package task_ranks

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

type TaskReorderer interface {
	ReorderTask(context.Context, string, ReorderRequest, uuid.UUID, bool) error
}

// Handler processes HTTP endpoints for task_ranks.
type Handler struct {
	tasks TaskReorderer
}

// NewHandler constructs a task_ranks HTTP handler.
func NewHandler(tasks TaskReorderer) *Handler {
	return &Handler{tasks: tasks}
}

// Reorder handles PATCH /api/task-ranks/{taskId}/reorder.
func (h *Handler) Reorder(w http.ResponseWriter, r *http.Request) {
	taskID, err := httpx.URLParamUUID(r, "taskId")
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	var req ReorderRequest
	if bErr := httpx.BindJSON(r, &req); bErr != nil {
		httpx.RespondError(w, r, bErr)
		return
	}
	userID, err := uuid.Parse(ctxhelper.GetUserID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, apperror.Unauthorized("Authentication required"))
		return
	}
	isSuperAdmin := middleware.Role(ctxhelper.GetUserRole(r.Context())) == middleware.RoleSuperAdmin
	if err := h.tasks.ReorderTask(r.Context(), taskID.String(), req, userID, isSuperAdmin); err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// RebalanceAll handles GET /api/task-ranks/rebalance.
func (h *Handler) RebalanceAll(w http.ResponseWriter, _ *http.Request) {
	httpx.RespondJSON(w, http.StatusOK, RebalanceMessageResponse{
		Message: "Rebalance utility would go here",
	})
}
