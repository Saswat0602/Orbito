-- +goose Up
-- Enforce at most one non-archived ACTIVE sprint per project at the database layer.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM "sprints"
        WHERE "status" = 'ACTIVE' AND "archive" = false
        GROUP BY "project_id"
        HAVING COUNT(*) > 1
    ) THEN
        RAISE EXCEPTION 'Cannot create sprints_one_active_per_project_idx: duplicate non-archived ACTIVE sprints exist. Complete or archive extra active sprints first.';
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX IF NOT EXISTS "sprints_one_active_per_project_idx"
    ON "sprints" ("project_id")
    WHERE "status" = 'ACTIVE' AND "archive" = false;

-- +goose Down
DROP INDEX IF EXISTS "sprints_one_active_per_project_idx";

