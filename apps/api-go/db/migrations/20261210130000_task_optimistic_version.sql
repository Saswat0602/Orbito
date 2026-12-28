-- +goose Up
-- AlterTable
ALTER TABLE "tasks" ADD COLUMN "version" INTEGER NOT NULL DEFAULT 1;


-- +goose Down
ALTER TABLE "tasks" DROP COLUMN IF EXISTS "version";
