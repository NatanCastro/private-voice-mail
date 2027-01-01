package audio

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/auth"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/middleware"
	"github.com/NatanCastro/private-voice-mail/backend/internal/web"
	"github.com/google/uuid"
)

const (
	// The rest of an upload stays in a temporary file
	maxUploadMemory = 1 << 20
	// For what a form has besides the file
	maxFormOverhead = 64 << 10
	uploadTimeout   = 10 * time.Minute

	// How much of a file that is too large is still received, so that the browser
	// gets the answer, in number of audios of the maximum size
	drainedAudios = 8

	maxPage = math.MaxInt32 / pageSize
)

// BindAudioRoutes takes the middleware that gives the handlers their user.
func BindAudioRoutes(ac *AudioController, mux *http.ServeMux, requireUser middleware.Middleware) {
	mux.Handle("POST /audio", requireUser(http.HandlerFunc(ac.SaveAudio)))
	mux.Handle("GET /audio", requireUser(http.HandlerFunc(ac.ListAudios)))
	mux.Handle("GET /audio/{id}", requireUser(http.HandlerFunc(ac.GetAudioById)))
	mux.Handle("GET /audio/{id}/file", requireUser(http.HandlerFunc(ac.GetAudioFile)))
	mux.Handle("DELETE /audio/{id}", requireUser(http.HandlerFunc(ac.DeleteAudio)))
}

type AudioController struct {
	store         *AudioService
	maxAudioBytes int64
}

func NewAudioController(s *AudioService, maxAudioBytes int64) *AudioController {
	as := &AudioController{
		store:         s,
		maxAudioBytes: maxAudioBytes,
	}
	return as
}

func (ac *AudioController) SaveAudio(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") == "" || !isMultipartFormData(r.Header.Get("Content-Type")) {
		slog.Error("ERROR: request Content-Type isn't multipart/form-data")
		http.Error(w, "request Content-Type isn't multipart/form-data", http.StatusBadRequest)
		return
	}

	web.SetReadTimeout(w, uploadTimeout)
	body := r.Body
	r.Body = http.MaxBytesReader(w, body, ac.maxAudioBytes+maxFormOverhead)
	err := r.ParseMultipartForm(maxUploadMemory)
	web.SetReadTimeout(w, 0)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		r.Body = body
		web.DrainBody(w, r, drainedAudios*ac.maxAudioBytes)
		ac.refuseLargeFile(w)
		return
	}
	if err != nil {
		slog.Error("ERROR: Failed to parse form data", slog.String("error", err.Error()))
		http.Error(w, "Unable to parse form data", http.StatusBadRequest)
		return
	}

	// net/http only does it for the original request, and r is a copy with the user
	defer r.MultipartForm.RemoveAll()

	file, file_header, err := r.FormFile("audio")
	if err != nil {
		slog.Error("ERROR: Could not read audio file from form", slog.String("error", err.Error()))
		http.Error(w, "Could not read audio file from form", http.StatusBadRequest)
		return
	}
	defer file.Close()
	if file_header.Size > ac.maxAudioBytes {
		ac.refuseLargeFile(w)
		return
	}

	file_id, err := ac.store.Save(r.Context(), auth.CurrentUser(r.Context()).Id, Upload{
		FileName: file_header.Filename,
		MimeType: file_header.Header.Get("Content-Type"),
		Data:     file,
		Size:     file_header.Size,
	})
	if errors.Is(err, ErrStorageFull) {
		http.Error(w, ErrStorageFull.Error(), http.StatusInsufficientStorage)
		return
	}
	if err != nil {
		slog.Error("ERROR: Something went wrong while saving file", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while saving file", http.StatusInternalServerError)
		return
	}

	// The audio is already saved: failing here would make the client retry and
	// duplicate it.
	if _, err := ac.store.SendAudioToStt(file_id, sttLanguage); err != nil {
		slog.Error("ERROR: Could not request the transcription", slog.String("id", file_id.String()), slog.String("error", err.Error()))
	}

	web.WriteJSON(w, http.StatusCreated, SaveAudioResponse{Id: file_id})
}

func (ac *AudioController) refuseLargeFile(w http.ResponseWriter) {
	http.Error(w, "the file is larger than "+strconv.FormatInt(ac.maxAudioBytes>>20, 10)+" MB", http.StatusRequestEntityTooLarge)
}

func isMultipartFormData(contentType string) bool {
	return strings.Contains(contentType, "multipart/form-data")
}

func (ac *AudioController) ListAudios(w http.ResponseWriter, r *http.Request) {
	page := 1
	if text := r.URL.Query().Get("page"); text != "" {
		var err error
		page, err = strconv.Atoi(text)
		if err != nil || page < 1 || page > maxPage {
			http.Error(w, "invalid page", http.StatusBadRequest)
			return
		}
	}

	response, err := ac.store.List(r.Context(), auth.CurrentUser(r.Context()).Id, page)
	if err != nil {
		slog.Error("ERROR: Could not list the audios", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while listing the audios", http.StatusInternalServerError)
		return
	}
	web.WriteJSON(w, http.StatusOK, response)
}

// pathId returns false if the id is invalid, after answering the request.
func pathId(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		slog.Error("invalid ID", slog.String("error", err.Error()))
		http.Error(w, "invalid ID", http.StatusBadRequest)
		return uuid.Nil, false
	}
	return id, true
}

func (ac *AudioController) GetAudioById(w http.ResponseWriter, r *http.Request) {
	id, ok := pathId(w, r)
	if !ok {
		return
	}

	audio, err := ac.store.FindOne(r.Context(), auth.CurrentUser(r.Context()).Id, id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "audio not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("ERROR: Could not get audio", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while getting the audio", http.StatusInternalServerError)
		return
	}

	web.WriteJSON(w, http.StatusOK, audio)
}

func (ac *AudioController) DeleteAudio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathId(w, r)
	if !ok {
		return
	}

	err := ac.store.Delete(r.Context(), auth.CurrentUser(r.Context()).Id, id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "audio not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("ERROR: Could not delete audio", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while deleting the audio", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetAudioFile passes on the response of the file server, without its type:
// both the type and the name come from who sent the file.
func (ac *AudioController) GetAudioFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathId(w, r)
	if !ok {
		return
	}

	audio, file, err := ac.store.OpenFile(r.Context(), auth.CurrentUser(r.Context()).Id, id, r.Method, fileRequestHeader(r.Header))
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "audio not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, files.ErrNotFound) {
		slog.Error("ERROR: The file of an audio is missing", slog.String("error", err.Error()))
		http.Error(w, "audio file not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("ERROR: Could not get the audio file", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while getting the audio file", http.StatusInternalServerError)
		return
	}
	defer file.Body.Close()

	header := w.Header()
	for _, name := range []string{"Accept-Ranges", "Content-Range", "Etag", "Last-Modified"} {
		if value := file.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// The browser can keep it, but has to ask again before using it, so that
	// it isn't available after signing out
	header.Set("Cache-Control", "private, no-cache")

	if file.StatusCode != http.StatusOK && file.StatusCode != http.StatusPartialContent {
		// The body would be an error page of the file server
		w.WriteHeader(file.StatusCode)
		return
	}
	if file.ContentLength >= 0 {
		header.Set("Content-Length", strconv.FormatInt(file.ContentLength, 10))
	}
	header.Set("Content-Type", safeMimeType(audio.MimeType))
	header.Set("Content-Disposition", contentDisposition(audio.Name))
	w.WriteHeader(file.StatusCode)
	if _, err := io.Copy(w, file.Body); err != nil && r.Context().Err() == nil {
		slog.Error("ERROR: Audio file interrupted", slog.String("id", id.String()), slog.String("error", err.Error()))
	}
}

// fileRequestHeader returns the headers that the file server has to answer.
func fileRequestHeader(header http.Header) http.Header {
	result := http.Header{}
	for _, name := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
		if value := header.Get(name); value != "" {
			result.Set(name, value)
		}
	}
	// The response to many ranges has a format of its own, described in the
	// type that isn't passed on. The whole file is also a valid answer.
	if strings.Contains(result.Get("Range"), ",") {
		result.Del("Range")
	}
	return result
}

var playableMimeTypes = map[string]bool{
	"audio/3gpp":   true,
	"audio/aac":    true,
	"audio/amr":    true,
	"audio/flac":   true,
	"audio/mp3":    true,
	"audio/mp4":    true,
	"audio/mpeg":   true,
	"audio/ogg":    true,
	"audio/opus":   true,
	"audio/wav":    true,
	"audio/wave":   true,
	"audio/webm":   true,
	"audio/x-flac": true,
	"audio/x-m4a":  true,
	"audio/x-wav":  true,
}

// safeMimeType never returns a type that a browser could run, like HTML. It
// leaves out the parameters, which players don't need.
func safeMimeType(mimeType string) string {
	mediaType, _, err := mime.ParseMediaType(mimeType)
	if err != nil || !playableMimeTypes[mediaType] {
		return "application/octet-stream"
	}
	return mediaType
}

// contentDisposition makes browsers download the file instead of opening it.
// That doesn't affect <audio>.
func contentDisposition(name string) string {
	name = strings.Map(func(char rune) rune {
		if char == '/' || char == '\\' {
			return '_'
		}
		return char
	}, cleanFileName(name))
	if value := mime.FormatMediaType("attachment", map[string]string{"filename": name}); value != "" {
		return value
	}
	return "attachment"
}
