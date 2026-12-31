package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/NatanCastro/private-voice-mail/backend/internal/audio"
	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/database"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/middleware"
	"github.com/NatanCastro/private-voice-mail/backend/internal/rabbitmq"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streadway/amqp"
)

func run(ctx context.Context) (err error) {
	audio.CreateAudioFolder()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ERROR: %v", r)
		}
	}()

	mux := http.NewServeMux()

	envService := config.NewEnvService()

	middlewareStack := middleware.CreateStack(
		middleware.Logging,
		middleware.CORS(envService.CorsAllowedOrigin),
	)

	pool, err := pgxpool.New(ctx, envService.DatabaseUrl)
	if err != nil {
		return fmt.Errorf("Could not create the Database pool: %w", err)
	}
	defer pool.Close()
	// The pool connects lazily, so ping to fail at startup if the database is unreachable.
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("Could not connect to the Database: %w", err)
	}
	q := database.New(pool)

	rabbitClient, err := rabbitmq.NewRabbitClient(envService)
	if err != nil {
		return fmt.Errorf("Could not connnect to rabbitmq: %w", err)
	}
	defer rabbitClient.Close()

	msgs, err := rabbitClient.ConsumeMessages(envService.SttResponseRoute)
	if err != nil {
		return fmt.Errorf("Failed to consume messages: %w", err)
	}

	go func() {
		for d := range msgs {
			go func(delivery amqp.Delivery) {
				// Also acknowledge invalid responses: they would fail again
				defer delivery.Ack(false)

				response, err := audio.ParseSttResponse(delivery.Body)
				if err != nil {
					slog.Error("Ignoring stt response", slog.String("error", err.Error()), slog.String("body", string(delivery.Body)))
					return
				}
				if response.Status == audio.SttStatusFailure {
					fmt.Printf("stt response for %s: failure: %q\n", response.AudioId, response.Error)
					return
				}
				fmt.Printf("stt response for %s: transcript: %q\n", response.AudioId, *response.Transcript)
			}(d)
		}
	}()

	fileService := files.NewFileService(envService)
	audioService := audio.NewAudioService(rabbitClient, fileService, envService, q)
	audioController := audio.NewAudioController(audioService)

	audio.BindAudioRoutes(audioController, mux)

	fmt.Printf("INFO: starting server at http://%s\n", envService.ListenAddress)
	if err := http.ListenAndServe(envService.ListenAddress, middlewareStack(mux)); err != nil {
		return fmt.Errorf("Could not serve the API: %w", err)
	}
	return nil
}

func main() {
	ctx := context.Background()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
}
