-- name: InsertOutboxJob :one
INSERT INTO "background_job_outbox" (
    id, idempotency_key, queue_name, task_type, payload,
    status, attempts, max_attempts, next_run_at, created_at, updated_at
) VALUES (
    $1, sqlc.narg(idempotency_key), $2, $3, $4,
    'PENDING', 0, $5, NOW(), NOW(), NOW()
)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING id;

-- name: HasCompletedOutboxKey :one
SELECT EXISTS (
    SELECT 1
    FROM "background_job_outbox"
    WHERE idempotency_key = $1
      AND status = 'COMPLETED'
) AS completed;

-- name: ClaimDueOutboxJobs :many
WITH candidates AS (
    SELECT id
    FROM "background_job_outbox"
    WHERE (status = 'PENDING' AND next_run_at <= NOW())
       OR (status = 'PROCESSING' AND locked_at IS NOT NULL AND locked_at < sqlc.arg(stale_cutoff)::timestamp)
    ORDER BY next_run_at ASC, created_at ASC
    LIMIT sqlc.arg(batch_limit)
    FOR UPDATE SKIP LOCKED
)
UPDATE "background_job_outbox" o
SET status = 'PROCESSING',
    locked_at = NOW(),
    updated_at = NOW()
FROM candidates c
WHERE o.id = c.id
RETURNING o.id, o.idempotency_key, o.queue_name, o.task_type, o.payload, o.attempts, o.max_attempts;

-- name: ClaimPendingOutboxForRedis :many
WITH candidates AS (
    SELECT id
    FROM "background_job_outbox"
    WHERE status = 'PENDING' AND next_run_at <= NOW()
    ORDER BY next_run_at ASC, created_at ASC
    LIMIT sqlc.arg(batch_limit)
    FOR UPDATE SKIP LOCKED
)
UPDATE "background_job_outbox" o
SET status = 'DISPATCHED_REDIS',
    completed_at = NOW(),
    locked_at = NULL,
    updated_at = NOW()
FROM candidates c
WHERE o.id = c.id
RETURNING o.id, o.idempotency_key, o.queue_name, o.task_type, o.payload;

-- name: CompleteOutboxJob :exec
UPDATE "background_job_outbox"
SET status = 'COMPLETED',
    attempts = attempts + 1,
    completed_at = NOW(),
    locked_at = NULL,
    last_error = NULL,
    updated_at = NOW()
WHERE id = $1;

-- name: ScheduleOutboxJobRetry :exec
UPDATE "background_job_outbox"
SET status = CASE WHEN attempts + 1 >= max_attempts THEN 'DEAD' ELSE 'PENDING' END,
    attempts = attempts + 1,
    next_run_at = $2,
    last_error = $3,
    locked_at = NULL,
    updated_at = NOW()
WHERE id = $1;

-- name: MarkOutboxJobDead :exec
UPDATE "background_job_outbox"
SET status = 'DEAD',
    attempts = attempts + 1,
    last_error = $2,
    locked_at = NULL,
    updated_at = NOW()
WHERE id = $1;

-- name: GetOutboxStats :one
SELECT
    COUNT(*) FILTER (WHERE status = 'PENDING')::bigint AS pending_count,
    COUNT(*) FILTER (WHERE status = 'PROCESSING')::bigint AS processing_count,
    COUNT(*) FILTER (WHERE status = 'COMPLETED')::bigint AS completed_count,
    COUNT(*) FILTER (WHERE status = 'DEAD')::bigint AS dead_count
FROM "background_job_outbox";

