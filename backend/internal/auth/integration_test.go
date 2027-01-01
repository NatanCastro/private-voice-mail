package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/testdb"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests need a real PostgreSQL. See testdb.NewEmpty.

const testPassword = "correct password"

type api struct {
	t    *testing.T
	pool *pgxpool.Pool
	mux  *http.ServeMux
}

func newApi(t *testing.T, env *config.EnvService) *api {
	pool := testdb.New(t)
	mux := http.NewServeMux()
	BindAuthRoutes(NewAuthController(NewAuthService(pool), env), mux)
	return &api{t, pool, mux}
}

func (a *api) send(method, path, body string, cookie *http.Cookie) *http.Response {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	a.mux.ServeHTTP(recorder, request)
	return recorder.Result()
}

func (a *api) expect(response *http.Response, status int) *http.Response {
	a.t.Helper()
	if response.StatusCode != status {
		a.t.Fatalf("expected status %d, got %d", status, response.StatusCode)
	}
	return response
}

func credentials(email, password string) string {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(body)
}

func (a *api) count(sql string, args ...any) int {
	a.t.Helper()
	var count int
	if err := a.pool.QueryRow(context.Background(), sql, args...).Scan(&count); err != nil {
		a.t.Fatal(err)
	}
	return count
}

func TestSessions(t *testing.T) {
	a := newApi(t, newTestEnv(t))

	a.expect(a.send("GET", "/auth/me", "", nil), 401)
	a.expect(a.send("POST", "/auth/logout", "", nil), 204)

	response := a.expect(a.send("POST", "/auth/register", credentials(" Ana@Example.com", testPassword), nil), 201)
	cookie := response.Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure || cookie.MaxAge != 30*24*3600 || cookie.Path != "/" {
		t.Errorf("unexpected cookie: %+v", cookie)
	}
	var user User
	if err := json.NewDecoder(response.Body).Decode(&user); err != nil || user.Email != "ana@example.com" {
		t.Errorf("unexpected user: %+v, error: %v", user, err)
	}
	a.expect(a.send("POST", "/auth/register", credentials("ANA@example.com", testPassword), nil), 409)
	a.expect(a.send("GET", "/auth/me", "", cookie), 200)

	if n := a.count("SELECT count(*) FROM sessions WHERE encode(token_hash, 'escape') LIKE '%' || $1 || '%'", cookie.Value); n != 0 {
		t.Error("the token is in the database")
	}

	// Signing in again replaces the session of the browser
	second := a.expect(a.send("POST", "/auth/login", credentials("ana@example.com", testPassword), cookie), 200).Cookies()[0]
	if second.Value == cookie.Value {
		t.Error("the token was reused")
	}
	a.expect(a.send("GET", "/auth/me", "", cookie), 401)
	a.expect(a.send("GET", "/auth/me", "", second), 200)

	a.expect(a.send("POST", "/auth/logout", "", second), 204)
	a.expect(a.send("GET", "/auth/me", "", second), 401)

	// Expired
	third := a.expect(a.send("POST", "/auth/login", credentials("ana@example.com", testPassword), nil), 200).Cookies()[0]
	if _, err := a.pool.Exec(context.Background(), "UPDATE sessions SET expires_at = now()"); err != nil {
		t.Fatal(err)
	}
	a.expect(a.send("GET", "/auth/me", "", third), 401)
	if err := NewAuthService(a.pool).DeleteExpiredSessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := a.count("SELECT count(*) FROM sessions"); n != 0 {
		t.Errorf("%d sessions left", n)
	}
}

func TestWrongCredentialsLookTheSame(t *testing.T) {
	a := newApi(t, newTestEnv(t))
	a.expect(a.send("POST", "/auth/register", credentials("ana@example.com", testPassword), nil), 201)

	var bodies []string
	for _, email := range []string{"ana@example.com", "nobody@example.com"} {
		response := a.expect(a.send("POST", "/auth/login", credentials(email, "wrong password"), nil), 401)
		body := new(strings.Builder)
		response.Write(body)
		bodies = append(bodies, body.String())
	}
	if bodies[0] != bodies[1] {
		t.Errorf("different answers:\n%s\n%s", bodies[0], bodies[1])
	}
}

func TestSimultaneousSignUps(t *testing.T) {
	a := newApi(t, newTestEnv(t))

	var mu sync.Mutex
	statuses := map[int]int{}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := a.send("POST", "/auth/register", credentials("ana@example.com", testPassword), nil)
			mu.Lock()
			defer mu.Unlock()
			statuses[response.StatusCode]++
		}()
	}
	wg.Wait()
	if statuses[201] != 1 || statuses[409] != 9 {
		t.Errorf("unexpected statuses: %v", statuses)
	}
}

func TestLimits(t *testing.T) {
	env := newTestEnv(t)
	env.LoginAttemptsPerAccount, env.LoginAttemptsPerIp, env.SignUpsPerIp = 3, 12, 2
	a := newApi(t, env)

	expectLimited := func(response *http.Response) {
		t.Helper()
		a.expect(response, 429)
		if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err != nil || seconds < 1 {
			t.Errorf("unexpected Retry-After: %q", response.Header.Get("Retry-After"))
		}
	}

	a.expect(a.send("POST", "/auth/register", credentials("ana@example.com", testPassword), nil), 201)
	// It doesn't count, because it is refused before any work
	a.expect(a.send("POST", "/auth/register", credentials("bia@example.com", "short"), nil), 400)
	a.expect(a.send("POST", "/auth/register", credentials("bia@example.com", testPassword), nil), 201)
	expectLimited(a.send("POST", "/auth/register", credentials("caio@example.com", testPassword), nil))

	// Only failures count for the account
	for range 5 {
		a.expect(a.send("POST", "/auth/login", credentials("ana@example.com", testPassword), nil), 200)
	}
	// An unknown email has the same limit
	for _, email := range []string{"ana@example.com", "nobody@example.com"} {
		for range 3 {
			a.expect(a.send("POST", "/auth/login", credentials(email, "wrong password"), nil), 401)
		}
	}
	// Refused because of the account, and it is the 12th attempt of the IP
	expectLimited(a.send("POST", "/auth/login", credentials("ana@example.com", testPassword), nil))
	// Refused because of the IP. One attempt comes back every 5 seconds, so a
	// slow machine may need a few more to run out of them.
	for range 20 {
		if response := a.send("POST", "/auth/login", credentials("bia@example.com", testPassword), nil); response.StatusCode != 200 {
			expectLimited(response)
			return
		}
	}
	t.Error("the attempts of the IP never ran out")
}

func TestResetPassword(t *testing.T) {
	a := newApi(t, newTestEnv(t))
	ana := a.expect(a.send("POST", "/auth/register", credentials("ana@example.com", testPassword), nil), 201).Cookies()[0]
	bia := a.expect(a.send("POST", "/auth/register", credentials("bia@example.com", testPassword), nil), 201).Cookies()[0]

	service := NewAuthService(a.pool)
	old, err := service.queries.GetUserByEmail(context.Background(), "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(context.Background(), "ana@example.com", "another password"); err != nil {
		t.Fatal(err)
	}

	a.expect(a.send("GET", "/auth/me", "", ana), 401)
	a.expect(a.send("GET", "/auth/me", "", bia), 200)
	a.expect(a.send("POST", "/auth/login", credentials("ana@example.com", testPassword), nil), 401)
	a.expect(a.send("POST", "/auth/login", credentials("ana@example.com", "another password"), nil), 200)

	// A sign-in that checked the old password just before the change
	if _, err := createSession(context.Background(), service.queries, old.ID, old.PasswordHash); err != ErrWrongCredentials {
		t.Errorf("expected ErrWrongCredentials, got %v", err)
	}
}
