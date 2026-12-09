-- name: FindTaskIDForDependency :one
SELECT id, project_id
FROM "tasks"
WHERE (sqlc.arg(is_uuid)::boolean = true AND id = sqlc.narg(task_uuid)::uuid)
   OR (sqlc.arg(is_uuid)::boolean = false AND slug = sqlc.arg(task_slug)::text)
LIMIT 1;

-- name: ListDependencyProjectAccess :many
SELECT p.id, o.id AS organization_id,
       (u.role = 'SUPER_ADMIN' OR o.owner_id = u.id
        OR COALESCE(pm.role IN ('OWNER', 'MANAGER', 'MEMBER'), false)
        OR (pm.user_id IS NULL AND p.visibility = 'INTERNAL'
            AND COALESCE(wm.role IN ('OWNER', 'MANAGER', 'MEMBER'), false))) AS can_write
FROM "projects" p
JOIN "workspaces" w ON w.id = p.workspace_id
JOIN "organizations" o ON o.id = w.organization_id
JOIN "users" u ON u.id = sqlc.arg(user_id)::uuid
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
  AND (u.role = 'SUPER_ADMIN' OR o.owner_id = u.id OR pm.user_id IS NOT NULL
       OR (p.visibility = 'INTERNAL' AND wm.user_id IS NOT NULL)
       OR (p.visibility = 'PUBLIC' AND (wm.user_id IS NOT NULL OR om.user_id IS NOT NULL)));

-- name: CheckDependencyExists :one
SELECT EXISTS(
    SELECT 1 FROM "task_dependencies"
    WHERE dependent_task_id = $1 AND blocking_task_id = $2
);

-- name: ListBlockingIDsForTask :many
SELECT blocking_task_id
FROM "task_dependencies"
WHERE dependent_task_id = $1;

-- name: CreateTaskDependencyRecord :one
INSERT INTO "task_dependencies" (
    id, type, dependent_task_id, blocking_task_id, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING id;

-- name: GetTaskDependencyDetailsByID :one
SELECT
    td.id, td.type, td.dependent_task_id, td.blocking_task_id, td.created_by_id, td.updated_by_id, td.created_at, td.updated_at,
    dt.title AS dep_title, dt.slug AS dep_slug, dt.project_id AS dep_project_id, dts.name AS dep_status_name,
    bt.title AS blk_title, bt.slug AS blk_slug, bt.project_id AS blk_project_id, bts.name AS blk_status_name,
    cu.id AS creator_id, cu.first_name AS creator_first_name, cu.last_name AS creator_last_name, cu.email AS creator_email
FROM "task_dependencies" td
JOIN "tasks" dt ON td.dependent_task_id = dt.id
JOIN "task_statuses" dts ON dt.status_id = dts.id
JOIN "tasks" bt ON td.blocking_task_id = bt.id
JOIN "task_statuses" bts ON bt.status_id = bts.id
LEFT JOIN "users" cu ON td.created_by_id = cu.id
WHERE td.id = $1;

-- name: ListTaskDependencies :many
SELECT
    td.id, td.type, td.dependent_task_id, td.blocking_task_id, td.created_by_id, td.updated_by_id, td.created_at, td.updated_at,
    dt.title AS dep_title, dt.slug AS dep_slug, dt.project_id AS dep_project_id, dts.name AS dep_status_name,
    bt.title AS blk_title, bt.slug AS blk_slug, bt.project_id AS blk_project_id, bts.name AS blk_status_name,
    cu.id AS creator_id, cu.first_name AS creator_first_name, cu.last_name AS creator_last_name, cu.email AS creator_email
FROM "task_dependencies" td
JOIN "tasks" dt ON td.dependent_task_id = dt.id
JOIN "task_statuses" dts ON dt.status_id = dts.id
JOIN "tasks" bt ON td.blocking_task_id = bt.id
JOIN "task_statuses" bts ON bt.status_id = bts.id
LEFT JOIN "users" cu ON td.created_by_id = cu.id
WHERE (sqlc.narg(project_id)::uuid IS NULL OR dt.project_id = sqlc.narg(project_id))
  AND dt.project_id = ANY(sqlc.arg(visible_projects)::uuid[])
  AND bt.project_id = ANY(sqlc.arg(visible_projects)::uuid[])
ORDER BY td.created_at DESC;

-- name: ListDependenciesTaskDependsOn :many
SELECT
    td.id, td.type, td.dependent_task_id, td.blocking_task_id, td.created_by_id, td.updated_by_id, td.created_at, td.updated_at,
    bt.title AS blk_title, bt.slug AS blk_slug, bts.name AS blk_status_name
FROM "task_dependencies" td
JOIN "tasks" dt ON td.dependent_task_id = dt.id
JOIN "tasks" bt ON td.blocking_task_id = bt.id
JOIN "task_statuses" bts ON bt.status_id = bts.id
WHERE td.dependent_task_id = sqlc.arg(task_id)::uuid
  AND dt.project_id = ANY(sqlc.arg(visible_projects)::uuid[])
  AND bt.project_id = ANY(sqlc.arg(visible_projects)::uuid[]);

-- name: ListDependenciesTaskBlocks :many
SELECT
    td.id, td.type, td.dependent_task_id, td.blocking_task_id, td.created_by_id, td.updated_by_id, td.created_at, td.updated_at,
    dt.title AS dep_title, dt.slug AS dep_slug, dts.name AS dep_status_name
FROM "task_dependencies" td
JOIN "tasks" dt ON td.dependent_task_id = dt.id
JOIN "tasks" bt ON td.blocking_task_id = bt.id
JOIN "task_statuses" dts ON dt.status_id = dts.id
WHERE td.blocking_task_id = sqlc.arg(task_id)::uuid
  AND dt.project_id = ANY(sqlc.arg(visible_projects)::uuid[])
  AND bt.project_id = ANY(sqlc.arg(visible_projects)::uuid[]);

-- name: UpdateTaskDependencyByID :one
UPDATE "task_dependencies"
SET
    type = COALESCE(sqlc.narg(type)::"DependencyType", type),
    dependent_task_id = COALESCE(sqlc.narg(dependent_task_id), dependent_task_id),
    blocking_task_id = COALESCE(sqlc.narg(blocking_task_id), blocking_task_id),
    updated_by_id = sqlc.arg(actor_id)::uuid,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
  AND task_dependencies.dependent_task_id = sqlc.arg(expected_dependent_id)::uuid
  AND task_dependencies.blocking_task_id = sqlc.arg(expected_blocking_id)::uuid
RETURNING id;

-- name: DeleteTaskDependencyByID :execrows
DELETE FROM "task_dependencies"
WHERE id = sqlc.arg(id)
  AND dependent_task_id = sqlc.arg(expected_dependent_id)::uuid
  AND blocking_task_id = sqlc.arg(expected_blocking_id)::uuid;

-- name: DeleteTaskDependencyByPair :execrows
DELETE FROM "task_dependencies"
WHERE dependent_task_id = $1 AND blocking_task_id = $2;

