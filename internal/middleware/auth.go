package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"

	"home-backend/pkg/response"
)

const wwwAuthenticateBearer = `Bearer realm="home-backend"`

// BearerAuth enforces static Bearer token authentication on all requests except
// GET/HEAD requests to explicitly allowlisted public paths.
func BearerAuth(apiKey string, logger *slog.Logger, publicPaths ...string) func(http.Handler) http.Handler {
	trimmedKey := strings.TrimSpace(apiKey)
	hasKey := trimmedKey != ""
	expectedHash := sha256.Sum256([]byte(trimmedKey))

	publicSet := make(map[string]bool, len(publicPaths))
	for _, p := range publicPaths {
		if p != "" {
			publicSet[p] = true
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && publicSet[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			if !hasKey {
				rejectUnauthorized(w, r, logger, "api_key_not_configured")
				return
			}

			token, reason := extractBearerToken(r.Header.Get("Authorization"))
			if reason != "" {
				rejectUnauthorized(w, r, logger, reason)
				return
			}

			providedHash := sha256.Sum256([]byte(token))
			if subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) != 1 {
				rejectUnauthorized(w, r, logger, "invalid_token")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func extractBearerToken(header string) (string, string) {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return "", "missing_authorization_header"
	}

	scheme, rest, found := strings.Cut(trimmed, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", "invalid_authorization_scheme"
	}

	token := strings.TrimSpace(rest)
	if token == "" {
		return "", "empty_bearer_token"
	}

	return token, ""
}

func rejectUnauthorized(w http.ResponseWriter, r *http.Request, logger *slog.Logger, reason string) {
	if logger != nil {
		logger.WarnContext(r.Context(), "unauthorized api request",
			slog.String("request_id", GetRequestID(r.Context())),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("ip", r.RemoteAddr),
			slog.String("reason", reason),
		)
	}

	w.Header().Set("WWW-Authenticate", wwwAuthenticateBearer)
	response.Error(w, http.StatusUnauthorized, "unauthorized")
}
