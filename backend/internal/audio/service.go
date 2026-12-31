package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	audio, err := as.DatabaseQueries.GetAudioById(context.Background(), id)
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

	return "Audio sent to stt, the result will come soon", nil
}
