package ai_chat

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

// ApplyChanges handles POST /api/ai-chat/apply-changes after explicit user confirmation.
func (h *Handler) ApplyChanges(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(ctxhelper.GetUserID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, apperror.Unauthorized("Unauthorized"))
		return
	}
	var req ApplyChangesRequest
	if err := httpx.BindJSON(r, &req); err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	isSuperAdmin := ctxhelper.GetUserRole(r.Context()) == string(middleware.RoleSuperAdmin)
	res, err := h.service.ApplyChanges(r.Context(), userID, isSuperAdmin, req)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}
