package main

import (
	"context"
	"fmt"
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

	middlewareStack := middleware.CreateStack(middleware.Logging)

	envService := config.NewEnvService()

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
				fmt.Printf("response: %s", string(delivery.Body))
				delivery.Ack(false)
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
