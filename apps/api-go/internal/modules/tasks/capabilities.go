package tasks

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/httpx"
)

type TaskCapabilities struct {
	CanEdit        bool `json:"canEdit"`
	CanDelete      bool `json:"canDelete"`
	CanCollaborate bool `json:"canCollaborate"`
	CanModerate    bool `json:"canModerate"`
}

func taskContentRole(row *sqlc.GetTaskAccessDetailsRow, userID uuid.UUID, isSuperAdmin bool) middleware.Role {
	if row.IsArchived || row.ProjectArchived || row.WorkspaceArchived || row.OrgArchived {
		return ""
	}
	return middleware.ProjectContentRole(row.Visibility, row.ProjectRole, row.WsRole, row.OrgRole, isSuperAdmin || row.OrgOwnerID == userID)
}

func (s *service) Capabilities(ctx context.Context, identifier string, userID uuid.UUID, isSuperAdmin bool) (TaskCapabilities, error) {
	row, access, err := s.requireTaskAccess(ctx, identifier, userID, isSuperAdmin)
	if err != nil {
		return TaskCapabilities{}, err
	}
	role := middleware.RoleRank[taskContentRole(row, userID, isSuperAdmin)]
	return TaskCapabilities{
		CanEdit:        access.canChange,
		CanDelete:      access.isElevated,
		CanCollaborate: role >= middleware.RoleRank[middleware.RoleMember],
		CanModerate:    role >= middleware.RoleRank[middleware.RoleManager],
	}, nil
}

func (h *Handler) GetCapabilities(w http.ResponseWriter, r *http.Request) {
	userID, isSuperAdmin, err := extractAuth(r)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	resolved, err := h.resolveTaskParam(r, chi.URLParam(r, "id"))
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	res, err := h.service.Capabilities(r.Context(), resolved, userID, isSuperAdmin)
	if err != nil {
		httpx.RespondError(w, r, err)
		return
	}
	httpx.RespondJSON(w, http.StatusOK, res)
}
