// Package command has what the operator of the server can do from a terminal.
package command

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/NatanCastro/private-voice-mail/backend/internal/audio"
	"github.com/NatanCastro/private-voice-mail/backend/internal/auth"
	"github.com/NatanCastro/private-voice-mail/backend/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

const usage = `usage:
  server                          start the API
  server reset-password <email>   change the password of an account to the one
                                  read from the standard input, and end its sessions
  server claim-audios <email>     give the audios without an owner to an account`

// Run runs the command in args, which don't include the name of the program.
func Run(ctx context.Context, env *config.EnvService, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) != 2 || (args[0] != "reset-password" && args[0] != "claim-audios") {
		return errors.New(usage)
	}
	name, email := args[0], args[1]

	pool, err := pgxpool.New(ctx, env.DatabaseUrl)
	if err != nil {
		return fmt.Errorf("Could not create the Database pool: %w", err)
	}
	defer pool.Close()
	authService := auth.NewAuthService(pool)

	user, err := authService.FindUser(ctx, email)
	if err != nil {
		return err
	}

	if name == "claim-audios" {
		count, err := audio.NewAudioService(nil, nil, env, pool).Claim(ctx, user.Id)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%d audios given to %s\n", count, user.Email)
		return nil
	}

	fmt.Fprintf(stdout, "New password for %s (one line, shown as you type): ", user.Email)
	password, err := readLine(stdin)
	fmt.Fprintln(stdout)
	if err != nil {
		return err
	}
	if err := authService.ResetPassword(ctx, user.Email, password); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Password of %s changed, and its sessions ended\n", user.Email)
	return nil
}

// readLine keeps the spaces, which can be part of a password.
func readLine(reader io.Reader) (string, error) {
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("Could not read the password: %w", err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}
