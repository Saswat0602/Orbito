-- DropIndex
DROP INDEX "automation_rules_ws_status_idx";

-- DropIndex
DROP INDEX "rule_executions_created_at_idx";

-- AlterTable
ALTER TABLE "background_job_outbox" ALTER COLUMN "updated_at" DROP DEFAULT;

-- AlterTable
ALTER TABLE "user_sessions" ALTER COLUMN "updated_at" DROP DEFAULT;
