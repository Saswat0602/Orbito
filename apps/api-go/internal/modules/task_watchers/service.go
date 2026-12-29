package task_watchers

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// CallerContext describes the authenticated user invoking task_watchers.
type CallerContext struct {
	UserID       uuid.UUID
	IsSuperAdmin bool
}

// Service defines business operations for task watchers.
type Service interface {
	Create(ctx context.Context, req CreateRequest, caller CallerContext) (*WatcherResponse, error)
	Unwatch(ctx context.Context, req CreateRequest, caller CallerContext) error
	ToggleWatch(ctx context.Context, req CreateRequest, caller CallerContext) (*ToggleWatchResponse, error)
	FindAll(ctx context.Context, caller CallerContext, taskIdentifier string, userID *uuid.UUID) ([]WatcherResponse, error)
	FindOne(ctx context.Context, id uuid.UUID, caller CallerContext) (*WatcherResponse, error)
	GetTaskWatchers(ctx context.Context, taskIdentifier string, caller CallerContext) ([]WatcherResponse, error)
	GetUserWatchedTasks(ctx context.Context, userID uuid.UUID, caller CallerContext) ([]WatcherResponse, error)
	IsUserWatchingTask(ctx context.Context, userID uuid.UUID, taskIdentifier string, caller CallerContext) (bool, error)
	Remove(ctx context.Context, id uuid.UUID, caller CallerContext) error
	GetWatcherStats(ctx context.Context, taskID, userID *uuid.UUID, caller CallerContext) (*WatcherStatsResponse, error)
}

type service struct {
	repo Repository
}

// NewService constructs a task_watchers service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func isScopeArchived(scope *sqlc.GetTaskProjectScopeForWatcherRow) bool {
	return scope.IsArchived || scope.ProjectArchived || scope.WorkspaceArchived || scope.OrgArchived
}

func (s *service) resolveCallerRole(ctx context.Context, scope *sqlc.GetTaskProjectScopeForWatcherRow, caller CallerContext) (middleware.Role, error) {
	if caller.IsSuperAdmin {
		return middleware.RoleSuperAdmin, nil
	}
	mem, err := s.repo.CheckCallerMembership(ctx, scope.ProjectID, scope.WorkspaceID, scope.OrganizationID, caller.UserID)
	if err != nil {
		return "", err
	}
	return middleware.ProjectContentRole(
		scope.Visibility,
		mem.ProjectRole,
		mem.WsRole,
		mem.OrgRole,
		mem.IsOrgOwner,
	), nil
}

func (s *service) canAccessScope(ctx context.Context, scope *sqlc.GetTaskProjectScopeForWatcherRow, caller CallerContext) (bool, error) {
	if !caller.IsSuperAdmin && isScopeArchived(scope) {
		return false, nil
	}
	role, err := s.resolveCallerRole(ctx, scope, caller)
	if err != nil {
		return false, err
	}
	return role != "", nil
}

func (s *service) canManageWatcher(ctx context.Context, scope *sqlc.GetTaskProjectScopeForWatcherRow, caller CallerContext, targetUserID uuid.UUID) error {
	if !caller.IsSuperAdmin && isScopeArchived(scope) {
		return apperror.Forbidden("Cannot modify watchers on an archived task or project")
	}
	role, err := s.resolveCallerRole(ctx, scope, caller)
	if err != nil {
		return apperror.Internal("Failed to verify task access")
	}
	if role == "" {
		return apperror.Forbidden("You do not have access to this task")
	}
	if middleware.RoleRank[role] < middleware.RoleRank[middleware.RoleMember] {
		return apperror.Forbidden("Viewers cannot modify task watchers")
	}
	if targetUserID != caller.UserID && !caller.IsSuperAdmin && middleware.RoleRank[role] < middleware.RoleRank[middleware.RoleManager] {
		return apperror.Forbidden("You can only manage your own watch subscriptions")
	}
	return nil
}

func (s *service) createWatcherForScope(ctx context.Context, scope *sqlc.GetTaskProjectScopeForWatcherRow, targetUserID uuid.UUID) (*WatcherResponse, error) {
	userAccess, err := s.repo.CheckTargetUserAccess(ctx, scope.ProjectID, scope.WorkspaceID, scope.OrganizationID, targetUserID)
	if err != nil {
		return nil, apperror.Internal("Failed to lookup user")
	}
	if userAccess == nil {
		return nil, apperror.NotFound("User not found")
	}
	targetRole := middleware.ProjectContentRole(
		scope.Visibility,
		userAccess.ProjectRole,
		userAccess.WsRole,
		userAccess.OrgRole,
		userAccess.IsOrgOwner,
	)
	if targetRole == "" {
		return nil, apperror.Forbidden("User does not have access to this task")
	}

	createdID, err := s.repo.CreateWatcher(ctx, uuid.New(), scope.TaskID, targetUserID)
	if err != nil {
		if errors.Is(err, ErrUniqueViolation) {
			return nil, apperror.Conflict("User is already watching this task")
		}
		return nil, apperror.Internal("Failed to watch task")
	}

	detail, err := s.repo.GetByID(ctx, createdID)
	if err != nil || detail == nil {
		return nil, apperror.Internal("Failed to fetch task watcher")
	}
	resp := mapDetailRow(detail)
	return &resp, nil
}

func (s *service) Create(ctx context.Context, req CreateRequest, caller CallerContext) (*WatcherResponse, error) {
	targetUserID, err := uuid.Parse(req.UserID)
	if err != nil {
		return nil, apperror.BadRequest("Validation failed (uuid is expected)")
	}

	scope, err := s.repo.GetTaskScope(ctx, req.TaskID, caller)
	if err != nil {
		return nil, apperror.Internal("Failed to lookup task")
	}
	if scope == nil {
		return nil, apperror.NotFound("Task not found")
	}

	if authErr := s.canManageWatcher(ctx, scope, caller, targetUserID); authErr != nil {
		return nil, authErr
	}

	return s.createWatcherForScope(ctx, scope, targetUserID)
}

func (s *service) Unwatch(ctx context.Context, req CreateRequest, caller CallerContext) error {
	targetUserID, err := uuid.Parse(req.UserID)
	if err != nil {
		return apperror.BadRequest("Validation failed (uuid is expected)")
	}
	scope, err := s.repo.GetTaskScope(ctx, req.TaskID, caller)
	if err != nil {
		return apperror.Internal("Failed to lookup task")
	}
	if scope == nil {
		return apperror.NotFound("Task watcher not found")
	}
	if authErr := s.canManageWatcher(ctx, scope, caller, targetUserID); authErr != nil {
		return authErr
	}

	affected, err := s.repo.DeleteByPair(ctx, scope.TaskID, targetUserID)
	if err != nil {
		return apperror.Internal("Failed to unwatch task")
	}
	if affected == 0 {
		return apperror.NotFound("Task watcher not found")
	}
	return nil
}

func (s *service) ToggleWatch(ctx context.Context, req CreateRequest, caller CallerContext) (*ToggleWatchResponse, error) {
	targetUserID, err := uuid.Parse(req.UserID)
	if err != nil {
		return nil, apperror.BadRequest("Validation failed (uuid is expected)")
	}
	scope, err := s.repo.GetTaskScope(ctx, req.TaskID, caller)
	if err != nil {
		return nil, apperror.Internal("Failed to lookup task")
	}
	if scope == nil {
		return nil, apperror.NotFound("Task not found")
	}
	if authErr := s.canManageWatcher(ctx, scope, caller, targetUserID); authErr != nil {
		return nil, authErr
	}
	pair, err := s.repo.FindByPair(ctx, scope.TaskID, targetUserID)
	if err != nil {
		return nil, apperror.Internal("Failed to check watch state")
	}
	if pair != nil {
		if _, delErr := s.repo.DeleteByPair(ctx, scope.TaskID, targetUserID); delErr != nil {
			return nil, apperror.Internal("Failed to unwatch task")
		}
		return &ToggleWatchResponse{IsWatching: false}, nil
	}
	created, err := s.createWatcherForScope(ctx, scope, targetUserID)
	if err != nil {
		return nil, err
	}
	return &ToggleWatchResponse{IsWatching: true, Watcher: created}, nil
}

func (s *service) FindAll(ctx context.Context, caller CallerContext, taskIdentifier string, userID *uuid.UUID) ([]WatcherResponse, error) {
	var taskUUIDPtr, filterUserPtr *uuid.UUID
	if taskIdentifier != "" {
		scope, err := s.repo.GetTaskScope(ctx, taskIdentifier, caller)
		if err != nil {
			return nil, apperror.Internal("Failed to lookup task")
		}
		if scope == nil {
			return []WatcherResponse{}, nil
		}
		allowed, accErr := s.canAccessScope(ctx, scope, caller)
		if accErr != nil {
			return nil, apperror.Internal("Failed to verify task access")
		}
		if !allowed {
			return nil, apperror.Forbidden("You do not have access to this task")
		}
		taskUUIDPtr = &scope.TaskID
		filterUserPtr = userID
	} else {
		if caller.IsSuperAdmin && userID != nil {
			filterUserPtr = userID
		} else {
			uid := caller.UserID
			filterUserPtr = &uid
		}
	}

	rows, err := s.repo.ListFiltered(ctx, taskUUIDPtr, filterUserPtr, caller)
	if err != nil {
		return nil, apperror.Internal("Failed to list task watchers")
	}
	out := make([]WatcherResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapFilteredRow(r))
	}
	return out, nil
}

func (s *service) FindOne(ctx context.Context, id uuid.UUID, caller CallerContext) (*WatcherResponse, error) {
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch task watcher")
	}
	if row == nil {
		return nil, apperror.NotFound("Task watcher not found")
	}

	scope, scopeErr := s.repo.GetTaskScope(ctx, row.TaskID.String(), caller)
	if scopeErr != nil || scope == nil {
		return nil, apperror.NotFound("Task watcher not found")
	}
	allowed, accErr := s.canAccessScope(ctx, scope, caller)
	if accErr != nil || !allowed {
		return nil, apperror.NotFound("Task watcher not found")
	}

	resp := mapDetailRow(row)
	return &resp, nil
}

func (s *service) GetTaskWatchers(ctx context.Context, taskIdentifier string, caller CallerContext) ([]WatcherResponse, error) {
	scope, err := s.repo.GetTaskScope(ctx, taskIdentifier, caller)
	if err != nil {
		return nil, apperror.Internal("Failed to lookup task")
	}
	if scope == nil {
		return nil, apperror.NotFound("Task not found")
	}
	allowed, accErr := s.canAccessScope(ctx, scope, caller)
	if accErr != nil {
		return nil, apperror.Internal("Failed to verify task access")
	}
	if !allowed {
		return nil, apperror.Forbidden("You do not have access to this task")
	}
	rows, err := s.repo.ListForTask(ctx, scope.TaskID)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch watchers")
	}
	out := make([]WatcherResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapTaskWatcherRow(r))
	}
	return out, nil
}

func (s *service) GetUserWatchedTasks(ctx context.Context, userID uuid.UUID, caller CallerContext) ([]WatcherResponse, error) {
	if !caller.IsSuperAdmin && caller.UserID != userID {
		return nil, apperror.Forbidden("You can only view your own watched tasks")
	}
	exists, err := s.repo.CheckUserExists(ctx, userID)
	if err != nil {
		return nil, apperror.Internal("Failed to verify user")
	}
	if !exists {
		return nil, apperror.NotFound("User not found")
	}
	rows, err := s.repo.ListWatchedByUser(ctx, userID, caller.IsSuperAdmin)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch watched tasks")
	}
	out := make([]WatcherResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapUserWatchedTaskRow(r))
	}
	return out, nil
}

func (s *service) IsUserWatchingTask(ctx context.Context, userID uuid.UUID, taskIdentifier string, caller CallerContext) (bool, error) {
	scope, err := s.repo.GetTaskScope(ctx, taskIdentifier, caller)
	if err != nil {
		return false, apperror.Internal("Failed to lookup task")
	}
	if scope == nil {
		return false, nil
	}
	allowed, accErr := s.canAccessScope(ctx, scope, caller)
	if accErr != nil {
		return false, apperror.Internal("Failed to verify task access")
	}
	if !allowed {
		return false, apperror.Forbidden("You do not have access to this task")
	}
	pair, err := s.repo.FindByPair(ctx, scope.TaskID, userID)
	if err != nil {
		return false, apperror.Internal("Failed to check watch state")
	}
	return pair != nil, nil
}

func (s *service) Remove(ctx context.Context, id uuid.UUID, caller CallerContext) error {
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return apperror.Internal("Failed to fetch task watcher")
	}
	if row == nil {
		return apperror.NotFound("Task watcher not found")
	}
	scope, scopeErr := s.repo.GetTaskScope(ctx, row.TaskID.String(), caller)
	if scopeErr != nil || scope == nil {
		if row.UserID != caller.UserID && !caller.IsSuperAdmin {
			return apperror.Forbidden("You can only remove your own watch on tasks")
		}
	} else {
		if authErr := s.canManageWatcher(ctx, scope, caller, row.UserID); authErr != nil {
			return authErr
		}
	}
	if _, delErr := s.repo.DeleteByID(ctx, id); delErr != nil {
		return apperror.Internal("Failed to remove task watcher")
	}
	return nil
}

func (s *service) GetWatcherStats(ctx context.Context, taskID, userID *uuid.UUID, caller CallerContext) (*WatcherStatsResponse, error) {
	if !caller.IsSuperAdmin {
		if taskID != nil {
			scope, err := s.repo.GetTaskScope(ctx, taskID.String(), caller)
			if err != nil {
				return nil, apperror.Internal("Failed to verify task access")
			}
			if scope == nil {
				return nil, apperror.NotFound("Task not found")
			}
			allowed, accErr := s.canAccessScope(ctx, scope, caller)
			if accErr != nil || !allowed {
				return nil, apperror.Forbidden("You do not have access to this task")
			}
		} else {
			uid := caller.UserID
			userID = &uid
		}
	}
	since := time.Now().UTC().Add(-7 * 24 * time.Hour)
	counts, err := s.repo.GetStatsCounts(ctx, since, taskID, userID, caller)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch watcher statistics")
	}

	var groups []WatcherGroupCount
	if taskID == nil {
		rawGroups, grpErr := s.repo.GroupMostWatched(ctx, userID, caller)
		if grpErr != nil {
			return nil, apperror.Internal("Failed to group watched tasks")
		}
		for _, g := range rawGroups {
			groups = append(groups, WatcherGroupCount{
				TaskID: g.TaskID.String(),
				Count:  map[string]int{"taskId": int(g.WatchCount)},
			})
		}
	}

	return &WatcherStatsResponse{
		TotalWatchers:    counts.TotalWatchers,
		MostWatchedTasks: groups,
		RecentWatches:    counts.RecentWatches,
	}, nil
}
