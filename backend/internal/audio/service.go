package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/database"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/rabbitmq"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("audio not found")

// sttLanguage is the language of every audio, until the user can choose it.
const sttLanguage = "portuguese"

const (
	databaseTimeout = 10 * time.Second
	resendInterval  = 30 * time.Second
)

type AudioService struct {
	RabbitMQClient  *rabbitmq.RabbitClient
	FileService     *files.FileService
	EnvService      *config.EnvService
	DatabaseQueries *database.Queries
}

func NewAudioService(
	rabbitMQClient *rabbitmq.RabbitClient,
	fileService *files.FileService,
	envService *config.EnvService,
	databaseQueries *database.Queries,
) *AudioService {
	return &AudioService{
		RabbitMQClient:  rabbitMQClient,
		FileService:     fileService,
		EnvService:      envService,
		DatabaseQueries: databaseQueries,
	}
}

func (as *AudioService) Save(fileName, mimeType string, audioData []byte) (uuid.UUID, error) {
	fileId := uuid.New()
	fileParts := strings.Split(fileName, ".")
	fileExtention := fileParts[len(fileParts)-1]
	newFileName := fmt.Sprintf("%s.%s", fileId, fileExtention)

	path, err := as.FileService.Save("http", "files", newFileName, audioData)

	if err != nil {
		return uuid.Nil, err
	}

	_, err = as.DatabaseQueries.InsertAudio(context.Background(), database.InsertAudioParams{
		ID:        fileId,
		Name:      fileName,
		Extension: fileExtention,
		MimeType:  mimeType,
		Path:      path,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("Could not save audio in the database: %w", err)
	}

	return fileId, nil
}

func (as *AudioService) FindOne(id uuid.UUID) (*Audio, error) {
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()

	audio, err := as.DatabaseQueries.GetAudioById(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("Could not find audio with Id %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("Could not find audio with Id %s: %w", id, err)
	}

	return &Audio{
		Id:        audio.ID,
		Name:      audio.Name,
		Extension: audio.Extension,
		MimeType:  audio.MimeType,
		Path:      audio.Path,

		Status:     audio.TranscriptionStatus,
		Transcript: audio.Transcript,
		Error:      audio.TranscriptionError,
	}, nil
}

func (as *AudioService) SendAudioToStt(id uuid.UUID, language string) (string, error) {
	audio, err := as.FindOne(id)
	if err != nil {
		return "", fmt.Errorf("Could not send audio to stt: %w", err)
	}

	message, err := json.Marshal(SttRequest{AudioId: id, AudioUrl: audio.Path, Language: language})
	if err != nil {
		return "", fmt.Errorf("Could not send audio to stt: %w", err)
	}
	err = as.RabbitMQClient.PublishMessage(as.EnvService.SttRequestRoute, message)
	if err != nil {
		return "", fmt.Errorf("Could not send audio to stt: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	if err := as.DatabaseQueries.MarkSttRequested(ctx, id); err != nil {
		return "", fmt.Errorf("Audio sent to stt, but could not save that it was: %w", err)
	}

	return "Audio sent to stt, the result will come soon", nil
}

// ResendSttRequests sends, now and periodically until ctx is canceled, the
// transcription requests that could not be sent when the audio was uploaded.
func (as *AudioService) ResendSttRequests(ctx context.Context) {
	ticker := time.NewTicker(resendInterval)
	defer ticker.Stop()

	for {
		if err := as.resendSttRequests(ctx); err != nil && ctx.Err() == nil {
			slog.Error("Could not resend the transcription requests, trying again later", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// resendSttRequests stops at the first error: the others would fail as well.
func (as *AudioService) resendSttRequests(ctx context.Context) error {
	listCtx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	ids, err := as.DatabaseQueries.ListAudiosToRequestStt(listCtx)
	if err != nil {
		return fmt.Errorf("Could not list the audios without a transcription request: %w", err)
	}

	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := as.SendAudioToStt(id, sttLanguage); err != nil {
			return err
		}
		slog.Info("Transcription request resent", slog.String("id", id.String()))
	}
	return nil
}

// SaveSttResponse can be called again with the same response. A failure never
// replaces a transcript. It returns ErrNotFound if the audio does not exist.
func (as *AudioService) SaveSttResponse(ctx context.Context, response *SttResponse) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	var rows int64
	var err error
	if response.Status == SttStatusFailure {
		rows, err = as.DatabaseQueries.SaveTranscriptionError(ctx, database.SaveTranscriptionErrorParams{
			ID:                 response.AudioId,
			TranscriptionError: withoutNul(response.Error),
		})
	} else {
		rows, err = as.DatabaseQueries.SaveTranscript(ctx, database.SaveTranscriptParams{
			ID:         response.AudioId,
			Transcript: withoutNul(*response.Transcript),
		})
	}
	if err != nil {
		return fmt.Errorf("Could not save the stt response for %s: %w", response.AudioId, err)
	}
	if rows == 0 {
		return fmt.Errorf("Could not save the stt response for %s: %w", response.AudioId, ErrNotFound)
	}
	return nil
}

// withoutNul removes the only character that JSON allows and PostgreSQL
// doesn't: saving it would fail forever.
func withoutNul(text string) string {
	return strings.ReplaceAll(text, "\x00", "")
}
