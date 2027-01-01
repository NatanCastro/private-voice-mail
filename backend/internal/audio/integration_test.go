package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/auth"
	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
	"github.com/NatanCastro/private-voice-mail/backend/internal/files"
	"github.com/NatanCastro/private-voice-mail/backend/internal/testdb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streadway/amqp"
)

// These tests need a real PostgreSQL. See testdb.NewEmpty. The file server and
// RabbitMQ are fake.

type fakeFileServer struct {
	mu     sync.Mutex
	files  map[string][]byte
	broken bool
}

func (fs *fakeFileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if user, password, _ := r.BasicAuth(); user != "upload_user" || password != "pass" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if fs.broken {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	content, found := fs.files[r.URL.Path]
	switch {
	case r.Method == http.MethodPut:
		fs.files[r.URL.Path], _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	case !found:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodDelete:
		delete(fs.files, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "text/html")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
	}
}

func (fs *fakeFileServer) setBroken(broken bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.broken = broken
}

func (fs *fakeFileServer) count() int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return len(fs.files)
}

type fakeRabbit struct {
	mu       sync.Mutex
	messages []SttRequest
	err      error
}

func (r *fakeRabbit) PublishMessage(_ config.MessageRoute, message []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	var request SttRequest
	if err := json.Unmarshal(message, &request); err != nil {
		return err
	}
	r.messages = append(r.messages, request)
	return nil
}

func (r *fakeRabbit) ConsumeMessages(config.MessageRoute) (<-chan amqp.Delivery, error) {
	return nil, errors.New("not implemented")
}
func (r *fakeRabbit) Close() error   { return nil }
func (r *fakeRabbit) IsClosed() bool { return false }

type api struct {
	t       *testing.T
	pool    *pgxpool.Pool
	files   *fakeFileServer
	rabbit  *fakeRabbit
	service *AudioService
	mux     *http.ServeMux
}

// newApi has limits of 1 KB for each audio and 3 KB for each account.
func newApi(t *testing.T) *api {
	t.Helper()
	pool := testdb.New(t)
	fileServer := &fakeFileServer{files: map[string][]byte{}}
	server := httptest.NewServer(fileServer)
	t.Cleanup(server.Close)

	t.Setenv("FILE_SERVER", strings.TrimPrefix(server.URL, "http://"))
	env, err := config.NewEnvService()
	if err != nil {
		t.Fatal(err)
	}
	env.MaxAudioBytes, env.AccountStorageBytes = 1024, 3*1024

	rabbit := &fakeRabbit{}
	service := NewAudioService(rabbit, files.NewFileService(env), env, pool)
	authController := auth.NewAuthController(auth.NewAuthService(pool), env)
	mux := http.NewServeMux()
	auth.BindAuthRoutes(authController, mux)
	BindAudioRoutes(NewAudioController(service, env.MaxAudioBytes), mux, authController.RequireUser)
	return &api{t, pool, fileServer, rabbit, service, mux}
}

// signUp returns the cookie of a new account.
func (a *api) signUp(name string) string {
	a.t.Helper()
	request := httptest.NewRequest("POST", "/auth/register",
		strings.NewReader(`{"email":"`+name+`@example.com","password":"correct password"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	a.mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		a.t.Fatalf("could not sign up: %d %s", recorder.Code, recorder.Body)
	}
	return strings.Split(recorder.Header().Get("Set-Cookie"), ";")[0]
}

// send takes the headers as name and value pairs.
func (a *api) send(cookie, method, path, body string, header ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Cookie", cookie)
	for i := 0; i < len(header); i += 2 {
		request.Header.Set(header[i], header[i+1])
	}
	recorder := httptest.NewRecorder()
	a.mux.ServeHTTP(recorder, request)
	return recorder
}

func (a *api) upload(cookie, fileName, mimeType, data string) *httptest.ResponseRecorder {
	return a.send(cookie, "POST", "/audio", multipartUpload(fileName, mimeType, data),
		"Content-Type", "multipart/form-data; boundary=XX")
}

func (a *api) mustUpload(cookie, fileName, mimeType, data string) string {
	a.t.Helper()
	response := a.upload(cookie, fileName, mimeType, data)
	a.expect(response, http.StatusCreated)
	var saved SaveAudioResponse
	a.decode(response, &saved)
	return saved.Id.String()
}

func (a *api) expect(response *httptest.ResponseRecorder, status int) {
	a.t.Helper()
	if response.Code != status {
		a.t.Fatalf("expected status %d, got %d: %s", status, response.Code, response.Body)
	}
}

func (a *api) decode(response *httptest.ResponseRecorder, value any) {
	a.t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), value); err != nil {
		a.t.Fatalf("invalid JSON %s: %v", response.Body, err)
	}
}

func (a *api) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), sql, args...); err != nil {
		a.t.Fatal(err)
	}
}

func (a *api) count(sql string) int {
	a.t.Helper()
	var count int
	if err := a.pool.QueryRow(context.Background(), sql).Scan(&count); err != nil {
		a.t.Fatal(err)
	}
	return count
}

func TestUploadAndRead(t *testing.T) {
	a := newApi(t)
	ana := a.signUp("ana")
	id := a.mustUpload(ana, "my song.mp3", "audio/mpeg", "0123456789")

	response := a.send(ana, "GET", "/audio/"+id, "")
	a.expect(response, 200)
	var fields map[string]any
	a.decode(response, &fields)
	createdAt, _ := fields["created_at"].(string)
	if _, err := time.Parse(time.RFC3339, createdAt); err != nil {
		t.Error(err)
	}
	delete(fields, "created_at")
	want := map[string]any{"id": id, "name": "my song.mp3", "extention": "mp3", "mime_type": "audio/mpeg",
		"size": 10.0, "status": "pending", "transcript": nil, "error": nil}
	if fmt.Sprint(fields) != fmt.Sprint(want) {
		t.Errorf("expected %v, got %v", want, fields)
	}

	file := a.send(ana, "GET", "/audio/"+id+"/file", "")
	a.expect(file, 200)
	if file.Body.String() != "0123456789" {
		t.Errorf("unexpected file: %q", file.Body)
	}
	for name, want := range map[string]string{
		"Content-Type":           "audio/mpeg",
		"Content-Length":         "10",
		"Accept-Ranges":          "bytes",
		"Content-Disposition":    `attachment; filename="my song.mp3"`,
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-cache",
	} {
		if got := file.Header().Get(name); got != want {
			t.Errorf("%s: expected %q, got %q", name, want, got)
		}
	}

	part := a.send(ana, "GET", "/audio/"+id+"/file", "", "Range", "bytes=2-4")
	a.expect(part, 206)
	if part.Body.String() != "234" || part.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Errorf("unexpected part: %q %q", part.Body, part.Header().Get("Content-Range"))
	}
	a.expect(a.send(ana, "GET", "/audio/"+id+"/file", "", "Range", "bytes=10-"), 416)
	a.expect(a.send(ana, "GET", "/audio/"+id+"/file", "", "Range", "bytes=0-1,4-5"), 200)

	if len(a.rabbit.messages) != 1 || a.rabbit.messages[0].AudioId.String() != id {
		t.Errorf("unexpected transcription requests: %+v", a.rabbit.messages)
	}
	if n := a.count("SELECT count(*) FROM file_deletions"); n != 0 {
		t.Errorf("%d files scheduled to be deleted", n)
	}
}

func TestUploadWithStrangeNames(t *testing.T) {
	a := newApi(t)
	ana := a.signUp("ana")
	for _, tt := range []struct{ name, mimeType, wantName, wantExtension string }{
		{"no extension", "", "no extension", ""},
		{"a.b?c", "text/html", "a.b?c", ""},
		{"evil.html", "text/html", "evil.html", "html"},
		{strings.Repeat("ã", 300) + ".mp3", "audio/mpeg", strings.Repeat("ã", 255), "mp3"},
		{"a." + strings.Repeat("x", 60), strings.Repeat("x", 200), "a." + strings.Repeat("x", 60), ""},
	} {
		id := a.mustUpload(ana, tt.name, tt.mimeType, "data")
		var audio Audio
		a.decode(a.send(ana, "GET", "/audio/"+id, ""), &audio)
		if audio.Name != tt.wantName || audio.Extension != tt.wantExtension {
			t.Errorf("%s: unexpected audio: %+v", tt.name, audio)
		}
		file := a.send(ana, "GET", "/audio/"+id+"/file", "")
		a.expect(file, 200)
		if got := file.Header().Get("Content-Type"); tt.mimeType != "audio/mpeg" && got != "application/octet-stream" {
			t.Errorf("%s: unexpected type %q", tt.name, got)
		}
	}
}

func TestAudiosOfOthers(t *testing.T) {
	a := newApi(t)
	ana, bia := a.signUp("ana"), a.signUp("bia")
	id := a.mustUpload(ana, "a.mp3", "audio/mpeg", "secret")

	for cookie, want := range map[string]int{bia: 404, "": 401, "session=invalid": 401} {
		a.expect(a.send(cookie, "GET", "/audio/"+id, ""), want)
		a.expect(a.send(cookie, "GET", "/audio/"+id+"/file", ""), want)
		a.expect(a.send(cookie, "DELETE", "/audio/"+id, ""), want)
	}
	a.expect(a.send("", "GET", "/audio", ""), 401)
	a.expect(a.upload("", "a.mp3", "audio/mpeg", "data"), 401)

	list := a.send(bia, "GET", "/audio", "")
	a.expect(list, 200)
	if list.Body.String() != `{"audios":[],"has_more":false}` {
		t.Errorf("unexpected list: %s", list.Body)
	}
	a.expect(a.send(ana, "GET", "/audio/"+id+"/file", ""), 200)
}

// Otherwise Firefox reports a network error instead of the 401.
func TestUploadWithoutSessionIsReceived(t *testing.T) {
	a := newApi(t)
	body := strings.NewReader(multipartUpload("a.mp3", "audio/mpeg", strings.Repeat("x", 1024)))
	recorder := httptest.NewRecorder()
	a.mux.ServeHTTP(recorder, httptest.NewRequest("POST", "/audio", body))
	a.expect(recorder, 401)
	if body.Len() != 0 {
		t.Errorf("%d bytes were not read", body.Len())
	}
}

func TestList(t *testing.T) {
	a := newApi(t)
	ana := a.signUp("ana")
	for i := range 41 {
		a.exec(`INSERT INTO audio (id, name, extension, mime_type, path, created_at, user_id)
			SELECT gen_random_uuid(), $1, '', '', '', now() + $2 * INTERVAL '1 second', id FROM users`, fmt.Sprint(i), i)
	}

	next := 40
	for page, want := range map[int]struct {
		count   int
		hasMore bool
	}{1: {20, true}, 2: {20, true}, 3: {1, false}, 4: {0, false}} {
		var list ListAudiosResponse
		a.decode(a.send(ana, "GET", fmt.Sprintf("/audio?page=%d", page), ""), &list)
		if len(list.Audios) != want.count || list.HasMore != want.hasMore {
			t.Errorf("page %d: %d audios, has_more %v", page, len(list.Audios), list.HasMore)
		}
		for i, audio := range list.Audios {
			if wantName := fmt.Sprint(next - (page-1)*20 - i); audio.Name != wantName {
				t.Errorf("page %d: expected %s in position %d, got %s", page, wantName, i, audio.Name)
			}
		}
	}
}

func TestStorageLimit(t *testing.T) {
	a := newApi(t)
	ana, bia := a.signUp("ana"), a.signUp("bia")
	kilobyte := strings.Repeat("x", 1024)
	a.expect(a.upload(ana, "a.mp3", "audio/mpeg", kilobyte+"x"), 413)

	var mu sync.Mutex
	statuses := map[int]int{}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := a.upload(ana, "a.mp3", "audio/mpeg", kilobyte)
			mu.Lock()
			defer mu.Unlock()
			statuses[response.Code]++
		}()
	}
	wg.Wait()
	if statuses[201] != 3 || statuses[507] != 7 {
		t.Errorf("unexpected statuses: %v", statuses)
	}
	if n := a.files.count(); n != 3 {
		t.Errorf("expected 3 files, got %d", n)
	}

	// Each account has its own, and deleting frees it
	a.mustUpload(bia, "b.mp3", "audio/mpeg", kilobyte)
	var list ListAudiosResponse
	a.decode(a.send(ana, "GET", "/audio", ""), &list)
	a.expect(a.send(ana, "DELETE", "/audio/"+list.Audios[0].Id.String(), ""), 204)
	a.mustUpload(ana, "a.mp3", "audio/mpeg", kilobyte)
}

func TestDelete(t *testing.T) {
	a := newApi(t)
	ana := a.signUp("ana")
	ctx := context.Background()

	id := a.mustUpload(ana, "a.mp3", "audio/mpeg", "data")
	a.expect(a.send(ana, "DELETE", "/audio/"+id, ""), 204)
	a.expect(a.send(ana, "DELETE", "/audio/"+id, ""), 404)
	a.expect(a.send(ana, "GET", "/audio/"+id, ""), 404)
	if a.files.count() != 0 || a.count("SELECT count(*) FROM file_deletions") != 0 {
		t.Error("the file was not deleted")
	}

	transcript := "late"
	err := a.service.SaveSttResponse(ctx, &SttResponse{AudioId: uuid.MustParse(id), Status: SttStatusOk, Transcript: &transcript})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// The audio is deleted even if the file can't be, which is tried again later
	id = a.mustUpload(ana, "a.mp3", "audio/mpeg", "data")
	a.files.setBroken(true)
	a.expect(a.send(ana, "DELETE", "/audio/"+id, ""), 204)
	a.expect(a.send(ana, "GET", "/audio/"+id, ""), 404)
	a.files.setBroken(false)
	if err := a.service.deletePendingFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if a.files.count() != 1 {
		t.Error("expected the file to wait for its next attempt")
	}
	a.exec("UPDATE file_deletions SET delete_after = now()")
	if err := a.service.deletePendingFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if a.files.count() != 0 || a.count("SELECT count(*) FROM file_deletions") != 0 {
		t.Error("the file was not deleted")
	}
}

func TestFailedUploadIsScheduledToBeDeleted(t *testing.T) {
	a := newApi(t)
	ana := a.signUp("ana")
	a.files.setBroken(true)
	a.expect(a.upload(ana, "a.mp3", "audio/mpeg", "data"), 500)
	if n := a.count("SELECT count(*) FROM audio"); n != 0 {
		t.Errorf("%d audios", n)
	}
	if n := a.count("SELECT count(*) FROM file_deletions WHERE delete_after > now() + INTERVAL '5 minutes'"); n != 1 {
		t.Errorf("%d files scheduled to be deleted", n)
	}
}

func TestClaim(t *testing.T) {
	a := newApi(t)
	ana, bia := a.signUp("ana"), a.signUp("bia")
	a.mustUpload(bia, "b.mp3", "audio/mpeg", "data")
	id := uuid.NewString()
	a.exec(`INSERT INTO audio (id, name, extension, mime_type, path)
		VALUES ($1, 'old.mp3', 'mp3', 'audio/mpeg', 'http://old-server/files/old.mp3')`, id)
	a.files.files["/files/old.mp3"] = []byte("old data")

	a.expect(a.send(ana, "GET", "/audio/"+id, ""), 404)

	user, err := auth.NewAuthService(a.pool).FindUser(context.Background(), "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1, 0} {
		if count, err := a.service.Claim(context.Background(), user.Id); err != nil || count != want {
			t.Errorf("expected %d audios, got %d, error: %v", want, count, err)
		}
	}

	var list ListAudiosResponse
	a.decode(a.send(ana, "GET", "/audio", ""), &list)
	if len(list.Audios) != 1 || list.Audios[0].Id.String() != id || list.Audios[0].Size != nil {
		t.Errorf("unexpected list: %+v", list)
	}
	file := a.send(ana, "GET", "/audio/"+id+"/file", "")
	a.expect(file, 200)
	if file.Body.String() != "old data" {
		t.Errorf("unexpected file: %q", file.Body)
	}
	a.expect(a.send(bia, "GET", "/audio/"+id, ""), 404)
}

func TestResendOfEveryUser(t *testing.T) {
	a := newApi(t)
	a.rabbit.err = errors.New("no broker")
	for _, name := range []string{"ana", "bia"} {
		a.mustUpload(a.signUp(name), "a.mp3", "audio/mpeg", "data")
	}
	a.exec("UPDATE audio SET created_at = now() - INTERVAL '2 minutes'")

	a.rabbit.err = nil
	for range 2 {
		if err := a.service.resendSttRequests(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(a.rabbit.messages) != 2 {
			t.Errorf("expected 2 requests, got %+v", a.rabbit.messages)
		}
	}
}
