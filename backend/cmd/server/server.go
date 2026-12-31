package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/audio"
	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/database"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/middleware"
	"github.com/NatanCastro/private-voice-mail/backend/internal/rabbitmq"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streadway/amqp"
)

const (
	saveRetryDelay  = 5 * time.Second
	shutdownTimeout = 10 * time.Second
)

// saveSttResponses saves one response at a time until ctx is canceled. A
// response is only acknowledged once saved: if the API stops before that,
// RabbitMQ delivers it again.
func saveSttResponses(ctx context.Context, msgs <-chan amqp.Delivery, audioService *audio.AudioService) {
	for {
		select {
		case <-ctx.Done():
			return
		case delivery, ok := <-msgs:
			if !ok {
				return
			}
			if !saveSttResponse(ctx, delivery.Body, audioService) {
				return
			}
			// It fails if the connection was lost meanwhile. RabbitMQ then
			// delivers the response again, and saving it twice is harmless.
			if err := delivery.Ack(false); err != nil {
				slog.Error("Could not acknowledge the stt response", slog.String("error", err.Error()))
			}
		}
	}
}

// saveSttResponse retries until the response is saved or can be ignored. It
// returns false if ctx is canceled first.
func saveSttResponse(ctx context.Context, body []byte, audioService *audio.AudioService) bool {
	response, err := audio.ParseSttResponse(body)
	if err != nil {
		slog.Error("Ignoring stt response", slog.String("error", err.Error()), slog.String("body", string(body)))
		return true
	}

	for {
		err := audioService.SaveSttResponse(ctx, response)
		if err == nil {
			slog.Info("Stt response saved", slog.String("id", response.AudioId.String()), slog.String("status", response.Status))
			return true
		}
		if errors.Is(err, audio.ErrNotFound) {
			slog.Error("Ignoring stt response", slog.String("error", err.Error()))
			return true
		}
		if ctx.Err() != nil {
			return false
		}

		slog.Error("Trying to save the stt response again", slog.Duration("in", saveRetryDelay), slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
			return false
		case <-time.After(saveRetryDelay):
		}
	}
}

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

	fileService := files.NewFileService(envService)
	audioService := audio.NewAudioService(rabbitClient, fileService, envService, q)
	audioController := audio.NewAudioController(audioService)

	audio.BindAudioRoutes(audioController, mux)

	// Deferred after the clients are, so they are closed only once these stop
	ctx, stopBackground := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer stopBackground()

	background.Add(2)
	go func() {
		defer background.Done()
		saveSttResponses(ctx, msgs, audioService)
	}()
	go func() {
		defer background.Done()
		audioService.ResendSttRequests(ctx)
	}()

	fmt.Printf("INFO: starting server at http://%s\n", envService.ListenAddress)
	server := &http.Server{Addr: envService.ListenAddress, Handler: middlewareStack(mux)}
	serverError := make(chan error, 1)
	go func() { serverError <- server.ListenAndServe() }()

	select {
	case err := <-serverError:
		return fmt.Errorf("Could not run the server: %w", err)
	case <-ctx.Done():
	}

	fmt.Println("INFO: stopping server")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("Could not stop the server cleanly: %w", err)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
}
