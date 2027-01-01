package command

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/auth"
	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/testdb"
)

func TestInvalidArguments(t *testing.T) {
	for _, args := range [][]string{{"reset-password"}, {"claim-audios"}, {"other", "a@b.co"}, {"claim-audios", "a@b.co", "x"}} {
		err := Run(context.Background(), &config.EnvService{}, args, strings.NewReader(""), new(bytes.Buffer))
		if err == nil || err.Error() != usage {
			t.Errorf("%v: expected the usage, got %v", args, err)
		}
	}
}

func TestReadLine(t *testing.T) {
	for input, want := range map[string]string{
		"password\n": "password", "password\r\n": "password", "password": "password", " a b \nother\n": " a b ", "": "",
	} {
		if got, err := readLine(strings.NewReader(input)); err != nil || got != want {
			t.Errorf("%q: expected %q, got %q, error: %v", input, want, got, err)
		}
	}
}

// It needs a real PostgreSQL. See testdb.NewEmpty.
func TestCommands(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	// Config().ConnString() is the URL from before the database was replaced
	connConfig := pool.Config().ConnConfig
	env := &config.EnvService{DatabaseUrl: strings.Join([]string{
		"host=" + connConfig.Host, "port=" + fmt.Sprint(connConfig.Port), "user=" + connConfig.User,
		"password=" + connConfig.Password, "dbname=" + connConfig.Database}, " ")}

	authService := auth.NewAuthService(pool)
	if _, _, err := authService.Register(ctx, "ana@example.com", "correct password"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audio (id, name, extension, mime_type, path)
		SELECT gen_random_uuid(), '', '', '', '' FROM generate_series(1, 3)`); err != nil {
		t.Fatal(err)
	}

	run := func(input string, args ...string) (string, error) {
		output := new(bytes.Buffer)
		err := Run(ctx, env, args, strings.NewReader(input), output)
		return output.String(), err
	}

	for _, want := range []string{"3 audios given to ana@example.com\n", "0 audios given to ana@example.com\n"} {
		if output, err := run("", "claim-audios", "Ana@example.com"); err != nil || output != want {
			t.Errorf("expected %q, got %q, error: %v", want, output, err)
		}
	}

	output, err := run("another password\n", "reset-password", "ana@example.com")
	if err != nil || strings.Contains(output, "another password") {
		t.Errorf("unexpected output %q, error: %v", output, err)
	}
	if _, _, err := authService.Login(ctx, "ana@example.com", "another password"); err != nil {
		t.Error(err)
	}
	if _, err := run("short\n", "reset-password", "ana@example.com"); err == nil {
		t.Error("a short password was accepted")
	}
	for _, name := range []string{"reset-password", "claim-audios"} {
		if _, err := run("another password\n", name, "nobody@example.com"); err == nil {
			t.Errorf("%s accepted an unknown email", name)
		}
	}
}
