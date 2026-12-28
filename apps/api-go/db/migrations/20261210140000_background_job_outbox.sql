-- +goose Up
-- CreateTable
CREATE TABLE "background_job_outbox" (
    "id" UUID NOT NULL,
    "idempotency_key" TEXT,
    "queue_name" TEXT NOT NULL,
    "task_type" TEXT NOT NULL,
    "payload" JSONB NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'PENDING',
    "attempts" INTEGER NOT NULL DEFAULT 0,
    "max_attempts" INTEGER NOT NULL DEFAULT 3,
    "next_run_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "last_error" TEXT,
    "locked_at" TIMESTAMP(3),
    "completed_at" TIMESTAMP(3),
    "created_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "background_job_outbox_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE UNIQUE INDEX "background_job_outbox_idempotency_key_key" ON "background_job_outbox"("idempotency_key");

-- CreateIndex
CREATE INDEX "background_job_outbox_status_next_run_at_idx" ON "background_job_outbox"("status", "next_run_at");

-- CreateIndex
CREATE INDEX "background_job_outbox_status_locked_at_idx" ON "background_job_outbox"("status", "locked_at");


-- +goose Down
DROP TABLE IF EXISTS "background_job_outbox";
