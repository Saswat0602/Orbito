-- name: ListTasksDueWithinWindowForCron :many
SELECT
    t.id, t.title, t.slug, t.due_date, w.organization_id, p.id AS project_id
FROM "tasks" t
JOIN "task_statuses" ts ON t.status_id = ts.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE t.due_date >= $1
  AND t.due_date <= $2
  AND ts.category <> 'DONE'
  AND t.is_archived = false AND p.archive = false AND w.archive = false AND o.archive = false
  AND EXISTS (SELECT 1 FROM "task_assignees" ta WHERE ta.task_id = t.id);

-- name: ListOverdueTasksWithAssigneesForCron :many
SELECT
    t.id AS task_id, t.title AS task_title, t.slug AS task_slug, t.due_date,
    p.id AS project_id, p.name AS project_name,
    o.name AS organization_name,
    u.id AS user_id, u.email AS user_email, u.first_name AS user_first_name, u.last_name AS user_last_name
FROM "tasks" t
JOIN "task_statuses" ts ON t.status_id = ts.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
JOIN "task_assignees" ta ON ta.task_id = t.id
JOIN "users" u ON ta.user_id = u.id
WHERE t.due_date < $1
  AND ts.category <> 'DONE'
  AND t.is_archived = false AND p.archive = false AND w.archive = false AND o.archive = false
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
ORDER BY t.due_date ASC;

-- name: ListActiveUsersForWeeklySummaryForCron :many
SELECT DISTINCT u.id, u.email, u.first_name, u.last_name
FROM "users" u
JOIN "task_assignees" ta ON ta.user_id = u.id
JOIN "tasks" t ON ta.task_id = t.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE u.status = 'ACTIVE'
  AND u.deleted_at IS NULL
  AND t.is_archived = false AND p.archive = false AND w.archive = false AND o.archive = false
  AND t.created_at >= $1;

-- name: DeleteOldNotificationsForCron :execrows
DELETE FROM "notifications" WHERE created_at < $1;

-- name: DeleteOldActivityLogsForCron :execrows
DELETE FROM "activity_logs" WHERE created_at < $1;

-- name: DeleteOldRuleExecutionsForCron :execrows
DELETE FROM "rule_executions" WHERE created_at < $1;

-- name: ActivatePlanningSprintsForCron :execrows
UPDATE "sprints" s
SET status = 'ACTIVE', updated_at = CURRENT_TIMESTAMP
WHERE s.id IN (
    SELECT DISTINCT ON (sp.project_id) sp.id
    FROM "sprints" sp
    JOIN "projects" p ON sp.project_id = p.id
    JOIN "workspaces" w ON p.workspace_id = w.id
    JOIN "organizations" o ON w.organization_id = o.id
    WHERE sp.status = 'PLANNING'
      AND sp.archive = false AND p.archive = false AND w.archive = false AND o.archive = false
      AND sp.start_date IS NOT NULL AND sp.end_date IS NOT NULL
      AND sp.start_date <= $1
      AND NOT EXISTS (
          SELECT 1 FROM "sprints" act
          WHERE act.project_id = sp.project_id AND act.status = 'ACTIVE' AND act.archive = false
      )
    ORDER BY sp.project_id, sp.start_date ASC, sp.created_at ASC
);

-- name: CompleteActiveSprintsForCron :execrows
UPDATE "sprints" s
SET status = 'COMPLETED', updated_at = CURRENT_TIMESTAMP
FROM "projects" p
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
WHERE s.project_id = p.id
  AND s.status = 'ACTIVE'
  AND s.archive = false AND p.archive = false AND w.archive = false AND o.archive = false
  AND s.end_date IS NOT NULL AND s.end_date <= $1;

-- name: ListAllOrganizationIDsForCron :many
SELECT id FROM "organizations" WHERE archive = false;

-- name: GetWeeklyAnalyticsForOrgCron :one
SELECT
    (SELECT COUNT(*)::bigint FROM "tasks" t
     JOIN "projects" p ON t.project_id = p.id
     JOIN "workspaces" w ON p.workspace_id = w.id
     JOIN "organizations" o ON w.organization_id = o.id
     WHERE w.organization_id = sqlc.arg(org_id)::uuid AND t.is_archived = false AND p.archive = false AND w.archive = false AND o.archive = false AND t.created_at >= sqlc.arg(since)::timestamp) AS tasks_created,
    (SELECT COUNT(*)::bigint FROM "tasks" t2
     JOIN "projects" p2 ON t2.project_id = p2.id
     JOIN "workspaces" w2 ON p2.workspace_id = w2.id
     JOIN "organizations" o2 ON w2.organization_id = o2.id
     JOIN "task_statuses" ts ON t2.status_id = ts.id
     WHERE w2.organization_id = sqlc.arg(org_id)::uuid AND t2.is_archived = false AND p2.archive = false AND w2.archive = false AND o2.archive = false AND ts.category = 'DONE' AND t2.updated_at >= sqlc.arg(since)::timestamp) AS tasks_completed,
    (SELECT COALESCE(SUM(te.time_spent), 0)::bigint FROM "time_entries" te
     JOIN "tasks" t3 ON te.task_id = t3.id
     JOIN "projects" p3 ON t3.project_id = p3.id
     JOIN "workspaces" w3 ON p3.workspace_id = w3.id
     JOIN "organizations" o3 ON w3.organization_id = o3.id
     WHERE w3.organization_id = sqlc.arg(org_id)::uuid AND t3.is_archived = false AND p3.archive = false AND w3.archive = false AND o3.archive = false AND te.date >= sqlc.arg(since)::timestamp) AS total_time_spent;

-- name: ListActiveRecurringTasksForCron :many
SELECT
    rt.id, rt.task_id, rt.recurrence_type, rt.interval, rt.days_of_week, rt.day_of_month, rt.month_of_year,
    rt.end_type, rt.end_date, rt.occurrence_count, rt.current_occurrence, rt.is_active, rt.next_occurrence,
    t.title, t.description, t.type, t.priority, t.project_id,
    COALESCE(ts.id, (
        SELECT ts2.id FROM "task_statuses" ts2
        WHERE ts2.workflow_id = p.workflow_id AND ts2.deleted_at IS NULL
        ORDER BY ts2.position ASC LIMIT 1
    )) AS status_id,
    sp.id AS sprint_id, t.created_by_id,
    p.slug AS project_slug, p.workspace_id, w.organization_id
FROM "recurring_tasks" rt
JOIN "tasks" t ON rt.task_id = t.id
JOIN "projects" p ON t.project_id = p.id
JOIN "workspaces" w ON p.workspace_id = w.id
JOIN "organizations" o ON w.organization_id = o.id
LEFT JOIN "task_statuses" ts ON t.status_id = ts.id AND ts.workflow_id = p.workflow_id AND ts.deleted_at IS NULL
LEFT JOIN "sprints" sp ON t.sprint_id = sp.id AND t.project_id = sp.project_id AND NOT sp.archive AND sp.status IN ('PLANNING', 'ACTIVE')
WHERE rt.is_active = true
  AND NOT t.is_archived AND NOT p.archive AND NOT w.archive AND NOT o.archive;

-- name: LockRecurringTaskForCron :one
SELECT id FROM "recurring_tasks"
WHERE id = $1 AND is_active = true
FOR UPDATE;

-- name: ListEligibleTaskParticipantsForCron :many
SELECT u.id
FROM "projects" p
JOIN "workspaces" w ON w.id = p.workspace_id
JOIN "organizations" o ON o.id = w.organization_id
JOIN "users" u ON u.id = ANY(sqlc.arg(user_ids)::uuid[])
WHERE p.id = sqlc.arg(project_id)::uuid
  AND NOT p.archive AND NOT w.archive AND NOT o.archive
  AND u.status = 'ACTIVE' AND u.deleted_at IS NULL
  AND (
      o.owner_id = u.id
      OR EXISTS(SELECT 1 FROM "project_members" pm WHERE pm.project_id = p.id AND pm.user_id = u.id)
      OR (p.visibility = 'INTERNAL' AND EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = u.id))
      OR (p.visibility = 'PUBLIC' AND (
          EXISTS(SELECT 1 FROM "workspace_members" wm WHERE wm.workspace_id = w.id AND wm.user_id = u.id)
          OR EXISTS(SELECT 1 FROM "organization_members" om WHERE om.organization_id = o.id AND om.user_id = u.id)
      ))
  );

-- name: DeactivateRecurringTaskForCron :exec
UPDATE "recurring_tasks"
SET is_active = false, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: ClearTaskIsRecurringForCron :exec
UPDATE "tasks"
SET is_recurring = false, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: FindExistingOccurrenceTaskForCron :one
SELECT id
FROM "tasks"
WHERE project_id = $1 AND title = $2 AND due_date = $3
LIMIT 1;

-- name: ListTaskAssigneeUserIDsForCron :many
SELECT user_id FROM "task_assignees" WHERE task_id = $1;

-- name: ListTaskReporterUserIDsForCron :many
SELECT user_id FROM "task_reporters" WHERE task_id = $1;

-- name: GetLastTaskNumberInProjectForCron :one
SELECT COALESCE(MAX(task_number), 0)::integer AS max_num
FROM "tasks"
WHERE project_id = $1;

-- name: InsertRecurringOccurrenceTaskForCron :one
INSERT INTO "tasks" (
    id, title, description, type, priority, project_id, status_id, sprint_id,
    due_date, task_number, slug, created_by_id, updated_by_id, is_recurring,
    created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $12, false,
    CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
) RETURNING id;

-- name: AdvanceRecurringTaskScheduleForCron :exec
UPDATE "recurring_tasks"
SET current_occurrence = current_occurrence + 1,
    next_occurrence = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1;
