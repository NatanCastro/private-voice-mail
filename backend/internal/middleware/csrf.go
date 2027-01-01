package middleware

import (
	"log/slog"
	"net/http"
)

// CSRF refuses requests that change something and come from a page of another
// origin, since the browser can send the session cookie with them. Browsers
// always send Origin in such requests, and other clients don't need to.
func CSRF(allowedOrigin string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			for _, origin := range r.Header.Values("Origin") {
				if origin != allowedOrigin {
					slog.Error("request refused because of its origin", slog.String("origin", origin))
					http.Error(w, "origin not allowed", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
