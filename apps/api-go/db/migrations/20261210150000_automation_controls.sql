-- +goose Up
-- Add workspace-level pause toggle and per-rule rate limits & failure circuit breaker columns.
ALTER TABLE "workspaces"
    ADD COLUMN IF NOT EXISTS "automations_paused" BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE "automation_rules"
    ADD COLUMN IF NOT EXISTS "max_runs_per_hour" INTEGER NOT NULL DEFAULT 60,
    ADD COLUMN IF NOT EXISTS "consecutive_failures" INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS "paused_reason" TEXT,
    ADD COLUMN IF NOT EXISTS "paused_at" TIMESTAMP(3);

CREATE INDEX IF NOT EXISTS "rule_executions_created_at_idx"
    ON "rule_executions"("created_at" DESC);

CREATE INDEX IF NOT EXISTS "automation_rules_ws_status_idx"
    ON "automation_rules"("workspace_id", "status");


-- +goose Down
DROP INDEX IF EXISTS "automation_rules_ws_status_idx";
DROP INDEX IF EXISTS "rule_executions_created_at_idx";
ALTER TABLE "automation_rules"
    DROP COLUMN IF EXISTS "max_runs_per_hour",
    DROP COLUMN IF EXISTS "consecutive_failures",
    DROP COLUMN IF EXISTS "paused_reason",
    DROP COLUMN IF EXISTS "paused_at";
ALTER TABLE "workspaces" DROP COLUMN IF EXISTS "automations_paused";
