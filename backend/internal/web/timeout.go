package web

import (
	"io"
	"net/http"
	"time"
)

// SetReadTimeout limits the time to receive the body of the request, and 0
// removes the limit. Without it, clients could hold connections forever. It
// must be removed after the body is read, or the request would be canceled.
func SetReadTimeout(w http.ResponseWriter, timeout time.Duration) {
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	// It is only unsupported by the recorders used in tests
	_ = http.NewResponseController(w).SetReadDeadline(deadline)
}

// drainTimeout limits how long a refused request can keep its connection.
const drainTimeout = 30 * time.Second

// DrainBody reads and ignores up to limit bytes of a request that is going to
// be refused. Some browsers only show the answer after sending everything, and
// report a network error if the connection is closed before that.
func DrainBody(w http.ResponseWriter, r *http.Request, limit int64) {
	// This client waits for permission to send the body, so the answer is enough
	if r.Header.Get("Expect") != "" {
		return
	}
	SetReadTimeout(w, drainTimeout)
	io.CopyN(io.Discard, r.Body, limit)
	SetReadTimeout(w, 0)
}
