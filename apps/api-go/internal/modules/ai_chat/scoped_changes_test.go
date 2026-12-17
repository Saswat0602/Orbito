package ai_chat

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/config"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/safehttp"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTaskMutator struct {
	updateCalls int
	createCalls int
	errByRole   map[string]error
	roleLookup  func(ctx context.Context) string
}

func (m *stubTaskMutator) CreateTask(ctx context.Context, in TaskCreateInput, _ uuid.UUID, isSuperAdmin bool) (*TaskMutationResult, error) {
	m.createCalls++
	if !isSuperAdmin && m.roleLookup != nil {
		if err := m.errByRole[m.roleLookup(ctx)]; err != nil {
			return nil, err
		}
	}
	id := uuid.NewString()
	return &TaskMutationResult{
		ID:      id,
		Title:   in.Title,
		Slug:    "new-task-1",
		TaskURL: "/acme/core/tasks/new-task-1",
	}, nil
}

func (m *stubTaskMutator) UpdateTask(ctx context.Context, taskID string, in TaskUpdateInput, _ uuid.UUID, isSuperAdmin bool) (*TaskMutationResult, error) {
	m.updateCalls++
	if !isSuperAdmin && m.roleLookup != nil {
		if err := m.errByRole[m.roleLookup(ctx)]; err != nil {
			return nil, err
		}
	}
	title := "Updated task"
	if in.Title != nil {
		title = *in.Title
	}
	return &TaskMutationResult{
		ID:      taskID,
		Title:   title,
		Slug:    "core-1",
		TaskURL: "/acme/core/tasks/core-1",
	}, nil
}

func TestScopedSummaryAndProposedChangesWithoutPrematureMutation(t *testing.T) {
	projID := uuid.New()
	wsID := uuid.New()
	statusTodoID := uuid.New()
	statusDoneID := uuid.New()
	taskID := uuid.New()
	secretOtherTaskID := uuid.New()
	userID := uuid.New()

	var capturedSystemPrompt string
	repo := &stubRepo{
		convs: make(map[uuid.UUID]sqlc.Conversation),
		scopedFn: func(q ScopedSummaryQuery) *ScopedSummaryData {
			require.Equal(t, userID, q.UserID)
			require.False(t, q.IsSuperAdmin)
			return &ScopedSummaryData{
				Projects: []ScopedProjectInfo{{
					ID: projID, Name: "Core Platform", Slug: "core", TaskPrefix: "CORE",
					Visibility: "PRIVATE", WorkspaceID: wsID, WorkspaceName: "Acme", WorkspaceSlug: "acme",
				}},
				Statuses: []ScopedStatusInfo{
					{ProjectID: projID, ID: statusTodoID, Name: "To Do", Category: "TODO"},
					{ProjectID: projID, ID: statusDoneID, Name: "Done", Category: "DONE"},
				},
				Tasks: []ScopedTaskInfo{{
					ID: taskID, Title: "Harden AI permissions", Slug: "core-12", TaskNumber: 12,
					Key: "CORE-12", Type: "TASK", Priority: "MEDIUM", Version: 3,
					ProjectID: projID, ProjectName: "Core Platform", ProjectSlug: "core", WorkspaceSlug: "acme",
					StatusID: statusTodoID, StatusName: "To Do", StatusCategory: "TODO",
				}},
			}
		},
	}
	settings := stubSettings{
		"ai_enabled": "true",
		"ai_api_url": "https://api.openai.com/v1",
		"ai_api_key": "sk-test",
		"ai_model":   "gpt-4o-mini",
	}

	svc := NewService(repo, settings, &config.Config{}, nil).(*service)
	mutator := &stubTaskMutator{}
	AttachTaskMutator(svc, mutator)

	svc.resolveDestFn = func(_ context.Context, rawURL string, _ safehttp.Options) (*safehttp.Destination, error) {
		client := &http.Client{Transport: providerTransport(func(req *http.Request) (*http.Response, error) {
			var payload struct {
				Messages []ChatMessage `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
			capturedSystemPrompt = payload.Messages[0].Content

			assistantReply := "Here is your summary for [CORE-12: Harden AI permissions](/acme/core/tasks/core-12).\n\n" +
				"```orbito-actions\n" +
				`[{"actionType":"UPDATE_TASK","taskId":"` + taskID.String() + `","summary":"Complete CORE-12","changes":{"statusName":"Done","priority":"HIGH"}},` +
				`{"actionType":"UPDATE_TASK","taskId":"` + secretOtherTaskID.String() + `","changes":{"priority":"LOW"}}]` +
				"\n```"
			bodyBytes, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": assistantReply}}},
			})
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(bodyBytes))}, nil
		})}
		return &safehttp.Destination{URL: rawURL, Client: client}, nil
	}

	ctx := ctxhelper.WithUserRole(context.Background(), "MEMBER")
	resp, err := svc.Chat(ctx, userID, ChatRequest{
		Message:   "Summarize our sprint tasks and mark CORE-12 Done with HIGH priority.",
		SessionID: "sess-scoped-1",
	})
	require.NoError(t, err)
	require.True(t, resp.Success)

	// Prompt grounded only with accessible workspace data + link.
	assert.Contains(t, capturedSystemPrompt, "/acme/core/tasks/core-12")
	assert.Contains(t, capturedSystemPrompt, "Core Platform")
	assert.NotContains(t, capturedSystemPrompt, secretOtherTaskID.String())

	// Raw JSON fenced action block stripped from user-facing message.
	assert.NotContains(t, resp.Message, "orbito-actions")
	assert.Contains(t, resp.Message, "/acme/core/tasks/core-12")

	// Reference cards link back to accessible entities.
	require.NotEmpty(t, resp.References)
	assert.Equal(t, "/acme/core/tasks/core-12", resp.References[0].URL)

	// Only verified accessible proposal survives; cross-tenant target dropped; zero mutations performed yet.
	require.Len(t, resp.ProposedActions, 1)
	prop := resp.ProposedActions[0]
	assert.Equal(t, "UPDATE_TASK", prop.ActionType)
	assert.Equal(t, taskID.String(), prop.TaskID)
	assert.Equal(t, "/acme/core/tasks/core-12", prop.TaskURL)
	require.NotNil(t, prop.ExpectedVersion)
	assert.Equal(t, int32(3), *prop.ExpectedVersion)
	require.NotNil(t, prop.Changes.StatusID)
	assert.Equal(t, statusDoneID.String(), *prop.Changes.StatusID)
	assert.Len(t, prop.Diffs, 2)
	assert.Equal(t, 0, mutator.updateCalls, "Chat must never mutate tasks before explicit user confirmation")
	assert.Equal(t, 0, mutator.createCalls)
}

func TestApplyChangesEnforcesCallerRBAC(t *testing.T) {
	repo := &stubRepo{convs: make(map[uuid.UUID]sqlc.Conversation)}
	svc := NewService(repo, stubSettings{}, &config.Config{}, nil).(*service)
	mutator := &stubTaskMutator{
		errByRole: map[string]error{
			"VIEWER": apperror.Forbidden("Viewers cannot modify tasks"),
		},
		roleLookup: ctxhelper.GetUserRole,
	}
	AttachTaskMutator(svc, mutator)

	h := NewHandler(svc)
	r := chi.NewRouter()
	userID := uuid.New()
	r.Mount("/ai-chat", Routes(h, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := ctxhelper.WithUserID(req.Context(), userID.String())
			ctx = ctxhelper.WithUserRole(ctx, req.Header.Get("Test-Role"))
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}))

	newPrio := "HIGH"
	payload, err := json.Marshal(ApplyChangesRequest{
		Actions: []ConfirmedTaskAction{{
			ProposalID: "p-1",
			ActionType: "UPDATE_TASK",
			TaskID:     uuid.NewString(),
			Changes:    TaskChangeFields{Priority: &newPrio},
		}},
	})
	require.NoError(t, err)

	// Viewer must be blocked with 403.
	viewerReq := httptest.NewRequest(http.MethodPost, "/ai-chat/apply-changes", bytes.NewReader(payload))
	viewerReq.Header.Set("Content-Type", "application/json")
	viewerReq.Header.Set("Test-Role", "VIEWER")
	viewerRec := httptest.NewRecorder()
	r.ServeHTTP(viewerRec, viewerReq)
	assert.Equal(t, http.StatusForbidden, viewerRec.Code)

	// Manager executes confirmed edit cleanly and gets canonical deep link back.
	mgrReq := httptest.NewRequest(http.MethodPost, "/ai-chat/apply-changes", bytes.NewReader(payload))
	mgrReq.Header.Set("Content-Type", "application/json")
	mgrReq.Header.Set("Test-Role", "MANAGER")
	mgrRec := httptest.NewRecorder()
	r.ServeHTTP(mgrRec, mgrReq)
	assert.Equal(t, http.StatusOK, mgrRec.Code)
	assert.True(t, strings.Contains(mgrRec.Body.String(), `"success":true`))
	assert.Contains(t, mgrRec.Body.String(), `/acme/core/tasks/core-1`)
}

func TestSelectResponseReferencesDoesNotTriggerOnGenericTaskWord(t *testing.T) {
	projID := uuid.New()
	taskID := uuid.New()
	data := &ScopedSummaryData{
		Projects: []ScopedProjectInfo{{
			ID: projID, Name: "Orbito Core", Slug: "orbito-core", TaskPrefix: "ORB",
			WorkspaceName: "Engineering", WorkspaceSlug: "engineering",
		}},
		Tasks: []ScopedTaskInfo{{
			ID: taskID, Title: "Configure PostgreSQL", Slug: "orb-4", Key: "ORB-4",
			ProjectID: projID, ProjectName: "Orbito Core", ProjectSlug: "orbito-core",
			WorkspaceSlug: "engineering", StatusName: "Done", Priority: "HIGH",
		}},
	}

	refs := selectResponseReferences(
		"can you execute a task for me",
		"Please let me know which project and task details you would like to create or update.",
		data,
	)
	assert.Empty(t, refs, "generic mention of 'task' must not dump all workspace items")

	summaryRefs := selectResponseReferences(
		"how many tasks and projects do I have?",
		"You have 1 project and 1 task.",
		data,
	)
	assert.Len(t, summaryRefs, 2)
}

func TestExtractGenericJSONActionBlockAndAssigneeResolution(t *testing.T) {
	projID := uuid.New()
	johnID := uuid.New()
	data := &ScopedSummaryData{
		Projects: []ScopedProjectInfo{{
			ID: projID, Name: "Orbito Core", Slug: "orbito-core", TaskPrefix: "ORB",
			WorkspaceName: "Engineering", WorkspaceSlug: "engineering",
		}},
		Members: []ScopedMemberInfo{{
			ProjectID: projID, UserID: johnID, Name: "John Doe", Email: "john.doe@orbito.io",
		}},
	}

	reply := "I'll create \"Audit API logs\" assigned to John.\n\n```json\n" +
		`[{"actionType":"CREATE_TASK","projectId":"` + projID.String() + `","changes":{"title":"Audit API logs","priority":"HIGH","dueDate":"2026-12-19","assigneeIds":["john"]}}]` +
		"\n```"

	svc := &service{}
	clean, _, proposals := svc.processReply("create task", reply, data)
	assert.Equal(t, `I'll create "Audit API logs" assigned to John.`, clean)
	require.Len(t, proposals, 1)
	require.NotNil(t, proposals[0].Changes.AssigneeIDs)
	assert.Equal(t, []string{johnID.String()}, *proposals[0].Changes.AssigneeIDs)

	var hasAssigneesDiff bool
	for _, d := range proposals[0].Diffs {
		if d.Field == "assignees" && d.After == "John Doe" {
			hasAssigneesDiff = true
		}
	}
	assert.True(t, hasAssigneesDiff, "expected Assignees diff with resolved member name")
}

