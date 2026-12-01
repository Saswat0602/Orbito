package parity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CoreEndpointCatalog lists representative endpoints across all active Go modules (excluding deferred Jira/Trello).
func CoreEndpointCatalog() []Case {
	const zeroID = "00000000-0000-0000-0000-000000000001"
	return []Case{
		{Name: "API Root", Module: "app", Method: http.MethodGet, Path: "/api"},
		{Name: "Health Liveness", Module: "health", Method: http.MethodGet, Path: "/api/health/liveness"},
		{Name: "Settings Registration", Module: "settings", Method: http.MethodGet, Path: "/api/settings/registration-status"},
		{Name: "Auth Registration", Module: "auth", Method: http.MethodGet, Path: "/api/auth/registration-status"},
		{Name: "Users Exists", Module: "users", Method: http.MethodGet, Path: "/api/users/exists"},
		{Name: "Admin Dashboard Unauth", Module: "admin", Method: http.MethodGet, Path: "/api/admin/dashboard"},
		{Name: "Organizations Unauth", Module: "organizations", Method: http.MethodGet, Path: "/api/organizations"},
		{Name: "Organization Members Unauth", Module: "organization_members", Method: http.MethodGet, Path: "/api/organization-members"},
		{Name: "Workspaces Unauth", Module: "workspaces", Method: http.MethodGet, Path: "/api/workspaces"},
		{Name: "Workspace Members Unauth", Module: "workspace_members", Method: http.MethodGet, Path: "/api/workspace-members"},
		{Name: "Invitations User Unauth", Module: "invitations", Method: http.MethodGet, Path: "/api/invitations/user"},
		{Name: "Projects Unauth", Module: "projects", Method: http.MethodGet, Path: "/api/projects"},
		{Name: "Project Members Unauth", Module: "project_members", Method: http.MethodGet, Path: "/api/project-members"},
		{Name: "Workflows Unauth", Module: "workflows", Method: http.MethodGet, Path: "/api/workflows"},
		{Name: "Task Statuses Unauth", Module: "task_statuses", Method: http.MethodGet, Path: "/api/task-statuses"},
		{Name: "Labels Unauth", Module: "labels", Method: http.MethodGet, Path: "/api/labels"},
		{Name: "Sprints Unauth", Module: "sprints", Method: http.MethodGet, Path: "/api/sprints"},
		{Name: "Task Ranks Unauth", Module: "task_ranks", Method: http.MethodGet, Path: "/api/task-ranks/rebalance"},
		{Name: "Tasks Unauth", Module: "tasks", Method: http.MethodGet, Path: "/api/tasks"},
		{Name: "Task Dependencies Unauth", Module: "task_dependencies", Method: http.MethodGet, Path: "/api/task-dependencies"},
		{Name: "Task Watchers Unauth", Module: "task_watchers", Method: http.MethodGet, Path: "/api/task-watchers"},
		{Name: "Task Labels Unauth", Module: "task_label", Method: http.MethodGet, Path: "/api/task-labels"},
		{Name: "Task Comments Unauth", Module: "task_comments", Method: http.MethodGet, Path: "/api/task-comments"},
		{Name: "Task Attachments Unauth", Module: "task_attachments", Method: http.MethodGet, Path: "/api/task-attachments"},
		{Name: "Time Entries Unauth", Module: "time_entries", Method: http.MethodGet, Path: "/api/time-entries"},
		{Name: "Gantt Unauth", Module: "gantt", Method: http.MethodGet, Path: "/api/gantt/project/" + zeroID},
		{Name: "Notifications Unauth", Module: "notifications", Method: http.MethodGet, Path: "/api/notifications"},
		{Name: "Activity Logs Unauth", Module: "activity_log", Method: http.MethodGet, Path: "/api/activity-logs"},
		{Name: "Queue Health", Module: "queue", Method: http.MethodGet, Path: "/api/health/queue"},
		{Name: "Automation Unauth", Module: "automation", Method: http.MethodGet, Path: "/api/automation/rules"},
		{Name: "Search Unauth", Module: "search", Method: http.MethodGet, Path: "/api/search/quick?q=test"},
		{Name: "Email Templates Unauth", Module: "inbox", Method: http.MethodGet, Path: "/api/email-templates"},
		{Name: "AI Chat Config Unauth", Module: "ai_chat", Method: http.MethodGet, Path: "/api/ai-chat/config"},
		{Name: "Public Shared Task 404", Module: "public", Method: http.MethodGet, Path: "/api/public/tasks/nonexistent-parity-token"},
		{Name: "Unknown 404 Envelope", Module: "app", Method: http.MethodGet, Path: "/api/nonexistent-parity-endpoint"},
	}
}

func TestCompareResponsesParityRules(t *testing.T) {
	nest := ResponseSnapshot{
		StatusCode:    http.StatusOK,
		ContentType:   "application/json; charset=utf-8",
		CorrelationID: "abc-123",
		Body:          []byte(`{"id":"uuid-1","status":"live","createdAt":"2026-01-01T00:00:00Z","meta":{"count":2}}`),
	}
	goSame := ResponseSnapshot{
		StatusCode:    http.StatusOK,
		ContentType:   "application/json",
		CorrelationID: "abc-123",
		Body:          []byte(`{"id":"uuid-2","status":"live","createdAt":"2026-12-01T00:00:00Z","meta":{"count":2}}`),
	}

	diffs := CompareResponses(nest, goSame, CompareOptions{})
	assert.Empty(t, diffs)

	goBroken := ResponseSnapshot{
		StatusCode:    http.StatusInternalServerError,
		ContentType:   "application/json",
		CorrelationID: "wrong-id",
		Body:          []byte(`{"status":"down"}`),
	}
	brokenDiffs := CompareResponses(nest, goBroken, CompareOptions{})
	require.GreaterOrEqual(t, len(brokenDiffs), 3)
}

func TestParityRunnerDualHTTP(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-correlation-id", r.Header.Get("x-correlation-id"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health/liveness":
			_, _ = w.Write([]byte(`{"status":"live","timestamp":"2026-01-01T00:00:00Z"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"statusCode":401,"message":"Unauthorized","error":"Unauthorized"}`))
		}
	})

	nestSrv := httptest.NewServer(handler)
	defer nestSrv.Close()
	goSrv := httptest.NewServer(handler)
	defer goSrv.Close()

	runner := NewRunner(nestSrv.URL, goSrv.URL, "")
	report := runner.RunSuite(context.Background(), []Case{
		{Name: "Health Liveness", Module: "health", Method: http.MethodGet, Path: "/api/health/liveness"},
		{Name: "Tasks Unauth", Module: "tasks", Method: http.MethodGet, Path: "/api/tasks"},
	})

	assert.Equal(t, 2, report.Total)
	assert.Equal(t, 2, report.Passed)
	assert.Equal(t, 0, report.Failed)
	assert.Equal(t, 100.0, report.PassRate)
}

func TestLiveDualServerParity(t *testing.T) {
	nestURL := os.Getenv("PARITY_NEST_URL")
	goURL := os.Getenv("PARITY_GO_URL")
	if nestURL == "" || goURL == "" {
		t.Skip("PARITY_NEST_URL and PARITY_GO_URL not set; skipping live dual-server parity run")
	}

	runner := NewRunner(nestURL, goURL, os.Getenv("PARITY_AUTH_TOKEN"))
	report := runner.RunSuite(context.Background(), CoreEndpointCatalog())
	for _, res := range report.Results {
		if !res.Passed {
			t.Errorf("parity mismatch for %s (%s %s): err=%s diffs=%+v",
				res.Case.Name, res.Case.Method, res.Case.Path, res.Error, res.Mismatches)
		}
	}
	assert.Equal(t, report.Total, report.Passed)
}
