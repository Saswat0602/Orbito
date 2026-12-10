package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubNotif struct {
	count int
	last  string
}

func (n *stubNotif) CreateAutomationNotification(_ context.Context, _ uuid.UUID, title, msg string) error {
	n.count++
	n.last = title + ": " + msg
	return nil
}

func TestAutomationControlsPauseLimitsDepthCircuitBreakerAndHistory(t *testing.T) {
	mgrID := uuid.New()
	viewerID := uuid.New()
	outsiderID := uuid.New()
	wsID := uuid.New()
	orgID := uuid.New()
	projID := uuid.New()
	taskID := uuid.New()
	statusID := uuid.New()
	badStatusID := uuid.New()

	repo := &stubRepo{
		rules: make(map[uuid.UUID]sqlc.GetAutomationRuleDetailByIDRow),
		rolesByUser: map[uuid.UUID]string{
			mgrID:      "MANAGER",
			viewerID:   "VIEWER",
			outsiderID: "",
		},
		projHierarchy: map[uuid.UUID]sqlc.GetProjectHierarchyForAutomationRow{
			projID: {ID: projID, WorkspaceID: wsID, OrganizationID: orgID},
		},
		tasks: map[uuid.UUID]sqlc.GetTaskForAutomationActionRow{
			taskID: {ID: taskID, ProjectID: projID, WorkspaceID: wsID, OrganizationID: orgID},
		},
		validStatuses: map[uuid.UUID]sqlc.ValidateTaskStatusForAutomationRow{
			statusID: {ID: statusID, Name: "Done", Category: sqlc.StatusCategoryDONE},
		},
		wsPaused:      make(map[uuid.UUID]bool),
		wsExecCount:   make(map[uuid.UUID]int64),
		ruleExecCount: make(map[uuid.UUID]int64),
	}
	enq := &stubEnqueuer{}
	notif := &stubNotif{}
	svc := NewService(repo, enq, nil, notif, nil)

	projStr := projID.String()
	limit := int32(2)
	rule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:           "Bounded Rule",
		TriggerType:    "STATUS_CHANGED", // alias normalization verified too
		ActionType:     "UPDATE_STATUS",
		ActionConfig:   map[string]any{"statusId": statusID.String()},
		ProjectID:      &projStr,
		MaxRunsPerHour: &limit,
	}, mgrID, false)
	require.NoError(t, err)
	assert.Equal(t, int32(2), rule.MaxRunsPerHour)
	assert.Equal(t, string(sqlc.TriggerTypeTASKSTATUSCHANGED), rule.TriggerType)
	assert.Equal(t, string(sqlc.ActionTypeCHANGESTATUS), rule.ActionType)

	// 1. Workspace pause blocks dispatch & worker execution.
	_, err = svc.UpdateControls(context.Background(), UpdateControlsRequest{
		WorkspaceID:       wsID.String(),
		AutomationsPaused: true,
	}, viewerID, false)
	require.Error(t, err, "VIEWER cannot toggle workspace automation pause")

	ctrl, err := svc.UpdateControls(context.Background(), UpdateControlsRequest{
		WorkspaceID:       wsID.String(),
		AutomationsPaused: true,
	}, mgrID, false)
	require.NoError(t, err)
	assert.True(t, ctrl.AutomationsPaused)

	svc.HandleTaskStatusChanged(context.Background(), taskID, projID, map[string]any{"to": "Done"}, mgrID)
	assert.Empty(t, enq.payloads, "Paused workspace must not dispatch automation triggers")

	// Unpause resumes dispatch cleanly.
	_, err = svc.UpdateControls(context.Background(), UpdateControlsRequest{
		WorkspaceID:       wsID.String(),
		AutomationsPaused: false,
	}, mgrID, false)
	require.NoError(t, err)

	// 2. Recursion max depth stops chain at 3.
	svc.HandleTaskStatusChanged(WithTriggerDepth(context.Background(), MaxTriggerDepth), taskID, projID, map[string]any{}, mgrID)
	assert.Empty(t, enq.payloads, "Depth >= 3 must abort trigger loop")

	depthErr := svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      rule.ID,
		Depth:       MaxTriggerDepth,
		TriggerData: map[string]any{"taskId": taskID.String()},
	})
	require.Error(t, depthErr)
	assert.True(t, errors.Is(depthErr, asynq.SkipRetry))

	// 3. Per-rule hourly limit & workspace minute rate limit both reject cleanly with SkipRetry and do NOT trip circuit breaker.
	repo.ruleExecCount[rule.ID] = 2
	limitErr := svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      rule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	})
	require.Error(t, limitErr)
	assert.True(t, errors.Is(limitErr, asynq.SkipRetry))
	assert.Equal(t, int32(0), repo.rules[rule.ID].ConsecutiveFailures)

	repo.ruleExecCount[rule.ID] = 0
	repo.wsExecCount[wsID] = int64(DefaultWorkspaceRunsPerMin)
	wsLimitErr := svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      rule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	})
	require.Error(t, wsLimitErr)
	assert.True(t, errors.Is(wsLimitErr, asynq.SkipRetry))
	repo.wsExecCount[wsID] = 0

	// 4. Circuit breaker auto-pauses a rule after 5 consecutive failures and notifies creator.
	brokenRule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:         "Failing Rule",
		TriggerType:  string(sqlc.TriggerTypeTASKCREATED),
		ActionType:   string(sqlc.ActionTypeCHANGESTATUS),
		ActionConfig: map[string]any{"statusId": badStatusID.String()},
		ProjectID:    &projStr,
	}, mgrID, false)
	require.NoError(t, err)

	for i := 0; i < int(CircuitBreakerThreshold); i++ {
		_ = svc.ExecuteJob(context.Background(), ExecutionJobPayload{
			RuleID:      brokenRule.ID,
			TriggerData: map[string]any{"taskId": taskID.String()},
		})
	}
	updatedBroken := repo.rules[brokenRule.ID]
	assert.Equal(t, sqlc.RuleStatusINACTIVE, updatedBroken.Status)
	assert.Equal(t, CircuitBreakerThreshold, updatedBroken.ConsecutiveFailures)
	assert.Contains(t, updatedBroken.PausedReason.String, "5 consecutive failures")
	assert.Equal(t, 1, notif.count)

	// 5. Run history endpoints respect RBAC and filters.
	repo.filteredExecRows = []sqlc.ListRuleExecutionsFilteredRow{
		{
			ID: uuid.New(), RuleID: rule.ID, RuleName: rule.Name,
			TriggerType: "TASK_STATUS_CHANGED", ActionType: "CHANGE_STATUS",
			Success: false, ErrorMessage: pgtype.Text{String: "rate limit", Valid: true},
			ExecutionTime: 12, CreatedAt: pgtype.Timestamp{Time: time.Now().UTC(), Valid: true},
		},
		{
			ID: uuid.New(), RuleID: brokenRule.ID, RuleName: brokenRule.Name,
			TriggerType: "TASK_CREATED", ActionType: "CHANGE_STATUS",
			Success: true, ExecutionTime: 8, CreatedAt: pgtype.Timestamp{Time: time.Now().UTC(), Valid: true},
		},
	}

	h := NewHandler(svc)
	r := chi.NewRouter()
	MountRoutes(r, h, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			uid := req.Header.Get("X-User-ID")
			next.ServeHTTP(w, req.WithContext(ctxhelper.WithUserID(req.Context(), uid)))
		})
	})

	outsiderReq := httptest.NewRequest(http.MethodGet, "/automation/executions?workspaceId="+wsID.String(), nil)
	outsiderReq.Header.Set("X-User-ID", outsiderID.String())
	outsiderRec := httptest.NewRecorder()
	r.ServeHTTP(outsiderRec, outsiderReq)
	assert.Equal(t, http.StatusForbidden, outsiderRec.Code)

	histReq := httptest.NewRequest(http.MethodGet, "/automation/executions?workspaceId="+wsID.String()+"&success=false", nil)
	histReq.Header.Set("X-User-ID", viewerID.String())
	histRec := httptest.NewRecorder()
	r.ServeHTTP(histRec, histReq)
	require.Equal(t, http.StatusOK, histRec.Code)
	var histResp PaginatedExecutionsResponse
	require.NoError(t, json.Unmarshal(histRec.Body.Bytes(), &histResp))
	assert.Equal(t, int64(1), histResp.Total)
	assert.Len(t, histResp.Items, 1)
	assert.False(t, histResp.Items[0].Success)

	// Toggle pause via PATCH /automation/controls
	patchBody, _ := json.Marshal(UpdateControlsRequest{WorkspaceID: wsID.String(), AutomationsPaused: true})
	patchReq := httptest.NewRequest(http.MethodPatch, "/automation/controls", bytes.NewReader(patchBody))
	patchReq.Header.Set("X-User-ID", mgrID.String())
	patchReq.Header.Set("Content-Type", "application/json")
	patchRec := httptest.NewRecorder()
	r.ServeHTTP(patchRec, patchReq)
	assert.Equal(t, http.StatusOK, patchRec.Code)
	assert.True(t, repo.wsPaused[wsID])
}

