package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	minPasswordLength = 10
	maxPasswordLength = 128
)

// One of the configurations of argon2id that OWASP recommends. Changing them
// keeps the saved passwords working, because each hash has its parameters.
const (
	argonMemory  = 19 * 1024 // KiB
	argonTime    = 2
	argonThreads = 1
	saltLength   = 16
	keyLength    = 32
)

const (
	// Each hash takes argonMemory, so this is what bounds the memory that
	// simultaneous requests can use: 76 MiB.
	maxConcurrentHashes = 4
	hashQueueTimeout    = 5 * time.Second
)

var errBusy = errors.New("too many passwords being checked")

var hashSlots = make(chan struct{}, maxConcurrentHashes)

// unknownUserHash is checked when there is no account with the email, so that
// the answer takes as long as with a wrong password.
var unknownUserHash = encodeHash(make([]byte, saltLength), make([]byte, keyLength))

func validatePassword(password string) error {
	if length := utf8.RuneCountInString(password); length < minPasswordLength || length > maxPasswordLength {
		return fmt.Errorf("the password must have %d to %d characters", minPasswordLength, maxPasswordLength)
	}
	return nil
}

// withHashSlot waits for its turn to run hash, or returns errBusy.
func withHashSlot(ctx context.Context, hash func()) error {
	timeout := time.NewTimer(hashQueueTimeout)
	defer timeout.Stop()

	select {
	case hashSlots <- struct{}{}:
	case <-timeout.C:
		return errBusy
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-hashSlots }()

	hash()
	return nil
}

func hashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("could not create the salt: %w", err)
	}

	var key []byte
	err := withHashSlot(ctx, func() {
		key = argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, keyLength)
	})
	if err != nil {
		return "", err
	}
	return encodeHash(salt, key), nil
}

func encodeHash(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func checkPassword(ctx context.Context, password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errors.New("unknown password hash format")
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false, fmt.Errorf("invalid password hash parameters: %w", err)
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("invalid password salt: %w", err)
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 || time == 0 || threads == 0 {
		return false, errors.New("invalid password hash")
	}

	var got []byte
	err = withHashSlot(ctx, func() {
		got = argon2.IDKey([]byte(password), salt, time, memory, threads, uint32(len(want)))
	})
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
