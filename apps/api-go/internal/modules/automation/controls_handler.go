package automation

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/httpx"
)

// GetControls handles GET /api/automation/controls?workspaceId=...
func (h *Handler) GetControls(w http.ResponseWriter, r *http.Request) {
	userID, isSuperAdmin, err := callerIdentity(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	wsIDRaw := strings.TrimSpace(httpx.QueryParam(r, "workspaceId", ""))
	wsID, err := uuid.Parse(wsIDRaw)
	if err != nil {
		httpx.RespondError(w, r, apperror.BadRequest("workspaceId query parameter must be a valid UUID"))
		return
	}
	res, err := h.service.GetControls(r.Context(), wsID, userID, isSuperAdmin)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

// UpdateControls handles PATCH /api/automation/controls.
func (h *Handler) UpdateControls(w http.ResponseWriter, r *http.Request) {
	userID, isSuperAdmin, err := callerIdentity(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	var req UpdateControlsRequest
	if bErr := httpx.BindJSON(r, &req); bErr != nil {
		httpx.RespondError(w, r, bErr)
		return
	}
	res, err := h.service.UpdateControls(r.Context(), req, userID, isSuperAdmin)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

// ListExecutions handles GET /api/automation/executions.
func (h *Handler) ListExecutions(w http.ResponseWriter, r *http.Request) {
	userID, isSuperAdmin, err := callerIdentity(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	res, err := h.service.ListExecutions(r.Context(), parseExecQuery(r, httpx.QueryParam(r, "ruleId", "")), userID, isSuperAdmin)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

// ListRuleExecutions handles GET /api/automation/rules/{id}/executions.
func (h *Handler) ListRuleExecutions(w http.ResponseWriter, r *http.Request) {
	userID, isSuperAdmin, err := callerIdentity(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	id, err := httpx.URLParamUUID(r, "id")
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	res, err := h.service.ListExecutions(r.Context(), parseExecQuery(r, id.String()), userID, isSuperAdmin)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}

func parseExecQuery(r *http.Request, ruleID string) ExecutionHistoryQuery {
	var successPtr *bool
	rawSuccess := strings.TrimSpace(httpx.QueryParam(r, "success", ""))
	if rawSuccess == "true" {
		v := true
		successPtr = &v
	} else if rawSuccess == "false" {
		v := false
		successPtr = &v
	}
	return ExecutionHistoryQuery{
		RuleID:      ruleID,
		WorkspaceID: httpx.QueryParam(r, "workspaceId", ""),
		ProjectID:   httpx.QueryParam(r, "projectId", ""),
		Success:     successPtr,
		Page:        httpx.QueryParamInt(r, "page", 1),
		Limit:       httpx.QueryParamInt(r, "limit", 20),
	}
}

