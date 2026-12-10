package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

// SessionTokenValidator extends TokenValidator to extract the device session claim (`sid`).
type SessionTokenValidator interface {
	TokenValidator
	ValidateAccessTokenWithSession(tokenStr string) (sub string, email string, role string, sid string, err error)
}

// SessionChecker verifies whether a device session is active and not revoked or expired.
type SessionChecker func(ctx context.Context, sessionID, userID uuid.UUID, ipAddress string) (bool, error)

// RequireAuthWithSessions wraps RequireAuth and enforces backing database session validity.
func RequireAuthWithSessions(
	validator TokenValidator,
	checker UserChecker,
	sessionChecker SessionChecker,
) func(http.Handler) http.Handler {
	baseAuth := RequireAuth(validator, checker)
	sessionValidator, _ := validator.(SessionTokenValidator)

	return func(next http.Handler) http.Handler {
		return baseAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sid := extractSessionIDFromRequest(r, sessionValidator)
			if sessionChecker != nil {
				userIDStr := ctxhelper.GetUserID(r.Context())
				userID, userErr := uuid.Parse(userIDStr)
				sidUUID, sidErr := uuid.Parse(sid)
				if userErr != nil || sid == "" || sidErr != nil {
					httpx.RespondError(w, r, apperror.Unauthorized("Session expired or revoked"))
					return
				}

				active, err := sessionChecker(r.Context(), sidUUID, userID, ExtractClientIP(r))
				if err != nil || !active {
					httpx.RespondError(w, r, apperror.Unauthorized("Session expired or revoked"))
					return
				}
				r = r.WithContext(ctxhelper.WithSessionID(r.Context(), sidUUID.String()))
			} else if sid != "" {
				r = r.WithContext(ctxhelper.WithSessionID(r.Context(), sid))
			}

			next.ServeHTTP(w, r)
		}))
	}
}

// ExtractAccessToken retrieves the bearer token or access_token cookie from an HTTP request.
func ExtractAccessToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		if tok := strings.TrimSpace(authHeader[7:]); tok != "" {
			return tok
		}
	}
	if cookie, err := r.Cookie("access_token"); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

// ExtractClientIP extracts a normalized client IP address from proxy headers or RemoteAddr.
func ExtractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return truncateString(stripHostPort(first), 128)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return truncateString(stripHostPort(xri), 128)
	}
	return truncateString(stripHostPort(strings.TrimSpace(r.RemoteAddr)), 128)
}

func extractSessionIDFromRequest(r *http.Request, validator SessionTokenValidator) string {
	if validator == nil {
		return ""
	}
	tokenStr := ExtractAccessToken(r)
	if tokenStr == "" {
		return ""
	}
	_, _, _, sid, err := validator.ValidateAccessTokenWithSession(tokenStr)
	if err != nil {
		return ""
	}
	return sid
}

func stripHostPort(raw string) string {
	if host, _, err := net.SplitHostPort(raw); err == nil {
		return host
	}
	return strings.Trim(raw, "[]")
}

func truncateString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

