package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/queue"
	"github.com/orbito/api-go/internal/shared/sanitize"
)

// RegisterProcessor binds the automation background worker handler on the queue runtime.
func RegisterProcessor(rt *queue.Runtime, svc Service) {
	rt.RegisterQueue(queue.QueueAutomation)
	rt.RegisterHandler(queue.TaskExecuteAutomationRule, func(ctx context.Context, raw []byte) error {
		var payload ExecutionJobPayload
		if err := json.Unmarshal(raw, &payload); err != nil {
			return queue.Permanent(fmt.Errorf("decode automation job payload: %w", err))
		}
		return svc.ExecuteJob(ctx, payload)
	})
}

// ExecuteJob processes one queued automation rule execution and records the outcome.
func (s *service) ExecuteJob(ctx context.Context, payload ExecutionJobPayload) error {
	start := time.Now()
	rule, err := s.repo.GetRuleDetailByID(ctx, payload.RuleID)
	if err != nil {
		return err
	}
	if rule == nil || rule.Status != sqlc.RuleStatusACTIVE {
		return nil
	}
	if wsID := s.resolveWorkspaceIDForRule(ctx, rule); wsID != nil {
		if paused, pErr := s.repo.IsWorkspacePaused(ctx, *wsID); pErr == nil && paused {
			return nil
		}
	}

	triggerJSON, _ := json.Marshal(payload.TriggerData)
	trigBy := pgtype.UUID{}
	createdBy := rule.CreatedByID
	if payload.TriggeredByID != nil && *payload.TriggeredByID != uuid.Nil {
		trigBy = pgtype.UUID{Bytes: *payload.TriggeredByID, Valid: true}
		createdBy = trigBy
	}

	if safetyErr := s.enforceExecutionSafety(ctx, rule, payload); safetyErr != nil {
		elapsed := safeInt32Duration(time.Since(start).Milliseconds())
		s.recordFailedExecution(ctx, rule, elapsed, triggerJSON, trigBy, createdBy, safetyErr.Error(), false)
		return safetyErr
	}

	execCtx := WithTriggerDepth(ctx, payload.Depth+1)
	actionResult, actErr := s.performAction(execCtx, rule, payload.TriggerData)
	elapsed := safeInt32Duration(time.Since(start).Milliseconds())

	if actErr != nil {
		s.recordFailedExecution(ctx, rule, elapsed, triggerJSON, trigBy, createdBy, actErr.Error(), true)
		if isPermanentAutomationFailure(actErr) {
			return queue.Permanent(actErr)
		}
		return actErr
	}

	resJSON, _ := json.Marshal(actionResult)
	if incErr := s.repo.IncrementRuleExecution(ctx, rule.ID); incErr != nil {
		s.log.Warn("Failed to increment rule execution count", "error", incErr.Error())
	}
	if recErr := s.repo.CreateExecutionRecord(ctx, sqlc.CreateRuleExecutionRecordParams{
		ID:            uuid.New(),
		Success:       true,
		ExecutionTime: elapsed,
		TriggerData:   triggerJSON,
		ActionResult:  resJSON,
		RuleID:        rule.ID,
		TriggeredByID: trigBy,
		CreatedByID:   createdBy,
	}); recErr != nil {
		return recErr
	}
	return nil
}

func validateRuleGovernsTask(rule *sqlc.GetAutomationRuleDetailByIDRow, taskScope *sqlc.GetTaskForAutomationActionRow) error {
	if !rule.ProjectID.Valid && !rule.WorkspaceID.Valid && !rule.OrganizationID.Valid {
		return fmt.Errorf("automation rule has no valid tenant scope")
	}
	if rule.ProjectID.Valid && uuid.UUID(rule.ProjectID.Bytes) != taskScope.ProjectID {
		return fmt.Errorf("rule project scope mismatch")
	}
	if rule.WorkspaceID.Valid && uuid.UUID(rule.WorkspaceID.Bytes) != taskScope.WorkspaceID {
		return fmt.Errorf("rule workspace scope mismatch")
	}
	if rule.OrganizationID.Valid && uuid.UUID(rule.OrganizationID.Bytes) != taskScope.OrganizationID {
		return fmt.Errorf("rule organization scope mismatch")
	}
	return nil
}

func (s *service) verifyRuleCreatorAccess(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow) error {
	if !rule.CreatedByID.Valid {
		return nil
	}
	creatorID := uuid.UUID(rule.CreatedByID.Bytes)
	roleStr, err := s.repo.ResolveScopeRole(ctx, pgUUIDPtrVal(rule.ProjectID), pgUUIDPtrVal(rule.WorkspaceID), pgUUIDPtrVal(rule.OrganizationID), creatorID)
	if err != nil {
		return fmt.Errorf("verify rule creator role: %w", err)
	}
	if middleware.RoleRank[middleware.Role(roleStr)] < middleware.RoleRank[middleware.RoleMember] {
		return fmt.Errorf("rule creator no longer holds write permissions in rule scope")
	}
	return nil
}

func (s *service) performAction(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow, triggerData map[string]any) (map[string]any, error) {
	actionCfg := decodeJSONMap(rule.ActionConfig)
	if len(actionCfg) == 0 {
		return nil, fmt.Errorf("action configuration is required")
	}
	taskID, err := extractTaskUUID(triggerData)
	if err != nil {
		return nil, err
	}
	taskScope, err := s.repo.GetTaskScope(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("load task scope: %w", err)
	}
	if taskScope == nil {
		return nil, fmt.Errorf("task %s not found or project archived", taskID)
	}
	if err := validateRuleGovernsTask(rule, taskScope); err != nil {
		return nil, err
	}
	if err := s.verifyRuleCreatorAccess(ctx, rule); err != nil {
		return nil, err
	}

	switch rule.ActionType {
	case sqlc.ActionTypeASSIGNTASK:
		return s.execAssignTask(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeCHANGESTATUS:
		return s.execChangeStatus(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeADDLABEL:
		return s.execAddLabel(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeREMOVELABEL:
		return s.execRemoveLabel(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeMOVETOSPRINT:
		return s.execMoveToSprint(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeSENDNOTIFICATION:
		return s.execSendNotification(ctx, taskScope, triggerData, actionCfg)
	case sqlc.ActionTypeADDCOMMENT:
		return s.execAddComment(ctx, rule, taskScope, actionCfg)
	case sqlc.ActionTypeCHANGEPRIORITY:
		return s.execChangePriority(ctx, taskScope, actionCfg)
	case sqlc.ActionTypeSETDUEDATE:
		return s.execSetDueDate(ctx, taskScope, actionCfg)
	default:
		return nil, fmt.Errorf("unsupported action type: %s", rule.ActionType)
	}
}

func (s *service) execAssignTask(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	assigneeIDs := extractUUIDSlice(cfg, "assigneeId")
	if len(assigneeIDs) == 0 {
		assigneeIDs = extractUUIDSlice(cfg, "assigneeIds")
	}
	if len(assigneeIDs) > 0 {
		ineligible, err := s.repo.ValidateTaskParticipants(ctx, taskScope.ProjectID, assigneeIDs)
		if err != nil {
			return nil, fmt.Errorf("validate automation assignees: %w", err)
		}
		if ineligible {
			return nil, fmt.Errorf("automation assignee must be an active member of the project's organization, workspace, or project")
		}
	}
	if err := s.repo.ReplaceTaskAssignees(ctx, taskScope.ID, assigneeIDs); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		for _, aid := range assigneeIDs {
			s.emitter.EmitTaskAssigned(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"assigneeId": aid.String()})
		}
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "assigneeIds": uuidsToStrings(assigneeIDs)}, nil
}

func (s *service) execChangeStatus(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	statusID, err := extractConfigUUID(cfg, "statusId")
	if err != nil {
		return nil, err
	}
	validStatus, err := s.repo.ValidateTaskStatus(ctx, taskScope.ID, statusID)
	if err != nil {
		return nil, fmt.Errorf("validate automation status: %w", err)
	}
	if validStatus == nil {
		return nil, fmt.Errorf("status %s does not belong to task project workflow", statusID)
	}
	isDone := validStatus.Category == sqlc.StatusCategoryDONE
	updated, statusRow, err := s.repo.UpdateTaskStatus(ctx, taskScope.ID, statusID, isDone)
	if err != nil {
		return nil, err
	}
	if s.emitter != nil && updated != nil {
		s.emitter.EmitTaskStatusChanged(updated.ProjectID.String(), taskScope.ID.String(), map[string]any{
			"statusId": statusID.String(),
			"status":   statusRow,
		})
	}
	res := map[string]any{"success": true, "taskId": taskScope.ID.String(), "statusId": statusID.String()}
	if statusRow != nil {
		res["statusName"] = statusRow.Name
	}
	return res, nil
}

func (s *service) execAddLabel(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	labelID, err := extractConfigUUID(cfg, "labelId")
	if err != nil {
		return nil, err
	}
	valid, err := s.repo.ValidateTaskLabel(ctx, taskScope.ID, labelID)
	if err != nil {
		return nil, fmt.Errorf("validate automation label: %w", err)
	}
	if !valid {
		return nil, fmt.Errorf("label %s does not belong to task workspace or organization", labelID)
	}
	if err := s.repo.AddTaskLabel(ctx, taskScope.ID, labelID); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitTaskUpdated(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"labelAdded": labelID.String()})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "labelId": labelID.String()}, nil
}

func (s *service) execRemoveLabel(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	labelID, err := extractConfigUUID(cfg, "labelId")
	if err != nil {
		return nil, err
	}
	valid, err := s.repo.ValidateTaskLabel(ctx, taskScope.ID, labelID)
	if err != nil {
		return nil, fmt.Errorf("validate automation label removal: %w", err)
	}
	if !valid {
		return nil, fmt.Errorf("label %s does not belong to task workspace or organization", labelID)
	}
	if err := s.repo.RemoveTaskLabel(ctx, taskScope.ID, labelID); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitTaskUpdated(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"labelRemoved": labelID.String()})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "labelRemoved": labelID.String()}, nil
}

func (s *service) execMoveToSprint(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	sprintID, err := extractConfigUUID(cfg, "sprintId")
	if err != nil {
		return nil, err
	}
	valid, err := s.repo.ValidateSprint(ctx, taskScope.ID, sprintID)
	if err != nil {
		return nil, fmt.Errorf("validate automation sprint: %w", err)
	}
	if !valid {
		return nil, fmt.Errorf("sprint %s does not belong to task project or is archived", sprintID)
	}
	if err := s.repo.MoveTaskToSprint(ctx, taskScope.ID, sprintID); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitTaskUpdated(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"sprintId": sprintID.String()})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "sprintId": sprintID.String()}, nil
}

func (s *service) execSendNotification(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, triggerData, cfg map[string]any) (map[string]any, error) {
	userID, err := extractConfigUUID(cfg, "userId")
	if err != nil {
		return nil, err
	}
	eligible, err := s.repo.IsUserActiveMemberInProject(ctx, taskScope.ProjectID, userID)
	if err != nil {
		return nil, fmt.Errorf("validate automation notification recipient: %w", err)
	}
	if !eligible {
		return nil, fmt.Errorf("notification recipient %s does not belong to project tenant", userID)
	}
	msg, _ := cfg["message"].(string)
	if msg == "" {
		msg = "Automation rule triggered"
	}
	if s.notifier != nil {
		if nErr := s.notifier.CreateAutomationNotification(ctx, userID, "Automation Notification", msg); nErr != nil {
			s.log.Warn("Failed to persist automation notification", "error", nErr.Error())
		}
	}
	if s.emitter != nil {
		s.emitter.EmitNotification(userID.String(), map[string]any{
			"type":    "automation",
			"message": msg,
			"data":    triggerData,
		})
	}
	return map[string]any{"success": true, "userId": userID.String(), "message": msg}, nil
}

func (s *service) execAddComment(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	content, _ := cfg["content"].(string)
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("comment content is required")
	}
	if !rule.CreatedByID.Valid {
		return nil, fmt.Errorf("rule creator is required to post automation comment")
	}
	authorID := uuid.UUID(rule.CreatedByID.Bytes)
	cleanContent := sanitize.HTML(content)
	if strings.TrimSpace(cleanContent) == "" {
		return nil, fmt.Errorf("comment content is required")
	}
	comment, err := s.repo.AddTaskComment(ctx, taskScope.ID, authorID, cleanContent)
	if err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitCommentAdded(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{
			"commentId": comment.ID.String(),
			"content":   comment.Content,
		})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "commentId": comment.ID.String()}, nil
}

func (s *service) execChangePriority(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	prioRaw, _ := cfg["priority"].(string)
	prio := sqlc.TaskPriority(strings.ToUpper(strings.TrimSpace(prioRaw)))
	switch prio {
	case sqlc.TaskPriorityLOWEST, sqlc.TaskPriorityLOW, sqlc.TaskPriorityMEDIUM, sqlc.TaskPriorityHIGH, sqlc.TaskPriorityHIGHEST:
	default:
		return nil, fmt.Errorf("invalid priority %q", prioRaw)
	}
	if err := s.repo.UpdateTaskPriority(ctx, taskScope.ID, prio); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitTaskUpdated(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"priority": string(prio)})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "priority": string(prio)}, nil
}

func (s *service) execSetDueDate(ctx context.Context, taskScope *sqlc.GetTaskForAutomationActionRow, cfg map[string]any) (map[string]any, error) {
	rawDate, _ := cfg["dueDate"].(string)
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(rawDate))
	if err != nil {
		parsed, err = time.Parse("2006-01-02", strings.TrimSpace(rawDate))
		if err != nil {
			return nil, fmt.Errorf("invalid dueDate %q", rawDate)
		}
	}
	if err := s.repo.UpdateTaskDueDate(ctx, taskScope.ID, parsed); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		s.emitter.EmitTaskUpdated(taskScope.ProjectID.String(), taskScope.ID.String(), map[string]any{"dueDate": parsed.UTC()})
	}
	return map[string]any{"success": true, "taskId": taskScope.ID.String(), "dueDate": parsed.UTC()}, nil
}

func checkTriggerConfig(rule *sqlc.AutomationRule, data map[string]any) bool {
	cfg := decodeJSONMap(rule.TriggerConfig)
	if len(cfg) == 0 {
		return true
	}
	taskMap, _ := data["task"].(map[string]any)
	checks := [][2]string{
		{"taskType", "type"},
		{"priority", "priority"},
		{"projectId", "projectId"},
		{"assigneeId", "assigneeId"},
	}
	for _, pair := range checks {
		want, ok := cfg[pair[0]]
		if !ok || want == nil || want == "" {
			continue
		}
		if taskMap == nil || !reflect.DeepEqual(taskMap[pair[1]], want) {
			return false
		}
	}
	return true
}

func extractTaskUUID(data map[string]any) (uuid.UUID, error) {
	raw, _ := data["taskId"].(string)
	if raw == "" {
		return uuid.Nil, fmt.Errorf("taskId is required in trigger data")
	}
	return uuid.Parse(raw)
}

func extractConfigUUID(cfg map[string]any, key string) (uuid.UUID, error) {
	raw, _ := cfg[key].(string)
	if raw == "" {
		return uuid.Nil, fmt.Errorf("%s is required in action config", key)
	}
	return uuid.Parse(raw)
}

func extractUUIDSlice(cfg map[string]any, key string) []uuid.UUID {
	val, exists := cfg[key]
	if !exists || val == nil {
		return nil
	}
	switch v := val.(type) {
	case string:
		if id, err := uuid.Parse(v); err == nil {
			return []uuid.UUID{id}
		}
	case []string:
		return parseUUIDList(v)
	case []any:
		strs := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				strs = append(strs, s)
			}
		}
		return parseUUIDList(strs)
	}
	return nil
}

func parseUUIDList(items []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(items))
	for _, s := range items {
		if id, err := uuid.Parse(strings.TrimSpace(s)); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func isPermanentAutomationFailure(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	permanentPhrases := []string{
		"no valid tenant scope",
		"scope mismatch",
		"outside",
		"not allowed",
		"not found",
		"invalid",
		"is required",
		"is required to",
		"is required in",
		"unsupported automation action",
		"unsupported action type",
		"lacks permission",
		"no longer holds write permissions",
		"must be an active member",
		"does not belong to",
		"archived",
	}
	for _, phrase := range permanentPhrases {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	return false
}

func uuidsToStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}
