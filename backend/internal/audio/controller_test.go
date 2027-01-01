package audio

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/auth"
	"github.com/google/uuid"
)

// signedIn stands in for AuthController.RequireUser.
func signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Id: uuid.New()})))
	})
}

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
		"invalid id":               {http.MethodGet, "/audio/not-a-uuid", "", ""},
		"invalid id of a file":     {http.MethodGet, "/audio/not-a-uuid/file", "", ""},
		"invalid id to delete":     {http.MethodDelete, "/audio/not-a-uuid", "", ""},
		"page that isn't a number": {http.MethodGet, "/audio?page=x", "", ""},
		"page zero":                {http.MethodGet, "/audio?page=0", "", ""},
		"page too large":           {http.MethodGet, "/audio?page=999999999999", "", ""},
	}

	mux := http.NewServeMux()
	BindAudioRoutes(NewAudioController(nil, 1<<20), mux, signedIn)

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

// multipartUpload returns the body of a form with one file, for the boundary XX.
func multipartUpload(fileName, mimeType, data string) string {
	contentType := ""
	if mimeType != "" {
		contentType = "Content-Type: " + mimeType + "\r\n"
	}
	return "--XX\r\nContent-Disposition: form-data; name=\"audio\"; filename=\"" + fileName + "\"\r\n" +
		contentType + "\r\n" + data + "\r\n--XX--\r\n"
}

func TestUploadTooLarge(t *testing.T) {
	mux := http.NewServeMux()
	BindAudioRoutes(NewAudioController(nil, 1<<20), mux, signedIn)

	for name, size := range map[string]int{"one byte": 1<<20 + 1, "a lot": 5 << 20} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/audio",
				strings.NewReader(multipartUpload("a.mp3", "audio/mpeg", strings.Repeat("x", size))))
			request.Header.Set("Content-Type", "multipart/form-data; boundary=XX")
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("expected status 413, got %d: %s", recorder.Code, recorder.Body)
			}
		})
	}
}

// Firefox only shows the answer after sending everything.
func TestRefusedUploadIsReceivedUpToALimit(t *testing.T) {
	const limit = 1 << 20
	mux := http.NewServeMux()
	BindAudioRoutes(NewAudioController(nil, limit), mux, signedIn)

	for name, tt := range map[string]struct{ size, wantUnread int }{
		"all":      {5 * limit, 0},
		"too much": {20 * limit, 10 * limit},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.NewReader(multipartUpload("a.mp3", "audio/mpeg", strings.Repeat("x", tt.size)))
			request := httptest.NewRequest(http.MethodPost, "/audio", body)
			request.Header.Set("Content-Type", "multipart/form-data; boundary=XX")
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("expected status 413, got %d: %s", recorder.Code, recorder.Body)
			}
			if unread := body.Len(); (unread == 0) != (tt.wantUnread == 0) || unread < tt.wantUnread {
				t.Errorf("%d bytes were not read", unread)
			}
		})
	}
}

func TestSafeMimeType(t *testing.T) {
	const unknown = "application/octet-stream"
	for mimeType, want := range map[string]string{
		"audio/mpeg":                 "audio/mpeg",
		"Audio/WebM; codecs=opus":    "audio/webm",
		"text/html":                  unknown,
		"image/svg+xml":              unknown,
		"audio/mpeg, text/html":      unknown,
		"audio/mpeg\r\nX-Other: yes": unknown,
		"audio/x-unknown":            unknown,
		"":                           unknown,
	} {
		if got := safeMimeType(mimeType); got != want {
			t.Errorf("%q: expected %q, got %q", mimeType, want, got)
		}
	}
}

func TestContentDisposition(t *testing.T) {
	for name, want := range map[string]string{
		"a.mp3":              `attachment; filename=a.mp3`,
		`my "best" song.mp3`: `attachment; filename="my \"best\" song.mp3"`,
		"áudio.mp3":          `attachment; filename*=utf-8''%C3%A1udio.mp3`,
		"a\r\nX-Other: yes":  `attachment; filename="aX-Other: yes"`,
		"../../etc/passwd":   `attachment; filename=.._.._etc_passwd`,
		"song\u202e3pm.exe":  `attachment; filename=song3pm.exe`,
		"invalid\xff.mp3":    `attachment; filename*=utf-8''invalid%EF%BF%BD.mp3`,
	} {
		if got := contentDisposition(name); got != want {
			t.Errorf("%q: expected %s, got %s", name, want, got)
		}
	}
}

// net/http only removes the temporary files of the original request, and the
// handler gets a copy of it, with the user.
func TestTemporaryFilesAreRemoved(t *testing.T) {
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)

	const maxAudioBytes = 2 << 20
	mux := http.NewServeMux()
	// Refused only after it was received, so no service is needed
	BindAudioRoutes(NewAudioController(nil, maxAudioBytes), mux, signedIn)
	server := httptest.NewServer(mux)
	defer server.Close()

	body := multipartUpload("a.mp3", "audio/mpeg", strings.Repeat("a", maxAudioBytes+1))
	response, err := http.Post(server.URL+"/audio", "multipart/form-data; boundary=XX", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status 413, got %d", response.StatusCode)
	}
	server.Close() // waits for the request to end

	left, err := os.ReadDir(temporary)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("%d temporary files left", len(left))
	}
}
