package queue

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// OutboxJob represents a durable PostgreSQL-backed fallback background job record.
type OutboxJob struct {
	ID             uuid.UUID
	IdempotencyKey string
	QueueName      string
	TaskType       string
	Payload        []byte
	Attempts       int32
	MaxAttempts    int32
}

// OutboxStats summarizes durable outbox job counts across lifecycle states.
type OutboxStats struct {
	Pending    int64 `json:"pending"`
	Processing int64 `json:"processing"`
	Completed  int64 `json:"completed"`
	Dead       int64 `json:"dead"`
}

// OutboxStore persists fallback jobs so Redis outages or worker restarts never lose queued work.
type OutboxStore interface {
	InsertJob(ctx context.Context, idempotencyKey, queueName, taskType string, payload []byte, maxAttempts int) (inserted bool, err error)
	ClaimDueJobs(ctx context.Context, limit int32, staleLease time.Duration) ([]OutboxJob, error)
	ClaimPendingForRedis(ctx context.Context, limit int32) ([]OutboxJob, error)
	CompleteJob(ctx context.Context, id uuid.UUID) error
	ScheduleRetry(ctx context.Context, id uuid.UUID, nextRunAt time.Time, errMsg string) error
	MarkDead(ctx context.Context, id uuid.UUID, errMsg string) error
	Stats(ctx context.Context) (OutboxStats, error)
}

type pgOutboxStore struct {
	queries *sqlc.Queries
}

// NewOutboxStore constructs a PostgreSQL-backed durable queue outbox store.
func NewOutboxStore(db *database.DB) OutboxStore {
	if db == nil {
		return nil
	}
	return &pgOutboxStore{queries: db.Queries()}
}

func (s *pgOutboxStore) InsertJob(ctx context.Context, idempotencyKey, queueName, taskType string, payload []byte, maxAttempts int) (bool, error) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	var keyParam pgtype.Text
	if idempotencyKey != "" {
		keyParam = pgtype.Text{String: idempotencyKey, Valid: true}
	}
	_, err := s.queries.InsertOutboxJob(ctx, sqlc.InsertOutboxJobParams{
		ID:             uuid.New(),
		IdempotencyKey: keyParam,
		QueueName:      queueName,
		TaskType:       taskType,
		Payload:        payload,
		MaxAttempts:    safeInt32(maxAttempts),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *pgOutboxStore) ClaimDueJobs(ctx context.Context, limit int32, staleLease time.Duration) ([]OutboxJob, error) {
	if limit <= 0 {
		limit = 20
	}
	staleCutoff := time.Now().UTC().Add(-staleLease)
	rows, err := s.queries.ClaimDueOutboxJobs(ctx, sqlc.ClaimDueOutboxJobsParams{
		BatchLimit:  limit,
		StaleCutoff: pgtype.Timestamp{Time: staleCutoff, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]OutboxJob, 0, len(rows))
	for _, r := range rows {
		out = append(out, OutboxJob{
			ID:             r.ID,
			IdempotencyKey: r.IdempotencyKey.String,
			QueueName:      r.QueueName,
			TaskType:       r.TaskType,
			Payload:        r.Payload,
			Attempts:       r.Attempts,
			MaxAttempts:    r.MaxAttempts,
		})
	}
	return out, nil
}

func (s *pgOutboxStore) ClaimPendingForRedis(ctx context.Context, limit int32) ([]OutboxJob, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.queries.ClaimPendingOutboxForRedis(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]OutboxJob, 0, len(rows))
	for _, r := range rows {
		out = append(out, OutboxJob{
			ID:             r.ID,
			IdempotencyKey: r.IdempotencyKey.String,
			QueueName:      r.QueueName,
			TaskType:       r.TaskType,
			Payload:        r.Payload,
		})
	}
	return out, nil
}

func (s *pgOutboxStore) CompleteJob(ctx context.Context, id uuid.UUID) error {
	return s.queries.CompleteOutboxJob(ctx, id)
}

func (s *pgOutboxStore) ScheduleRetry(ctx context.Context, id uuid.UUID, nextRunAt time.Time, errMsg string) error {
	return s.queries.ScheduleOutboxJobRetry(ctx, sqlc.ScheduleOutboxJobRetryParams{
		ID:        id,
		NextRunAt: pgtype.Timestamp{Time: nextRunAt.UTC(), Valid: true},
		LastError: pgtype.Text{String: truncateErr(errMsg, 1000), Valid: errMsg != ""},
	})
}

func (s *pgOutboxStore) MarkDead(ctx context.Context, id uuid.UUID, errMsg string) error {
	return s.queries.MarkOutboxJobDead(ctx, sqlc.MarkOutboxJobDeadParams{
		ID:        id,
		LastError: pgtype.Text{String: truncateErr(errMsg, 1000), Valid: errMsg != ""},
	})
}

func (s *pgOutboxStore) Stats(ctx context.Context) (OutboxStats, error) {
	row, err := s.queries.GetOutboxStats(ctx)
	if err != nil {
		return OutboxStats{}, err
	}
	return OutboxStats{
		Pending:    row.PendingCount,
		Processing: row.ProcessingCount,
		Completed:  row.CompletedCount,
		Dead:       row.DeadCount,
	}, nil
}

func safeInt32(v int) int32 {
	if v < 1 {
		return 1
	}
	if v > 1000 {
		return 1000
	}
	return int32(v)
}

func truncateErr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

