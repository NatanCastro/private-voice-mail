package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRF(t *testing.T) {
	const allowedOrigin = "http://localhost:5173"

	tests := map[string]struct {
		method, origin string
		want           int
	}{
		"POST from the frontend":        {http.MethodPost, allowedOrigin, http.StatusTeapot},
		"POST without origin":           {http.MethodPost, "", http.StatusTeapot},
		"POST from another site":        {http.MethodPost, "http://evil.example", http.StatusForbidden},
		"POST from another port":        {http.MethodPost, "http://localhost:3000", http.StatusForbidden},
		"POST from a sandboxed page":    {http.MethodPost, "null", http.StatusForbidden},
		"DELETE from another site":      {http.MethodDelete, "http://evil.example", http.StatusForbidden},
		"unknown method from elsewhere": {"PURGE", "http://evil.example", http.StatusForbidden},
		// It changes nothing, and CORS hides the response
		"GET from another site": {http.MethodGet, "http://evil.example", http.StatusTeapot},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			handler := CSRF(allowedOrigin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTeapot)
			}))
			request := httptest.NewRequest(tt.method, "/audio", nil)
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != tt.want {
				t.Errorf("expected status %d, got %d", tt.want, recorder.Code)
			}
		})
	}
}
