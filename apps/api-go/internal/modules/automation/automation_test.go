package automation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/queue"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubRepo struct {
	rules           map[uuid.UUID]sqlc.GetAutomationRuleDetailByIDRow
	executions      []sqlc.CreateRuleExecutionRecordParams
	statusSet       uuid.UUID
	assignedIDs     []uuid.UUID
	labelRemovedID  uuid.UUID
	sprintMovedID   uuid.UUID
	commentAdded    string
	rolesByUser     map[uuid.UUID]string
	projHierarchy   map[uuid.UUID]sqlc.GetProjectHierarchyForAutomationRow
	tasks           map[uuid.UUID]sqlc.GetTaskForAutomationActionRow
	validStatuses   map[uuid.UUID]sqlc.ValidateTaskStatusForAutomationRow
	validLabels     map[uuid.UUID]bool
	validSprints      map[uuid.UUID]bool
	ineligibleUsers   map[uuid.UUID]bool
	wsPaused          map[uuid.UUID]bool
	wsExecCount       map[uuid.UUID]int64
	ruleExecCount     map[uuid.UUID]int64
	filteredExecRows  []sqlc.ListRuleExecutionsFilteredRow
}

func (s *stubRepo) CreateRule(_ context.Context, params sqlc.CreateAutomationRuleParams) (uuid.UUID, error) {
	now := pgtype.Timestamp{Time: time.Now().UTC(), Valid: true}
	s.rules[params.ID] = sqlc.GetAutomationRuleDetailByIDRow{
		ID:             params.ID,
		Name:           params.Name,
		Description:    params.Description,
		Status:         params.Status,
		TriggerType:    params.TriggerType,
		TriggerConfig:  params.TriggerConfig,
		ActionType:     params.ActionType,
		ActionConfig:   params.ActionConfig,
		OrganizationID: params.OrganizationID,
		WorkspaceID:    params.WorkspaceID,
		ProjectID:      params.ProjectID,
		MaxRunsPerHour: params.MaxRunsPerHour,
		CreatedByID:    params.CreatedByID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	return params.ID, nil
}

func (s *stubRepo) GetRuleDetailByID(_ context.Context, id uuid.UUID) (*sqlc.GetAutomationRuleDetailByIDRow, error) {
	r, ok := s.rules[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

func (s *stubRepo) ListRules(_ context.Context, _, _, _ pgtype.UUID) ([]sqlc.ListAutomationRulesFilteredRow, error) {
	return nil, nil
}

func (s *stubRepo) ListAccessibleRules(_ context.Context, _ uuid.UUID) ([]sqlc.ListAccessibleAutomationRulesForUserRow, error) {
	return nil, nil
}

func (s *stubRepo) GetProjectHierarchy(_ context.Context, projectID uuid.UUID) (*sqlc.GetProjectHierarchyForAutomationRow, error) {
	if h, ok := s.projHierarchy[projectID]; ok {
		return &h, nil
	}
	return &sqlc.GetProjectHierarchyForAutomationRow{
		ID: projectID, WorkspaceID: uuid.New(), OrganizationID: uuid.New(),
	}, nil
}

func (s *stubRepo) GetWorkspaceHierarchy(_ context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceHierarchyForAutomationRow, error) {
	return &sqlc.GetWorkspaceHierarchyForAutomationRow{ID: wsID, OrganizationID: uuid.New()}, nil
}

func (s *stubRepo) ResolveScopeRole(_ context.Context, _, _, _ *uuid.UUID, userID uuid.UUID) (string, error) {
	if r, ok := s.rolesByUser[userID]; ok {
		return r, nil
	}
	return "MANAGER", nil
}

func (s *stubRepo) ListRuleExecutions(_ context.Context, _ uuid.UUID, _ int32) ([]sqlc.ListRuleExecutionsByRuleIDRow, error) {
	return nil, nil
}

func (s *stubRepo) UpdateRule(_ context.Context, params sqlc.UpdateAutomationRuleByIDParams) (int64, error) {
	if _, ok := s.rules[params.ID]; !ok {
		return 0, nil
	}
	return 1, nil
}

func (s *stubRepo) ToggleRuleStatus(_ context.Context, id uuid.UUID) (*sqlc.AutomationRule, error) {
	r, ok := s.rules[id]
	if !ok {
		return nil, nil
	}
	if r.Status == sqlc.RuleStatusACTIVE {
		r.Status = sqlc.RuleStatusINACTIVE
	} else {
		r.Status = sqlc.RuleStatusACTIVE
	}
	s.rules[id] = r
	return &sqlc.AutomationRule{ID: id, Status: r.Status}, nil
}

func (s *stubRepo) DeleteRule(_ context.Context, id uuid.UUID) (int64, error) {
	if _, ok := s.rules[id]; !ok {
		return 0, nil
	}
	delete(s.rules, id)
	return 1, nil
}

func (s *stubRepo) GetRuleStats(_ context.Context, _ uuid.UUID) (*sqlc.GetAutomationRuleStatsRowRow, error) {
	return &sqlc.GetAutomationRuleStatsRowRow{TotalExecutions: 2, SuccessCount: 1, AvgExecutionTime: 15}, nil
}

func (s *stubRepo) ListActiveRulesByTrigger(_ context.Context, trigger sqlc.TriggerType, projectID, _, _ pgtype.UUID) ([]sqlc.AutomationRule, error) {
	var out []sqlc.AutomationRule
	for _, r := range s.rules {
		if r.Status == sqlc.RuleStatusACTIVE && r.TriggerType == trigger && (!projectID.Valid || r.ProjectID == projectID) {
			out = append(out, sqlc.AutomationRule{
				ID:            r.ID,
				Status:        r.Status,
				TriggerType:   r.TriggerType,
				TriggerConfig: r.TriggerConfig,
				ActionType:    r.ActionType,
				ActionConfig:  r.ActionConfig,
				ProjectID:     r.ProjectID,
			})
		}
	}
	return out, nil
}

func (s *stubRepo) IncrementRuleExecution(_ context.Context, _ uuid.UUID) error { return nil }
func (s *stubRepo) CreateExecutionRecord(_ context.Context, p sqlc.CreateRuleExecutionRecordParams) error {
	s.executions = append(s.executions, p)
	return nil
}
func (s *stubRepo) GetTaskScope(_ context.Context, taskID uuid.UUID) (*sqlc.GetTaskForAutomationActionRow, error) {
	if t, ok := s.tasks[taskID]; ok {
		return &t, nil
	}
	return nil, nil
}
func (s *stubRepo) ValidateTaskParticipants(_ context.Context, _ uuid.UUID, userIDs []uuid.UUID) (bool, error) {
	for _, id := range userIDs {
		if s.ineligibleUsers[id] {
			return true, nil
		}
	}
	return false, nil
}
func (s *stubRepo) ValidateTaskStatus(_ context.Context, _ uuid.UUID, statusID uuid.UUID) (*sqlc.ValidateTaskStatusForAutomationRow, error) {
	if st, ok := s.validStatuses[statusID]; ok {
		return &st, nil
	}
	return nil, nil
}
func (s *stubRepo) ValidateTaskLabel(_ context.Context, _ uuid.UUID, labelID uuid.UUID) (bool, error) {
	return s.validLabels[labelID], nil
}
func (s *stubRepo) ValidateSprint(_ context.Context, _ uuid.UUID, sprintID uuid.UUID) (bool, error) {
	return s.validSprints[sprintID], nil
}
func (s *stubRepo) IsUserActiveMemberInProject(_ context.Context, _ uuid.UUID, userID uuid.UUID) (bool, error) {
	return !s.ineligibleUsers[userID], nil
}
func (s *stubRepo) ReplaceTaskAssignees(_ context.Context, _ uuid.UUID, ids []uuid.UUID) error {
	s.assignedIDs = ids
	return nil
}
func (s *stubRepo) UpdateTaskStatus(_ context.Context, taskID, statusID uuid.UUID, _ bool) (*sqlc.UpdateTaskStatusForAutomationRow, *sqlc.GetTaskStatusSummaryForAutomationRow, error) {
	s.statusSet = statusID
	projID := uuid.New()
	if t, ok := s.tasks[taskID]; ok {
		projID = t.ProjectID
	}
	return &sqlc.UpdateTaskStatusForAutomationRow{ID: taskID, ProjectID: projID, StatusID: statusID}, &sqlc.GetTaskStatusSummaryForAutomationRow{ID: statusID, Name: "Done", Category: sqlc.StatusCategoryDONE}, nil
}
func (s *stubRepo) AddTaskLabel(_ context.Context, _, _ uuid.UUID) error { return nil }
func (s *stubRepo) RemoveTaskLabel(_ context.Context, _, labelID uuid.UUID) error {
	s.labelRemovedID = labelID
	return nil
}
func (s *stubRepo) MoveTaskToSprint(_ context.Context, _, sprintID uuid.UUID) error {
	s.sprintMovedID = sprintID
	return nil
}
func (s *stubRepo) AddTaskComment(_ context.Context, taskID, authorID uuid.UUID, content string) (*sqlc.InsertTaskCommentForAutomationRow, error) {
	s.commentAdded = content
	return &sqlc.InsertTaskCommentForAutomationRow{ID: uuid.New(), TaskID: taskID, AuthorID: authorID, Content: content}, nil
}
func (s *stubRepo) UpdateTaskPriority(_ context.Context, _ uuid.UUID, _ sqlc.TaskPriority) error {
	return nil
}
func (s *stubRepo) UpdateTaskDueDate(_ context.Context, _ uuid.UUID, _ time.Time) error { return nil }

func (s *stubRepo) GetWorkspaceControls(_ context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceAutomationPauseStateRow, error) {
	paused := s.wsPaused != nil && s.wsPaused[wsID]
	return &sqlc.GetWorkspaceAutomationPauseStateRow{ID: wsID, AutomationsPaused: paused}, nil
}

func (s *stubRepo) IsWorkspacePaused(_ context.Context, wsID uuid.UUID) (bool, error) {
	return s.wsPaused != nil && s.wsPaused[wsID], nil
}

func (s *stubRepo) SetWorkspacePaused(_ context.Context, wsID uuid.UUID, paused bool) (bool, error) {
	if s.wsPaused == nil {
		s.wsPaused = make(map[uuid.UUID]bool)
	}
	s.wsPaused[wsID] = paused
	return paused, nil
}

func (s *stubRepo) CountWorkspaceExecutionsSince(_ context.Context, wsID uuid.UUID, _ time.Time) (int64, error) {
	if s.wsExecCount == nil {
		return 0, nil
	}
	return s.wsExecCount[wsID], nil
}

func (s *stubRepo) CountRuleExecutionsSince(_ context.Context, ruleID uuid.UUID, _ time.Time) (int64, error) {
	if s.ruleExecCount == nil {
		return 0, nil
	}
	return s.ruleExecCount[ruleID], nil
}

func (s *stubRepo) RecordRuleFailureAndMaybePause(_ context.Context, ruleID uuid.UUID, threshold int32, reason string) (*sqlc.RecordRuleFailureAndMaybePauseRow, error) {
	r, ok := s.rules[ruleID]
	if !ok {
		return nil, nil
	}
	r.ConsecutiveFailures++
	if r.ConsecutiveFailures >= threshold {
		r.Status = sqlc.RuleStatusINACTIVE
		r.PausedReason = pgtype.Text{String: reason, Valid: reason != ""}
		r.PausedAt = pgtype.Timestamp{Time: time.Now().UTC(), Valid: true}
	}
	s.rules[ruleID] = r
	return &sqlc.RecordRuleFailureAndMaybePauseRow{
		Status:              r.Status,
		ConsecutiveFailures: r.ConsecutiveFailures,
		PausedReason:        r.PausedReason,
		PausedAt:            r.PausedAt,
	}, nil
}

func (s *stubRepo) ListExecutionsFiltered(_ context.Context, params sqlc.ListRuleExecutionsFilteredParams) ([]sqlc.ListRuleExecutionsFilteredRow, int64, error) {
	out := make([]sqlc.ListRuleExecutionsFilteredRow, 0)
	for _, row := range s.filteredExecRows {
		if params.RuleID.Valid && uuid.UUID(params.RuleID.Bytes) != row.RuleID {
			continue
		}
		if params.Success.Valid && params.Success.Bool != row.Success {
			continue
		}
		out = append(out, row)
	}
	total := int64(len(out))
	start := int(params.Offs)
	if start >= len(out) {
		return nil, total, nil
	}
	end := start + int(params.Lim)
	if end > len(out) {
		end = len(out)
	}
	return out[start:end], total, nil
}

type stubEnqueuer struct {
	payloads []ExecutionJobPayload
}

func (e *stubEnqueuer) Enqueue(_ context.Context, _, _ string, payload any) error {
	raw, _ := json.Marshal(payload)
	var job ExecutionJobPayload
	_ = json.Unmarshal(raw, &job)
	e.payloads = append(e.payloads, job)
	return nil
}

func TestAutomationTriggerDispatchAndExecuteJob(t *testing.T) {
	userID := uuid.New()
	projID := uuid.New()
	wsID := uuid.New()
	orgID := uuid.New()
	taskID := uuid.New()
	statusID := uuid.New()
	foreignStatusID := uuid.New()
	foreignUserID := uuid.New()
	sprintID := uuid.New()
	labelID := uuid.New()

	repo := &stubRepo{
		rules: make(map[uuid.UUID]sqlc.GetAutomationRuleDetailByIDRow),
		rolesByUser: map[uuid.UUID]string{
			userID: "MANAGER",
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
		validLabels:     map[uuid.UUID]bool{labelID: true},
		validSprints:    map[uuid.UUID]bool{sprintID: true},
		ineligibleUsers: map[uuid.UUID]bool{foreignUserID: true},
	}
	enq := &stubEnqueuer{}
	svc := NewService(repo, enq, nil, nil, nil)

	// Unscoped rule must be rejected
	_, unscopedErr := svc.Create(context.Background(), CreateRuleRequest{
		Name:        "Global exploit",
		TriggerType: string(sqlc.TriggerTypeTASKCREATED),
		ActionType:  string(sqlc.ActionTypeCHANGESTATUS),
	}, userID, false)
	require.Error(t, unscopedErr)

	// Viewer cannot create rule
	viewerID := uuid.New()
	repo.rolesByUser[viewerID] = "VIEWER"
	projStr := projID.String()
	_, viewerErr := svc.Create(context.Background(), CreateRuleRequest{
		Name:        "Viewer attempt",
		TriggerType: string(sqlc.TriggerTypeTASKCREATED),
		ActionType:  string(sqlc.ActionTypeCHANGESTATUS),
		ProjectID:   &projStr,
	}, viewerID, false)
	require.Error(t, viewerErr)

	rule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:          "Move bugs to Triage",
		TriggerType:   string(sqlc.TriggerTypeTASKCREATED),
		TriggerConfig: map[string]any{"taskType": "BUG"},
		ActionType:    string(sqlc.ActionTypeCHANGESTATUS),
		ActionConfig:  map[string]any{"statusId": statusID.String()},
		ProjectID:     &projStr,
	}, userID, false)
	require.NoError(t, err)
	assert.Equal(t, "ACTIVE", rule.Status)

	svc.HandleTaskCreated(context.Background(), taskID, projID, map[string]any{"type": "FEATURE"}, &userID)
	assert.Empty(t, enq.payloads, "non-matching taskType must not trigger")

	svc.HandleTaskCreated(context.Background(), taskID, projID, map[string]any{"type": "BUG"}, &userID)
	require.Len(t, enq.payloads, 1)

	require.NoError(t, svc.ExecuteJob(context.Background(), enq.payloads[0]))
	assert.Equal(t, statusID, repo.statusSet)
	require.Len(t, repo.executions, 1)
	assert.True(t, repo.executions[0].Success)

	// Foreign status from another project must be rejected cleanly
	badStatusRule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:         "Bad status",
		TriggerType:  string(sqlc.TriggerTypeTASKCREATED),
		ActionType:   string(sqlc.ActionTypeCHANGESTATUS),
		ActionConfig: map[string]any{"statusId": foreignStatusID.String()},
		ProjectID:    &projStr,
	}, userID, false)
	require.NoError(t, err)
	require.Error(t, svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      badStatusRule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	}))

	// Non-member assignee must be rejected
	badAssignRule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:         "Bad assign",
		TriggerType:  string(sqlc.TriggerTypeTASKCREATED),
		ActionType:   string(sqlc.ActionTypeASSIGNTASK),
		ActionConfig: map[string]any{"assigneeId": foreignUserID.String()},
		ProjectID:    &projStr,
	}, userID, false)
	require.NoError(t, err)
	require.Error(t, svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      badAssignRule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	}))

	// REMOVELABEL and MOVETOSPRINT work within same project scope
	rmLabelRule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:         "Remove label",
		TriggerType:  string(sqlc.TriggerTypeTASKCREATED),
		ActionType:   string(sqlc.ActionTypeREMOVELABEL),
		ActionConfig: map[string]any{"labelId": labelID.String()},
		ProjectID:    &projStr,
	}, userID, false)
	require.NoError(t, err)
	require.NoError(t, svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      rmLabelRule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	}))
	assert.Equal(t, labelID, repo.labelRemovedID)

	sprintRule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:         "Move to sprint",
		TriggerType:  string(sqlc.TriggerTypeTASKCREATED),
		ActionType:   string(sqlc.ActionTypeMOVETOSPRINT),
		ActionConfig: map[string]any{"sprintId": sprintID.String()},
		ProjectID:    &projStr,
	}, userID, false)
	require.NoError(t, err)
	require.NoError(t, svc.ExecuteJob(context.Background(), ExecutionJobPayload{
		RuleID:      sprintRule.ID,
		TriggerData: map[string]any{"taskId": taskID.String()},
	}))
	assert.Equal(t, sprintID, repo.sprintMovedID)

	toggled, err := svc.ToggleStatus(context.Background(), rule.ID, userID, false)
	require.NoError(t, err)
	assert.Equal(t, "INACTIVE", toggled.Status)

	stats, err := svc.GetExecutionStats(context.Background(), rule.ID, userID, false)
	require.NoError(t, err)
	assert.Equal(t, int64(2), stats.TotalExecutions)
	assert.Equal(t, 50.0, stats.SuccessRate)
}

func TestAutomationHandlerMountAndStats(t *testing.T) {
	userID := uuid.New()
	projID := uuid.New()
	repo := &stubRepo{
		rules: make(map[uuid.UUID]sqlc.GetAutomationRuleDetailByIDRow),
		projHierarchy: map[uuid.UUID]sqlc.GetProjectHierarchyForAutomationRow{
			projID: {ID: projID, WorkspaceID: uuid.New(), OrganizationID: uuid.New()},
		},
		rolesByUser: map[uuid.UUID]string{userID: "MANAGER"},
	}
	svc := NewService(repo, nil, nil, nil, nil)
	h := NewHandler(svc)

	projStr := projID.String()
	rule, err := svc.Create(context.Background(), CreateRuleRequest{
		Name:        "Test rule",
		TriggerType: string(sqlc.TriggerTypeTASKCREATED),
		ActionType:  string(sqlc.ActionTypeSENDNOTIFICATION),
		ProjectID:   &projStr,
	}, userID, false)
	require.NoError(t, err)

	r := chi.NewRouter()
	MountRoutes(r, h, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(ctxhelper.WithUserID(req.Context(), userID.String())))
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/automation/rules/"+rule.ID.String()+"/stats", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	delReq := httptest.NewRequest(http.MethodDelete, "/automation/rules/"+rule.ID.String(), nil)
	delRec := httptest.NewRecorder()
	r.ServeHTTP(delRec, delReq)
	assert.Equal(t, http.StatusNoContent, delRec.Code)
	assert.Equal(t, queue.QueueAutomation, "automation")
}

func TestIsPermanentAutomationFailure(t *testing.T) {
	permanent := []string{
		"rule project scope mismatch",
		"rule creator no longer holds write permissions in rule scope",
		"unsupported action type: UNKNOWN",
		"automation assignee must be an active member of the project",
		"status 123 does not belong to task project workflow",
		"rule creator is required to post automation comment",
		"taskId is required in trigger data",
		"task abc not found or project archived",
	}
	for _, msg := range permanent {
		assert.True(t, isPermanentAutomationFailure(errors.New(msg)), "expected permanent: %s", msg)
	}
	assert.False(t, isPermanentAutomationFailure(errors.New("dial tcp timeout")))
	assert.False(t, isPermanentAutomationFailure(nil))
}
