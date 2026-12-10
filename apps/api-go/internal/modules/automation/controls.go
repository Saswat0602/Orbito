package automation

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/queue"
	"github.com/orbito/api-go/internal/shared/apperror"
)

const (
	// DefaultWorkspaceRunsPerMin caps automation executions per workspace per minute.
	DefaultWorkspaceRunsPerMin int32 = 60
	// DefaultRuleMaxRunsPerHour sets default hourly execution limit per rule.
	DefaultRuleMaxRunsPerHour int32 = 60
	// MaxTriggerDepth stops infinite automation trigger loops after 3 hops.
	MaxTriggerDepth = 3
	// CircuitBreakerThreshold auto-pauses an automation rule after 5 consecutive failures.
	CircuitBreakerThreshold int32 = 5
)

type triggerDepthKey struct{}

// WithTriggerDepth attaches automation recursion depth to the context.
func WithTriggerDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, triggerDepthKey{}, depth)
}

// TriggerDepth returns the current automation recursion depth (default 0).
func TriggerDepth(ctx context.Context) int {
	if ctx == nil {
		return 0
	}
	if d, ok := ctx.Value(triggerDepthKey{}).(int); ok && d > 0 {
		return d
	}
	return 0
}

// GetControls returns the workspace automation pause state and active safety thresholds.
func (s *service) GetControls(ctx context.Context, workspaceID uuid.UUID, callerID uuid.UUID, isSuperAdmin bool) (*AutomationControlsResponse, error) {
	if err := s.authorizeScope(ctx, nil, &workspaceID, nil, callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view workspace automation controls"); err != nil {
		return nil, err
	}
	row, err := s.repo.GetWorkspaceControls(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("load workspace automation controls: %w", err)
	}
	if row == nil {
		return nil, apperror.NotFound("Workspace not found")
	}
	return &AutomationControlsResponse{
		WorkspaceID:             workspaceID,
		AutomationsPaused:       row.AutomationsPaused,
		WorkspaceRateLimitPerMn: DefaultWorkspaceRunsPerMin,
		DefaultMaxRunsPerHour:   DefaultRuleMaxRunsPerHour,
		MaxTriggerDepth:         MaxTriggerDepth,
		CircuitBreakerFailures:  CircuitBreakerThreshold,
	}, nil
}

// UpdateControls allows workspace Managers, Owners, and Super Admins to pause or resume automations.
func (s *service) UpdateControls(ctx context.Context, req UpdateControlsRequest, callerID uuid.UUID, isSuperAdmin bool) (*AutomationControlsResponse, error) {
	wsID, err := uuid.Parse(strings.TrimSpace(req.WorkspaceID))
	if err != nil {
		return nil, apperror.BadRequest("workspaceId must be a valid UUID")
	}
	if err := s.authorizeScope(ctx, nil, &wsID, nil, callerID, isSuperAdmin, middleware.RoleManager, "Insufficient permissions to manage workspace automation controls"); err != nil {
		return nil, err
	}
	paused, err := s.repo.SetWorkspacePaused(ctx, wsID, req.AutomationsPaused)
	if err != nil {
		return nil, fmt.Errorf("update workspace automation controls: %w", err)
	}
	return &AutomationControlsResponse{
		WorkspaceID:             wsID,
		AutomationsPaused:       paused,
		WorkspaceRateLimitPerMn: DefaultWorkspaceRunsPerMin,
		DefaultMaxRunsPerHour:   DefaultRuleMaxRunsPerHour,
		MaxTriggerDepth:         MaxTriggerDepth,
		CircuitBreakerFailures:  CircuitBreakerThreshold,
	}, nil
}

// ListExecutions returns paginated run history scoped cleanly to the caller's authorized rule, project, or workspace.
func (s *service) ListExecutions(ctx context.Context, q ExecutionHistoryQuery, callerID uuid.UUID, isSuperAdmin bool) (*PaginatedExecutionsResponse, error) {
	var ruleFilter, wsFilter, projFilter pgtype.UUID
	switch {
	case strings.TrimSpace(q.RuleID) != "":
		parsed, err := uuid.Parse(strings.TrimSpace(q.RuleID))
		if err != nil {
			return nil, apperror.BadRequest("ruleId must be a valid UUID")
		}
		detail, err := s.repo.GetRuleDetailByID(ctx, parsed)
		if err != nil {
			return nil, fmt.Errorf("get automation rule: %w", err)
		}
		if detail == nil {
			return nil, apperror.NotFound("Automation rule not found")
		}
		if err := s.authorizeScope(ctx, pgUUIDPtrVal(detail.ProjectID), pgUUIDPtrVal(detail.WorkspaceID), pgUUIDPtrVal(detail.OrganizationID), callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view this rule execution history"); err != nil {
			return nil, err
		}
		ruleFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	case strings.TrimSpace(q.ProjectID) != "":
		parsed, err := uuid.Parse(strings.TrimSpace(q.ProjectID))
		if err != nil {
			return nil, apperror.BadRequest("projectId must be a valid UUID")
		}
		if err := s.authorizeScope(ctx, &parsed, nil, nil, callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view project execution history"); err != nil {
			return nil, err
		}
		projFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	case strings.TrimSpace(q.WorkspaceID) != "":
		parsed, err := uuid.Parse(strings.TrimSpace(q.WorkspaceID))
		if err != nil {
			return nil, apperror.BadRequest("workspaceId must be a valid UUID")
		}
		if err := s.authorizeScope(ctx, nil, &parsed, nil, callerID, isSuperAdmin, middleware.RoleViewer, "You do not have permission to view workspace execution history"); err != nil {
			return nil, err
		}
		wsFilter = pgtype.UUID{Bytes: parsed, Valid: true}
	default:
		if !isSuperAdmin {
			return nil, apperror.BadRequest("workspaceId, projectId, or ruleId is required")
		}
	}

	page := q.Page
	if page < 1 {
		page = 1
	}
	limit := q.Limit
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	var successFilter pgtype.Bool
	if q.Success != nil {
		successFilter = pgtype.Bool{Bool: *q.Success, Valid: true}
	}

	rows, total, err := s.repo.ListExecutionsFiltered(ctx, sqlc.ListRuleExecutionsFilteredParams{
		RuleID:      ruleFilter,
		WorkspaceID: wsFilter,
		ProjectID:   projFilter,
		Success:     successFilter,
		Offs:        int32(offset),
		Lim:         int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list rule executions: %w", err)
	}
	items := make([]ExecutionHistoryItem, 0, len(rows))
	for i := range rows {
		items = append(items, mapFilteredExecutionRow(&rows[i]))
	}
	return &PaginatedExecutionsResponse{
		Items: items,
		Total: total,
		Page:  page,
		Limit: limit,
	}, nil
}

func (s *service) resolveWorkspaceIDForRule(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow) *uuid.UUID {
	if rule == nil {
		return nil
	}
	if rule.WorkspaceID.Valid {
		id := uuid.UUID(rule.WorkspaceID.Bytes)
		return &id
	}
	if rule.ProjectID.Valid {
		hier, err := s.repo.GetProjectHierarchy(ctx, uuid.UUID(rule.ProjectID.Bytes))
		if err == nil && hier != nil {
			return &hier.WorkspaceID
		}
	}
	return nil
}

func (s *service) enforceExecutionSafety(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow, payload ExecutionJobPayload) error {
	if payload.Depth >= MaxTriggerDepth {
		return queue.Permanent(fmt.Errorf("automation recursion depth %d reached max limit %d", payload.Depth, MaxTriggerDepth))
	}
	now := time.Now().UTC()

	if wsID := s.resolveWorkspaceIDForRule(ctx, rule); wsID != nil {
		wsCount, err := s.repo.CountWorkspaceExecutionsSince(ctx, *wsID, now.Add(-1*time.Minute))
		if err != nil {
			s.log.Warn("failed checking workspace automation rate limit", slog.String("error", err.Error()))
		} else if wsCount >= int64(DefaultWorkspaceRunsPerMin) {
			return queue.Permanent(fmt.Errorf("workspace automation rate limit exceeded (%d/min)", DefaultWorkspaceRunsPerMin))
		}
	}

	hourlyLimit := rule.MaxRunsPerHour
	if hourlyLimit <= 0 {
		hourlyLimit = DefaultRuleMaxRunsPerHour
	}
	ruleCount, err := s.repo.CountRuleExecutionsSince(ctx, rule.ID, now.Add(-1*time.Hour))
	if err != nil {
		s.log.Warn("failed checking rule hourly limit", slog.String("error", err.Error()))
	} else if ruleCount >= int64(hourlyLimit) {
		return queue.Permanent(fmt.Errorf("rule hourly execution limit exceeded (%d/hr)", hourlyLimit))
	}
	return nil
}

func (s *service) recordFailedExecution(ctx context.Context, rule *sqlc.GetAutomationRuleDetailByIDRow, elapsed int32, triggerJSON []byte, trigBy, createdBy pgtype.UUID, errMsg string, countForBreaker bool) {
	if err := s.repo.CreateExecutionRecord(ctx, sqlc.CreateRuleExecutionRecordParams{
		ID:            uuid.New(),
		Success:       false,
		ErrorMessage:  pgtype.Text{String: errMsg, Valid: true},
		ExecutionTime: elapsed,
		TriggerData:   triggerJSON,
		ActionResult:  nil,
		RuleID:        rule.ID,
		TriggeredByID: trigBy,
		CreatedByID:   createdBy,
	}); err != nil {
		s.log.Warn("Failed to record failed automation execution", slog.String("error", err.Error()))
	}
	if !countForBreaker {
		return
	}
	reason := fmt.Sprintf("Automatically paused after %d consecutive failures: %s", CircuitBreakerThreshold, errMsg)
	if len(reason) > 280 {
		reason = reason[:277] + "..."
	}
	res, err := s.repo.RecordRuleFailureAndMaybePause(ctx, rule.ID, CircuitBreakerThreshold, reason)
	if err != nil || res == nil {
		return
	}
	if res.Status == sqlc.RuleStatusINACTIVE && res.ConsecutiveFailures >= CircuitBreakerThreshold && s.notifier != nil && rule.CreatedByID.Valid {
		creatorID := uuid.UUID(rule.CreatedByID.Bytes)
		_ = s.notifier.CreateAutomationNotification(
			ctx,
			creatorID,
			"Automation Rule Auto-Paused",
			fmt.Sprintf("Rule %q was paused after %d consecutive failures: %s", rule.Name, res.ConsecutiveFailures, errMsg),
		)
	}
}

