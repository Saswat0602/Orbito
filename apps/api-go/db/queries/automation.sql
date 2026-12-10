-- name: CreateAutomationRule :one
INSERT INTO "automation_rules" (
    id, name, description, status, trigger_type, trigger_config,
    action_type, action_config, organization_id, workspace_id, project_id,
    max_runs_per_hour, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11,
    $12, $13, $13, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING id;

-- name: GetAutomationRuleDetailByID :one
SELECT
    ar.id, ar.name, ar.description, ar.status, ar.trigger_type, ar.trigger_config,
    ar.action_type, ar.action_config, ar.organization_id, ar.workspace_id, ar.project_id,
    ar.execution_count, ar.last_executed, ar.max_runs_per_hour, ar.consecutive_failures,
    ar.paused_reason, ar.paused_at, ar.created_by_id, ar.updated_by_id, ar.created_at, ar.updated_at,
    u.id AS creator_id, u.first_name AS creator_first_name, u.last_name AS creator_last_name, u.email AS creator_email,
    o.name AS org_name,
    w.name AS workspace_name,
    p.name AS project_name, p.slug AS project_slug
FROM "automation_rules" ar
LEFT JOIN "users" u ON ar.created_by_id = u.id
LEFT JOIN "organizations" o ON ar.organization_id = o.id
LEFT JOIN "workspaces" w ON ar.workspace_id = w.id
LEFT JOIN "projects" p ON ar.project_id = p.id
WHERE ar.id = $1
LIMIT 1;

-- name: ListAutomationRulesFiltered :many
SELECT
    ar.id, ar.name, ar.description, ar.status, ar.trigger_type, ar.trigger_config,
    ar.action_type, ar.action_config, ar.organization_id, ar.workspace_id, ar.project_id,
    ar.execution_count, ar.last_executed, ar.max_runs_per_hour, ar.consecutive_failures,
    ar.paused_reason, ar.paused_at, ar.created_by_id, ar.updated_by_id, ar.created_at, ar.updated_at,
    u.id AS creator_id, u.first_name AS creator_first_name, u.last_name AS creator_last_name, u.email AS creator_email,
    o.name AS org_name,
    w.name AS workspace_name,
    p.name AS project_name, p.slug AS project_slug
FROM "automation_rules" ar
LEFT JOIN "users" u ON ar.created_by_id = u.id
LEFT JOIN "organizations" o ON ar.organization_id = o.id
LEFT JOIN "workspaces" w ON ar.workspace_id = w.id
LEFT JOIN "projects" p ON ar.project_id = p.id
WHERE (sqlc.narg(project_id)::uuid IS NULL OR ar.project_id = sqlc.narg(project_id)::uuid)
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR ar.workspace_id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(organization_id)::uuid IS NULL OR ar.organization_id = sqlc.narg(organization_id)::uuid)
ORDER BY ar.created_at DESC;

-- name: ListRuleExecutionsByRuleID :many
SELECT
    re.id, re.success, re.error_message, re.execution_time,
    re.trigger_data, re.action_result, re.rule_id, re.triggered_by_id,
    re.created_by_id, re.updated_by_id, re.created_at, re.updated_at,
    u.id AS trig_user_id, u.first_name AS trig_first_name, u.last_name AS trig_last_name, u.email AS trig_email
FROM "rule_executions" re
LEFT JOIN "users" u ON re.triggered_by_id = u.id
WHERE re.rule_id = $1
ORDER BY re.created_at DESC
LIMIT $2;

-- name: UpdateAutomationRuleByID :execrows
UPDATE "automation_rules"
SET
    name = COALESCE(sqlc.narg(name)::text, name),
    description = COALESCE(sqlc.narg(description)::text, description),
    status = COALESCE(sqlc.narg(status)::"RuleStatus", status),
    trigger_type = COALESCE(sqlc.narg(trigger_type)::"TriggerType", trigger_type),
    trigger_config = COALESCE(sqlc.narg(trigger_config)::jsonb, trigger_config),
    action_type = COALESCE(sqlc.narg(action_type)::"ActionType", action_type),
    action_config = COALESCE(sqlc.narg(action_config)::jsonb, action_config),
    max_runs_per_hour = COALESCE(sqlc.narg(max_runs_per_hour)::int, max_runs_per_hour),
    consecutive_failures = CASE WHEN sqlc.narg(status)::"RuleStatus" = 'ACTIVE'::"RuleStatus" THEN 0 ELSE consecutive_failures END,
    paused_reason = CASE WHEN sqlc.narg(status)::"RuleStatus" = 'ACTIVE'::"RuleStatus" THEN NULL ELSE paused_reason END,
    paused_at = CASE WHEN sqlc.narg(status)::"RuleStatus" = 'ACTIVE'::"RuleStatus" THEN NULL ELSE paused_at END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::uuid;

-- name: ToggleAutomationRuleStatus :one
UPDATE "automation_rules"
SET status = CASE WHEN status = 'ACTIVE' THEN 'INACTIVE'::"RuleStatus" ELSE 'ACTIVE'::"RuleStatus" END,
    consecutive_failures = CASE WHEN status != 'ACTIVE' THEN 0 ELSE consecutive_failures END,
    paused_reason = CASE WHEN status != 'ACTIVE' THEN NULL ELSE paused_reason END,
    paused_at = CASE WHEN status != 'ACTIVE' THEN NULL ELSE paused_at END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: DeleteAutomationRuleByID :execrows
DELETE FROM "automation_rules" WHERE id = $1;

-- name: IncrementAutomationRuleExecution :exec
UPDATE "automation_rules"
SET execution_count = execution_count + 1,
    last_executed = CURRENT_TIMESTAMP,
    consecutive_failures = 0,
    paused_reason = NULL,
    paused_at = NULL,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreateRuleExecutionRecord :one
INSERT INTO "rule_executions" (
    id, success, error_message, execution_time, trigger_data, action_result,
    rule_id, triggered_by_id, created_by_id, updated_by_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $9, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING *;

-- name: GetAutomationRuleStatsRow :one
SELECT
    COUNT(*)::bigint AS total_executions,
    COALESCE(SUM(CASE WHEN success THEN 1 ELSE 0 END), 0)::bigint AS success_count,
    COALESCE(AVG(execution_time), 0)::double precision AS avg_execution_time
FROM "rule_executions"
WHERE rule_id = $1;

-- name: ListActiveAutomationRulesByTrigger :many
SELECT *
FROM "automation_rules"
WHERE status = 'ACTIVE'
  AND trigger_type = sqlc.arg(trigger_type)::"TriggerType"
  AND (
    (sqlc.narg(project_id)::uuid IS NOT NULL AND project_id = sqlc.narg(project_id)::uuid)
    OR (sqlc.narg(workspace_id)::uuid IS NOT NULL AND project_id IS NULL AND workspace_id = sqlc.narg(workspace_id)::uuid)
    OR (sqlc.narg(organization_id)::uuid IS NOT NULL AND project_id IS NULL AND workspace_id IS NULL AND organization_id = sqlc.narg(organization_id)::uuid)
  );

-- name: GetTaskForAutomationAction :one
SELECT
    t.id, t.title, t.project_id, t.priority, t.status_id,
    p.workspace_id, p.workflow_id, w.organization_id
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE t.id = $1
  AND NOT t.is_archived AND NOT p.archive AND NOT w.archive AND NOT o.archive
LIMIT 1;

-- name: UpdateTaskStatusForAutomation :one
UPDATE "tasks"
SET status_id = $2,
    completed_at = CASE WHEN $3::boolean THEN COALESCE(completed_at, CURRENT_TIMESTAMP) ELSE NULL END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, project_id, status_id;

-- name: GetTaskStatusSummaryForAutomation :one
SELECT ts.id, ts.name, ts.color, ts.category
FROM "task_statuses" ts
WHERE ts.id = $1 AND ts.deleted_at IS NULL
LIMIT 1;

-- name: ValidateTaskStatusForAutomation :one
SELECT ts.id, ts.name, ts.color, ts.category
FROM "tasks" t
JOIN "projects" p ON t.project_id = p.id
JOIN "task_statuses" ts ON ts.workflow_id = p.workflow_id
WHERE t.id = $1 AND ts.id = $2 AND ts.deleted_at IS NULL
LIMIT 1;

-- name: ValidateTaskLabelForAutomation :one
SELECT l.id, p.workspace_id AS label_workspace_id
FROM "labels" l
JOIN "projects" p ON l.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "tasks" t ON t.id = $1
JOIN "projects" tp ON t.project_id = tp.id
JOIN "workspaces" tw ON tp.workspace_id = tw.id
WHERE l.id = $2
  AND w.organization_id = tw.organization_id
  AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND (
      p.workspace_id = tw.id
      OR EXISTS(
          SELECT 1 FROM "workspace_labels" wl
          WHERE wl.label_id = l.id AND wl.workspace_id = tw.id
      )
  )
LIMIT 1;

-- name: RemoveTaskLabelForAutomation :execrows
DELETE FROM "task_labels"
WHERE task_id = $1 AND label_id = $2;

-- name: ValidateSprintForAutomation :one
SELECT s.id, s.name
FROM "tasks" t
JOIN "sprints" s ON s.project_id = t.project_id
WHERE t.id = $1 AND s.id = $2 AND NOT s.archive
LIMIT 1;

-- name: MoveTaskToSprintForAutomation :execrows
UPDATE "tasks"
SET sprint_id = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: GetProjectHierarchyForAutomation :one
SELECT p.id, p.workspace_id, w.organization_id
FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE p.id = $1 AND NOT p.archive AND NOT w.archive AND NOT o.archive
LIMIT 1;

-- name: GetWorkspaceHierarchyForAutomation :one
SELECT w.id, w.organization_id
FROM "workspaces" w
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.id = $1 AND NOT w.archive AND NOT o.archive
LIMIT 1;

-- name: GetAutomationProjectRoleForUser :one
SELECT CASE
    WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
    WHEN pm.role IS NOT NULL THEN pm.role::text
    WHEN p.visibility = 'INTERNAL' OR wm.role IN ('OWNER', 'MANAGER') THEN COALESCE(wm.role::text, '')
    WHEN p.visibility = 'PUBLIC' AND (wm.role IS NOT NULL OR om.role IS NOT NULL) THEN 'VIEWER'
    ELSE ''
END::text AS role
FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "users" u ON u.id = $2
LEFT JOIN "project_members" pm ON pm.project_id = p.id AND pm.user_id = u.id
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE p.id = $1 AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
LIMIT 1;

-- name: GetAutomationWorkspaceRoleForUser :one
SELECT CASE
    WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
    WHEN wm.role IS NOT NULL THEN wm.role::text
    ELSE ''
END::text AS role
FROM "workspaces" w
JOIN "organizations" o ON w.organization_id = o.id
JOIN "users" u ON u.id = $2
LEFT JOIN "workspace_members" wm ON wm.workspace_id = w.id AND wm.user_id = u.id
WHERE w.id = $1 AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
LIMIT 1;

-- name: GetAutomationOrgRoleForUser :one
SELECT CASE
    WHEN u.role = 'SUPER_ADMIN' OR o.owner_id = u.id THEN 'OWNER'
    WHEN om.role IS NOT NULL THEN om.role::text
    ELSE ''
END::text AS role
FROM "organizations" o
JOIN "users" u ON u.id = $2
LEFT JOIN "organization_members" om ON om.organization_id = o.id AND om.user_id = u.id
WHERE o.id = $1 AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
LIMIT 1;

-- name: ListAccessibleAutomationRulesForUser :many
SELECT
    ar.id, ar.name, ar.description, ar.status, ar.trigger_type, ar.trigger_config,
    ar.action_type, ar.action_config, ar.organization_id, ar.workspace_id, ar.project_id,
    ar.execution_count, ar.last_executed, ar.max_runs_per_hour, ar.consecutive_failures,
    ar.paused_reason, ar.paused_at, ar.created_by_id, ar.updated_by_id, ar.created_at, ar.updated_at,
    u.id AS creator_id, u.first_name AS creator_first_name, u.last_name AS creator_last_name, u.email AS creator_email,
    o.name AS org_name,
    w.name AS workspace_name,
    p.name AS project_name, p.slug AS project_slug
FROM "automation_rules" ar
JOIN "users" actor ON actor.id = $1
LEFT JOIN "users" u ON ar.created_by_id = u.id
LEFT JOIN "organizations" o ON ar.organization_id = o.id
LEFT JOIN "workspaces" w ON ar.workspace_id = w.id
LEFT JOIN "projects" p ON ar.project_id = p.id
WHERE actor.status = 'ACTIVE' AND actor.deleted_at IS NULL
  AND (
      actor.role = 'SUPER_ADMIN'
      OR (ar.project_id IS NOT NULL AND EXISTS (
          SELECT 1 FROM "projects" p2
          JOIN "workspaces" w2 ON p2.workspace_id = w2.id
          JOIN "organizations" o2 ON w2.organization_id = o2.id
          WHERE p2.id = ar.project_id AND NOT p2.archive AND NOT w2.archive AND NOT o2.archive
            AND (
                o2.owner_id = actor.id
                OR EXISTS (SELECT 1 FROM "project_members" pm WHERE pm.project_id = p2.id AND pm.user_id = actor.id)
                OR (p2.visibility = 'INTERNAL' AND EXISTS (SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w2.id AND wm.user_id = actor.id))
                OR EXISTS (SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w2.id AND wm.user_id = actor.id AND wm.role IN ('OWNER', 'MANAGER'))
                OR (p2.visibility = 'PUBLIC' AND EXISTS (SELECT 1 FROM "organization_members" om WHERE om.organization_id = o2.id AND om.user_id = actor.id))
            )
      ))
      OR (ar.project_id IS NULL AND ar.workspace_id IS NOT NULL AND EXISTS (
          SELECT 1 FROM "workspaces" w2
          JOIN "organizations" o2 ON w2.organization_id = o2.id
          WHERE w2.id = ar.workspace_id AND NOT w2.archive AND NOT o2.archive
            AND (
                o2.owner_id = actor.id
                OR EXISTS (SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w2.id AND wm.user_id = actor.id)
            )
      ))
      OR (ar.project_id IS NULL AND ar.workspace_id IS NULL AND ar.organization_id IS NOT NULL AND EXISTS (
          SELECT 1 FROM "organizations" o2
          WHERE o2.id = ar.organization_id AND NOT o2.archive
            AND (
                o2.owner_id = actor.id
                OR EXISTS (SELECT 1 FROM "organization_members" om WHERE om.organization_id = o2.id AND om.user_id = actor.id)
            )
      ))
  )
ORDER BY ar.created_at DESC;

-- name: IsUserActiveMemberInProjectScope :one
SELECT EXISTS (
    SELECT 1
    FROM "projects" p
    JOIN "workspaces" w ON w.id = p.workspace_id
    JOIN "organizations" o ON o.id = w.organization_id
    JOIN "users" u ON u.id = $2
    WHERE p.id = $1
      AND NOT p.archive AND NOT w.archive AND NOT o.archive
      AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
      AND (
          u.role = 'SUPER_ADMIN'
          OR o.owner_id = u.id
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = u.id)
          OR EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = u.id)
          OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = u.id)
      )
);

-- name: UpdateTaskPriorityForAutomation :execrows
UPDATE "tasks"
SET priority = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: UpdateTaskDueDateForAutomation :execrows
UPDATE "tasks"
SET due_date = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: DeleteTaskAssigneesForAutomation :exec
DELETE FROM "task_assignees" WHERE task_id = $1;

-- name: InsertTaskAssigneeForAutomation :exec
INSERT INTO "task_assignees" (task_id, user_id, created_at)
VALUES ($1, $2, CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

-- name: InsertTaskLabelForAutomation :exec
INSERT INTO "task_labels" (task_id, label_id, created_at)
VALUES ($1, $2, CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

-- name: InsertTaskCommentForAutomation :one
INSERT INTO "task_comments" (id, task_id, author_id, content, created_at, updated_at)
VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
RETURNING id, task_id, author_id, content, created_at, updated_at;

-- name: GetWorkspaceAutomationPauseState :one
SELECT w.id, w.automations_paused, w.organization_id
FROM "workspaces" w
JOIN "organizations" o ON w.organization_id = o.id
WHERE w.id = $1 AND NOT w.archive AND NOT o.archive
LIMIT 1;

-- name: SetWorkspaceAutomationPaused :one
UPDATE "workspaces"
SET automations_paused = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1 AND NOT archive
RETURNING id, automations_paused;

-- name: CountWorkspaceExecutionsSince :one
SELECT COUNT(*)::bigint AS count
FROM "rule_executions" re
JOIN "automation_rules" ar ON re.rule_id = ar.id
WHERE ar.workspace_id = $1 AND re.created_at >= $2;

-- name: CountRuleExecutionsSince :one
SELECT COUNT(*)::bigint AS count
FROM "rule_executions" re
WHERE re.rule_id = $1 AND re.created_at >= $2;

-- name: RecordRuleFailureAndMaybePause :one
UPDATE "automation_rules"
SET consecutive_failures = consecutive_failures + 1,
    status = CASE WHEN consecutive_failures + 1 >= $2 THEN 'INACTIVE'::"RuleStatus" ELSE status END,
    paused_reason = CASE WHEN consecutive_failures + 1 >= $2 THEN $3 ELSE paused_reason END,
    paused_at = CASE WHEN consecutive_failures + 1 >= $2 THEN CURRENT_TIMESTAMP ELSE paused_at END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING status, consecutive_failures, paused_reason, paused_at;

-- name: ListRuleExecutionsFiltered :many
SELECT
    re.id, re.success, re.error_message, re.execution_time,
    re.trigger_data, re.action_result, re.rule_id, re.triggered_by_id,
    re.created_at, re.updated_at,
    ar.name AS rule_name, ar.trigger_type::text AS trigger_type, ar.action_type::text AS action_type,
    u.id AS trig_user_id, u.first_name AS trig_first_name, u.last_name AS trig_last_name, u.email AS trig_email
FROM "rule_executions" re
JOIN "automation_rules" ar ON re.rule_id = ar.id
LEFT JOIN "users" u ON re.triggered_by_id = u.id
WHERE (sqlc.narg(rule_id)::uuid IS NULL OR re.rule_id = sqlc.narg(rule_id)::uuid)
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR ar.workspace_id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR ar.project_id = sqlc.narg(project_id)::uuid)
  AND (sqlc.narg(success)::boolean IS NULL OR re.success = sqlc.narg(success)::boolean)
ORDER BY re.created_at DESC
LIMIT sqlc.arg(lim)::int OFFSET sqlc.arg(offs)::int;

-- name: CountRuleExecutionsFiltered :one
SELECT COUNT(*)::bigint AS total
FROM "rule_executions" re
JOIN "automation_rules" ar ON re.rule_id = ar.id
WHERE (sqlc.narg(rule_id)::uuid IS NULL OR re.rule_id = sqlc.narg(rule_id)::uuid)
  AND (sqlc.narg(workspace_id)::uuid IS NULL OR ar.workspace_id = sqlc.narg(workspace_id)::uuid)
  AND (sqlc.narg(project_id)::uuid IS NULL OR ar.project_id = sqlc.narg(project_id)::uuid)
  AND (sqlc.narg(success)::boolean IS NULL OR re.success = sqlc.narg(success)::boolean);
