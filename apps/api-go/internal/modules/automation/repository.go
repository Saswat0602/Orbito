package automation

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// Repository encapsulates persistence for automation rules, executions, and task side-effects.
type Repository interface {
	CreateRule(ctx context.Context, params sqlc.CreateAutomationRuleParams) (uuid.UUID, error)
	GetRuleDetailByID(ctx context.Context, id uuid.UUID) (*sqlc.GetAutomationRuleDetailByIDRow, error)
	ListRules(ctx context.Context, projectID, workspaceID, orgID pgtype.UUID) ([]sqlc.ListAutomationRulesFilteredRow, error)
	ListAccessibleRules(ctx context.Context, userID uuid.UUID) ([]sqlc.ListAccessibleAutomationRulesForUserRow, error)
	ListRuleExecutions(ctx context.Context, ruleID uuid.UUID, limit int32) ([]sqlc.ListRuleExecutionsByRuleIDRow, error)
	UpdateRule(ctx context.Context, params sqlc.UpdateAutomationRuleByIDParams) (int64, error)
	ToggleRuleStatus(ctx context.Context, id uuid.UUID) (*sqlc.AutomationRule, error)
	DeleteRule(ctx context.Context, id uuid.UUID) (int64, error)
	GetRuleStats(ctx context.Context, ruleID uuid.UUID) (*sqlc.GetAutomationRuleStatsRowRow, error)

	GetProjectHierarchy(ctx context.Context, projectID uuid.UUID) (*sqlc.GetProjectHierarchyForAutomationRow, error)
	GetWorkspaceHierarchy(ctx context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceHierarchyForAutomationRow, error)
	ResolveScopeRole(ctx context.Context, projectID, workspaceID, orgID *uuid.UUID, userID uuid.UUID) (string, error)

	ListActiveRulesByTrigger(ctx context.Context, trigger sqlc.TriggerType, projectID, workspaceID, orgID pgtype.UUID) ([]sqlc.AutomationRule, error)
	IncrementRuleExecution(ctx context.Context, id uuid.UUID) error
	CreateExecutionRecord(ctx context.Context, params sqlc.CreateRuleExecutionRecordParams) error

	GetTaskScope(ctx context.Context, taskID uuid.UUID) (*sqlc.GetTaskForAutomationActionRow, error)
	ValidateTaskParticipants(ctx context.Context, projectID uuid.UUID, userIDs []uuid.UUID) (bool, error)
	ValidateTaskStatus(ctx context.Context, taskID, statusID uuid.UUID) (*sqlc.ValidateTaskStatusForAutomationRow, error)
	ValidateTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) (bool, error)
	ValidateSprint(ctx context.Context, taskID, sprintID uuid.UUID) (bool, error)
	IsUserActiveMemberInProject(ctx context.Context, projectID, userID uuid.UUID) (bool, error)
	ReplaceTaskAssignees(ctx context.Context, taskID uuid.UUID, assigneeIDs []uuid.UUID) error
	UpdateTaskStatus(ctx context.Context, taskID, statusID uuid.UUID, isDone bool) (*sqlc.UpdateTaskStatusForAutomationRow, *sqlc.GetTaskStatusSummaryForAutomationRow, error)
	AddTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) error
	RemoveTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) error
	MoveTaskToSprint(ctx context.Context, taskID, sprintID uuid.UUID) error
	AddTaskComment(ctx context.Context, taskID, authorID uuid.UUID, content string) (*sqlc.InsertTaskCommentForAutomationRow, error)
	UpdateTaskPriority(ctx context.Context, taskID uuid.UUID, priority sqlc.TaskPriority) error
	UpdateTaskDueDate(ctx context.Context, taskID uuid.UUID, dueDate time.Time) error

	GetWorkspaceControls(ctx context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceAutomationPauseStateRow, error)
	IsWorkspacePaused(ctx context.Context, wsID uuid.UUID) (bool, error)
	SetWorkspacePaused(ctx context.Context, wsID uuid.UUID, paused bool) (bool, error)
	CountWorkspaceExecutionsSince(ctx context.Context, wsID uuid.UUID, since time.Time) (int64, error)
	CountRuleExecutionsSince(ctx context.Context, ruleID uuid.UUID, since time.Time) (int64, error)
	RecordRuleFailureAndMaybePause(ctx context.Context, ruleID uuid.UUID, threshold int32, reason string) (*sqlc.RecordRuleFailureAndMaybePauseRow, error)
	ListExecutionsFiltered(ctx context.Context, params sqlc.ListRuleExecutionsFilteredParams) ([]sqlc.ListRuleExecutionsFilteredRow, int64, error)
}

type pgRepository struct {
	db      *database.DB
	queries *sqlc.Queries
}

// NewRepository creates a PostgreSQL-backed automation repository.
func NewRepository(db *database.DB) Repository {
	return &pgRepository{
		db:      db,
		queries: sqlc.New(db.Pool()),
	}
}

func (r *pgRepository) CreateRule(ctx context.Context, params sqlc.CreateAutomationRuleParams) (uuid.UUID, error) {
	id, err := r.queries.CreateAutomationRule(ctx, params)
	if err != nil {
		return uuid.Nil, apperror.Map(err)
	}
	return id, nil
}

func (r *pgRepository) GetRuleDetailByID(ctx context.Context, id uuid.UUID) (*sqlc.GetAutomationRuleDetailByIDRow, error) {
	row, err := r.queries.GetAutomationRuleDetailByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ListRules(ctx context.Context, projectID, workspaceID, orgID pgtype.UUID) ([]sqlc.ListAutomationRulesFilteredRow, error) {
	return r.queries.ListAutomationRulesFiltered(ctx, sqlc.ListAutomationRulesFilteredParams{
		ProjectID:      projectID,
		WorkspaceID:    workspaceID,
		OrganizationID: orgID,
	})
}

func (r *pgRepository) ListAccessibleRules(ctx context.Context, userID uuid.UUID) ([]sqlc.ListAccessibleAutomationRulesForUserRow, error) {
	return r.queries.ListAccessibleAutomationRulesForUser(ctx, userID)
}

func (r *pgRepository) GetProjectHierarchy(ctx context.Context, projectID uuid.UUID) (*sqlc.GetProjectHierarchyForAutomationRow, error) {
	row, err := r.queries.GetProjectHierarchyForAutomation(ctx, projectID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) GetWorkspaceHierarchy(ctx context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceHierarchyForAutomationRow, error) {
	row, err := r.queries.GetWorkspaceHierarchyForAutomation(ctx, wsID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ResolveScopeRole(ctx context.Context, projectID, workspaceID, orgID *uuid.UUID, userID uuid.UUID) (string, error) {
	var role string
	var err error
	switch {
	case projectID != nil && *projectID != uuid.Nil:
		role, err = r.queries.GetAutomationProjectRoleForUser(ctx, sqlc.GetAutomationProjectRoleForUserParams{
			ID:   *projectID,
			ID_2: userID,
		})
	case workspaceID != nil && *workspaceID != uuid.Nil:
		role, err = r.queries.GetAutomationWorkspaceRoleForUser(ctx, sqlc.GetAutomationWorkspaceRoleForUserParams{
			ID:   *workspaceID,
			ID_2: userID,
		})
	case orgID != nil && *orgID != uuid.Nil:
		role, err = r.queries.GetAutomationOrgRoleForUser(ctx, sqlc.GetAutomationOrgRoleForUserParams{
			ID:   *orgID,
			ID_2: userID,
		})
	default:
		return "", nil
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return role, nil
}

func (r *pgRepository) ListRuleExecutions(ctx context.Context, ruleID uuid.UUID, limit int32) ([]sqlc.ListRuleExecutionsByRuleIDRow, error) {
	return r.queries.ListRuleExecutionsByRuleID(ctx, sqlc.ListRuleExecutionsByRuleIDParams{
		RuleID: ruleID,
		Limit:  limit,
	})
}

func (r *pgRepository) UpdateRule(ctx context.Context, params sqlc.UpdateAutomationRuleByIDParams) (int64, error) {
	return r.queries.UpdateAutomationRuleByID(ctx, params)
}

func (r *pgRepository) ToggleRuleStatus(ctx context.Context, id uuid.UUID) (*sqlc.AutomationRule, error) {
	row, err := r.queries.ToggleAutomationRuleStatus(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) DeleteRule(ctx context.Context, id uuid.UUID) (int64, error) {
	return r.queries.DeleteAutomationRuleByID(ctx, id)
}

func (r *pgRepository) GetRuleStats(ctx context.Context, ruleID uuid.UUID) (*sqlc.GetAutomationRuleStatsRowRow, error) {
	row, err := r.queries.GetAutomationRuleStatsRow(ctx, ruleID)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ListActiveRulesByTrigger(ctx context.Context, trigger sqlc.TriggerType, projectID, workspaceID, orgID pgtype.UUID) ([]sqlc.AutomationRule, error) {
	return r.queries.ListActiveAutomationRulesByTrigger(ctx, sqlc.ListActiveAutomationRulesByTriggerParams{
		TriggerType:    trigger,
		ProjectID:      projectID,
		WorkspaceID:    workspaceID,
		OrganizationID: orgID,
	})
}

func (r *pgRepository) IncrementRuleExecution(ctx context.Context, id uuid.UUID) error {
	return r.queries.IncrementAutomationRuleExecution(ctx, id)
}

func (r *pgRepository) CreateExecutionRecord(ctx context.Context, params sqlc.CreateRuleExecutionRecordParams) error {
	_, err := r.queries.CreateRuleExecutionRecord(ctx, params)
	return err
}

func (r *pgRepository) GetTaskScope(ctx context.Context, taskID uuid.UUID) (*sqlc.GetTaskForAutomationActionRow, error) {
	row, err := r.queries.GetTaskForAutomationAction(ctx, taskID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ReplaceTaskAssignees(ctx context.Context, taskID uuid.UUID, assigneeIDs []uuid.UUID) error {
	return r.db.WithTx(ctx, func(q *sqlc.Queries) error {
		if err := q.DeleteTaskAssigneesForAutomation(ctx, taskID); err != nil {
			return err
		}
		for _, uid := range assigneeIDs {
			if err := q.InsertTaskAssigneeForAutomation(ctx, sqlc.InsertTaskAssigneeForAutomationParams{
				TaskID: taskID,
				UserID: uid,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *pgRepository) ValidateTaskParticipants(ctx context.Context, projectID uuid.UUID, userIDs []uuid.UUID) (bool, error) {
	if len(userIDs) == 0 {
		return false, nil
	}
	return r.queries.HasIneligibleTaskParticipants(ctx, sqlc.HasIneligibleTaskParticipantsParams{
		ProjectIds: []uuid.UUID{projectID},
		UserIds:    userIDs,
	})
}

func (r *pgRepository) ValidateTaskStatus(ctx context.Context, taskID, statusID uuid.UUID) (*sqlc.ValidateTaskStatusForAutomationRow, error) {
	row, err := r.queries.ValidateTaskStatusForAutomation(ctx, sqlc.ValidateTaskStatusForAutomationParams{
		ID:   taskID,
		ID_2: statusID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ValidateTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) (bool, error) {
	_, err := r.queries.ValidateTaskLabelForAutomation(ctx, sqlc.ValidateTaskLabelForAutomationParams{
		ID:   taskID,
		ID_2: labelID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *pgRepository) ValidateSprint(ctx context.Context, taskID, sprintID uuid.UUID) (bool, error) {
	_, err := r.queries.ValidateSprintForAutomation(ctx, sqlc.ValidateSprintForAutomationParams{
		ID:   taskID,
		ID_2: sprintID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *pgRepository) IsUserActiveMemberInProject(ctx context.Context, projectID, userID uuid.UUID) (bool, error) {
	return r.queries.IsUserActiveMemberInProjectScope(ctx, sqlc.IsUserActiveMemberInProjectScopeParams{
		ID:   projectID,
		ID_2: userID,
	})
}

func (r *pgRepository) UpdateTaskStatus(ctx context.Context, taskID, statusID uuid.UUID, isDone bool) (*sqlc.UpdateTaskStatusForAutomationRow, *sqlc.GetTaskStatusSummaryForAutomationRow, error) {
	updated, err := r.queries.UpdateTaskStatusForAutomation(ctx, sqlc.UpdateTaskStatusForAutomationParams{
		ID:       taskID,
		StatusID: statusID,
		Column3:  isDone,
	})
	if err != nil {
		return nil, nil, apperror.Map(err)
	}
	statusRow, stErr := r.queries.GetTaskStatusSummaryForAutomation(ctx, statusID)
	if stErr != nil {
		return &updated, nil, nil
	}
	return &updated, &statusRow, nil
}

func (r *pgRepository) AddTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) error {
	return r.queries.InsertTaskLabelForAutomation(ctx, sqlc.InsertTaskLabelForAutomationParams{
		TaskID:  taskID,
		LabelID: labelID,
	})
}

func (r *pgRepository) RemoveTaskLabel(ctx context.Context, taskID, labelID uuid.UUID) error {
	_, err := r.queries.RemoveTaskLabelForAutomation(ctx, sqlc.RemoveTaskLabelForAutomationParams{
		TaskID:  taskID,
		LabelID: labelID,
	})
	return err
}

func (r *pgRepository) MoveTaskToSprint(ctx context.Context, taskID, sprintID uuid.UUID) error {
	_, err := r.queries.MoveTaskToSprintForAutomation(ctx, sqlc.MoveTaskToSprintForAutomationParams{
		ID:       taskID,
		SprintID: pgtype.UUID{Bytes: sprintID, Valid: true},
	})
	return err
}

func (r *pgRepository) AddTaskComment(ctx context.Context, taskID, authorID uuid.UUID, content string) (*sqlc.InsertTaskCommentForAutomationRow, error) {
	row, err := r.queries.InsertTaskCommentForAutomation(ctx, sqlc.InsertTaskCommentForAutomationParams{
		ID:       uuid.New(),
		TaskID:   taskID,
		AuthorID: authorID,
		Content:  content,
	})
	if err != nil {
		return nil, apperror.Map(err)
	}
	return &row, nil
}

func (r *pgRepository) UpdateTaskPriority(ctx context.Context, taskID uuid.UUID, priority sqlc.TaskPriority) error {
	_, err := r.queries.UpdateTaskPriorityForAutomation(ctx, sqlc.UpdateTaskPriorityForAutomationParams{
		ID:       taskID,
		Priority: priority,
	})
	return err
}

func (r *pgRepository) UpdateTaskDueDate(ctx context.Context, taskID uuid.UUID, dueDate time.Time) error {
	_, err := r.queries.UpdateTaskDueDateForAutomation(ctx, sqlc.UpdateTaskDueDateForAutomationParams{
		ID:      taskID,
		DueDate: pgtype.Timestamp{Time: dueDate.UTC(), Valid: true},
	})
	return err
}

func decodeJSONMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func encodeJSONBytes(m map[string]any) ([]byte, error) {
	if m == nil {
		return nil, nil
	}
	return json.Marshal(m)
}
