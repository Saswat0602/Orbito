package ai_chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// TaskCreateInput carries parameters needed by TaskMutator to create a task under caller RBAC.
type TaskCreateInput struct {
	ProjectID   string
	Title       string
	Description *string
	Type        *string
	Priority    *string
	DueDate     *string
	StatusID    *string
	SprintID    *string
	AssigneeIDs []string
}

// TaskUpdateInput carries parameters needed by TaskMutator to update a task under caller RBAC.
type TaskUpdateInput struct {
	Title           *string
	Description     *string
	Type            *string
	Priority        *string
	DueDate         *string
	StatusID        *string
	SprintID        *string
	AssigneeIDs     *[]string
	ExpectedVersion *int32
}

// TaskMutationResult summarizes the persisted task returned by TaskMutator.
type TaskMutationResult struct {
	ID      string
	Title   string
	Slug    string
	TaskURL string
}

// TaskMutator delegates confirmed AI task changes to the tasks domain service so all RBAC and validation rules run.
type TaskMutator interface {
	CreateTask(ctx context.Context, input TaskCreateInput, userID uuid.UUID, isSuperAdmin bool) (*TaskMutationResult, error)
	UpdateTask(ctx context.Context, taskID string, input TaskUpdateInput, userID uuid.UUID, isSuperAdmin bool) (*TaskMutationResult, error)
}

// AttachTaskMutator wires a task service adapter onto ai_chat.Service.
func AttachTaskMutator(svc Service, mutator TaskMutator) {
	if s, ok := svc.(*service); ok {
		s.taskMutator = mutator
	}
}

var (
	fencedActionsRe         = regexp.MustCompile("(?s)```orbito-actions\\s*(.*?)\\s*```")
	xmlActionsRe            = regexp.MustCompile("(?s)<orbito-actions>\\s*(.*?)\\s*</orbito-actions>")
	genericFencedBlockRe    = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")
	unclosedOrbitoActionsRe = regexp.MustCompile("(?s)```orbito-actions.*$")
	validPriorities         = map[string]bool{"LOWEST": true, "LOW": true, "MEDIUM": true, "HIGH": true, "HIGHEST": true}
	validTaskTypes          = map[string]bool{"TASK": true, "STORY": true, "BUG": true, "EPIC": true, "SUBTASK": true}
)

type rawProposedAction struct {
	ActionType string           `json:"actionType"`
	TaskID     string           `json:"taskId"`
	ProjectID  string           `json:"projectId"`
	Summary    string           `json:"summary"`
	Changes    TaskChangeFields `json:"changes"`
}

func (s *service) processReply(userPrompt, reply string, data *ScopedSummaryData) (string, []ContextReference, []ProposedTaskAction) {
	cleanReply, rawProposals := extractRawProposals(reply)
	proposals := validateAndEnrichProposals(rawProposals, data)
	refs := selectResponseReferences(userPrompt, cleanReply, data)
	return cleanReply, refs, proposals
}

func parseActionBlock(block string) []rawProposedAction {
	trimmed := strings.TrimSpace(block)
	if trimmed == "" {
		return nil
	}
	var list []rawProposedAction
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		valid := make([]rawProposedAction, 0, len(list))
		for _, item := range list {
			at := strings.ToUpper(strings.TrimSpace(item.ActionType))
			if at == "CREATE_TASK" || at == "UPDATE_TASK" {
				valid = append(valid, item)
			}
		}
		if len(valid) > 0 {
			return valid
		}
	}
	var single rawProposedAction
	if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
		at := strings.ToUpper(strings.TrimSpace(single.ActionType))
		if at == "CREATE_TASK" || at == "UPDATE_TASK" {
			return []rawProposedAction{single}
		}
	}
	return nil
}

func extractRawProposals(reply string) (string, []rawProposedAction) {
	var actions []rawProposedAction
	cleaned := fencedActionsRe.ReplaceAllStringFunc(reply, func(match string) string {
		if sub := fencedActionsRe.FindStringSubmatch(match); len(sub) == 2 {
			actions = append(actions, parseActionBlock(sub[1])...)
		}
		return ""
	})
	cleaned = xmlActionsRe.ReplaceAllStringFunc(cleaned, func(match string) string {
		if sub := xmlActionsRe.FindStringSubmatch(match); len(sub) == 2 {
			actions = append(actions, parseActionBlock(sub[1])...)
		}
		return ""
	})
	// Some LLM providers emit ```json instead of ```orbito-actions; strip and parse only if it contains valid task actions.
	cleaned = genericFencedBlockRe.ReplaceAllStringFunc(cleaned, func(match string) string {
		sub := genericFencedBlockRe.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		if parsed := parseActionBlock(sub[1]); len(parsed) > 0 {
			actions = append(actions, parsed...)
			return ""
		}
		return match
	})
	cleaned = unclosedOrbitoActionsRe.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned), actions
}

func validateAndEnrichProposals(raw []rawProposedAction, data *ScopedSummaryData) []ProposedTaskAction {
	if len(raw) == 0 || data == nil {
		return nil
	}
	tasksByID := make(map[string]ScopedTaskInfo, len(data.Tasks))
	tasksByKey := make(map[string]ScopedTaskInfo, len(data.Tasks))
	for _, t := range data.Tasks {
		tasksByID[strings.ToLower(t.ID.String())] = t
		if t.Key != "" {
			tasksByKey[strings.ToLower(t.Key)] = t
		}
		if t.Slug != "" {
			tasksByKey[strings.ToLower(t.Slug)] = t
		}
	}
	projectsByID := make(map[string]ScopedProjectInfo, len(data.Projects))
	for _, p := range data.Projects {
		projectsByID[strings.ToLower(p.ID.String())] = p
	}

	out := make([]ProposedTaskAction, 0, len(raw))
	for _, item := range raw {
		actionType := strings.ToUpper(strings.TrimSpace(item.ActionType))
		switch actionType {
		case "UPDATE_TASK":
			task, ok := resolveScopedTask(item.TaskID, tasksByID, tasksByKey)
			if !ok {
				continue // Drop unverified or cross-tenant targets cleanly.
			}
			changes, diffs := normalizeAndDiffUpdate(task, item.Changes, data)
			if len(diffs) == 0 {
				continue
			}
			ver := task.Version
			summary := strings.TrimSpace(item.Summary)
			if summary == "" {
				summary = fmt.Sprintf("Update %s (%s)", task.Key, task.Title)
			}
			out = append(out, ProposedTaskAction{
				ProposalID:      uuid.NewString(),
				ActionType:      "UPDATE_TASK",
				TaskID:          task.ID.String(),
				TaskKey:         task.Key,
				TaskTitle:       task.Title,
				TaskURL:         taskDetailURL(task.WorkspaceSlug, task.ProjectSlug, task.Slug, task.ID.String()),
				ProjectID:       task.ProjectID.String(),
				ProjectName:     task.ProjectName,
				Summary:         summary,
				ExpectedVersion: &ver,
				Changes:         changes,
				Diffs:           diffs,
			})
		case "CREATE_TASK":
			proj, ok := resolveScopedProject(item.ProjectID, projectsByID, data.Projects)
			if !ok || item.Changes.Title == nil || strings.TrimSpace(*item.Changes.Title) == "" {
				continue
			}
			changes, diffs := normalizeAndDiffCreate(proj, item.Changes, data)
			summary := strings.TrimSpace(item.Summary)
			if summary == "" {
				summary = fmt.Sprintf("Create task \"%s\" in %s", *changes.Title, proj.Name)
			}
			out = append(out, ProposedTaskAction{
				ProposalID:  uuid.NewString(),
				ActionType:  "CREATE_TASK",
				TaskTitle:   *changes.Title,
				ProjectID:   proj.ID.String(),
				ProjectName: proj.Name,
				Summary:     summary,
				Changes:     changes,
				Diffs:       diffs,
			})
		}
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func resolveScopedTask(rawID string, byID, byKey map[string]ScopedTaskInfo) (ScopedTaskInfo, bool) {
	k := strings.ToLower(strings.TrimSpace(rawID))
	if k == "" {
		return ScopedTaskInfo{}, false
	}
	if t, ok := byID[k]; ok {
		return t, true
	}
	t, ok := byKey[k]
	return t, ok
}

func resolveScopedProject(rawID string, byID map[string]ScopedProjectInfo, all []ScopedProjectInfo) (ScopedProjectInfo, bool) {
	k := strings.ToLower(strings.TrimSpace(rawID))
	if k != "" {
		p, ok := byID[k]
		return p, ok
	}
	if len(all) == 1 {
		return all[0], true
	}
	return ScopedProjectInfo{}, false
}

func findProjectStatus(projectID uuid.UUID, statusID, statusName *string, data *ScopedSummaryData) (id string, name string, found bool) {
	targetID := ""
	if statusID != nil {
		targetID = strings.TrimSpace(*statusID)
	}
	targetName := ""
	if statusName != nil {
		targetName = strings.TrimSpace(*statusName)
	}
	for _, st := range data.Statuses {
		if st.ProjectID != projectID {
			continue
		}
		if targetID != "" && strings.EqualFold(st.ID.String(), targetID) {
			return st.ID.String(), st.Name, true
		}
		if targetName != "" && strings.EqualFold(st.Name, targetName) {
			return st.ID.String(), st.Name, true
		}
	}
	return "", "", false
}

func findProjectSprint(projectID uuid.UUID, sprintID, sprintName *string, data *ScopedSummaryData) (id string, name string, found bool) {
	targetID := ""
	if sprintID != nil {
		targetID = strings.TrimSpace(*sprintID)
	}
	targetName := ""
	if sprintName != nil {
		targetName = strings.TrimSpace(*sprintName)
	}
	for _, sp := range data.Sprints {
		if sp.ProjectID != projectID {
			continue
		}
		if targetID != "" && strings.EqualFold(sp.ID.String(), targetID) {
			return sp.ID.String(), sp.Name, true
		}
		if targetName != "" && strings.EqualFold(sp.Name, targetName) {
			return sp.ID.String(), sp.Name, true
		}
	}
	return "", "", false
}

func normalizeAndDiffUpdate(task ScopedTaskInfo, raw TaskChangeFields, data *ScopedSummaryData) (TaskChangeFields, []ProposedFieldDiff) {
	var clean TaskChangeFields
	var diffs []ProposedFieldDiff

	if raw.Title != nil {
		val := strings.TrimSpace(*raw.Title)
		if val != "" && val != task.Title {
			clean.Title = &val
			diffs = append(diffs, ProposedFieldDiff{Field: "title", Label: "Title", Before: task.Title, After: val})
		}
	}
	if raw.Description != nil {
		val := strings.TrimSpace(*raw.Description)
		clean.Description = &val
		diffs = append(diffs, ProposedFieldDiff{Field: "description", Label: "Description", Before: "(existing)", After: truncatePreview(val, 80)})
	}
	if raw.StatusID != nil || raw.StatusName != nil {
		if stID, stName, ok := findProjectStatus(task.ProjectID, raw.StatusID, raw.StatusName, data); ok && stID != task.StatusID.String() {
			clean.StatusID = &stID
			clean.StatusName = &stName
			diffs = append(diffs, ProposedFieldDiff{Field: "status", Label: "Status", Before: task.StatusName, After: stName})
		}
	}
	if raw.Priority != nil {
		p := strings.ToUpper(strings.TrimSpace(*raw.Priority))
		if validPriorities[p] && p != task.Priority {
			clean.Priority = &p
			diffs = append(diffs, ProposedFieldDiff{Field: "priority", Label: "Priority", Before: task.Priority, After: p})
		}
	}
	if raw.Type != nil {
		tp := strings.ToUpper(strings.TrimSpace(*raw.Type))
		if validTaskTypes[tp] && tp != task.Type {
			clean.Type = &tp
			diffs = append(diffs, ProposedFieldDiff{Field: "type", Label: "Type", Before: task.Type, After: tp})
		}
	}
	if raw.DueDate != nil {
		d := strings.TrimSpace(*raw.DueDate)
		beforeDue := "None"
		if task.DueDate != nil {
			beforeDue = task.DueDate.Format("2006-01-02")
		}
		if d != "" && d != beforeDue {
			clean.DueDate = &d
			diffs = append(diffs, ProposedFieldDiff{Field: "dueDate", Label: "Due Date", Before: beforeDue, After: d})
		}
	}
	if raw.SprintID != nil || raw.SprintName != nil {
		if spID, spName, ok := findProjectSprint(task.ProjectID, raw.SprintID, raw.SprintName, data); ok {
			beforeSprint := task.SprintName
			if beforeSprint == "" {
				beforeSprint = "Backlog"
			}
			clean.SprintID = &spID
			clean.SprintName = &spName
			diffs = append(diffs, ProposedFieldDiff{Field: "sprint", Label: "Sprint", Before: beforeSprint, After: spName})
		}
	}
	if raw.AssigneeIDs != nil {
		if ids, names := resolveProjectAssignees(task.ProjectID, *raw.AssigneeIDs, data); len(ids) > 0 {
			clean.AssigneeIDs = &ids
			beforeAssignees := task.AssigneeNames
			if beforeAssignees == "" {
				beforeAssignees = "Unassigned"
			}
			diffs = append(diffs, ProposedFieldDiff{Field: "assignees", Label: "Assignees", Before: beforeAssignees, After: strings.Join(names, ", ")})
		}
	}
	return clean, diffs
}

func resolveProjectAssignees(projectID uuid.UUID, rawTargets []string, data *ScopedSummaryData) ([]string, []string) {
	if len(rawTargets) == 0 {
		return nil, nil
	}
	var members []ScopedMemberInfo
	if data != nil {
		for _, m := range data.Members {
			if m.ProjectID == projectID {
				members = append(members, m)
			}
		}
	}

	seen := make(map[string]bool)
	ids := make([]string, 0, len(rawTargets))
	names := make([]string, 0, len(rawTargets))
	addResolved := func(id, name string) {
		if seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
		names = append(names, name)
	}

	for _, raw := range rawTargets {
		target := strings.TrimSpace(raw)
		if target == "" {
			continue
		}
		if len(members) == 0 {
			if parsed, err := uuid.Parse(target); err == nil {
				addResolved(parsed.String(), "Selected member")
			}
			continue
		}
		lower := strings.ToLower(target)
		var matched *ScopedMemberInfo
		for i := range members {
			m := &members[i]
			if strings.EqualFold(m.UserID.String(), target) ||
				strings.EqualFold(m.Email, target) ||
				strings.EqualFold(m.Name, target) {
				matched = m
				break
			}
		}
		if matched == nil {
			var prefixMatches []*ScopedMemberInfo
			for i := range members {
				m := &members[i]
				if strings.HasPrefix(strings.ToLower(m.Name), lower) || strings.HasPrefix(strings.ToLower(m.Email), lower) {
					prefixMatches = append(prefixMatches, m)
				}
			}
			if len(prefixMatches) == 1 {
				matched = prefixMatches[0]
			}
		}
		if matched != nil {
			addResolved(matched.UserID.String(), matched.Name)
		}
	}
	return ids, names
}

func normalizeAndDiffCreate(proj ScopedProjectInfo, raw TaskChangeFields, data *ScopedSummaryData) (TaskChangeFields, []ProposedFieldDiff) {
	title := strings.TrimSpace(*raw.Title)
	clean := TaskChangeFields{Title: &title}
	diffs := []ProposedFieldDiff{{Field: "title", Label: "Title", Before: "New", After: title}}

	if raw.Description != nil {
		val := strings.TrimSpace(*raw.Description)
		if val != "" {
			clean.Description = &val
			diffs = append(diffs, ProposedFieldDiff{Field: "description", Label: "Description", Before: "None", After: truncatePreview(val, 80)})
		}
	}
	if raw.StatusID != nil || raw.StatusName != nil {
		if stID, stName, ok := findProjectStatus(proj.ID, raw.StatusID, raw.StatusName, data); ok {
			clean.StatusID = &stID
			clean.StatusName = &stName
			diffs = append(diffs, ProposedFieldDiff{Field: "status", Label: "Status", Before: "Default", After: stName})
		}
	}
	if raw.Priority != nil {
		p := strings.ToUpper(strings.TrimSpace(*raw.Priority))
		if validPriorities[p] {
			clean.Priority = &p
			diffs = append(diffs, ProposedFieldDiff{Field: "priority", Label: "Priority", Before: "MEDIUM", After: p})
		}
	}
	if raw.Type != nil {
		tp := strings.ToUpper(strings.TrimSpace(*raw.Type))
		if validTaskTypes[tp] {
			clean.Type = &tp
			diffs = append(diffs, ProposedFieldDiff{Field: "type", Label: "Type", Before: "TASK", After: tp})
		}
	}
	if raw.DueDate != nil {
		d := strings.TrimSpace(*raw.DueDate)
		if d != "" {
			clean.DueDate = &d
			diffs = append(diffs, ProposedFieldDiff{Field: "dueDate", Label: "Due Date", Before: "None", After: d})
		}
	}
	if raw.SprintID != nil || raw.SprintName != nil {
		if spID, spName, ok := findProjectSprint(proj.ID, raw.SprintID, raw.SprintName, data); ok {
			clean.SprintID = &spID
			clean.SprintName = &spName
			diffs = append(diffs, ProposedFieldDiff{Field: "sprint", Label: "Sprint", Before: "Backlog", After: spName})
		}
	}
	if raw.AssigneeIDs != nil {
		if ids, names := resolveProjectAssignees(proj.ID, *raw.AssigneeIDs, data); len(ids) > 0 {
			clean.AssigneeIDs = &ids
			diffs = append(diffs, ProposedFieldDiff{Field: "assignees", Label: "Assignees", Before: "Unassigned", After: strings.Join(names, ", ")})
		}
	}
	return clean, diffs
}

func truncatePreview(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// ApplyChanges executes user-confirmed AI task proposals strictly under the caller's RBAC permissions.
func (s *service) ApplyChanges(ctx context.Context, userID uuid.UUID, isSuperAdmin bool, req ApplyChangesRequest) (*ApplyChangesResponse, error) {
	if s.taskMutator == nil {
		return nil, apperror.New(http.StatusServiceUnavailable, "Service Unavailable", "Task mutation engine is unavailable")
	}
	if len(req.Actions) == 0 {
		return nil, apperror.BadRequest("At least one action is required")
	}

	results := make([]AppliedActionResult, 0, len(req.Actions))
	var firstErr error
	succeeded := 0

	for _, action := range req.Actions {
		var res *TaskMutationResult
		var err error
		switch action.ActionType {
		case "UPDATE_TASK":
			if strings.TrimSpace(action.TaskID) == "" {
				err = apperror.BadRequest("taskId is required for UPDATE_TASK")
			} else {
				res, err = s.taskMutator.UpdateTask(ctx, action.TaskID, TaskUpdateInput{
					Title:           action.Changes.Title,
					Description:     action.Changes.Description,
					Type:            action.Changes.Type,
					Priority:        action.Changes.Priority,
					DueDate:         action.Changes.DueDate,
					StatusID:        action.Changes.StatusID,
					SprintID:        action.Changes.SprintID,
					AssigneeIDs:     action.Changes.AssigneeIDs,
					ExpectedVersion: action.ExpectedVersion,
				}, userID, isSuperAdmin)
			}
		case "CREATE_TASK":
			if strings.TrimSpace(action.ProjectID) == "" || action.Changes.Title == nil || strings.TrimSpace(*action.Changes.Title) == "" {
				err = apperror.BadRequest("projectId and title are required for CREATE_TASK")
			} else {
				var assignees []string
				if action.Changes.AssigneeIDs != nil {
					assignees = *action.Changes.AssigneeIDs
				}
				res, err = s.taskMutator.CreateTask(ctx, TaskCreateInput{
					ProjectID:   action.ProjectID,
					Title:       strings.TrimSpace(*action.Changes.Title),
					Description: action.Changes.Description,
					Type:        action.Changes.Type,
					Priority:    action.Changes.Priority,
					DueDate:     action.Changes.DueDate,
					StatusID:    action.Changes.StatusID,
					SprintID:    action.Changes.SprintID,
					AssigneeIDs: assignees,
				}, userID, isSuperAdmin)
			}
		default:
			err = apperror.BadRequest("Unsupported AI action type")
		}

		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			msg := err.Error()
			results = append(results, AppliedActionResult{
				ProposalID: action.ProposalID,
				ActionType: action.ActionType,
				TaskID:     action.TaskID,
				Success:    false,
				Error:      &msg,
			})
			continue
		}

		succeeded++
		outItem := AppliedActionResult{
			ProposalID: action.ProposalID,
			ActionType: action.ActionType,
			Success:    true,
		}
		if res != nil {
			outItem.TaskID = res.ID
			outItem.Title = res.Title
			outItem.TaskURL = res.TaskURL
		}
		results = append(results, outItem)
	}

	if succeeded == 0 && firstErr != nil {
		return nil, firstErr
	}
	return &ApplyChangesResponse{
		Success: succeeded > 0,
		Results: results,
	}, nil
}
