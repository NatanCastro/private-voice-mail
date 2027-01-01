package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORS(t *testing.T) {
	const allowedOrigin = "http://localhost:5173"

	tests := map[string]struct {
		method        string
		origin        string
		requestMethod string // Access-Control-Request-Method, sent by preflights

		wantAllowed   bool
		wantPreflight bool // answered by the middleware, not by the next handler
	}{
		"allowed origin":             {method: http.MethodPost, origin: allowedOrigin, wantAllowed: true},
		"other origin":               {method: http.MethodPost, origin: "http://evil.example"},
		"origin with allowed prefix": {method: http.MethodPost, origin: allowedOrigin + ".evil.example"},
		"no origin":                  {method: http.MethodGet},
		"allowed preflight":          {method: http.MethodOptions, origin: allowedOrigin, requestMethod: http.MethodPost, wantAllowed: true, wantPreflight: true},
		"other origin's preflight":   {method: http.MethodOptions, origin: "http://evil.example", requestMethod: http.MethodPost, wantPreflight: true},
		"OPTIONS but no preflight":   {method: http.MethodOptions, origin: allowedOrigin, wantAllowed: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			nextCalled := false
			handler := CORS(allowedOrigin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusTeapot)
			}))

			request := httptest.NewRequest(tt.method, "/audio", nil)
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			if tt.requestMethod != "" {
				request.Header.Set("Access-Control-Request-Method", tt.requestMethod)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			header := recorder.Result().Header

			wantOrigin, wantCredentials, wantExposed, wantMethods, wantHeaders := "", "", "", "", ""
			if tt.wantAllowed {
				wantOrigin, wantCredentials = allowedOrigin, "true"
			}
			if tt.wantAllowed && !tt.wantPreflight {
				wantExposed = "Retry-After"
			}
			if tt.wantAllowed && tt.wantPreflight {
				wantMethods, wantHeaders = "GET, POST, DELETE", "Content-Type"
			}
			wantStatus := http.StatusTeapot
			if tt.wantPreflight {
				wantStatus = http.StatusNoContent
			}

			if nextCalled == tt.wantPreflight {
				t.Errorf("next handler called: %v", nextCalled)
			}
			if recorder.Code != wantStatus {
				t.Errorf("expected status %d, got %d", wantStatus, recorder.Code)
			}
			for name, want := range map[string]string{
				"Access-Control-Allow-Origin":      wantOrigin,
				"Access-Control-Allow-Credentials": wantCredentials,
				"Access-Control-Expose-Headers":    wantExposed,
				"Access-Control-Allow-Methods":     wantMethods,
				"Access-Control-Allow-Headers":     wantHeaders,
				"Vary":                             "Origin",
			} {
				if got := header.Get(name); got != want {
					t.Errorf("%s: expected %q, got %q", name, want, got)
				}
			}
		})
	}
}
