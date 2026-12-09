package task_dependencies

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// Repository defines database operations for task dependencies.
type Repository interface {
	FindTask(ctx context.Context, identifier string) (*sqlc.FindTaskIDForDependencyRow, error)
	ListProjectAccess(ctx context.Context, userID uuid.UUID) ([]sqlc.ListDependencyProjectAccessRow, error)
	CheckExists(ctx context.Context, dependentTaskID, blockingTaskID uuid.UUID) (bool, error)
	ListBlockingIDs(ctx context.Context, dependentTaskID uuid.UUID) ([]uuid.UUID, error)
	Create(ctx context.Context, id uuid.UUID, depType sqlc.DependencyType, dependentTaskID, blockingTaskID uuid.UUID, createdBy *uuid.UUID) (uuid.UUID, error)
	GetByID(ctx context.Context, id uuid.UUID) (*sqlc.GetTaskDependencyDetailsByIDRow, error)
	ListAll(ctx context.Context, projectID *uuid.UUID, visible []uuid.UUID) ([]sqlc.ListTaskDependenciesRow, error)
	ListDependsOn(ctx context.Context, dependentTaskID uuid.UUID, visible []uuid.UUID) ([]sqlc.ListDependenciesTaskDependsOnRow, error)
	ListBlocks(ctx context.Context, blockingTaskID uuid.UUID, visible []uuid.UUID) ([]sqlc.ListDependenciesTaskBlocksRow, error)
	Update(ctx context.Context, previous *sqlc.GetTaskDependencyDetailsByIDRow, actorID uuid.UUID, depType *sqlc.DependencyType, dependentTaskID, blockingTaskID *uuid.UUID) (uuid.UUID, error)
	DeleteByID(ctx context.Context, previous *sqlc.GetTaskDependencyDetailsByIDRow) (int64, error)
	DeleteByPair(ctx context.Context, dependentTaskID, blockingTaskID uuid.UUID) (int64, error)
}

type pgRepository struct {
	queries *sqlc.Queries
}

// NewRepository constructs a PostgreSQL task_dependencies repository.
func NewRepository(db *database.DB) Repository {
	return &pgRepository{queries: db.Queries()}
}

func (r *pgRepository) FindTask(ctx context.Context, identifier string) (*sqlc.FindTaskIDForDependencyRow, error) {
	var arg sqlc.FindTaskIDForDependencyParams
	if parsed, err := uuid.Parse(identifier); err == nil {
		arg.IsUuid = true
		arg.TaskUuid = pgtype.UUID{Bytes: parsed, Valid: true}
	} else {
		arg.IsUuid = false
		arg.TaskSlug = identifier
	}
	task, err := r.queries.FindTaskIDForDependency(ctx, arg)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &task, nil
}

func (r *pgRepository) ListProjectAccess(ctx context.Context, userID uuid.UUID) ([]sqlc.ListDependencyProjectAccessRow, error) {
	return r.queries.ListDependencyProjectAccess(ctx, userID)
}

func (r *pgRepository) CheckExists(ctx context.Context, dependentTaskID, blockingTaskID uuid.UUID) (bool, error) {
	return r.queries.CheckDependencyExists(ctx, sqlc.CheckDependencyExistsParams{
		DependentTaskID: dependentTaskID,
		BlockingTaskID:  blockingTaskID,
	})
}

func (r *pgRepository) ListBlockingIDs(ctx context.Context, dependentTaskID uuid.UUID) ([]uuid.UUID, error) {
	return r.queries.ListBlockingIDsForTask(ctx, dependentTaskID)
}

func (r *pgRepository) Create(ctx context.Context, id uuid.UUID, depType sqlc.DependencyType, dependentTaskID, blockingTaskID uuid.UUID, createdBy *uuid.UUID) (uuid.UUID, error) {
	var cb pgtype.UUID
	if createdBy != nil {
		cb = pgtype.UUID{Bytes: *createdBy, Valid: true}
	}
	return r.queries.CreateTaskDependencyRecord(ctx, sqlc.CreateTaskDependencyRecordParams{
		ID:              id,
		Type:            depType,
		DependentTaskID: dependentTaskID,
		BlockingTaskID:  blockingTaskID,
		CreatedByID:     cb,
	})
}

func (r *pgRepository) GetByID(ctx context.Context, id uuid.UUID) (*sqlc.GetTaskDependencyDetailsByIDRow, error) {
	row, err := r.queries.GetTaskDependencyDetailsByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ListAll(ctx context.Context, projectID *uuid.UUID, visible []uuid.UUID) ([]sqlc.ListTaskDependenciesRow, error) {
	var pid pgtype.UUID
	if projectID != nil {
		pid = pgtype.UUID{Bytes: *projectID, Valid: true}
	}
	return r.queries.ListTaskDependencies(ctx, sqlc.ListTaskDependenciesParams{ProjectID: pid, VisibleProjects: visible})
}

func (r *pgRepository) ListDependsOn(ctx context.Context, dependentTaskID uuid.UUID, visible []uuid.UUID) ([]sqlc.ListDependenciesTaskDependsOnRow, error) {
	return r.queries.ListDependenciesTaskDependsOn(ctx, sqlc.ListDependenciesTaskDependsOnParams{TaskID: dependentTaskID, VisibleProjects: visible})
}

func (r *pgRepository) ListBlocks(ctx context.Context, blockingTaskID uuid.UUID, visible []uuid.UUID) ([]sqlc.ListDependenciesTaskBlocksRow, error) {
	return r.queries.ListDependenciesTaskBlocks(ctx, sqlc.ListDependenciesTaskBlocksParams{TaskID: blockingTaskID, VisibleProjects: visible})
}

func (r *pgRepository) Update(ctx context.Context, previous *sqlc.GetTaskDependencyDetailsByIDRow, actorID uuid.UUID, depType *sqlc.DependencyType, dependentTaskID, blockingTaskID *uuid.UUID) (uuid.UUID, error) {
	arg := sqlc.UpdateTaskDependencyByIDParams{
		ID: previous.ID, ActorID: actorID, ExpectedDependentID: previous.DependentTaskID, ExpectedBlockingID: previous.BlockingTaskID,
	}
	if depType != nil {
		arg.Type = sqlc.NullDependencyType{DependencyType: *depType, Valid: true}
	}
	if dependentTaskID != nil {
		arg.DependentTaskID = pgtype.UUID{Bytes: *dependentTaskID, Valid: true}
	}
	if blockingTaskID != nil {
		arg.BlockingTaskID = pgtype.UUID{Bytes: *blockingTaskID, Valid: true}
	}
	return r.queries.UpdateTaskDependencyByID(ctx, arg)
}

func (r *pgRepository) DeleteByID(ctx context.Context, previous *sqlc.GetTaskDependencyDetailsByIDRow) (int64, error) {
	return r.queries.DeleteTaskDependencyByID(ctx, sqlc.DeleteTaskDependencyByIDParams{
		ID: previous.ID, ExpectedDependentID: previous.DependentTaskID, ExpectedBlockingID: previous.BlockingTaskID,
	})
}

func (r *pgRepository) DeleteByPair(ctx context.Context, dependentTaskID, blockingTaskID uuid.UUID) (int64, error) {
	return r.queries.DeleteTaskDependencyByPair(ctx, sqlc.DeleteTaskDependencyByPairParams{
		DependentTaskID: dependentTaskID,
		BlockingTaskID:  blockingTaskID,
	})
}
