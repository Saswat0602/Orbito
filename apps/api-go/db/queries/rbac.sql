-- name: GetOrganizationMemberRole :one
SELECT r.role FROM (
    SELECT om.role, 1 AS priority
    FROM "organization_members" om
    WHERE om."user_id" = $1 AND om."organization_id" = $2
    UNION ALL
    SELECT 'OWNER'::"Role" AS role, 2 AS priority
    FROM "organizations" o
    WHERE o.id = $2 AND o."owner_id" = $1
) r
ORDER BY r.priority ASC
LIMIT 1;

-- name: GetOrganizationIDBySlug :one
SELECT id FROM "organizations"
WHERE slug = $1 AND archive = false;

-- name: GetWorkspaceMemberRole :one
SELECT role FROM "workspace_members"
WHERE "user_id" = $1 AND "workspace_id" = $2;

-- name: GetWorkspaceIDBySlug :one
SELECT id FROM "workspaces"
WHERE slug = $1 AND archive = false;

-- name: GetProjectMemberRole :one
SELECT role FROM "project_members"
WHERE "user_id" = $1 AND "project_id" = $2;

-- name: GetProjectScopeInfo :one
SELECT p.id, p.visibility, p."workspace_id", w."organization_id"
FROM "projects" p
JOIN "workspaces" w ON w.id = p."workspace_id"
JOIN "organizations" o ON o.id = w."organization_id"
WHERE p.id = $1 AND p.archive = false AND w.archive = false AND o.archive = false;

-- name: GetProjectScopeInfoBySlug :one
SELECT p.id, p.visibility, p."workspace_id", w."organization_id"
FROM "projects" p
JOIN "workspaces" w ON w.id = p."workspace_id"
JOIN "organizations" o ON o.id = w."organization_id"
WHERE p.slug = $1 AND p.archive = false AND w.archive = false AND o.archive = false;
