package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func saveExample(service *FileService) error {
	return service.Save(context.Background(), service.Path("a.mp3"), strings.NewReader("audio data"), 10)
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

			service := newTestService(server)
			path := service.Path("a.mp3")
			if err := service.Save(context.Background(), path, strings.NewReader("audio data"), 10); err != nil {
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

			if err := saveExample(newTestService(server)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestSaveUnreachable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	service := newTestService(server)
	server.Close()

	if err := saveExample(service); err == nil {
		t.Error("expected an error")
	}
}

func TestDelete(t *testing.T) {
	for status, wantError := range map[int]bool{
		http.StatusNoContent: false,
		http.StatusNotFound:  false, // already deleted
		http.StatusForbidden: true,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/files/a b?.mp3" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if _, _, ok := r.BasicAuth(); !ok {
					t.Error("no credentials")
				}
				w.WriteHeader(status)
			}))
			defer server.Close()

			// Saved when the file server had another address, with a name that
			// isn't escaped
			err := newTestService(server).Delete(context.Background(), "http://old-server:1/files/a b?.mp3")
			if (err != nil) != wantError {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestInvalidPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	// Deleting the folder would delete every file
	for _, path := range []string{"", "http://localhost/files/", "http://localhost/files/..", "http://localhost/files/."} {
		if err := newTestService(server).Delete(context.Background(), path); err == nil {
			t.Errorf("%q: expected an error", path)
		}
	}
}

func TestOpen(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files/a.mp3" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Range") != "bytes=0-3" {
			t.Errorf("unexpected range: %q", r.Header.Get("Range"))
		}
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("data"))
	}))
	defer server.Close()
	service := newTestService(server)

	response, err := service.Open(context.Background(), http.MethodGet, service.Path("a.mp3"), http.Header{"Range": {"bytes=0-3"}})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "data" || response.StatusCode != http.StatusPartialContent {
		t.Errorf("unexpected response: %d %q, error: %v", response.StatusCode, body, err)
	}

	if _, err := service.Open(context.Background(), http.MethodGet, service.Path("b.mp3"), nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

// The password must not reach the server that a redirect points to.
func TestRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the redirect was followed")
	}))
	defer other.Close()
	server := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer server.Close()
	service := newTestService(server)

	if err := saveExample(service); err == nil {
		t.Error("Save: expected an error")
	}
	if err := service.Delete(context.Background(), service.Path("a.mp3")); err == nil {
		t.Error("Delete: expected an error")
	}
	if _, err := service.Open(context.Background(), http.MethodGet, service.Path("a.mp3"), nil); err == nil {
		t.Error("Open: expected an error")
	}
}
