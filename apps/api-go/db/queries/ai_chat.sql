-- name: ListConversationsByUserID :many
SELECT id, title, session_id, user_id, created_at, updated_at
FROM "conversations"
WHERE user_id = $1
ORDER BY updated_at DESC
LIMIT 100;

-- name: ListChatMessagesBatch :many
SELECT id, role, content, conversation_id, created_at
FROM "chat_messages"
WHERE conversation_id = ANY($1::uuid[])
ORDER BY created_at ASC;

-- name: ListChatMessagesByConversationID :many
SELECT id, role, content, conversation_id, created_at
FROM "chat_messages"
WHERE conversation_id = $1
ORDER BY created_at ASC
LIMIT $2;

-- name: GetConversationByIDAndUser :one
SELECT id, title, session_id, user_id, created_at, updated_at
FROM "conversations"
WHERE id = $1 AND user_id = $2
LIMIT 1;

-- name: GetConversationBySessionID :one
SELECT id, title, session_id, user_id, created_at, updated_at
FROM "conversations"
WHERE session_id = $1
LIMIT 1;

-- name: CreateConversationRecord :one
INSERT INTO "conversations" (
    id, title, session_id, user_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING *;

-- name: RenameConversationByIDAndUser :one
UPDATE "conversations"
SET title = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: TouchConversationUpdatedAt :exec
UPDATE "conversations"
SET updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: DeleteConversationByIDAndUser :execrows
DELETE FROM "conversations" WHERE id = $1 AND user_id = $2;

-- name: DeleteConversationBySessionIDAndUser :execrows
DELETE FROM "conversations" WHERE session_id = $1 AND user_id = $2;

-- name: DeleteMessagesByConversationID :exec
DELETE FROM "chat_messages" WHERE conversation_id = $1;

-- name: InsertChatMessageRecord :one
INSERT INTO "chat_messages" (
    id, role, content, conversation_id, created_at
) VALUES (
    $1, $2, $3, $4, CURRENT_TIMESTAMP
) RETURNING *;

-- name: ListScopedProjectsForSummary :many
SELECT
    p.id,
    p.name,
    p.slug,
    p.task_prefix,
    p.visibility::text AS visibility,
    w.id AS workspace_id,
    w.name AS workspace_name,
    w.slug AS workspace_slug,
    w.organization_id
FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE p.archive = false
  AND w.archive = false
  AND o.archive = false
  AND (sqlc.narg(organization_id)::uuid IS NULL OR w.organization_id = sqlc.narg(organization_id))
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR p.workspace_id = sqlc.narg(workspace_id))
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id))
  AND (
      sqlc.arg(is_admin)::boolean = true
      OR o.owner_id = sqlc.arg(user_id)
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS (SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = p.workspace_id AND wm.user_id = sqlc.arg(user_id))
          OR EXISTS (SELECT 1 FROM "organization_members" om WHERE om.organization_id = w.organization_id AND om.user_id = sqlc.arg(user_id))
      ))
      OR (p.visibility = 'INTERNAL' AND EXISTS (SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = p.workspace_id AND wm.user_id = sqlc.arg(user_id)))
      OR EXISTS (SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(user_id))
  )
ORDER BY p.updated_at DESC
LIMIT 20;

-- name: ListScopedTasksForSummary :many
SELECT
    t.id,
    t.title,
    t.slug,
    t.task_number,
    t.type::text AS type,
    t.priority::text AS priority,
    t.due_date,
    t.version,
    t.project_id,
    p.name AS project_name,
    p.slug AS project_slug,
    w.slug AS workspace_slug,
    ts.id AS status_id,
    ts.name AS status_name,
    ts.category::text AS status_category,
    sp.id AS sprint_id,
    sp.name AS sprint_name,
    COALESCE((
        SELECT string_agg(
            COALESCE(NULLIF(TRIM(COALESCE(u.first_name, '') || ' ' || COALESCE(u.last_name, '')), ''), u.email),
            ', '
        )
        FROM "task_assignees" ta
        JOIN "users" u ON u.id = ta.user_id
        WHERE ta.task_id = t.id
    ), '')::text AS assignee_names
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "task_statuses" ts ON t.status_id = ts.id
LEFT JOIN "sprints" sp ON t.sprint_id = sp.id AND t.project_id = sp.project_id
WHERE t.project_id = ANY(sqlc.arg(project_ids)::uuid[])
  AND t.is_archived = false
  AND p.archive = false
  AND w.archive = false
ORDER BY
    CASE
        WHEN t.due_date IS NOT NULL AND t.due_date < CURRENT_TIMESTAMP AND ts.category::text != 'DONE' THEN 0
        ELSE 1
    END ASC,
    t.updated_at DESC
LIMIT 60;

-- name: ListScopedSprintsForSummary :many
SELECT
    sp.id,
    sp.name,
    sp.status::text AS status,
    sp.start_date,
    sp.end_date,
    sp.project_id,
    p.name AS project_name,
    p.slug AS project_slug,
    w.slug AS workspace_slug,
    (SELECT COUNT(*) FROM "tasks" t WHERE t.sprint_id = sp.id AND t.is_archived = false)::int AS total_tasks,
    (SELECT COUNT(*) FROM "tasks" t JOIN "task_statuses" ts ON ts.id = t.status_id WHERE t.sprint_id = sp.id AND t.is_archived = false AND ts.category::text = 'DONE')::int AS done_tasks
FROM "sprints" sp
JOIN "projects" p ON sp.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
WHERE sp.project_id = ANY(sqlc.arg(project_ids)::uuid[])
  AND sp.status IN ('ACTIVE'::"SprintStatus", 'PLANNING'::"SprintStatus")
ORDER BY
    CASE WHEN sp.status = 'ACTIVE'::"SprintStatus" THEN 0 ELSE 1 END ASC,
    sp.start_date ASC NULLS LAST
LIMIT 12;

-- name: ListProjectStatusesForAI :many
SELECT
    p.id AS project_id,
    ts.id AS status_id,
    ts.name AS status_name,
    ts.category::text AS status_category,
    ts.position
FROM "projects" p
JOIN "task_statuses" ts ON ts.workflow_id = p.workflow_id
WHERE p.id = ANY(sqlc.arg(project_ids)::uuid[])
  AND ts.deleted_at IS NULL
ORDER BY ts.position ASC;

