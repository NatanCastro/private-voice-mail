package files

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
)

func newTestService(server *httptest.Server) *FileService {
	return NewFileService(&config.EnvService{
		FileServer:         server.Listener.Addr().String(),
		FileServerInternal: server.Listener.Addr().String(),
		FileServerUser:     "uploader",
		FileServerPassword: "p@ss:/word",
	})
}

func TestSave(t *testing.T) {
	// 201 for a new file and 204 for a replaced one, like nginx
	for _, status := range []int{http.StatusCreated, http.StatusNoContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/files/a.mp3" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if user, password, ok := r.BasicAuth(); !ok || user != "uploader" || password != "p@ss:/word" {
					t.Errorf("unexpected credentials: %q %q", user, password)
				}
				if body, err := io.ReadAll(r.Body); err != nil || string(body) != "audio data" {
					t.Errorf("unexpected body: %q, error: %v", body, err)
				}
				w.WriteHeader(status)
			}))
			defer server.Close()

			path, err := newTestService(server).Save("http", "files", "a.mp3", []byte("audio data"))
			if err != nil {
				t.Fatal(err)
			}
			// It is stored and sent to stt-backend, so it can't have the password
			if want := server.URL + "/files/a.mp3"; path != want {
				t.Errorf("expected path %q, got %q", want, path)
			}
		})
	}
}

func TestSaveRefused(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusRequestEntityTooLarge, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()

			if path, err := newTestService(server).Save("http", "files", "a.mp3", []byte("audio data")); err == nil {
				t.Errorf("expected an error, got path %q", path)
			}
		})
	}
}

func TestSaveUnreachable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	service := newTestService(server)
	server.Close()

	if path, err := service.Save("http", "files", "a.mp3", []byte("audio data")); err == nil {
		t.Errorf("expected an error, got path %q", path)
	}
}
