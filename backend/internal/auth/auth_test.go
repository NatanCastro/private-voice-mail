package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
)

func TestPassword(t *testing.T) {
	ctx := context.Background()
	hash, err := hashPassword(ctx, "correct password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("unexpected hash: %s", hash)
	}
	if other, _ := hashPassword(ctx, "correct password"); other == hash {
		t.Error("the salt was repeated")
	}

	for password, want := range map[string]bool{"correct password": true, "Correct password": false, "": false} {
		if got, err := checkPassword(ctx, password, hash); err != nil || got != want {
			t.Errorf("%q: expected %v, got %v, error: %v", password, want, got, err)
		}
	}
	// Made with other parameters
	if ok, err := checkPassword(ctx, "password", "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"); err != nil || !ok {
		t.Errorf("hash with other parameters: %v, error: %v", ok, err)
	}
	if ok, err := checkPassword(ctx, "anything", unknownUserHash); err != nil || ok {
		t.Errorf("unknown user: %v, error: %v", ok, err)
	}
	for _, invalid := range []string{"", "x", "$argon2id$v=19$m=1,t=0,p=1$AAAA$AAAA", "$argon2id$v=19$m=1,t=1,p=1$AAAA$"} {
		if _, err := checkPassword(ctx, "anything", invalid); err == nil {
			t.Errorf("%q: expected an error", invalid)
		}
	}
}

func TestPasswordLength(t *testing.T) {
	for length, valid := range map[int]bool{9: false, 10: true, 128: true, 129: false} {
		if err := validatePassword(strings.Repeat("ã", length)); (err == nil) != valid {
			t.Errorf("%d characters: unexpected error %v", length, err)
		}
	}
}

func TestHashesWaitForTheirTurn(t *testing.T) {
	for range maxConcurrentHashes {
		hashSlots <- struct{}{}
	}
	defer func() {
		for range maxConcurrentHashes {
			<-hashSlots
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := hashPassword(ctx, "correct password"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected to be waiting until the deadline, got %v", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	for email, want := range map[string]string{
		" Ana@Example.COM\n":               "ana@example.com",
		"ana+x@localhost":                  "ana+x@localhost",
		"":                                 "",
		"ana":                              "",
		"@example.com":                     "",
		"ana@":                             "",
		"ana@a@example.com":                "",
		"ana b@example.com":                "",
		"ana@example..com":                 "",
		"ana@example.com\x00":              "",
		"Ana <ana@example.com>":            "",
		"аna@example.com":                  "", // the first letter is Cyrillic
		strings.Repeat("a", 250) + "@b.co": "",
	} {
		got, err := normalizeEmail(email)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: expected %q, got %q, error: %v", email, want, got, err)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(3, 30*time.Second)
	l.now = func() time.Time { return now }

	expect := func(key string, wantWait time.Duration) {
		t.Helper()
		wait, ok := l.take(key)
		if ok != (wantWait == 0) || (wait-wantWait).Abs() > time.Millisecond {
			t.Errorf("expected to wait %v, got %v, %v", wantWait, wait, ok)
		}
	}

	for range 3 {
		expect("a", 0)
	}
	expect("a", 10*time.Second)
	expect("b", 0)
	now = now.Add(4 * time.Second)
	expect("a", 6*time.Second)
	// Being refused doesn't make the wait longer
	now = now.Add(6 * time.Second)
	expect("a", 0)
	expect("a", 10*time.Second)

	l.giveBack("a")
	expect("a", 0)
	expect("a", 10*time.Second)
	// It never gets more than the limit
	now = now.Add(time.Hour)
	l.giveBack("a")
	for range 3 {
		expect("a", 0)
	}
	expect("a", 10*time.Second)
}

func TestLimiterMemory(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(1, time.Minute)
	l.now = func() time.Time { return now }
	l.maxKeys = 3

	for _, key := range []string{"a", "b", "c", "d", "e"} {
		now = now.Add(time.Second)
		if _, ok := l.take(key); !ok {
			t.Errorf("%s was refused", key)
		}
		if len(l.buckets) > 3 {
			t.Errorf("%d keys", len(l.buckets))
		}
	}
	// The most recent ones are still limited
	if _, ok := l.take("d"); ok {
		t.Error("d was forgotten")
	}
	now = now.Add(time.Hour)
	l.take("f")
	if len(l.buckets) != 1 {
		t.Errorf("expected only f, got %d keys", len(l.buckets))
	}
}

func TestClientIp(t *testing.T) {
	for address, want := range map[string]string{
		"192.0.2.1:1234":              "192.0.2.1",
		"[::ffff:192.0.2.1]:1234":     "192.0.2.1",
		"[2001:db8:1:2:3:4:5:6]:1234": "2001:db8:1:2::/64",
		"[fe80::1%eth0]:1234":         "fe80::/64",
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = address
		request.Header.Set("X-Forwarded-For", "198.51.100.1")
		if got := clientIp(request, false); got != want {
			t.Errorf("%s: expected %s, got %s", address, want, got)
		}
	}
}

func TestClientIpBehindProxy(t *testing.T) {
	for name, tt := range map[string]struct {
		forwarded []string
		want      string
	}{
		"one address":              {[]string{"198.51.100.1"}, "198.51.100.1"},
		"IPv6":                     {[]string{"2001:db8:1:2:3:4:5:6"}, "2001:db8:1:2::/64"},
		"address sent by client":   {[]string{"203.0.113.9, 198.51.100.1"}, "198.51.100.1"},
		"header sent by client":    {[]string{"203.0.113.9", "198.51.100.1"}, "198.51.100.1"},
		"without the header":       {nil, "192.0.2.1"},
		"header without addresses": {[]string{"198.51.100.1, unknown"}, "192.0.2.1"},
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "192.0.2.1:1234"
		for _, value := range tt.forwarded {
			request.Header.Add("X-Forwarded-For", value)
		}
		if got := clientIp(request, true); got != tt.want {
			t.Errorf("%s: expected %s, got %s", name, tt.want, got)
		}
	}
}

func newTestEnv(t *testing.T) *config.EnvService {
	t.Helper()
	env, err := config.NewEnvService()
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// The controller has no service here: these requests must be refused before it
// is used.
func TestInvalidCredentials(t *testing.T) {
	const json = "application/json"
	tests := map[string]struct{ path, contentType, body string }{
		"register without content type":     {"/auth/register", "", `{"email":"a@b.co","password":"1234567890"}`},
		"register with a form":              {"/auth/register", "text/plain", `{"email":"a@b.co","password":"1234567890"}`},
		"register with invalid JSON":        {"/auth/register", json, `{`},
		"register without email":            {"/auth/register", json, `{"password":"1234567890"}`},
		"register with a short password":    {"/auth/register", json, `{"email":"a@b.co","password":"123456789"}`},
		"register with a long password":     {"/auth/register", json, `{"email":"a@b.co","password":"` + strings.Repeat("x", 129) + `"}`},
		"register with a body too large":    {"/auth/register", json, `{"email":"a@b.co","password":"1234567890"}` + strings.Repeat(" ", 4096)},
		"login with a form":                 {"/auth/login", "application/x-www-form-urlencoded", "email=a@b.co&password=1234567890"},
		"login with an invalid email":       {"/auth/login", json, `{"email":"a","password":"1234567890"}`},
		"login without password":            {"/auth/login", json, `{"email":"a@b.co"}`},
		"logout with a form":                {"/auth/logout", "text/plain", ""},
		"login with an email of wrong type": {"/auth/login", json, `{"email":1,"password":"1234567890"}`},
	}

	mux := http.NewServeMux()
	BindAuthRoutes(NewAuthController(nil, newTestEnv(t)), mux)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			if tt.contentType != "" {
				request.Header.Set("Content-Type", tt.contentType)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d: %s", recorder.Code, recorder.Body)
			}
		})
	}
}
