package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/database"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/rabbitmq"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound    = errors.New("audio not found")
	ErrStorageFull = errors.New("account storage full")
)

// sttLanguage is the language of every audio, until the user can choose it.
const sttLanguage = "portuguese"

const (
	databaseTimeout = 10 * time.Second
	resendInterval  = 30 * time.Second

	pageSize = 20

	// Of the columns in the database
	maxNameLength     = 255
	maxMimeTypeLength = 100
)

type AudioService struct {
	RabbitMQClient  rabbitmq.RabbitClientInterface
	FileService     *files.FileService
	EnvService      *config.EnvService
	DatabaseQueries *database.Queries
	pool            *pgxpool.Pool
}

func NewAudioService(
	rabbitMQClient rabbitmq.RabbitClientInterface,
	fileService *files.FileService,
	envService *config.EnvService,
	pool *pgxpool.Pool,
) *AudioService {
	return &AudioService{
		RabbitMQClient:  rabbitMQClient,
		FileService:     fileService,
		EnvService:      envService,
		DatabaseQueries: database.New(pool),
		pool:            pool,
	}
}

// Upload is a file sent by a user. Its name and type can be anything.
type Upload struct {
	FileName string
	MimeType string
	Data     io.Reader
	Size     int64
}

var safeExtension = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)

// Save returns ErrStorageFull if the file doesn't fit in the user's storage.
func (as *AudioService) Save(ctx context.Context, userId uuid.UUID, upload Upload) (uuid.UUID, error) {
	// It can't stop halfway if the client disconnects
	ctx = context.WithoutCancel(ctx)

	// It is checked again when the audio is inserted. This only avoids sending
	// files that won't fit.
	if err := as.checkStorage(ctx, as.DatabaseQueries, userId, upload.Size); err != nil {
		return uuid.Nil, err
	}

	id := uuid.New()
	storedName := id.String()
	extension := ""
	if i := strings.LastIndex(upload.FileName, "."); i >= 0 && safeExtension.MatchString(upload.FileName[i+1:]) {
		extension = upload.FileName[i+1:]
		storedName += "." + extension
	}
	path := as.FileService.Path(storedName)

	// If anything fails from here on, even the API itself, the file is deleted
	// later. insertAudio cancels that.
	if err := as.scheduleFileDeletion(ctx, path, unfinishedUploadDelay); err != nil {
		return uuid.Nil, fmt.Errorf("Could not save audio in the database: %w", err)
	}
	if err := as.FileService.Save(ctx, path, upload.Data, upload.Size); err != nil {
		return uuid.Nil, err
	}

	err := as.insertAudio(ctx, database.InsertAudioParams{
		ID:        id,
		UserID:    userId,
		Name:      cleanFileName(upload.FileName),
		Extension: extension,
		MimeType:  cleanMimeType(upload.MimeType),
		Path:      path,
		Size:      upload.Size,
	})
	if errors.Is(err, ErrStorageFull) {
		as.deleteFile(ctx, path)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("Could not save audio in the database: %w", err)
	}
	return id, nil
}

// insertAudio locks the user, so that simultaneous uploads can't each see the
// storage without the others and exceed it together.
func (as *AudioService) insertAudio(ctx context.Context, audio database.InsertAudioParams) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	return pgx.BeginFunc(ctx, as.pool, func(tx pgx.Tx) error {
		q := as.DatabaseQueries.WithTx(tx)
		if _, err := q.LockUser(ctx, audio.UserID); err != nil {
			return err
		}
		if err := as.checkStorage(ctx, q, audio.UserID, audio.Size); err != nil {
			return err
		}
		rows, err := q.RemoveFileDeletion(ctx, audio.Path)
		if err != nil {
			return err
		}
		if rows == 0 {
			return errors.New("the upload took so long that its file was deleted")
		}
		return q.InsertAudio(ctx, audio)
	})
}

func (as *AudioService) checkStorage(ctx context.Context, q *database.Queries, userId uuid.UUID, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	used, err := q.GetUserStorage(ctx, userId)
	if err != nil {
		return fmt.Errorf("Could not get the storage in use: %w", err)
	}
	if used+size > as.EnvService.AccountStorageBytes {
		return ErrStorageFull
	}
	return nil
}

// cleanFileName makes the name fit in the database, without invisible
// characters, which could also disguise it.
func cleanFileName(name string) string {
	name = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return -1
		}
		return char
	}, strings.ToValidUTF8(name, "\uFFFD"))

	if runes := []rune(name); len(runes) > maxNameLength {
		name = string(runes[:maxNameLength])
	}
	return name
}

func cleanMimeType(mimeType string) string {
	mimeType = withoutNul(strings.ToValidUTF8(mimeType, ""))
	if len(mimeType) > maxMimeTypeLength {
		return ""
	}
	return mimeType
}

func toAudio(audio database.Audio) Audio {
	return Audio{
		Id:        audio.ID,
		Name:      audio.Name,
		Extension: audio.Extension,
		MimeType:  audio.MimeType,
		Size:      audio.Size,

		Status:     audio.TranscriptionStatus,
		Transcript: audio.Transcript,
		Error:      audio.TranscriptionError,

		CreatedAt: audio.CreatedAt.Time.UTC(),
	}
}

// findOne returns ErrNotFound also if the audio isn't of the user.
func (as *AudioService) findOne(ctx context.Context, userId, id uuid.UUID) (*database.Audio, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	audio, err := as.DatabaseQueries.GetUserAudio(ctx, database.GetUserAudioParams{ID: id, UserID: userId})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("Could not find audio with Id %s: %w", id, err)
	}
	return &audio, nil
}

func (as *AudioService) FindOne(ctx context.Context, userId, id uuid.UUID) (*Audio, error) {
	found, err := as.findOne(ctx, userId, id)
	if err != nil {
		return nil, err
	}
	audio := toAudio(*found)
	return &audio, nil
}

// List returns one page, starting at 1, with the newest audios first.
func (as *AudioService) List(ctx context.Context, userId uuid.UUID, page int) (*ListAudiosResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	// One more than the page, to know if there is another one
	found, err := as.DatabaseQueries.ListUserAudios(ctx, database.ListUserAudiosParams{
		UserID: userId,
		Limit:  pageSize + 1,
		Offset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, fmt.Errorf("Could not list the audios: %w", err)
	}

	hasMore := len(found) > pageSize
	if hasMore {
		found = found[:pageSize]
	}
	audios := make([]Audio, 0, len(found))
	for _, audio := range found {
		audios = append(audios, toAudio(audio))
	}
	return &ListAudiosResponse{Audios: audios, HasMore: hasMore}, nil
}

// OpenFile returns the audio and the response of the file server, whose body
// the caller must close. See FileService.Open.
func (as *AudioService) OpenFile(ctx context.Context, userId, id uuid.UUID, method string, header http.Header) (*Audio, *http.Response, error) {
	found, err := as.findOne(ctx, userId, id)
	if err != nil {
		return nil, nil, err
	}
	response, err := as.FileService.Open(ctx, method, found.Path, header)
	if err != nil {
		return nil, nil, fmt.Errorf("Could not open the file of audio %s: %w", id, err)
	}
	audio := toAudio(*found)
	return &audio, response, nil
}

// Delete returns ErrNotFound if the user has no such audio. The audio stops
// existing at once. If its file can't be deleted now, it is deleted later.
func (as *AudioService) Delete(ctx context.Context, userId, id uuid.UUID) error {
	ctx = context.WithoutCancel(ctx)
	queryCtx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	path, err := as.DatabaseQueries.DeleteUserAudio(queryCtx, database.DeleteUserAudioParams{ID: id, UserID: userId})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("Could not delete audio with Id %s: %w", id, err)
	}
	as.deleteFile(ctx, path)
	return nil
}

// Claim gives the user every audio without an owner, and returns how many.
func (as *AudioService) Claim(ctx context.Context, userId uuid.UUID) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	count, err := as.DatabaseQueries.ClaimAudios(ctx, userId)
	if err != nil {
		return 0, fmt.Errorf("Could not claim the audios: %w", err)
	}
	return count, nil
}

func (as *AudioService) SendAudioToStt(id uuid.UUID, language string) (string, error) {
	findCtx, cancelFind := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancelFind()
	path, err := as.DatabaseQueries.GetAudioPath(findCtx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("Could not send audio to stt: %w", err)
	}

	message, err := json.Marshal(SttRequest{AudioId: id, AudioUrl: path, Language: language})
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
// The exception is an audio deleted meanwhile.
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
		if _, err := as.SendAudioToStt(id, sttLanguage); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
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
