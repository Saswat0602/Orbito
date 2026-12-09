-- name: ListAuthorizedLiveRoomUsers :many
WITH target AS (
    SELECT o.id AS organization_id, NULL::uuid AS workspace_id, NULL::uuid AS project_id,
           NULL::"ProjectVisibility" AS visibility, o.owner_id
    FROM "organizations" o
    WHERE sqlc.arg(room_kind)::text = 'org' AND o.id = sqlc.arg(room_id)::uuid AND NOT o.archive
    UNION ALL
    SELECT o.id, w.id, NULL::uuid, NULL::"ProjectVisibility", o.owner_id
    FROM "workspaces" w
    JOIN "organizations" o ON o.id = w.organization_id
    WHERE sqlc.arg(room_kind)::text = 'workspace' AND w.id = sqlc.arg(room_id)::uuid
      AND NOT w.archive AND NOT o.archive
    UNION ALL
    SELECT o.id, w.id, p.id, p.visibility, o.owner_id
    FROM "projects" p
    JOIN "workspaces" w ON w.id = p.workspace_id
    JOIN "organizations" o ON o.id = w.organization_id
    WHERE NOT p.archive AND NOT w.archive AND NOT o.archive
      AND ((sqlc.arg(room_kind)::text = 'project' AND p.id = sqlc.arg(room_id)::uuid)
           OR (sqlc.arg(room_kind)::text = 'task' AND EXISTS (
               SELECT 1 FROM "tasks" t
               WHERE t.id = sqlc.arg(room_id)::uuid AND t.project_id = p.id AND NOT t.is_archived
           )))
)
SELECT u.id
FROM target
JOIN "users" u ON u.id = ANY(sqlc.arg(user_ids)::uuid[])
WHERE u.status = 'ACTIVE' AND u.deleted_at IS NULL
  AND (u.role = 'SUPER_ADMIN' OR target.owner_id = u.id
       OR (target.workspace_id IS NULL AND EXISTS (
           SELECT 1 FROM "organization_members" m
           WHERE m.organization_id = target.organization_id AND m.user_id = u.id
       ))
       OR ((target.project_id IS NULL OR target.visibility = 'INTERNAL') AND EXISTS (
           SELECT 1 FROM "workspace_members" m
           WHERE m.workspace_id = target.workspace_id AND m.user_id = u.id
       ))
       OR EXISTS (
           SELECT 1 FROM "project_members" m
           WHERE m.project_id = target.project_id AND m.user_id = u.id
       ));
