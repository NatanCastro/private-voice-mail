package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/web"
)

const (
	sessionCookie   = "session"
	bodyReadTimeout = 10 * time.Second
)

// How long it takes to get all the attempts of each limit back.
//
// Behind Docker's port mapping, or a proxy without TRUST_PROXY, every client
// can have the same IP. So the limits by IP must be enough for everybody
// together, and give the attempts back fast. What slows down guessing a
// password is the limit by account. It can also refuse its owner, so it counts
// only failures and gives one attempt back every 30 seconds. Sessions already
// open are never affected.
const (
	loginAccountWindow = 5 * time.Minute
	loginIpWindow      = time.Minute
	signUpIpWindow     = time.Hour
)

func BindAuthRoutes(ac *AuthController, mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register", ac.Register)
	mux.HandleFunc("POST /auth/login", ac.Login)
	mux.HandleFunc("POST /auth/logout", ac.Logout)
	mux.Handle("GET /auth/me", ac.RequireUser(http.HandlerFunc(ac.Me)))
}

type AuthController struct {
	service      *AuthService
	cookieSecure bool
	trustProxy   bool
	maxJsonBytes int64
	// Of requests that need a session and don't have it
	maxDrainBytes int64

	loginsByAccount *limiter
	loginsByIp      *limiter
	signUpsByIp     *limiter
}

func NewAuthController(service *AuthService, env *config.EnvService) *AuthController {
	return &AuthController{
		service:      service,
		cookieSecure: env.CookieSecure,
		trustProxy:   env.TrustProxy,
		maxJsonBytes: env.MaxJsonBytes,
		// An audio of the maximum size, and the rest of its form
		maxDrainBytes: env.MaxAudioBytes + 64<<10,

		loginsByAccount: newLimiter(env.LoginAttemptsPerAccount, loginAccountWindow),
		loginsByIp:      newLimiter(env.LoginAttemptsPerIp, loginIpWindow),
		signUpsByIp:     newLimiter(env.SignUpsPerIp, signUpIpWindow),
	}
}

type contextKey struct{}

// WithUser is what RequireUser does for the handlers after it.
func WithUser(ctx context.Context, user *User) context.Context {
	return context.WithValue(ctx, contextKey{}, user)
}

// CurrentUser can only be called from handlers behind RequireUser.
func CurrentUser(ctx context.Context) *User {
	return ctx.Value(contextKey{}).(*User)
}

// RequireUser answers 401 unless there is a valid session. It still receives
// the audio of an upload, so that the browser gets the answer.
func (ac *AuthController) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := ac.service.FindSession(r.Context(), sessionToken(r))
		if err != nil {
			web.DrainBody(w, r, ac.maxDrainBytes)
		}
		if errors.Is(err, ErrNoSession) {
			http.Error(w, "not signed in", http.StatusUnauthorized)
			return
		}
		if err != nil {
			slog.Error("ERROR: Could not check the session", slog.String("error", err.Error()))
			http.Error(w, "Something went wrong while checking the session", http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
	})
}

func (ac *AuthController) Register(w http.ResponseWriter, r *http.Request) {
	email, password, ok := ac.readCredentials(w, r)
	if !ok {
		return
	}
	// Before the limit, so that typing mistakes don't use the attempts
	if err := validatePassword(password); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if wait, ok := ac.signUpsByIp.take(clientIp(r, ac.trustProxy)); !ok {
		tooManyRequests(w, wait)
		return
	}

	user, token, err := ac.service.Register(r.Context(), email, password)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	ac.signIn(w, r, http.StatusCreated, user, token)
}

func (ac *AuthController) Login(w http.ResponseWriter, r *http.Request) {
	email, password, ok := ac.readCredentials(w, r)
	if !ok {
		return
	}
	if wait, ok := ac.loginsByIp.take(clientIp(r, ac.trustProxy)); !ok {
		tooManyRequests(w, wait)
		return
	}
	// The same for unknown emails, or the 429 would tell which ones exist.
	// Taken before the check, so that parallel attempts can't pass the limit.
	if wait, ok := ac.loginsByAccount.take(email); !ok {
		tooManyRequests(w, wait)
		return
	}

	user, token, err := ac.service.Login(r.Context(), email, password)
	if !errors.Is(err, ErrWrongCredentials) {
		ac.loginsByAccount.giveBack(email)
	}
	if err != nil {
		writeAuthError(w, err)
		return
	}
	ac.signIn(w, r, http.StatusOK, user, token)
}

// signIn replaces the session that the browser already had, if any.
func (ac *AuthController) signIn(w http.ResponseWriter, r *http.Request, status int, user *User, token string) {
	if err := ac.service.Logout(r.Context(), sessionToken(r)); err != nil {
		slog.Error("ERROR: Could not end the previous session", slog.String("error", err.Error()))
	}
	http.SetCookie(w, ac.newCookie(token, int(sessionDuration.Seconds())))
	web.WriteJSON(w, status, user)
}

func (ac *AuthController) Logout(w http.ResponseWriter, r *http.Request) {
	// There is no body to read, so the Content-Type is optional. But it can't be
	// one of those that a form of another site can send.
	if r.Header.Get("Content-Type") != "" && !isJSON(r) {
		http.Error(w, "request Content-Type isn't application/json", http.StatusBadRequest)
		return
	}

	// The cookie is kept if this fails: the session would still be valid
	if err := ac.service.Logout(r.Context(), sessionToken(r)); err != nil {
		slog.Error("ERROR: Could not sign out", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while signing out", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, ac.newCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (ac *AuthController) Me(w http.ResponseWriter, r *http.Request) {
	web.WriteJSON(w, http.StatusOK, CurrentUser(r.Context()))
}

func (ac *AuthController) newCookie(token string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   ac.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// isJSON matters because other sites can't send JSON without a preflight,
// which CORS refuses, while they can send forms.
func isJSON(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

// readCredentials returns a normalized email. If it returns false, the request
// was already answered.
func (ac *AuthController) readCredentials(w http.ResponseWriter, r *http.Request) (email, password string, ok bool) {
	if !isJSON(r) {
		http.Error(w, "request Content-Type isn't application/json", http.StatusBadRequest)
		return "", "", false
	}

	web.SetReadTimeout(w, bodyReadTimeout)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, ac.maxJsonBytes))
	web.SetReadTimeout(w, 0)
	var credentials struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err != nil || json.Unmarshal(body, &credentials) != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return "", "", false
	}

	email, err = normalizeEmail(credentials.Email)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", "", false
	}
	if credentials.Password == "" {
		http.Error(w, "missing password", http.StatusBadRequest)
		return "", "", false
	}
	return email, credentials.Password, true
}

func tooManyRequests(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(wait.Seconds())))))
	http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
}

func writeAuthError(w http.ResponseWriter, err error) {
	var invalid InvalidInputError
	switch {
	case errors.As(err, &invalid):
		http.Error(w, invalid.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrEmailTaken):
		http.Error(w, ErrEmailTaken.Error(), http.StatusConflict)
	case errors.Is(err, ErrWrongCredentials):
		http.Error(w, ErrWrongCredentials.Error(), http.StatusUnauthorized)
	case errors.Is(err, errBusy):
		tooManyRequests(w, hashQueueTimeout)
	default:
		slog.Error("ERROR: Could not sign in or up", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
	}
}
