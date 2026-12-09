package task_dependencies

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// Service defines business operations for task dependencies.
type Service interface {
	Create(ctx context.Context, req CreateRequest, callerID uuid.UUID) (*DependencyResponse, error)
	CreateBulk(ctx context.Context, req BulkCreateRequest, callerID uuid.UUID) ([]DependencyResponse, error)
	FindAll(ctx context.Context, projectID *uuid.UUID) ([]DependencyResponse, error)
	FindOne(ctx context.Context, id uuid.UUID) (*DependencyResponse, error)
	GetTaskDependencies(ctx context.Context, taskIdentifier string) (*TaskDependenciesSummaryResponse, error)
	GetBlockedTasks(ctx context.Context, taskIdentifier string) ([]DependencyResponse, error)
	Update(ctx context.Context, id uuid.UUID, req UpdateRequest) (*DependencyResponse, error)
	Remove(ctx context.Context, id uuid.UUID) error
	RemoveByTasks(ctx context.Context, dependentIdentifier, blockingIdentifier string) error
	GetDependencyStats(ctx context.Context, projectID uuid.UUID) (*DependencyStatsResponse, error)
}

type service struct {
	repo Repository
}

// NewService constructs a task_dependencies service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) validateNoCycles(ctx context.Context, dependentTaskID, blockingTaskID uuid.UUID) error {
	visited := make(map[uuid.UUID]bool)

	var existsPath func(currentID, targetID uuid.UUID) (bool, error)
	existsPath = func(currentID, targetID uuid.UUID) (bool, error) {
		if currentID == targetID {
			return true, nil
		}
		visited[currentID] = true

		nextIDs, err := s.repo.ListBlockingIDs(ctx, currentID)
		if err != nil {
			return false, err
		}
		for _, nid := range nextIDs {
			if !visited[nid] {
				hasPath, pathErr := existsPath(nid, targetID)
				if pathErr != nil {
					return false, pathErr
				}
				if hasPath {
					return true, nil
				}
			}
		}
		return false, nil
	}

	hasCycle, err := existsPath(blockingTaskID, dependentTaskID)
	if err != nil {
		return apperror.Internal("Failed to validate dependency graph")
	}
	if hasCycle {
		return apperror.BadRequest("Creating this dependency would result in a circular dependency")
	}
	return nil
}

func (s *service) Create(ctx context.Context, req CreateRequest, callerID uuid.UUID) (*DependencyResponse, error) {
	access, err := s.loadAccess(ctx, callerID)
	if err != nil {
		return nil, err
	}
	return s.create(ctx, access, req)
}

func (s *service) create(ctx context.Context, access dependencyAccess, req CreateRequest) (*DependencyResponse, error) {
	if req.DependentTaskID == req.BlockingTaskID {
		return nil, apperror.BadRequest("A task cannot depend on itself")
	}

	dependent, err := s.resolveWritableTask(ctx, access, req.DependentTaskID)
	if err != nil {
		return nil, err
	}
	blocking, err := s.resolveWritableTask(ctx, access, req.BlockingTaskID)
	if err != nil {
		return nil, err
	}
	if dependent.ID == blocking.ID {
		return nil, apperror.BadRequest("A task cannot depend on itself")
	}
	if err := access.requireSameOrganization(dependent.ProjectID, blocking.ProjectID); err != nil {
		return nil, err
	}

	exists, err := s.repo.CheckExists(ctx, dependent.ID, blocking.ID)
	if err != nil {
		return nil, apperror.Internal("Failed to check existing dependency")
	}
	if exists {
		return nil, apperror.Conflict("Dependency relationship already exists")
	}

	if cycleErr := s.validateNoCycles(ctx, dependent.ID, blocking.ID); cycleErr != nil {
		return nil, cycleErr
	}

	depType := sqlc.DependencyTypeBLOCKS
	if req.Type != nil && *req.Type != "" {
		depType = sqlc.DependencyType(*req.Type)
	}

	newID, err := s.repo.Create(ctx, uuid.New(), depType, dependent.ID, blocking.ID, &access.actorID)
	if err != nil {
		return nil, apperror.Internal("Failed to create task dependency")
	}

	detail, err := s.getDependency(ctx, access, newID, false)
	if err != nil {
		return nil, err
	}
	mapped := mapDetailRow(detail)
	return &mapped, nil
}

func (s *service) CreateBulk(ctx context.Context, req BulkCreateRequest, callerID uuid.UUID) ([]DependencyResponse, error) {
	access, err := s.loadAccess(ctx, callerID)
	if err != nil {
		return nil, err
	}
	results := make([]DependencyResponse, 0, len(req.Dependencies))
	for _, item := range req.Dependencies {
		created, err := s.create(ctx, access, item)
		if err != nil {
			continue
		}
		results = append(results, *created)
	}
	return results, nil
}

func (s *service) FindAll(ctx context.Context, projectID *uuid.UUID) ([]DependencyResponse, error) {
	rows, err := s.listVisibleDependencies(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]DependencyResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapListRow(r))
	}
	return out, nil
}

func (s *service) FindOne(ctx context.Context, id uuid.UUID) (*DependencyResponse, error) {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	row, err := s.getDependency(ctx, access, id, false)
	if err != nil {
		return nil, err
	}
	mapped := mapDetailRow(row)
	return &mapped, nil
}

func (s *service) GetTaskDependencies(ctx context.Context, taskIdentifier string) (*TaskDependenciesSummaryResponse, error) {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	task, err := s.resolveTask(ctx, access, taskIdentifier)
	if err != nil {
		return nil, err
	}

	depsOnRows, err := s.repo.ListDependsOn(ctx, task.ID, access.visible)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch task dependencies")
	}
	blocksRows, err := s.repo.ListBlocks(ctx, task.ID, access.visible)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch blocked tasks")
	}

	dependsOn := make([]DependencyResponse, 0, len(depsOnRows))
	for _, r := range depsOnRows {
		dependsOn = append(dependsOn, mapDependsOnRow(r))
	}
	blocks := make([]DependencyResponse, 0, len(blocksRows))
	for _, r := range blocksRows {
		blocks = append(blocks, mapBlocksRow(r))
	}

	return &TaskDependenciesSummaryResponse{
		DependsOn: dependsOn,
		Blocks:    blocks,
	}, nil
}

func (s *service) GetBlockedTasks(ctx context.Context, taskIdentifier string) ([]DependencyResponse, error) {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	task, err := s.resolveTask(ctx, access, taskIdentifier)
	if err != nil {
		return nil, err
	}
	blocksRows, err := s.repo.ListBlocks(ctx, task.ID, access.visible)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch blocked tasks")
	}
	out := make([]DependencyResponse, 0, len(blocksRows))
	for _, r := range blocksRows {
		out = append(out, mapBlocksRow(r))
	}
	return out, nil
}

func (s *service) Update(ctx context.Context, id uuid.UUID, req UpdateRequest) (*DependencyResponse, error) {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	existing, err := s.getDependency(ctx, access, id, true)
	if err != nil {
		return nil, err
	}

	var newDepID, newBlkID *uuid.UUID
	resolvedDep := existing.DependentTaskID
	resolvedBlk := existing.BlockingTaskID
	depProject := existing.DepProjectID
	blkProject := existing.BlkProjectID

	if req.DependentTaskID != nil && *req.DependentTaskID != "" {
		task, resErr := s.resolveWritableTask(ctx, access, *req.DependentTaskID)
		if resErr != nil {
			return nil, resErr
		}
		resolvedDep, depProject = task.ID, task.ProjectID
		newDepID = &resolvedDep
	}
	if req.BlockingTaskID != nil && *req.BlockingTaskID != "" {
		task, resErr := s.resolveWritableTask(ctx, access, *req.BlockingTaskID)
		if resErr != nil {
			return nil, resErr
		}
		resolvedBlk, blkProject = task.ID, task.ProjectID
		newBlkID = &resolvedBlk
	}

	if err := access.requireSameOrganization(depProject, blkProject); err != nil {
		return nil, err
	}
	if resolvedDep != existing.DependentTaskID || resolvedBlk != existing.BlockingTaskID {
		if resolvedDep == resolvedBlk {
			return nil, apperror.BadRequest("A task cannot depend on itself")
		}
		if cycleErr := s.validateNoCycles(ctx, resolvedDep, resolvedBlk); cycleErr != nil {
			return nil, cycleErr
		}
	}

	var depType *sqlc.DependencyType
	if req.Type != nil && *req.Type != "" {
		dt := sqlc.DependencyType(*req.Type)
		depType = &dt
	}

	if _, updErr := s.repo.Update(ctx, existing, access.actorID, depType, newDepID, newBlkID); updErr != nil {
		if errors.Is(updErr, pgx.ErrNoRows) {
			return nil, apperror.Conflict("Task dependency changed. Refresh and try again.")
		}
		return nil, apperror.Internal("Failed to update task dependency")
	}

	updated, err := s.getDependency(ctx, access, id, false)
	if err != nil {
		return nil, err
	}
	mapped := mapDetailRow(updated)
	return &mapped, nil
}

func (s *service) Remove(ctx context.Context, id uuid.UUID) error {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return err
	}
	row, err := s.getDependency(ctx, access, id, true)
	if err != nil {
		return err
	}
	affected, err := s.repo.DeleteByID(ctx, row)
	if err != nil {
		return apperror.Internal("Failed to remove task dependency")
	}
	if affected == 0 {
		return apperror.NotFound("Task dependency not found")
	}
	return nil
}

func (s *service) RemoveByTasks(ctx context.Context, dependentIdentifier, blockingIdentifier string) error {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return err
	}
	dependent, err := s.resolveWritableTask(ctx, access, dependentIdentifier)
	if err != nil {
		return err
	}
	blocking, err := s.resolveWritableTask(ctx, access, blockingIdentifier)
	if err != nil {
		return err
	}

	affected, err := s.repo.DeleteByPair(ctx, dependent.ID, blocking.ID)
	if err != nil {
		return apperror.Internal("Failed to remove task dependency")
	}
	if affected == 0 {
		return apperror.NotFound("Task dependency not found")
	}
	return nil
}

func (s *service) GetDependencyStats(ctx context.Context, projectID uuid.UUID) (*DependencyStatsResponse, error) {
	rows, err := s.listVisibleDependencies(ctx, &projectID)
	if err != nil {
		return nil, err
	}

	blockedSet := make(map[uuid.UUID]struct{}, len(rows))
	for _, r := range rows {
		blockedSet[r.DependentTaskID] = struct{}{}
	}

	return &DependencyStatsResponse{
		TotalDependencies: len(rows),
		BlockedTasks:      len(blockedSet),
		CriticalPath:      []string{},
	}, nil
}
