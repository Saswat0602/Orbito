-- name: CreateOrganization :one
INSERT INTO "organizations" (
    id, name, slug, description, avatar, website, settings, owner_id, created_by_id, updated_by_id, created_at, updated_at, archive
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, false
) RETURNING *;

-- name: GetOrganizationDetailsByID :one
SELECT o.*, 
       u.id AS owner_user_id, u.first_name AS owner_first_name, u.last_name AS owner_last_name, u.email AS owner_email, u.avatar AS owner_avatar
FROM "organizations" o
JOIN "users" u ON o.owner_id = u.id
WHERE o.id = $1 AND o.archive = false;

-- name: GetOrganizationBySlug :one
SELECT o.*,
       u.id AS owner_user_id, u.first_name AS owner_first_name, u.last_name AS owner_last_name, u.email AS owner_email, u.avatar AS owner_avatar
FROM "organizations" o
JOIN "users" u ON o.owner_id = u.id
WHERE o.slug = $1 AND o.archive = false;

-- name: ListOrganizationsForUser :many
SELECT o.*, om.role AS user_role,
       u.id AS owner_user_id, u.first_name AS owner_first_name, u.last_name AS owner_last_name, u.email AS owner_email
FROM "organizations" o
JOIN "organization_members" om ON o.id = om.organization_id
JOIN "users" u ON o.owner_id = u.id
WHERE om.user_id = $1 AND o.archive = false
ORDER BY o.created_at DESC;

-- name: UpdateOrganization :one
UPDATE "organizations"
SET name = COALESCE(NULLIF($2, ''), name),
    slug = COALESCE(NULLIF($3, ''), slug),
    description = COALESCE($4, description),
    avatar = COALESCE($5, avatar),
    website = COALESCE($6, website),
    settings = COALESCE($7, settings),
    updated_by_id = $8,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1 AND archive = false
RETURNING *;

-- name: ArchiveOrganization :exec
UPDATE "organizations"
SET archive = true,
    updated_by_id = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: GetOrganizationArchiveState :one
SELECT id, archive FROM "organizations" WHERE id = $1;

-- name: ArchiveOrganizationWorkspaces :exec
UPDATE "workspaces"
SET archive = true,
    updated_by_id = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE organization_id = $1 AND archive = false;

-- name: ArchiveOrganizationProjects :exec
UPDATE "projects" p
SET archive = true,
    updated_by_id = $2,
    updated_at = CURRENT_TIMESTAMP
FROM "workspaces" w
WHERE p.workspace_id = w.id AND w.organization_id = $1 AND p.archive = false;

-- name: DeleteOrganization :exec
DELETE FROM "organizations"
WHERE id = $1;

-- name: TransferOrganizationOwner :exec
UPDATE "organizations"
SET owner_id = $2,
    updated_by_id = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreateOrganizationMember :one
INSERT INTO "organization_members" (
    id, role, joined_at, user_id, organization_id, created_by_id, updated_by_id, created_at, updated_at, is_default
) VALUES (
    $1, $2, CURRENT_TIMESTAMP, $3, $4, $5, $6, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, $7
) RETURNING *;

-- name: GetOrganizationMember :one
SELECT * FROM "organization_members"
WHERE user_id = $1 AND organization_id = $2;

-- name: UpdateOrganizationMemberRole :exec
UPDATE "organization_members"
SET role = $3,
    updated_by_id = $4,
    updated_at = CURRENT_TIMESTAMP
WHERE organization_id = $1 AND user_id = $2;

-- name: CountOrganizationMembers :one
SELECT COUNT(*) FROM "organization_members"
WHERE organization_id = $1;

-- name: CountOrganizationWorkspaces :one
SELECT COUNT(*) FROM "workspaces" w
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND w.archive = false AND o.archive = false
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
  );

-- name: CountOrganizationProjects :one
SELECT COUNT(*) FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  );

-- name: CountOrganizationTasks :one
SELECT COUNT(*) FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  );

-- name: CountOrganizationTasksCompleted :one
SELECT COUNT(*) FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_statuses" ts ON t.status_id = ts.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND ts.category = 'DONE'
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  );

-- name: OrganizationProjectPortfolioStats :many
SELECT p.status, COUNT(*) AS count
FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  )
GROUP BY p.status;

-- name: OrganizationTaskStatusStats :many
SELECT ts.name AS status_name, ts.category AS status_category, ts.color AS status_color, COUNT(*) AS count
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_statuses" ts ON t.status_id = ts.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  )
GROUP BY ts.name, ts.category, ts.color;

-- name: OrganizationTaskTypeStats :many
SELECT t.type AS task_type, COUNT(*) AS count
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  )
GROUP BY t.type;

-- name: OrganizationSprintMetrics :one
SELECT
    COUNT(*) AS total_sprints,
    COUNT(*) FILTER (WHERE s.status = 'ACTIVE') AS active_sprints,
    COUNT(*) FILTER (WHERE s.status = 'COMPLETED') AS completed_sprints
FROM "sprints" s
JOIN "projects" p ON s.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND s.archive = false AND p.archive = false AND w.archive = false AND o.archive = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  );

-- name: OrganizationQualityMetrics :one
SELECT
    COUNT(*) FILTER (WHERE t.due_date < CURRENT_TIMESTAMP AND ts.category != 'DONE') AS overdue_tasks,
    COUNT(*) FILTER (WHERE t.type = 'BUG') AS bug_tasks,
    COUNT(*) FILTER (WHERE t.priority IN ('HIGH', 'HIGHEST')) AS high_priority_tasks
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_statuses" ts ON t.status_id = ts.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  );

-- name: OrganizationTeamUtilization :many
SELECT
    u.id AS user_id,
    u.first_name,
    u.last_name,
    COUNT(t.id) AS task_count
FROM "task_assignees" ta
JOIN "tasks" t ON ta.task_id = t.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_statuses" ts ON t.status_id = ts.id
JOIN "users" u ON ta.user_id = u.id
WHERE w.organization_id = sqlc.arg(organization_id)::uuid
  AND u.deleted_at IS NULL
  AND ts.category != 'DONE'
  AND p.archive = false AND w.archive = false AND o.archive = false AND t.is_archived = false
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR w.id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR p.id = sqlc.narg(project_id)::uuid)
  AND (
      sqlc.arg(is_super_admin)::boolean = true
      OR o.owner_id = sqlc.arg(caller_user_id)::uuid
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = sqlc.arg(caller_user_id)::uuid)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = sqlc.arg(caller_user_id)::uuid)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = sqlc.arg(caller_user_id)::uuid)
      ))
  )
GROUP BY u.id, u.first_name, u.last_name
ORDER BY task_count DESC
LIMIT 20;

-- name: CheckOrganizationSlugExists :one
SELECT EXISTS(
    SELECT 1 FROM "organizations"
    WHERE slug = $1 AND ($2::uuid IS NULL OR id != $2)
);

-- name: SetUserDefaultOrganization :exec
UPDATE "users"
SET default_organization_id = $2
WHERE id = $1 AND default_organization_id IS NULL;

-- name: ClearUserDefaultOrganization :exec
UPDATE "users"
SET default_organization_id = NULL
WHERE default_organization_id = $1;

-- name: CreateWorkflow :one
INSERT INTO "workflows" (
    id, name, description, is_default, organization_id, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING *;

-- name: CreateTaskStatus :one
INSERT INTO "task_statuses" (
    id, name, color, category, position, is_default, workflow_id, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING *;

-- name: CreateStatusTransition :one
INSERT INTO "status_transitions" (
    id, name, description, workflow_id, from_status_id, to_status_id, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING *;
