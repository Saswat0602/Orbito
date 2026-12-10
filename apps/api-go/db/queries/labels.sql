-- name: GetProjectWorkspaceForLabel :one
SELECT
    p.id,
    p.name,
    p.slug,
    p.workspace_id,
    w.organization_id,
    CASE
        WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
        WHEN pm.role IS NOT NULL THEN pm.role::text
        WHEN p.visibility = 'INTERNAL' OR wm.role IN ('OWNER', 'MANAGER') THEN COALESCE(wm.role::text, '')
        WHEN p.visibility = 'PUBLIC' AND (wm.role IS NOT NULL OR om.role IS NOT NULL) THEN 'VIEWER'
        ELSE ''
    END::text AS effective_role
FROM "projects" p
JOIN "workspaces" w ON w.id = p.workspace_id
JOIN "organizations" o ON o.id = w.organization_id
JOIN "users" u ON u.id = sqlc.arg(user_id)::uuid
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE p.id = sqlc.arg(id)::uuid
  AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL;

-- name: CreateLabelRecord :one
INSERT INTO "labels" (
    id, name, color, description, project_id,
    created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING id;

-- name: UpsertWorkspaceLabel :exec
INSERT INTO "workspace_labels" (workspace_id, label_id, created_at)
VALUES ($1, $2, CURRENT_TIMESTAMP)
ON CONFLICT (workspace_id, label_id) DO NOTHING;

-- name: GetLabelDetailsByID :one
SELECT
    l.id, l.name, l.color, l.description, l.project_id,
    l.created_by_id, l.updated_by_id, l.created_at, l.updated_at,
    p.name AS project_name, p.slug AS project_slug, p.workspace_id,
    w.name AS workspace_name, w.slug AS workspace_slug, w.organization_id,
    o.name AS org_name, o.slug AS org_slug,
    cu.id AS created_by_user_id, cu.email AS created_by_email, cu.first_name AS created_by_first_name, cu.last_name AS created_by_last_name,
    uu.id AS updated_by_user_id, uu.email AS updated_by_email, uu.first_name AS updated_by_first_name, uu.last_name AS updated_by_last_name,
    (SELECT COUNT(*) FROM "task_labels" tl WHERE tl.label_id = l.id) AS task_label_count,
    CASE
        WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
        WHEN pm.role IS NOT NULL THEN pm.role::text
        WHEN p.visibility = 'INTERNAL' OR wm.role IN ('OWNER', 'MANAGER') THEN COALESCE(wm.role::text, '')
        WHEN p.visibility = 'PUBLIC' AND (wm.role IS NOT NULL OR om.role IS NOT NULL) THEN 'VIEWER'
        ELSE ''
    END::text AS effective_role
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "users" u ON u.id = sqlc.arg(user_id)::uuid
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
LEFT JOIN "users" cu ON l.created_by_id = cu.id
LEFT JOIN "users" uu ON l.updated_by_id = uu.id
WHERE l.id = sqlc.arg(id)::uuid
  AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL;

-- name: ListLabelsByWorkspaceID :many
SELECT
    l.id, l.name, l.color, l.description, l.project_id,
    l.created_by_id, l.updated_by_id, l.created_at, l.updated_at,
    p.name AS project_name, p.slug AS project_slug, p.workspace_id,
    w.name AS workspace_name, w.slug AS workspace_slug,
    (SELECT COUNT(*) FROM "task_labels" tl WHERE tl.label_id = l.id) AS task_label_count
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "workspaces" tw ON tw.id = $1
WHERE NOT p.archive AND NOT w.archive AND NOT o.archive
  AND w.organization_id = tw.organization_id
  AND (
      p.workspace_id = $1
      OR EXISTS(
          SELECT 1 FROM "workspace_labels" wl
          WHERE wl.label_id = l.id AND wl.workspace_id = $1
      )
  )
ORDER BY l.name ASC;

-- name: ListAccessibleLabelsForUser :many
SELECT
    l.id, l.name, l.color, l.description, l.project_id,
    l.created_by_id, l.updated_by_id, l.created_at, l.updated_at,
    p.name AS project_name, p.slug AS project_slug, p.workspace_id,
    w.name AS workspace_name, w.slug AS workspace_slug,
    (SELECT COUNT(*) FROM "task_labels" tl WHERE tl.label_id = l.id) AS task_label_count
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "users" u ON u.id = $1
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
  AND (
      u.role = 'SUPER_ADMIN'
      OR o.owner_id = u.id
      OR pm.user_id IS NOT NULL
      OR (p.visibility = 'INTERNAL' AND wm.user_id IS NOT NULL)
      OR (wm.role IN ('OWNER', 'MANAGER'))
      OR (p.visibility = 'PUBLIC' AND (wm.user_id IS NOT NULL OR om.user_id IS NOT NULL))
  )
ORDER BY l.name ASC;

-- name: ListTaskLabelEntriesByLabelID :many
SELECT
    tl.task_id, tl.label_id, tl.created_by_id, tl.updated_by_id, tl.created_at, tl.updated_at,
    t.title AS task_title, t.slug AS task_slug, t.type AS task_type, t.priority AS task_priority,
    ts.id AS status_id, ts.name AS status_name, ts.color AS status_color, ts.category AS status_category
FROM "task_labels" tl
JOIN "tasks" t ON tl.task_id = t.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_statuses" ts ON t.status_id = ts.id
JOIN "users" u ON u.id = $2
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE tl.label_id = $1
  AND NOT t.is_archived AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
  AND (
      u.role = 'SUPER_ADMIN'
      OR o.owner_id = u.id
      OR pm.user_id IS NOT NULL
      OR (p.visibility = 'INTERNAL' AND wm.user_id IS NOT NULL)
      OR (wm.role IN ('OWNER', 'MANAGER'))
      OR (p.visibility = 'PUBLIC' AND (wm.user_id IS NOT NULL OR om.user_id IS NOT NULL))
  );

-- name: ListTaskAssigneesForTaskIDs :many
SELECT
    ta.task_id,
    u.id, u.first_name, u.last_name, u.avatar
FROM "task_assignees" ta
JOIN "users" u ON ta.user_id = u.id
WHERE ta.task_id = ANY($1::uuid[]);

-- name: UpdateLabelByID :one
UPDATE "labels"
SET
    name = COALESCE(sqlc.narg(name), name),
    color = COALESCE(sqlc.narg(color), color),
    description = COALESCE(sqlc.narg(description), description),
    updated_by_id = sqlc.narg(updated_by_id),
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id;

-- name: DeleteLabelByID :execrows
DELETE FROM "labels"
WHERE id = $1;

-- name: FindTaskWorkspaceAccessByIDOrSlug :one
SELECT
    t.id AS task_id,
    t.project_id,
    p.workspace_id,
    w.organization_id,
    p.archive AS project_archived,
    CASE
        WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
        WHEN pm.role IS NOT NULL THEN pm.role::text
        WHEN p.visibility = 'INTERNAL' OR wm.role IN ('OWNER', 'MANAGER') THEN COALESCE(wm.role::text, '')
        WHEN p.visibility = 'PUBLIC' AND (wm.role IS NOT NULL OR om.role IS NOT NULL) THEN 'VIEWER'
        ELSE ''
    END::text AS effective_role
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "users" u ON u.id = sqlc.arg(user_id)::uuid
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE (
    (sqlc.arg(is_uuid)::boolean = true AND t.id = sqlc.narg(task_uuid)::uuid)
    OR (sqlc.arg(is_uuid)::boolean = false AND t.slug = sqlc.arg(task_slug)::text)
)
  AND NOT t.is_archived AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
LIMIT 1;

-- name: GetLabelWorkspaceCheck :one
SELECT
    l.id,
    p.workspace_id AS project_workspace_id,
    w.organization_id AS label_organization_id,
    EXISTS(
        SELECT 1 FROM "workspace_labels" wl
        WHERE wl.label_id = l.id AND wl.workspace_id = $2
    ) AS in_target_workspace
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE l.id = $1
  AND NOT p.archive AND NOT w.archive AND NOT o.archive;

-- name: AssignTaskLabel :exec
INSERT INTO "task_labels" (task_id, label_id, created_at, updated_at)
VALUES ($1, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);

-- name: RemoveTaskLabel :execrows
DELETE FROM "task_labels"
WHERE task_id = $1 AND label_id = $2;

-- name: DeleteAllTaskLabelsByTaskID :exec
DELETE FROM "task_labels"
WHERE task_id = $1;

-- name: ListWorkspaceValidLabelIDs :many
SELECT l.id
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE l.id = ANY($1::uuid[])
  AND w.organization_id = $3
  AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND (
      p.workspace_id = $2
      OR EXISTS(
          SELECT 1 FROM "workspace_labels" wl
          WHERE wl.label_id = l.id AND wl.workspace_id = $2
      )
  );

-- name: ListLabelsByTaskID :many
SELECT
    l.id, l.name, l.color, l.description, l.project_id,
    l.created_by_id, l.updated_by_id, l.created_at, l.updated_at,
    p.name AS project_name, p.slug AS project_slug
FROM "task_labels" tl
JOIN "labels" l ON tl.label_id = l.id
JOIN "projects" p ON l.project_id = p.id
WHERE tl.task_id = $1;
