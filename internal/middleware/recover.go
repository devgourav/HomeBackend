package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"home-backend/pkg/response"
)

// Recoverer catches unhandled panics and prevents server crash.
func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					stack := debug.Stack()
					reqID := GetRequestID(r.Context())

					logger.ErrorContext(r.Context(), "panic recovered",
						slog.String("request_id", reqID),
						slog.Any("error", rec),
						slog.String("stack", string(stack)),
						slog.String("method", r.Method),
						slog.String("path", r.URL.Path),
					)

					response.Error(w, http.StatusInternalServerError, fmt.Sprintf("Internal Server Error (ID: %s)", reqID))
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}
