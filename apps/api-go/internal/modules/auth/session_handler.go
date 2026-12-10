package auth

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

// ListSessions handles GET /api/auth/sessions for the authenticated user.
func (h *Handler) ListSessions(w http.ResponseWriter, r *http.Request) {
	userID, err := h.authenticatedUserID(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}

	res, err := h.service.ListSessions(r.Context(), userID, h.resolveCurrentSessionID(r))
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

// RevokeSession handles DELETE /api/auth/sessions/{id}.
func (h *Handler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	userID, err := h.authenticatedUserID(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}

	rawID := chi.URLParam(r, "id")
	sessionID, err := uuid.Parse(rawID)
	if err != nil {
		httpx.RespondError(w, r, apperror.BadRequest("Invalid session ID"))
		return
	}

	if err := h.service.RevokeSession(r.Context(), userID, sessionID); err != nil {
		httpx.RespondError(w, r, err)
		return
	}

	// Clear cookies if caller revoked their own active session.
	if currentSID := h.resolveCurrentSessionID(r); currentSID != "" && currentSID == sessionID.String() {
		ClearAuthCookies(w, h.isProd)
	}
	httpx.RespondJSON(w, http.StatusOK, map[string]string{"message": "Session revoked successfully"})
}

// RevokeOtherSessions handles POST /api/auth/sessions/revoke-others.
func (h *Handler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	userID, err := h.authenticatedUserID(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}

	currentSID, err := uuid.Parse(h.resolveCurrentSessionID(r))
	if err != nil || currentSID == uuid.Nil {
		httpx.RespondError(w, r, apperror.BadRequest("Current session is not identifiable"))
		return
	}

	res, err := h.service.RevokeOtherSessions(r.Context(), userID, currentSID)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

func (h *Handler) authenticatedUserID(r *http.Request) (uuid.UUID, error) {
	userIDStr := ctxhelper.GetUserID(r.Context())
	if userIDStr == "" {
		return uuid.Nil, apperror.Unauthorized("Unauthorized")
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		return uuid.Nil, apperror.Unauthorized("Invalid user ID")
	}
	return userID, nil
}

func (h *Handler) resolveCurrentSessionID(r *http.Request) string {
	if sid := ctxhelper.GetSessionID(r.Context()); sid != "" {
		return sid
	}
	if h.service != nil && h.service.tokenSvc != nil {
		if tokenStr := middleware.ExtractAccessToken(r); tokenStr != "" {
			if _, _, _, sid, err := h.service.tokenSvc.ValidateAccessTokenWithSession(tokenStr); err == nil && sid != "" {
				return sid
			}
		}
	}
	return ""
}

func (h *Handler) sessionContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := WithRequestMeta(r.Context(), ExtractRequestMetadata(r))
		if ctxhelper.GetSessionID(ctx) == "" {
			if sid := h.resolveCurrentSessionID(r); sid != "" {
				ctx = ctxhelper.WithSessionID(ctx, sid)
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
