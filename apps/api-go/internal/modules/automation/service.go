package automation

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/queue"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// QueueEnqueuer abstracts background job enqueueing.
type QueueEnqueuer interface {
	Enqueue(ctx context.Context, queueName, taskType string, payload any) error
}

// KeyedQueueEnqueuer supports idempotency keys on enqueued background jobs.
type KeyedQueueEnqueuer interface {
	EnqueueWithKey(ctx context.Context, queueName, taskType, idempotencyKey string, payload any) error
}

// EventEmitter abstracts WebSocket broadcasts triggered by automation actions.
type EventEmitter interface {
	EmitTaskAssigned(projectID, taskID string, payload any)
	EmitTaskStatusChanged(projectID, taskID string, payload any)
	EmitTaskUpdated(projectID, taskID string, payload any)
	EmitCommentAdded(projectID, taskID string, payload any)
	EmitNotification(userID string, payload any)
}

// Notifier abstracts persisting notifications created by SEND_NOTIFICATION actions.
type Notifier interface {
	CreateAutomationNotification(ctx context.Context, userID uuid.UUID, title, message string) error
}

// Service exposes automation rule CRUD, execution stats, event dispatching, and worker execution.
type Service interface {
	Create(ctx context.Context, req CreateRuleRequest, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error)
	FindAll(ctx context.Context, orgID, workspaceID, projectID string, callerID uuid.UUID, isSuperAdmin bool) ([]RuleResponse, error)
	FindOne(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error)
	Update(ctx context.Context, id uuid.UUID, req UpdateRuleRequest, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error)
	ToggleStatus(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error)
	Remove(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) error
	GetExecutionStats(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleStatsResponse, error)
	GetControls(ctx context.Context, workspaceID uuid.UUID, callerID uuid.UUID, isSuperAdmin bool) (*AutomationControlsResponse, error)
	UpdateControls(ctx context.Context, req UpdateControlsRequest, callerID uuid.UUID, isSuperAdmin bool) (*AutomationControlsResponse, error)
	ListExecutions(ctx context.Context, q ExecutionHistoryQuery, callerID uuid.UUID, isSuperAdmin bool) (*PaginatedExecutionsResponse, error)

	HandleTaskCreated(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any, reporterID *uuid.UUID)
	HandleTaskUpdated(ctx context.Context, taskID, projectID uuid.UUID, updates map[string]any, userID uuid.UUID)
	HandleTaskStatusChanged(ctx context.Context, taskID, projectID uuid.UUID, statusChange map[string]any, userID uuid.UUID)
	HandleTaskAssigned(ctx context.Context, taskID, projectID uuid.UUID, assigneeID string, userID uuid.UUID)
	HandleSprintEvent(ctx context.Context, triggerType string, projectID uuid.UUID, sprintData map[string]any, userID uuid.UUID)
	HandleCommentAdded(ctx context.Context, taskID, projectID uuid.UUID, commentData map[string]any, userID uuid.UUID)
	HandleTaskDueSoon(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any)
	HandleTaskOverdue(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any)
	ExecuteJob(ctx context.Context, payload ExecutionJobPayload) error
}

type service struct {
	repo     Repository
	enqueuer QueueEnqueuer
	emitter  EventEmitter
	notifier Notifier
	log      *slog.Logger
}

// NewService constructs an automation service.
func NewService(repo Repository, enqueuer QueueEnqueuer, emitter EventEmitter, notifier Notifier, log *slog.Logger) Service {
	if log == nil {
		log = slog.Default()
	}
	return &service{
		repo:     repo,
		enqueuer: enqueuer,
		emitter:  emitter,
		notifier: notifier,
		log:      log,
	}
}

func (s *service) authorizeScope(ctx context.Context, projID, wsID, orgID *uuid.UUID, callerID uuid.UUID, isSuperAdmin bool, minRole middleware.Role, msg string) error {
	if isSuperAdmin {
		return nil
	}
	if callerID == uuid.Nil {
		return apperror.Unauthorized("Authentication required")
	}
	if (projID == nil || *projID == uuid.Nil) && (wsID == nil || *wsID == uuid.Nil) && (orgID == nil || *orgID == uuid.Nil) {
		return apperror.Forbidden(msg)
	}
	roleStr, err := s.repo.ResolveScopeRole(ctx, projID, wsID, orgID, callerID)
	if err != nil {
		return fmt.Errorf("resolve automation scope permissions: %w", err)
	}
	if middleware.RoleRank[middleware.Role(roleStr)] < middleware.RoleRank[minRole] {
		return apperror.Forbidden(msg)
	}
	return nil
}

func pgUUIDPtrVal(v pgtype.UUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	id := uuid.UUID(v.Bytes)
	return &id
}

func (s *service) resolveValidatedRuleScope(ctx context.Context, rawProj, rawWS, rawOrg pgtype.UUID) (pgtype.UUID, pgtype.UUID, pgtype.UUID, error) {
	if !rawProj.Valid && !rawWS.Valid && !rawOrg.Valid {
		return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.BadRequest("Automation rule must be scoped to a project, workspace, or organization")
	}
	if rawProj.Valid {
		hier, err := s.repo.GetProjectHierarchy(ctx, uuid.UUID(rawProj.Bytes))
		if err != nil {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("check project scope: %w", err)
		}
		if hier == nil {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.NotFound("Project not found")
		}
		if rawWS.Valid && uuid.UUID(rawWS.Bytes) != hier.WorkspaceID {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.BadRequest("projectId does not belong to workspaceId")
		}
		if rawOrg.Valid && uuid.UUID(rawOrg.Bytes) != hier.OrganizationID {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.BadRequest("projectId does not belong to organizationId")
		}
		return rawProj, pgtype.UUID{Bytes: hier.WorkspaceID, Valid: true}, pgtype.UUID{Bytes: hier.OrganizationID, Valid: true}, nil
	}
	if rawWS.Valid {
		hier, err := s.repo.GetWorkspaceHierarchy(ctx, uuid.UUID(rawWS.Bytes))
		if err != nil {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("check workspace scope: %w", err)
		}
		if hier == nil {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.NotFound("Workspace not found")
		}
		if rawOrg.Valid && uuid.UUID(rawOrg.Bytes) != hier.OrganizationID {
			return pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, apperror.BadRequest("workspaceId does not belong to organizationId")
		}
		return pgtype.UUID{}, rawWS, pgtype.UUID{Bytes: hier.OrganizationID, Valid: true}, nil
	}
	return pgtype.UUID{}, pgtype.UUID{}, rawOrg, nil
}

func (s *service) Create(ctx context.Context, req CreateRuleRequest, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error) {
	trig, ok := parseTriggerType(req.TriggerType)
	if !ok {
		return nil, apperror.BadRequest("Invalid triggerType")
	}
	act, ok := parseActionType(req.ActionType)
	if !ok {
		return nil, apperror.BadRequest("Invalid actionType")
	}
	status := sqlc.RuleStatusACTIVE
	if req.Status != nil && *req.Status != "" {
		parsedStatus, stOK := parseRuleStatus(*req.Status)
		if !stOK {
			return nil, apperror.BadRequest("Invalid rule status")
		}
		status = parsedStatus
	}

	orgUUID, err := parseOptionalPgUUID(req.OrganizationID, "organizationId")
	if err != nil {
		return nil, err
	}
	wsUUID, err := parseOptionalPgUUID(req.WorkspaceID, "workspaceId")
	if err != nil {
		return nil, err
	}
	projUUID, err := parseOptionalPgUUID(req.ProjectID, "projectId")
	if err != nil {
		return nil, err
	}

	projUUID, wsUUID, orgUUID, err = s.resolveValidatedRuleScope(ctx, projUUID, wsUUID, orgUUID)
	if err != nil {
		return nil, err
	}
	if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(projUUID), pgUUIDPtrVal(wsUUID), pgUUIDPtrVal(orgUUID), callerID, isSuperAdmin, middleware.RoleManager, "Insufficient permissions to create automation rules in this scope"); authErr != nil {
		return nil, authErr
	}

	trigJSON, err := encodeJSONBytes(req.TriggerConfig)
	if err != nil {
		return nil, apperror.BadRequest("Invalid triggerConfig JSON")
	}
	actJSON, err := encodeJSONBytes(req.ActionConfig)
	if err != nil {
		return nil, apperror.BadRequest("Invalid actionConfig JSON")
	}

	maxHourly := DefaultRuleMaxRunsPerHour
	if req.MaxRunsPerHour != nil && *req.MaxRunsPerHour > 0 {
		maxHourly = *req.MaxRunsPerHour
	}

	id, err := s.repo.CreateRule(ctx, sqlc.CreateAutomationRuleParams{
		ID:             uuid.New(),
		Name:           strings.TrimSpace(req.Name),
		Description:    toPgText(req.Description),
		Status:         status,
		TriggerType:    trig,
		TriggerConfig:  trigJSON,
		ActionType:     act,
		ActionConfig:   actJSON,
		OrganizationID: orgUUID,
		WorkspaceID:    wsUUID,
		ProjectID:      projUUID,
		MaxRunsPerHour: maxHourly,
		CreatedByID:    pgtype.UUID{Bytes: callerID, Valid: callerID != uuid.Nil},
	})
	if err != nil {
		return nil, err
	}
	return s.FindOne(ctx, id, callerID, isSuperAdmin)
}

func (s *service) FindAll(ctx context.Context, orgID, workspaceID, projectID string, callerID uuid.UUID, isSuperAdmin bool) ([]RuleResponse, error) {
	var projFilter, wsFilter, orgFilter pgtype.UUID
	switch {
	case projectID != "":
		parsed, err := uuid.Parse(projectID)
		if err != nil {
			return nil, apperror.BadRequest("projectId must be a valid UUID")
		}
		projFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	case workspaceID != "":
		parsed, err := uuid.Parse(workspaceID)
		if err != nil {
			return nil, apperror.BadRequest("workspaceId must be a valid UUID")
		}
		wsFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	case orgID != "":
		parsed, err := uuid.Parse(orgID)
		if err != nil {
			return nil, apperror.BadRequest("organizationId must be a valid UUID")
		}
		orgFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	}

	if !projFilter.Valid && !wsFilter.Valid && !orgFilter.Valid {
		if !isSuperAdmin {
			rows, err := s.repo.ListAccessibleRules(ctx, callerID)
			if err != nil {
				return nil, fmt.Errorf("list accessible automation rules: %w", err)
			}
			out := make([]RuleResponse, 0, len(rows))
			for i := range rows {
				r := sqlc.ListAutomationRulesFilteredRow(rows[i])
				out = append(out, mapListRow(&r))
			}
			return out, nil
		}
	} else {
		if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(projFilter), pgUUIDPtrVal(wsFilter), pgUUIDPtrVal(orgFilter), callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view automation rules in this scope"); authErr != nil {
			return nil, authErr
		}
	}

	rows, err := s.repo.ListRules(ctx, projFilter, wsFilter, orgFilter)
	if err != nil {
		return nil, fmt.Errorf("list automation rules: %w", err)
	}
	out := make([]RuleResponse, 0, len(rows))
	for i := range rows {
		out = append(out, mapListRow(&rows[i]))
	}
	return out, nil
}

func (s *service) FindOne(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error) {
	detail, err := s.repo.GetRuleDetailByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation rule: %w", err)
	}
	if detail == nil {
		return nil, apperror.NotFound("Automation rule not found")
	}
	if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(detail.ProjectID), pgUUIDPtrVal(detail.WorkspaceID), pgUUIDPtrVal(detail.OrganizationID), callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view this automation rule"); authErr != nil {
		return nil, authErr
	}

	execRows, execErr := s.repo.ListRuleExecutions(ctx, id, 10)
	if execErr != nil {
		return nil, fmt.Errorf("list rule executions: %w", execErr)
	}
	resp := mapDetailRow(detail, execRows)
	return &resp, nil
}

func (s *service) Update(ctx context.Context, id uuid.UUID, req UpdateRuleRequest, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error) {
	detail, err := s.repo.GetRuleDetailByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation rule: %w", err)
	}
	if detail == nil {
		return nil, apperror.NotFound("Automation rule not found")
	}
	if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(detail.ProjectID), pgUUIDPtrVal(detail.WorkspaceID), pgUUIDPtrVal(detail.OrganizationID), callerID, isSuperAdmin, middleware.RoleManager, "Insufficient permissions to update this automation rule"); authErr != nil {
		return nil, authErr
	}

	params := sqlc.UpdateAutomationRuleByIDParams{
		ID:          id,
		Name:        toPgText(req.Name),
		Description: toPgText(req.Description),
	}
	if req.Status != nil {
		st, ok := parseRuleStatus(*req.Status)
		if !ok {
			return nil, apperror.BadRequest("Invalid rule status")
		}
		params.Status = sqlc.NullRuleStatus{RuleStatus: st, Valid: true}
	}
	if req.TriggerType != nil {
		trig, ok := parseTriggerType(*req.TriggerType)
		if !ok {
			return nil, apperror.BadRequest("Invalid triggerType")
		}
		params.TriggerType = sqlc.NullTriggerType{TriggerType: trig, Valid: true}
	}
	if req.ActionType != nil {
		act, ok := parseActionType(*req.ActionType)
		if !ok {
			return nil, apperror.BadRequest("Invalid actionType")
		}
		params.ActionType = sqlc.NullActionType{ActionType: act, Valid: true}
	}
	if req.TriggerConfig != nil {
		b, err := encodeJSONBytes(req.TriggerConfig)
		if err != nil {
			return nil, apperror.BadRequest("Invalid triggerConfig JSON")
		}
		params.TriggerConfig = b
	}
	if req.ActionConfig != nil {
		b, err := encodeJSONBytes(req.ActionConfig)
		if err != nil {
			return nil, apperror.BadRequest("Invalid actionConfig JSON")
		}
		params.ActionConfig = b
	}
	if req.MaxRunsPerHour != nil && *req.MaxRunsPerHour > 0 {
		params.MaxRunsPerHour = pgtype.Int4{Int32: *req.MaxRunsPerHour, Valid: true}
	}

	affected, err := s.repo.UpdateRule(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("update automation rule: %w", err)
	}
	if affected == 0 {
		return nil, apperror.NotFound("Automation rule not found")
	}
	return s.FindOne(ctx, id, callerID, isSuperAdmin)
}

func (s *service) ToggleStatus(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleResponse, error) {
	detail, err := s.repo.GetRuleDetailByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation rule: %w", err)
	}
	if detail == nil {
		return nil, apperror.NotFound("Automation rule not found")
	}
	if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(detail.ProjectID), pgUUIDPtrVal(detail.WorkspaceID), pgUUIDPtrVal(detail.OrganizationID), callerID, isSuperAdmin, middleware.RoleManager, "Insufficient permissions to toggle this automation rule"); authErr != nil {
		return nil, authErr
	}
	toggled, err := s.repo.ToggleRuleStatus(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("toggle automation rule: %w", err)
	}
	if toggled == nil {
		return nil, apperror.NotFound("Automation rule not found")
	}
	return s.FindOne(ctx, id, callerID, isSuperAdmin)
}

func (s *service) Remove(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) error {
	detail, err := s.repo.GetRuleDetailByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get automation rule: %w", err)
	}
	if detail == nil {
		return apperror.NotFound("Automation rule not found")
	}
	if authErr := s.authorizeScope(ctx, pgUUIDPtrVal(detail.ProjectID), pgUUIDPtrVal(detail.WorkspaceID), pgUUIDPtrVal(detail.OrganizationID), callerID, isSuperAdmin, middleware.RoleManager, "Insufficient permissions to delete this automation rule"); authErr != nil {
		return authErr
	}
	affected, err := s.repo.DeleteRule(ctx, id)
	if err != nil {
		return fmt.Errorf("delete automation rule: %w", err)
	}
	if affected == 0 {
		return apperror.NotFound("Automation rule not found")
	}
	return nil
}

func (s *service) GetExecutionStats(ctx context.Context, id, callerID uuid.UUID, isSuperAdmin bool) (*RuleStatsResponse, error) {
	rule, err := s.FindOne(ctx, id, callerID, isSuperAdmin)
	if err != nil {
		return nil, err
	}
	stats, err := s.repo.GetRuleStats(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation stats: %w", err)
	}
	failureCount := stats.TotalExecutions - stats.SuccessCount
	var successRate float64
	if stats.TotalExecutions > 0 {
		successRate = float64(stats.SuccessCount) * 100.0 / float64(stats.TotalExecutions)
	}
	return &RuleStatsResponse{
		RuleID:           rule.ID,
		RuleName:         rule.Name,
		TotalExecutions:  stats.TotalExecutions,
		SuccessCount:     stats.SuccessCount,
		FailureCount:     failureCount,
		SuccessRate:      successRate,
		AvgExecutionTime: stats.AvgExecutionTime,
		LastExecuted:     rule.LastExecuted,
	}, nil
}

func (s *service) HandleTaskCreated(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any, reporterID *uuid.UUID) {
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKCREATED, &projectID, map[string]any{
		"taskId": taskID.String(),
		"task":   taskData,
	}, reporterID)
}

func (s *service) HandleTaskUpdated(ctx context.Context, taskID, projectID uuid.UUID, updates map[string]any, userID uuid.UUID) {
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKUPDATED, &projectID, map[string]any{
		"taskId":  taskID.String(),
		"updates": updates,
	}, &userID)
}

func (s *service) HandleTaskStatusChanged(ctx context.Context, taskID, projectID uuid.UUID, statusChange map[string]any, userID uuid.UUID) {
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKSTATUSCHANGED, &projectID, map[string]any{
		"taskId":       taskID.String(),
		"statusChange": statusChange,
	}, &userID)
}

func (s *service) HandleTaskAssigned(ctx context.Context, taskID, projectID uuid.UUID, assigneeID string, userID uuid.UUID) {
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKASSIGNED, &projectID, map[string]any{
		"taskId":     taskID.String(),
		"assigneeId": assigneeID,
	}, &userID)
}

func (s *service) HandleSprintEvent(ctx context.Context, triggerType string, projectID uuid.UUID, sprintData map[string]any, userID uuid.UUID) {
	trig, ok := parseTriggerType(triggerType)
	if !ok {
		return
	}
	s.dispatchTrigger(ctx, trig, &projectID, map[string]any{
		"projectId": projectID.String(),
		"sprint":    sprintData,
	}, &userID)
}

func (s *service) HandleCommentAdded(ctx context.Context, taskID, projectID uuid.UUID, commentData map[string]any, userID uuid.UUID) {
	s.dispatchTrigger(ctx, sqlc.TriggerTypeCOMMENTADDED, &projectID, map[string]any{
		"taskId":    taskID.String(),
		"projectId": projectID.String(),
		"comment":   commentData,
	}, &userID)
}

func (s *service) HandleTaskDueSoon(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any) {
	payload := map[string]any{"taskId": taskID.String(), "projectId": projectID.String()}
	for k, v := range taskData {
		payload[k] = v
	}
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKDUEDATEAPPROACHING, &projectID, payload, nil)
}

func (s *service) HandleTaskOverdue(ctx context.Context, taskID, projectID uuid.UUID, taskData map[string]any) {
	payload := map[string]any{"taskId": taskID.String(), "projectId": projectID.String()}
	for k, v := range taskData {
		payload[k] = v
	}
	s.dispatchTrigger(ctx, sqlc.TriggerTypeTASKOVERDUE, &projectID, payload, nil)
}

func (s *service) dispatchTrigger(ctx context.Context, trig sqlc.TriggerType, projectID *uuid.UUID, triggerData map[string]any, actorID *uuid.UUID) {
	depth := TriggerDepth(ctx)
	if depth >= MaxTriggerDepth {
		s.log.Warn("Skipping automation trigger because recursion depth reached max", slog.String("trigger", string(trig)), slog.Int("depth", depth))
		return
	}
	if s.enqueuer == nil || projectID == nil || *projectID == uuid.Nil {
		return
	}
	hier, err := s.repo.GetProjectHierarchy(ctx, *projectID)
	if err != nil || hier == nil {
		return
	}
	paused, pErr := s.repo.IsWorkspacePaused(ctx, hier.WorkspaceID)
	if pErr != nil {
		s.log.Warn("Failed checking workspace automation pause state", slog.String("workspaceId", hier.WorkspaceID.String()), slog.String("error", pErr.Error()))
	} else if paused {
		return
	}
	projFilter := pgtype.UUID{Bytes: hier.ID, Valid: true}
	wsFilter := pgtype.UUID{Bytes: hier.WorkspaceID, Valid: true}
	orgFilter := pgtype.UUID{Bytes: hier.OrganizationID, Valid: true}
	rules, err := s.repo.ListActiveRulesByTrigger(ctx, trig, projFilter, wsFilter, orgFilter)
	if err != nil {
		s.log.Warn("Failed to query active automation rules", slog.String("trigger", string(trig)), slog.String("error", err.Error()))
		return
	}
	for i := range rules {
		rule := rules[i]
		if !checkTriggerConfig(&rule, triggerData) {
			continue
		}
		execKey := "auto-" + rule.ID.String() + "-" + uuid.NewString()
		payload := ExecutionJobPayload{
			ExecutionKey:  execKey,
			RuleID:        rule.ID,
			TriggerType:   string(trig),
			TriggerData:   triggerData,
			TriggeredByID: actorID,
			Depth:         depth,
		}
		var enqErr error
		if keyed, ok := s.enqueuer.(KeyedQueueEnqueuer); ok {
			enqErr = keyed.EnqueueWithKey(ctx, queue.QueueAutomation, queue.TaskExecuteAutomationRule, execKey, payload)
		} else {
			enqErr = s.enqueuer.Enqueue(ctx, queue.QueueAutomation, queue.TaskExecuteAutomationRule, payload)
		}
		if enqErr != nil {
			s.log.Warn("Failed to enqueue automation rule execution", slog.String("ruleId", rule.ID.String()), slog.String("error", enqErr.Error()))
		}
	}
}

func parseTriggerType(raw string) (sqlc.TriggerType, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	switch normalized {
	case "STATUS_CHANGED":
		return sqlc.TriggerTypeTASKSTATUSCHANGED, true
	case "ASSIGNEE_CHANGED":
		return sqlc.TriggerTypeTASKASSIGNED, true
	case "DUE_DATE_APPROACHING":
		return sqlc.TriggerTypeTASKDUEDATEAPPROACHING, true
	case "PRIORITY_CHANGED":
		return sqlc.TriggerTypeTASKUPDATED, true
	}
	val := sqlc.TriggerType(normalized)
	switch val {
	case sqlc.TriggerTypeTASKCREATED,
		sqlc.TriggerTypeTASKUPDATED,
		sqlc.TriggerTypeTASKSTATUSCHANGED,
		sqlc.TriggerTypeTASKASSIGNED,
		sqlc.TriggerTypeTASKDUEDATEAPPROACHING,
		sqlc.TriggerTypeTASKOVERDUE,
		sqlc.TriggerTypeSPRINTSTARTED,
		sqlc.TriggerTypeSPRINTCOMPLETED,
		sqlc.TriggerTypePROJECTCREATED,
		sqlc.TriggerTypeCOMMENTADDED:
		return val, true
	default:
		return "", false
	}
}

func parseActionType(raw string) (sqlc.ActionType, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	switch normalized {
	case "UPDATE_STATUS":
		return sqlc.ActionTypeCHANGESTATUS, true
	case "ASSIGN_USER":
		return sqlc.ActionTypeASSIGNTASK, true
	}
	val := sqlc.ActionType(normalized)
	switch val {
	case sqlc.ActionTypeASSIGNTASK,
		sqlc.ActionTypeCHANGESTATUS,
		sqlc.ActionTypeADDLABEL,
		sqlc.ActionTypeREMOVELABEL,
		sqlc.ActionTypeSETDUEDATE,
		sqlc.ActionTypeSENDNOTIFICATION,
		sqlc.ActionTypeSENDEMAIL,
		sqlc.ActionTypeADDCOMMENT,
		sqlc.ActionTypeMOVETOSPRINT,
		sqlc.ActionTypeCHANGEPRIORITY:
		return val, true
	default:
		return "", false
	}
}

func parseRuleStatus(raw string) (sqlc.RuleStatus, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	if normalized == "PAUSED" {
		return sqlc.RuleStatusINACTIVE, true
	}
	val := sqlc.RuleStatus(normalized)
	switch val {
	case sqlc.RuleStatusACTIVE, sqlc.RuleStatusINACTIVE, sqlc.RuleStatusDRAFT:
		return val, true
	default:
		return "", false
	}
}

func parseOptionalPgUUID(raw *string, fieldName string) (pgtype.UUID, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return pgtype.UUID{}, nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return pgtype.UUID{}, apperror.BadRequest(fieldName + " must be a valid UUID")
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func toPgText(raw *string) pgtype.Text {
	if raw == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *raw, Valid: true}
}

func safeInt32Duration(ms int64) int32 {
	if ms < 0 {
		return 0
	}
	if ms > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(ms)
}
