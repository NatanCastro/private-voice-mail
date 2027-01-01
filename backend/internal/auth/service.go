package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/database"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrEmailTaken       = errors.New("there is already an account with this email")
	ErrWrongCredentials = errors.New("wrong email or password")
	ErrNoSession        = errors.New("not signed in")
	ErrUnknownUser      = errors.New("there is no account with this email")
)

// InvalidInputError has a message that can be shown to the user.
type InvalidInputError struct{ message string }

func (e InvalidInputError) Error() string { return e.message }

const (
	sessionDuration = 30 * 24 * time.Hour
	tokenLength     = 32
	maxEmailLength  = 254
	databaseTimeout = 10 * time.Second
)

type User struct {
	Id    uuid.UUID `json:"id"`
	Email string    `json:"email"`
}

type AuthService struct {
	pool    *pgxpool.Pool
	queries *database.Queries
}

func NewAuthService(pool *pgxpool.Pool) *AuthService {
	return &AuthService{pool: pool, queries: database.New(pool)}
}

// normalizeEmail returns what identifies an account. Only the obviously wrong
// emails are refused, since the only real check would be to send a message.
func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	invalid := InvalidInputError{"invalid email"}
	if len(email) > maxEmailLength {
		return "", invalid
	}
	// ASCII only: other letters can look the same and be different emails
	for _, char := range email {
		if char <= ' ' || char > '~' {
			return "", invalid
		}
	}
	name, domain, found := strings.Cut(email, "@")
	if !found || name == "" || domain == "" || strings.ContainsAny(domain, "@,;:<>()[]\\\"/") ||
		strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", invalid
	}
	return email, nil
}

// Register creates an account from a normalized email, and signs it in.
func (as *AuthService) Register(ctx context.Context, email, password string) (*User, string, error) {
	if err := validatePassword(password); err != nil {
		return nil, "", InvalidInputError{err.Error()}
	}
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return nil, "", fmt.Errorf("Could not hash the password: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	user := &User{Id: uuid.New(), Email: email}
	var token string
	err = pgx.BeginFunc(ctx, as.pool, func(tx pgx.Tx) error {
		q := as.queries.WithTx(tx)
		_, err := q.InsertUser(ctx, database.InsertUserParams{ID: user.Id, Email: email, PasswordHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEmailTaken
		}
		if err != nil {
			return err
		}
		token, err = createSession(ctx, q, user.Id, hash)
		return err
	})
	if err != nil {
		return nil, "", fmt.Errorf("Could not create the account: %w", err)
	}
	return user, token, nil
}

// Login returns ErrWrongCredentials, after the same work, both for an unknown
// email and for a wrong password.
func (as *AuthService) Login(ctx context.Context, email, password string) (*User, string, error) {
	queryCtx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	user, err := as.queries.GetUserByEmail(queryCtx, email)
	known := !errors.Is(err, pgx.ErrNoRows)
	if known && err != nil {
		return nil, "", fmt.Errorf("Could not find the account: %w", err)
	}

	hash := user.PasswordHash
	if !known {
		hash = unknownUserHash
	}
	correct, err := checkPassword(ctx, password, hash)
	if err != nil {
		return nil, "", fmt.Errorf("Could not check the password: %w", err)
	}
	if !known || !correct {
		return nil, "", ErrWrongCredentials
	}

	sessionCtx, cancelSession := context.WithTimeout(ctx, databaseTimeout)
	defer cancelSession()
	token, err := createSession(sessionCtx, as.queries, user.ID, hash)
	if err != nil {
		return nil, "", fmt.Errorf("Could not create the session: %w", err)
	}
	return &User{Id: user.ID, Email: user.Email}, token, nil
}

// createSession returns the token of a new session. passwordHash is the one
// that was checked: if it is no longer the current one, there is no session.
func createSession(ctx context.Context, q *database.Queries, userId uuid.UUID, passwordHash string) (string, error) {
	token := make([]byte, tokenLength)
	if _, err := rand.Read(token); err != nil {
		return "", fmt.Errorf("could not create the token: %w", err)
	}
	hash := sha256.Sum256(token)

	rows, err := q.InsertSession(ctx, database.InsertSessionParams{
		TokenHash:    hash[:],
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(sessionDuration), Valid: true},
		UserID:       userId,
		PasswordHash: passwordHash,
	})
	if err != nil {
		return "", err
	}
	if rows == 0 {
		return "", ErrWrongCredentials
	}
	return base64.RawURLEncoding.EncodeToString(token), nil
}

// hashToken returns false if the token can't be one of ours.
func hashToken(token string) ([]byte, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != tokenLength {
		return nil, false
	}
	hash := sha256.Sum256(decoded)
	return hash[:], true
}

// FindSession returns ErrNoSession if the token is invalid or expired.
func (as *AuthService) FindSession(ctx context.Context, token string) (*User, error) {
	hash, ok := hashToken(token)
	if !ok {
		return nil, ErrNoSession
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	user, err := as.queries.GetSessionUser(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("Could not find the session: %w", err)
	}
	return &User{Id: user.ID, Email: user.Email}, nil
}

// Logout does nothing if there is no such session.
func (as *AuthService) Logout(ctx context.Context, token string) error {
	hash, ok := hashToken(token)
	if !ok {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	if err := as.queries.DeleteSession(ctx, hash); err != nil {
		return fmt.Errorf("Could not delete the session: %w", err)
	}
	return nil
}

func (as *AuthService) DeleteExpiredSessions(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	if err := as.queries.DeleteExpiredSessions(ctx); err != nil {
		return fmt.Errorf("Could not delete the expired sessions: %w", err)
	}
	return nil
}

// FindUser returns ErrUnknownUser if nobody has the email.
func (as *AuthService) FindUser(ctx context.Context, email string) (*User, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	user, err := as.queries.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownUser
	}
	if err != nil {
		return nil, fmt.Errorf("Could not find the account: %w", err)
	}
	return &User{Id: user.ID, Email: user.Email}, nil
}

// ResetPassword also ends every session of the account.
func (as *AuthService) ResetPassword(ctx context.Context, email, password string) error {
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	if err := validatePassword(password); err != nil {
		return InvalidInputError{err.Error()}
	}
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return fmt.Errorf("Could not hash the password: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	err = pgx.BeginFunc(ctx, as.pool, func(tx pgx.Tx) error {
		q := as.queries.WithTx(tx)
		id, err := q.UpdatePassword(ctx, database.UpdatePasswordParams{Email: email, PasswordHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownUser
		}
		if err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
	if err != nil {
		return fmt.Errorf("Could not reset the password: %w", err)
	}
	return nil
}
