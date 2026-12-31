package audio

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

func BindAudioRoutes(ac *AudioController, mux *http.ServeMux) {
	mux.HandleFunc("POST /audio", ac.SaveAudio)
	mux.HandleFunc("GET /audio/{id}", ac.GetAudioById)
}

type AudioController struct {
	store *AudioService
}

func NewAudioController(s *AudioService) *AudioController {
	as := &AudioController{
		store: s,
	}
	return as
}

func (ac *AudioController) SaveAudio(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") == "" || !isMultipartFormData(r.Header.Get("Content-Type")) {
		slog.Error("ERROR: request Content-Type isn't multipart/form-data")
		http.Error(w, "request Content-Type isn't multipart/form-data", http.StatusBadRequest)
		return
	}

	err := r.ParseMultipartForm(10 << 20)
	if err != nil {
		slog.Error("ERROR: Failed to parse form data", slog.String("error", err.Error()))
		http.Error(w, "Unable to parse form data", http.StatusBadRequest)
		return
	}

	file, file_header, err := r.FormFile("audio")
	if err != nil {
		slog.Error("ERROR: Could not read audio file from form", slog.String("error", err.Error()))
		http.Error(w, "Could not read audio file from form", http.StatusBadRequest)
		return
	}
	defer file.Close()

	buf := bytes.NewBuffer(nil)
	if _, err := io.Copy(buf, file); err != nil {
		slog.Error("ERROR: Could not read file content", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while reading the file", http.StatusInternalServerError)
		return
	}

	file_id, err := ac.store.Save(file_header.Filename, string(file_header.Header["Content-Type"][0]), buf.Bytes())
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

	writeJSON(w, http.StatusCreated, SaveAudioResponse{Id: file_id})
}

func isMultipartFormData(contentType string) bool {
	return strings.Contains(contentType, "multipart/form-data")
}

func (ac *AudioController) GetAudioById(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))

	if err != nil {
		slog.Error("invalid ID", slog.String("error", err.Error()))
		http.Error(w, "invalid ID", http.StatusBadRequest)
		return
	}

	audio, err := ac.store.FindOne(id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "audio not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("ERROR: Could not get audio", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong while getting the audio", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, audio)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	response, err := json.Marshal(value)
	if err != nil {
		slog.Error("ERROR: Failed to create response JSON", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(response)
}
