package ai_chat

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
)

func itoa32(n int32) string {
	return strconv.FormatInt(int64(n), 10)
}

func parseOptionalUUID(raw string) pgtype.UUID {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "global" || trimmed == "undefined" || trimmed == "null" {
		return pgtype.UUID{}
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}
}

func projectBoardURL(wsSlug, projSlug string) string {
	if wsSlug == "" || projSlug == "" {
		return ""
	}
	return fmt.Sprintf("/%s/%s/tasks", wsSlug, projSlug)
}

func taskDetailURL(wsSlug, projSlug, taskSlug, taskID string) string {
	if wsSlug == "" || projSlug == "" {
		return ""
	}
	target := taskSlug
	if target == "" {
		target = taskID
	}
	return fmt.Sprintf("/%s/%s/tasks/%s", wsSlug, projSlug, target)
}

func sprintDetailURL(wsSlug, projSlug, sprintID string) string {
	if wsSlug == "" || projSlug == "" || sprintID == "" {
		return ""
	}
	return fmt.Sprintf("/%s/%s/sprints/%s", wsSlug, projSlug, sprintID)
}

func (s *service) loadScopedSummary(ctx context.Context, userID uuid.UUID, req ChatRequest) *ScopedSummaryData {
	if s.repo == nil {
		return nil
	}
	isSuperAdmin := ctxhelper.GetUserRole(ctx) == string(middleware.RoleSuperAdmin)
	data, err := s.repo.LoadScopedSummaryData(ctx, ScopedSummaryQuery{
		UserID:         userID,
		IsSuperAdmin:   isSuperAdmin,
		OrganizationID: parseOptionalUUID(req.CurrentOrganizationID),
		WorkspaceID:    parseOptionalUUID(req.WorkspaceID),
		ProjectID:      parseOptionalUUID(req.ProjectID),
	})
	if err != nil {
		if s.log != nil {
			s.log.Warn("failed loading scoped AI summary context", slog.String("error", err.Error()))
		}
		return nil
	}
	return data
}

// BuildGroundedSystemPrompt augments the base system prompt with strict RBAC-scoped workspace context and action formatting instructions.
func BuildGroundedSystemPrompt(tone, customSystemPrompt string, data *ScopedSummaryData) string {
	base := BuildSystemPrompt(tone, customSystemPrompt)
	var b strings.Builder
	b.WriteString(base)
	b.WriteString("\n\nAUTHORIZED WORKSPACE CONTEXT (STRICTLY SCOPED TO CALLER PERMISSIONS):\n")
	b.WriteString(fmt.Sprintf("- Current UTC date: %s.\n", time.Now().UTC().Format("2006-01-02")))
	b.WriteString("- Never reference, summarize, or propose edits for any project, sprint, or task outside this list.\n")
	b.WriteString("- When citing tasks, projects, or sprints in summaries, always include markdown links using their exact URL (e.g. [TASK-1: Title](/ws/proj/tasks/task-slug)).\n")
	b.WriteString("- Never apply task changes automatically or claim they are saved yet. Only when the user asks to create or update a specific task with concrete details, explain the plan briefly and include a fenced ```orbito-actions JSON array block (supported fields: actionType \"UPDATE_TASK\"|\"CREATE_TASK\", taskId, projectId, changes {title, description, statusId, statusName, priority, type, dueDate, assigneeIds, sprintId, sprintName}) so the user can review and confirm. Never mention \"orbito-actions\" or internal JSON block syntax in your prose reply.\n")

	if data == nil || len(data.Projects) == 0 {
		b.WriteString("Accessible projects in current scope: NONE (0 accessible projects/tasks).\n")
		return b.String()
	}

	b.WriteString("\nProjects:\n")
	for _, p := range data.Projects {
		b.WriteString(fmt.Sprintf("- Project ID: %s | Name: %s (%s/%s) | Link: %s\n",
			p.ID.String(), p.Name, p.WorkspaceName, p.Visibility, projectBoardURL(p.WorkspaceSlug, p.Slug)))
	}

	if len(data.Statuses) > 0 {
		b.WriteString("\nProject Statuses:\n")
		for _, st := range data.Statuses {
			b.WriteString(fmt.Sprintf("- ProjectID: %s | StatusID: %s | Name: %s | Category: %s\n",
				st.ProjectID.String(), st.ID.String(), st.Name, st.Category))
		}
	}

	if len(data.Members) > 0 {
		b.WriteString("\nProject Members (valid assigneeIds):\n")
		for _, m := range data.Members {
			b.WriteString(fmt.Sprintf("- ProjectID: %s | UserID: %s | Name: %s | Email: %s\n",
				m.ProjectID.String(), m.UserID.String(), m.Name, m.Email))
		}
	}

	if len(data.Sprints) > 0 {
		b.WriteString("\nSprints:\n")
		for _, sp := range data.Sprints {
			b.WriteString(fmt.Sprintf("- SprintID: %s | Name: %s | Status: %s | Progress: %d/%d done | ProjectID: %s | Link: %s\n",
				sp.ID.String(), sp.Name, sp.Status, sp.DoneTasks, sp.TotalTasks, sp.ProjectID.String(),
				sprintDetailURL(sp.WorkspaceSlug, sp.ProjectSlug, sp.ID.String())))
		}
	}

	if len(data.Tasks) > 0 {
		now := time.Now().UTC()
		b.WriteString("\nTasks (up to 60 most urgent/recent):\n")
		for _, t := range data.Tasks {
			dueStr := "none"
			if t.DueDate != nil {
				dueStr = t.DueDate.Format("2006-01-02")
				if t.DueDate.Before(now) && t.StatusCategory != "DONE" {
					dueStr += " (OVERDUE)"
				}
			}
			assignee := t.AssigneeNames
			if assignee == "" {
				assignee = "Unassigned"
			}
			b.WriteString(fmt.Sprintf("- TaskID: %s | Key: %s | Title: %s | Status: %s | Priority: %s | Due: %s | Assignee: %s | Link: %s\n",
				t.ID.String(), t.Key, t.Title, t.StatusName, t.Priority, dueStr, assignee,
				taskDetailURL(t.WorkspaceSlug, t.ProjectSlug, t.Slug, t.ID.String())))
		}
	} else {
		b.WriteString("\nTasks: none in accessible scope.\n")
	}

	return b.String()
}

func selectResponseReferences(userPrompt, reply string, data *ScopedSummaryData) []ContextReference {
	if data == nil || (len(data.Projects) == 0 && len(data.Tasks) == 0 && len(data.Sprints) == 0) {
		return nil
	}
	const maxRefs = 8
	refs := make([]ContextReference, 0, maxRefs)
	seen := make(map[string]bool)
	lowerReply := strings.ToLower(reply + "\n" + userPrompt)

	addRef := func(ref ContextReference) {
		if len(refs) >= maxRefs || seen[ref.ID] || ref.URL == "" {
			return
		}
		seen[ref.ID] = true
		refs = append(refs, ref)
	}

	// Prioritize tasks explicitly cited by title, key, or ID in the reply or query.
	for _, t := range data.Tasks {
		if strings.Contains(lowerReply, strings.ToLower(t.ID.String())) ||
			strings.Contains(lowerReply, strings.ToLower(t.Key)) ||
			strings.Contains(lowerReply, strings.ToLower(t.Slug)) ||
			strings.Contains(lowerReply, strings.ToLower(t.Title)) {
			addRef(ContextReference{
				ID:        t.ID.String(),
				Type:      "task",
				Key:       t.Key,
				Title:     t.Title,
				Subtitle:  fmt.Sprintf("%s · %s · %s", t.ProjectName, t.StatusName, t.Priority),
				URL:       taskDetailURL(t.WorkspaceSlug, t.ProjectSlug, t.Slug, t.ID.String()),
				ProjectID: t.ProjectID.String(),
			})
		}
	}

	for _, sp := range data.Sprints {
		if strings.Contains(lowerReply, strings.ToLower(sp.ID.String())) ||
			strings.Contains(lowerReply, strings.ToLower(sp.Name)) {
			addRef(ContextReference{
				ID:        sp.ID.String(),
				Type:      "sprint",
				Title:     sp.Name,
				Subtitle:  fmt.Sprintf("%s · %d/%d done", sp.ProjectName, sp.DoneTasks, sp.TotalTasks),
				URL:       sprintDetailURL(sp.WorkspaceSlug, sp.ProjectSlug, sp.ID.String()),
				ProjectID: sp.ProjectID.String(),
			})
		}
	}

	// Include top accessible tasks/projects only when the user explicitly asks for a summary, overview, or list.
	lowerPrompt := strings.ToLower(userPrompt)
	summaryIntent := strings.Contains(lowerPrompt, "summar") ||
		strings.Contains(lowerPrompt, "overview") ||
		strings.Contains(lowerPrompt, "overdue") ||
		strings.Contains(lowerPrompt, "backlog") ||
		strings.Contains(lowerPrompt, "how many task") ||
		strings.Contains(lowerPrompt, "how many project") ||
		strings.Contains(lowerPrompt, "how many workspace") ||
		strings.Contains(lowerPrompt, "list task") ||
		strings.Contains(lowerPrompt, "list all task") ||
		strings.Contains(lowerPrompt, "show task") ||
		strings.Contains(lowerPrompt, "what task") ||
		strings.Contains(lowerPrompt, "which task") ||
		strings.Contains(lowerPrompt, "list project") ||
		strings.Contains(lowerPrompt, "show project") ||
		strings.Contains(lowerPrompt, "sprint progress") ||
		strings.Contains(lowerPrompt, "sprint status") ||
		strings.Contains(lowerPrompt, "project status")
	if summaryIntent {
		for _, t := range data.Tasks {
			addRef(ContextReference{
				ID:        t.ID.String(),
				Type:      "task",
				Key:       t.Key,
				Title:     t.Title,
				Subtitle:  fmt.Sprintf("%s · %s · %s", t.ProjectName, t.StatusName, t.Priority),
				URL:       taskDetailURL(t.WorkspaceSlug, t.ProjectSlug, t.Slug, t.ID.String()),
				ProjectID: t.ProjectID.String(),
			})
		}
		for _, p := range data.Projects {
			addRef(ContextReference{
				ID:          p.ID.String(),
				Type:        "project",
				Key:         p.TaskPrefix,
				Title:       p.Name,
				Subtitle:    fmt.Sprintf("%s · %s", p.WorkspaceName, p.Visibility),
				URL:         projectBoardURL(p.WorkspaceSlug, p.Slug),
				WorkspaceID: p.WorkspaceID.String(),
				ProjectID:   p.ID.String(),
			})
		}
	}

	return refs
}

