package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/modules/task_ranks"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// Repository encapsulates all SQL queries used by background cron jobs.
type Repository interface {
	ListTasksDueWithinWindow(ctx context.Context, start, end time.Time) ([]sqlc.ListTasksDueWithinWindowForCronRow, error)
	ListOverdueTasksWithAssignees(ctx context.Context, cutoff time.Time) ([]sqlc.ListOverdueTasksWithAssigneesForCronRow, error)
	ListActiveUsersForWeeklySummary(ctx context.Context, since time.Time) ([]sqlc.ListActiveUsersForWeeklySummaryForCronRow, error)
	DeleteOldNotifications(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteOldActivityLogs(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteOldRuleExecutions(ctx context.Context, cutoff time.Time) (int64, error)
	ActivatePlanningSprints(ctx context.Context, now time.Time) (int64, error)
	CompleteActiveSprints(ctx context.Context, now time.Time) (int64, error)
	ListAllOrganizationIDs(ctx context.Context) ([]uuid.UUID, error)
	GetWeeklyAnalyticsForOrg(ctx context.Context, orgID uuid.UUID, since time.Time) (sqlc.GetWeeklyAnalyticsForOrgCronRow, error)

	ListActiveRecurringTasks(ctx context.Context) ([]sqlc.ListActiveRecurringTasksForCronRow, error)
	DeactivateRecurringTask(ctx context.Context, recurringID, taskID uuid.UUID) error
	FindExistingOccurrenceTask(ctx context.Context, projectID uuid.UUID, title string, dueDate time.Time) (bool, error)
	ListTaskAssigneeUserIDs(ctx context.Context, taskID uuid.UUID) ([]uuid.UUID, error)
	ListTaskReporterUserIDs(ctx context.Context, taskID uuid.UUID) ([]uuid.UUID, error)
	CreateRecurringOccurrenceTx(ctx context.Context, row sqlc.ListActiveRecurringTasksForCronRow, assignees, reporters []uuid.UUID, nextOcc time.Time) (uuid.UUID, bool, error)
}

type pgRepository struct {
	db      *database.DB
	queries *sqlc.Queries
}

// NewRepository creates a PostgreSQL repository for the scheduler module.
func NewRepository(db *database.DB) Repository {
	return &pgRepository{
		db:      db,
		queries: sqlc.New(db.Pool()),
	}
}

func (r *pgRepository) TryRunWithLock(ctx context.Context, lockKey string, fn func(context.Context)) bool {
	if r.db == nil || r.db.Pool() == nil {
		fn(ctx)
		return true
	}
	conn, err := r.db.Pool().Acquire(ctx)
	if err != nil {
		return false
	}
	defer conn.Release()

	key := "scheduler:" + lockKey
	var acquired bool
	if scanErr := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtext($1))", key).Scan(&acquired); scanErr != nil || !acquired {
		return false
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", key)
	}()

	fn(ctx)
	return true
}

func (r *pgRepository) ListTasksDueWithinWindow(ctx context.Context, start, end time.Time) ([]sqlc.ListTasksDueWithinWindowForCronRow, error) {
	return r.queries.ListTasksDueWithinWindowForCron(ctx, sqlc.ListTasksDueWithinWindowForCronParams{
		DueDate:   pgtype.Timestamp{Time: start.UTC(), Valid: true},
		DueDate_2: pgtype.Timestamp{Time: end.UTC(), Valid: true},
	})
}

func (r *pgRepository) ListOverdueTasksWithAssignees(ctx context.Context, cutoff time.Time) ([]sqlc.ListOverdueTasksWithAssigneesForCronRow, error) {
	return r.queries.ListOverdueTasksWithAssigneesForCron(ctx, pgtype.Timestamp{Time: cutoff.UTC(), Valid: true})
}

func (r *pgRepository) ListActiveUsersForWeeklySummary(ctx context.Context, since time.Time) ([]sqlc.ListActiveUsersForWeeklySummaryForCronRow, error) {
	return r.queries.ListActiveUsersForWeeklySummaryForCron(ctx, pgtype.Timestamp{Time: since.UTC(), Valid: true})
}

func (r *pgRepository) DeleteOldNotifications(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.queries.DeleteOldNotificationsForCron(ctx, pgtype.Timestamp{Time: cutoff.UTC(), Valid: true})
}

func (r *pgRepository) DeleteOldActivityLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.queries.DeleteOldActivityLogsForCron(ctx, pgtype.Timestamp{Time: cutoff.UTC(), Valid: true})
}

func (r *pgRepository) DeleteOldRuleExecutions(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.queries.DeleteOldRuleExecutionsForCron(ctx, pgtype.Timestamp{Time: cutoff.UTC(), Valid: true})
}

func (r *pgRepository) ActivatePlanningSprints(ctx context.Context, now time.Time) (int64, error) {
	return r.queries.ActivatePlanningSprintsForCron(ctx, pgtype.Timestamp{Time: now.UTC(), Valid: true})
}

func (r *pgRepository) CompleteActiveSprints(ctx context.Context, now time.Time) (int64, error) {
	return r.queries.CompleteActiveSprintsForCron(ctx, pgtype.Timestamp{Time: now.UTC(), Valid: true})
}

func (r *pgRepository) ListAllOrganizationIDs(ctx context.Context) ([]uuid.UUID, error) {
	return r.queries.ListAllOrganizationIDsForCron(ctx)
}

func (r *pgRepository) GetWeeklyAnalyticsForOrg(ctx context.Context, orgID uuid.UUID, since time.Time) (sqlc.GetWeeklyAnalyticsForOrgCronRow, error) {
	return r.queries.GetWeeklyAnalyticsForOrgCron(ctx, sqlc.GetWeeklyAnalyticsForOrgCronParams{
		OrgID: orgID,
		Since: pgtype.Timestamp{Time: since.UTC(), Valid: true},
	})
}

func (r *pgRepository) ListActiveRecurringTasks(ctx context.Context) ([]sqlc.ListActiveRecurringTasksForCronRow, error) {
	return r.queries.ListActiveRecurringTasksForCron(ctx)
}

func (r *pgRepository) DeactivateRecurringTask(ctx context.Context, recurringID, taskID uuid.UUID) error {
	return r.db.WithTx(ctx, func(q *sqlc.Queries) error {
		if err := q.DeactivateRecurringTaskForCron(ctx, recurringID); err != nil {
			return err
		}
		return q.ClearTaskIsRecurringForCron(ctx, taskID)
	})
}

func (r *pgRepository) FindExistingOccurrenceTask(ctx context.Context, projectID uuid.UUID, title string, dueDate time.Time) (bool, error) {
	_, err := r.queries.FindExistingOccurrenceTaskForCron(ctx, sqlc.FindExistingOccurrenceTaskForCronParams{
		ProjectID: projectID,
		Title:     title,
		DueDate:   pgtype.Timestamp{Time: dueDate.UTC(), Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *pgRepository) ListTaskAssigneeUserIDs(ctx context.Context, taskID uuid.UUID) ([]uuid.UUID, error) {
	return r.queries.ListTaskAssigneeUserIDsForCron(ctx, taskID)
}

func (r *pgRepository) ListTaskReporterUserIDs(ctx context.Context, taskID uuid.UUID) ([]uuid.UUID, error) {
	return r.queries.ListTaskReporterUserIDsForCron(ctx, taskID)
}

func filterParticipantSet(allowed []uuid.UUID) map[uuid.UUID]struct{} {
	set := make(map[uuid.UUID]struct{}, len(allowed))
	for _, id := range allowed {
		set[id] = struct{}{}
	}
	return set
}

func (r *pgRepository) CreateRecurringOccurrenceTx(
	ctx context.Context,
	row sqlc.ListActiveRecurringTasksForCronRow,
	assignees, reporters []uuid.UUID,
	nextOcc time.Time,
) (uuid.UUID, bool, error) {
	var createdID uuid.UUID
	var created bool
	err := r.db.WithTx(ctx, func(q *sqlc.Queries) error {
		if _, lErr := q.LockRecurringTaskForCron(ctx, row.ID); lErr != nil {
			if errors.Is(lErr, pgx.ErrNoRows) {
				return nil
			}
			return lErr
		}
		if _, pErr := q.LockProjectForTaskWrite(ctx, row.ProjectID); pErr != nil {
			if errors.Is(pErr, pgx.ErrNoRows) {
				return nil
			}
			return pErr
		}

		// Re-check idempotently under row lock so concurrent workers cannot double-create.
		if _, exErr := q.FindExistingOccurrenceTaskForCron(ctx, sqlc.FindExistingOccurrenceTaskForCronParams{
			ProjectID: row.ProjectID,
			Title:     row.Title,
			DueDate:   row.NextOccurrence,
		}); exErr == nil {
			return q.AdvanceRecurringTaskScheduleForCron(ctx, sqlc.AdvanceRecurringTaskScheduleForCronParams{
				ID:             row.ID,
				NextOccurrence: pgtype.Timestamp{Time: nextOcc.UTC(), Valid: true},
			})
		} else if !errors.Is(exErr, pgx.ErrNoRows) {
			return exErr
		}

		sprintID := row.SprintID
		if sprintID.Valid {
			if _, spErr := q.LockSprintForTaskAssignment(ctx, sqlc.LockSprintForTaskAssignmentParams{
				SprintID:  uuid.UUID(sprintID.Bytes),
				ProjectID: row.ProjectID,
			}); spErr != nil {
				sprintID = pgtype.UUID{}
			}
		}

		statusID := row.StatusID
		if _, stErr := q.GetTaskStatusForProject(ctx, sqlc.GetTaskStatusForProjectParams{
			ProjectID: row.ProjectID,
			StatusID:  statusID,
		}); stErr != nil {
			fallbackID, fbErr := q.GetFirstActiveStatusForProjectInbox(ctx, row.ProjectID)
			if fbErr != nil {
				return fbErr
			}
			statusID = fallbackID
		}

		combined := append(append([]uuid.UUID(nil), assignees...), reporters...)
		var allowedSet map[uuid.UUID]struct{}
		if len(combined) > 0 {
			allowed, alErr := q.ListEligibleTaskParticipantsForCron(ctx, sqlc.ListEligibleTaskParticipantsForCronParams{
				ProjectID: row.ProjectID,
				UserIds:   combined,
			})
			if alErr != nil {
				return alErr
			}
			allowedSet = filterParticipantSet(allowed)
		}

		lastNum, numErr := q.GetLastTaskNumberInProjectForCron(ctx, row.ProjectID)
		if numErr != nil {
			return numErr
		}
		nextNum := lastNum + 1
		slug := fmt.Sprintf("%s-%d", row.ProjectSlug, nextNum)

		id, insErr := q.InsertRecurringOccurrenceTaskForCron(ctx, sqlc.InsertRecurringOccurrenceTaskForCronParams{
			ID:          uuid.New(),
			Title:       row.Title,
			Description: row.Description,
			Type:        row.Type,
			Priority:    row.Priority,
			ProjectID:   row.ProjectID,
			StatusID:    statusID,
			SprintID:    sprintID,
			DueDate:     row.NextOccurrence,
			TaskNumber:  nextNum,
			Slug:        slug,
			CreatedByID: row.CreatedByID,
		})
		if insErr != nil {
			return insErr
		}
		createdID = id
		created = true

		for _, uid := range assignees {
			if _, ok := allowedSet[uid]; !ok {
				continue
			}
			if aErr := q.InsertTaskAssignee(ctx, sqlc.InsertTaskAssigneeParams{TaskID: id, UserID: uid}); aErr != nil {
				return aErr
			}
		}
		for _, uid := range reporters {
			if _, ok := allowedSet[uid]; !ok {
				continue
			}
			if rErr := q.InsertTaskReporter(ctx, sqlc.InsertTaskReporterParams{TaskID: id, UserID: uid}); rErr != nil {
				return rErr
			}
		}
		if rkErr := task_ranks.SeedForTasksBatchWithQueries(ctx, q, []uuid.UUID{id}, row.ProjectID, row.WorkspaceID, row.OrganizationID); rkErr != nil {
			return rkErr
		}
		return q.AdvanceRecurringTaskScheduleForCron(ctx, sqlc.AdvanceRecurringTaskScheduleForCronParams{
			ID:             row.ID,
			NextOccurrence: pgtype.Timestamp{Time: nextOcc.UTC(), Valid: true},
		})
	})
	return createdID, created, err
}
