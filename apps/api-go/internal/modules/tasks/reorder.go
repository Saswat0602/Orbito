package tasks

import (
	"context"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/modules/task_ranks"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// ReorderEventEmitter broadcasts task reorder updates to connected collaborators.
type ReorderEventEmitter interface {
	EmitTaskReordered(projectID string, payload any)
}

// RankReader resolves the persisted numeric rank after reordering.
type RankReader interface {
	GetCurrentRank(ctx context.Context, taskID uuid.UUID, scopeType sqlc.ScopeType, scopeID uuid.UUID, viewType sqlc.ViewType) (*float64, error)
}

func (s *service) ReorderTask(ctx context.Context, taskIDOrSlug string, req task_ranks.ReorderRequest, userID uuid.UUID, isSuperAdmin bool) error {
	if s.rankSvc == nil || s.repo == nil {
		return apperror.Internal("Task ordering is unavailable")
	}
	scopeID, err := uuid.Parse(req.ScopeID)
	if err != nil {
		return apperror.BadRequest("scopeId must be a UUID")
	}
	scope := sqlc.ScopeType(req.ScopeType)
	task, err := s.repo.GetTaskAccessDetails(ctx, taskIDOrSlug, userID)
	if err != nil || task == nil {
		return apperror.NotFound("Task not found")
	}
	if !taskInRankScope(task, scope, scopeID) || !canRankTask(task, scope, userID, isSuperAdmin, middleware.RoleMember) {
		return apperror.Forbidden("Insufficient permissions for this task ordering scope")
	}

	seen := map[uuid.UUID]bool{task.ID: true}
	for _, neighbor := range []**string{&req.AfterTaskID, &req.BeforeTaskID} {
		if *neighbor == nil || **neighbor == "" {
			continue
		}
		row, err := s.repo.GetTaskAccessDetails(ctx, **neighbor, userID)
		if err != nil || row == nil || !taskInRankScope(row, scope, scopeID) || !canRankTask(row, scope, userID, isSuperAdmin, middleware.RoleViewer) {
			return apperror.BadRequest("Ordering anchors must be visible tasks in the selected scope")
		}
		if seen[row.ID] {
			return apperror.BadRequest("Ordering anchors must refer to distinct tasks")
		}
		seen[row.ID] = true
		id := row.ID.String()
		*neighbor = &id
	}
	if err := s.rankSvc.Reorder(ctx, task.ID, req); err != nil {
		return err
	}
	if s.emitter != nil {
		if ext, ok := s.emitter.(ReorderEventEmitter); ok {
			var newRank *float64
			if rr, okReader := s.rankSvc.(RankReader); okReader {
				newRank, _ = rr.GetCurrentRank(ctx, task.ID, scope, scopeID, sqlc.ViewType(req.ViewType))
			}
			ext.EmitTaskReordered(task.ProjectID.String(), map[string]any{
				"taskId":       task.ID.String(),
				"projectId":    task.ProjectID.String(),
				"scopeType":    req.ScopeType,
				"scopeId":      req.ScopeID,
				"viewType":     req.ViewType,
				"afterTaskId":  req.AfterTaskID,
				"beforeTaskId": req.BeforeTaskID,
				"rank":         newRank,
			})
		}
	}
	return nil
}

func taskInRankScope(task *sqlc.GetTaskAccessDetailsRow, scope sqlc.ScopeType, id uuid.UUID) bool {
	switch scope {
	case sqlc.ScopeTypePROJECT:
		return task.ProjectID == id
	case sqlc.ScopeTypeWORKSPACE:
		return task.WorkspaceID == id
	case sqlc.ScopeTypeORGANIZATION:
		return task.OrganizationID == id
	default:
		return false
	}
}

func canRankTask(task *sqlc.GetTaskAccessDetailsRow, scope sqlc.ScopeType, userID uuid.UUID, isSuperAdmin bool, minimum middleware.Role) bool {
	if task.IsArchived || task.ProjectArchived || task.WorkspaceArchived || task.OrgArchived {
		return false
	}
	if isSuperAdmin || task.OrgOwnerID == userID {
		return true
	}
	projectRole := task.ProjectRole
	if !projectRole.Valid && task.Visibility == sqlc.ProjectVisibilityINTERNAL {
		projectRole = task.WsRole
	}
	if !roleAllowsRank(projectRole, minimum) {
		return false
	}
	switch scope {
	case sqlc.ScopeTypeWORKSPACE:
		return roleAllowsRank(task.WsRole, minimum)
	case sqlc.ScopeTypeORGANIZATION:
		return roleAllowsRank(task.OrgRole, minimum)
	default:
		return true
	}
}

func roleAllowsRank(role sqlc.NullRole, minimum middleware.Role) bool {
	return role.Valid && middleware.RoleRank[middleware.Role(role.Role)] >= middleware.RoleRank[minimum]
}
