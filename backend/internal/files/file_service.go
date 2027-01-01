package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/config"
)

const (
	uploadTimeout = 30 * time.Second
	deleteTimeout = 10 * time.Second
	// Only until the response starts: a download lasts as long as the client
	// takes to receive it
	openTimeout = 10 * time.Second
)

var ErrNotFound = errors.New("file not found in the file server")

type FileService struct {
	EnvService *config.EnvService
	client     *http.Client
}

func NewFileService(envService *config.EnvService) *FileService {
	// The requests have the password, so they go only to the file server: not
	// to a proxy, and not to where a redirect points to.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true

	return &FileService{
		EnvService: envService,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Path is what identifies the file in the database and for stt-backend: its
// URL in the file server.
func (fs *FileService) Path(fileName string) string {
	return fmt.Sprintf("http://%s/files/%s", fs.EnvService.FileServer, fileName)
}

// newRequest uses only the file name of path, because the address of the file
// server may have changed since the path was saved.
func (fs *FileService) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	fileName := path[strings.LastIndex(path, "/")+1:]
	if fileName == "" || fileName == "." || fileName == ".." {
		return nil, fmt.Errorf("invalid file path %q", path)
	}
	url := url.URL{
		Scheme: "http",
		Host:   fs.EnvService.FileServerInternal,
		Path:   "/files/" + fileName,
	}
	request, err := http.NewRequestWithContext(ctx, method, url.String(), body)
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(fs.EnvService.FileServerUser, fs.EnvService.FileServerPassword)
	return request, nil
}

func isSuccess(response *http.Response) bool {
	return response.StatusCode >= 200 && response.StatusCode <= 299
}

func (fs *FileService) Save(ctx context.Context, path string, data io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()

	if size == 0 {
		// Otherwise net/http would take it as an unknown size
		data = http.NoBody
	}
	request, err := fs.newRequest(ctx, http.MethodPut, path, data)
	if err != nil {
		return err
	}
	request.ContentLength = size

	response, err := fs.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if !isSuccess(response) {
		return fmt.Errorf("file server refused the upload: %s", response.Status)
	}
	return nil
}

// Delete succeeds if the file is already gone.
func (fs *FileService) Delete(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	request, err := fs.newRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	response, err := fs.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if !isSuccess(response) && response.StatusCode != http.StatusNotFound {
		return fmt.Errorf("file server refused to delete the file: %s", response.Status)
	}
	return nil
}

// Open asks for the file with the given method (GET or HEAD) and headers, and
// returns the response of the file server, whose body the caller must close.
// The status is 200, 206 (part of the file), 304 (not modified), 412 or 416
// (invalid range). It returns ErrNotFound if there is no such file.
func (fs *FileService) Open(ctx context.Context, method, path string, header http.Header) (*http.Response, error) {
	// Canceled by the timeout, or when the body is closed
	ctx, cancel := context.WithCancel(ctx)
	timeout := time.AfterFunc(openTimeout, cancel)

	request, err := fs.newRequest(ctx, method, path, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for name, values := range header {
		request.Header[name] = values
	}

	response, err := fs.client.Do(request)
	if err != nil {
		cancel()
		return nil, err
	}
	if !timeout.Stop() {
		response.Body.Close()
		return nil, errors.New("file server took too long to answer")
	}

	switch response.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusNotModified,
		http.StatusPreconditionFailed, http.StatusRequestedRangeNotSatisfiable:
		response.Body = &cancelingBody{response.Body, cancel}
		return response, nil
	}
	response.Body.Close()
	cancel()
	if response.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("file server refused the download: %s", response.Status)
}

type cancelingBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelingBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}
