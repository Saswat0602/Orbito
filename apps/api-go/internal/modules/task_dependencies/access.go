package task_dependencies

import (
	"context"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
)

type dependencyAccess struct {
	actorID  uuid.UUID
	projects map[uuid.UUID]sqlc.ListDependencyProjectAccessRow
	visible  []uuid.UUID
}

func (s *service) loadAccess(ctx context.Context, actorID uuid.UUID) (dependencyAccess, error) {
	if actorID == uuid.Nil {
		var err error
		actorID, err = uuid.Parse(ctxhelper.GetUserID(ctx))
		if err != nil || actorID == uuid.Nil {
			return dependencyAccess{}, apperror.Unauthorized("Authentication required")
		}
	}
	if s.repo == nil {
		return dependencyAccess{}, apperror.Internal("Task dependencies are unavailable")
	}
	rows, err := s.repo.ListProjectAccess(ctx, actorID)
	if err != nil {
		return dependencyAccess{}, apperror.Internal("Failed to check project access", err)
	}
	access := dependencyAccess{
		actorID: actorID, projects: make(map[uuid.UUID]sqlc.ListDependencyProjectAccessRow, len(rows)),
		visible: make([]uuid.UUID, 0, len(rows)),
	}
	for _, row := range rows {
		access.projects[row.ID] = row
		access.visible = append(access.visible, row.ID)
	}
	return access, nil
}

func (a dependencyAccess) readProject(projectID uuid.UUID) bool {
	_, ok := a.projects[projectID]
	return ok
}

func (a dependencyAccess) requireProjectWrite(projectID uuid.UUID) error {
	project := a.projects[projectID]
	if !project.CanWrite.Valid || !project.CanWrite.Bool {
		return apperror.Forbidden("Both tasks must be in projects you can edit")
	}
	return nil
}

func (a dependencyAccess) requireSameOrganization(firstProject, secondProject uuid.UUID) error {
	if a.projects[firstProject].OrganizationID != a.projects[secondProject].OrganizationID {
		return apperror.BadRequest("Dependencies must link tasks in the same organization")
	}
	return nil
}

func (s *service) resolveTask(ctx context.Context, access dependencyAccess, identifier string) (*sqlc.FindTaskIDForDependencyRow, error) {
	task, err := s.repo.FindTask(ctx, identifier)
	if err != nil {
		return nil, apperror.Internal("Failed to look up task", err)
	}
	if task == nil || !access.readProject(task.ProjectID) {
		return nil, apperror.NotFound("Task not found")
	}
	return task, nil
}

func (s *service) resolveWritableTask(ctx context.Context, access dependencyAccess, identifier string) (*sqlc.FindTaskIDForDependencyRow, error) {
	task, err := s.resolveTask(ctx, access, identifier)
	if err != nil {
		return nil, err
	}
	if err := access.requireProjectWrite(task.ProjectID); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *service) listVisibleDependencies(ctx context.Context, projectID *uuid.UUID) ([]sqlc.ListTaskDependenciesRow, error) {
	access, err := s.loadAccess(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if projectID != nil && !access.readProject(*projectID) {
		return nil, apperror.NotFound("Project not found")
	}
	rows, err := s.repo.ListAll(ctx, projectID, access.visible)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch task dependencies", err)
	}
	return rows, nil
}

func (s *service) getDependency(ctx context.Context, access dependencyAccess, id uuid.UUID, write bool) (*sqlc.GetTaskDependencyDetailsByIDRow, error) {
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("Failed to fetch task dependency", err)
	}
	if row == nil || !access.readProject(row.DepProjectID) || !access.readProject(row.BlkProjectID) {
		return nil, apperror.NotFound("Task dependency not found")
	}
	if write {
		for _, project := range []uuid.UUID{row.DepProjectID, row.BlkProjectID} {
			if err := access.requireProjectWrite(project); err != nil {
				return nil, err
			}
		}
	}
	return row, nil
}
