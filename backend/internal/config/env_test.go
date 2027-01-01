package config

import (
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	t.Setenv("MAX_AUDIO_MB", "2")
	t.Setenv("ACCOUNT_STORAGE_MB", "")
	t.Setenv("COOKIE_SECURE", "true")
	env, err := NewEnvService()
	if err != nil {
		t.Fatal(err)
	}
	if env.MaxAudioBytes != 2<<20 || env.AccountStorageBytes != 500<<20 || !env.CookieSecure || env.TrustProxy {
		t.Errorf("unexpected values: %+v", env)
	}
}

func TestInvalidVariables(t *testing.T) {
	variables := map[string]string{"MAX_AUDIO_MB": "25MB", "SIGNUPS_PER_IP": "0", "LOGIN_ATTEMPTS_PER_IP": "-1", "COOKIE_SECURE": "maybe", "TRUST_PROXY": "caddy"}
	for name, value := range variables {
		t.Setenv(name, value)
	}
	_, err := NewEnvService()
	if err == nil {
		t.Fatal("expected an error")
	}
	for name := range variables {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not in the error: %v", name, err)
		}
	}
}
