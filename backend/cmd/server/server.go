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

	"github.com/jackc/pgx/v5"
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

	middlewareStack := middleware.CreateStack(middleware.Logging)

	envService := config.NewEnvService()

	conn, err := pgx.Connect(ctx, envService.DatabaseUrl)
	if err != nil {
		return fmt.Errorf("Could not connect to the Database: %w", err)
	}
	defer conn.Close(context.Background())
	q := database.New(conn)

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

	fmt.Println("INFO: starting server at http://localhost:8000")
	http.ListenAndServe("localhost:8000", middlewareStack(mux))
	return nil
}

func main() {
	ctx := context.Background()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
	}
}
