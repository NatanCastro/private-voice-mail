package audio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
)

// The controller has no service here: these requests must be refused before
// it is used.
func TestInvalidRequests(t *testing.T) {
	const multipartType = "multipart/form-data; boundary=XX"

	tests := map[string]struct {
		method, path, contentType, body string
	}{
		"upload without content type": {http.MethodPost, "/audio", "", "data"},
		"upload that isn't a form":    {http.MethodPost, "/audio", "application/json", "{}"},
		"upload without a boundary":   {http.MethodPost, "/audio", "multipart/form-data", "data"},
		"upload with a broken form":   {http.MethodPost, "/audio", multipartType, "data"},
		"upload without the audio field": {http.MethodPost, "/audio", multipartType,
			"--XX\r\nContent-Disposition: form-data; name=\"other\"; filename=\"a.mp3\"\r\nContent-Type: audio/mpeg\r\n\r\ndata\r\n--XX--\r\n"},
		"upload with audio as text": {http.MethodPost, "/audio", multipartType,
			"--XX\r\nContent-Disposition: form-data; name=\"audio\"\r\n\r\ndata\r\n--XX--\r\n"},
		"invalid id": {http.MethodGet, "/audio/not-a-uuid", "", ""},
	}

	mux := http.NewServeMux()
	BindAudioRoutes(NewAudioController(nil), mux)

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.contentType != "" {
				request.Header.Set("Content-Type", tt.contentType)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d: %s", recorder.Code, recorder.Body)
			}
		})
	}
}

// The Content-Type of the file is optional. The file server refuses the upload,
// so nothing after it is needed.
func TestUploadOfAFileWithoutContentType(t *testing.T) {
	fileServer := httptest.NewServer(http.NotFoundHandler())
	defer fileServer.Close()
	t.Setenv("FILE_SERVER", strings.TrimPrefix(fileServer.URL, "http://"))
	env := config.NewEnvService()

	mux := http.NewServeMux()
	BindAudioRoutes(NewAudioController(NewAudioService(nil, files.NewFileService(env), env, nil)), mux)

	request := httptest.NewRequest(http.MethodPost, "/audio", strings.NewReader(
		"--XX\r\nContent-Disposition: form-data; name=\"audio\"; filename=\"a.mp3\"\r\n\r\ndata\r\n--XX--\r\n"))
	request.Header.Set("Content-Type", "multipart/form-data; boundary=XX")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", recorder.Code, recorder.Body)
	}
}
