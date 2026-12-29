package tasks

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/sanitize"
)

func (s *service) BulkCreate(ctx context.Context, req BulkCreateTasksRequest, userID uuid.UUID, isSuperAdmin bool) (*BulkCreateResponse, error) {
	projectID := uuid.MustParse(req.ProjectID)
	statusID := uuid.MustParse(req.StatusID)

	meta, err := s.repo.GetProjectMeta(ctx, projectID)
	if err != nil {
		return nil, apperror.NotFound("Project not found")
	}
	canChange, err := s.repo.GetProjectAccessForCreate(ctx, projectID, userID, isSuperAdmin)
	if err != nil {
		return nil, err
	}
	if !canChange {
		return nil, apperror.Forbidden("Insufficient permissions to create task in this project")
	}

	var sprintUUID pgtype.UUID
	if req.SprintID != nil && *req.SprintID != "" {
		sid := uuid.MustParse(*req.SprintID)
		sprintUUID = pgtype.UUID{Bytes: sid, Valid: true}
	} else {
		sprintUUID, err = s.repo.GetDefaultSprintID(ctx, projectID)
		if err != nil {
			return nil, err
		}
	}

	items := make([]CreateTxInput, 0, len(req.Tasks))
	for _, t := range req.Tasks {
		taskType := sqlc.TaskTypeTASK
		if t.Type != nil && *t.Type != "" {
			taskType = sqlc.TaskType(*t.Type)
		}
		priority := sqlc.TaskPriorityMEDIUM
		if t.Priority != nil && *t.Priority != "" {
			priority = sqlc.TaskPriority(*t.Priority)
		}
		var desc pgtype.Text
		if t.Description != nil {
			desc = pgtype.Text{String: sanitize.HTML(*t.Description), Valid: true}
		}
		var dueTS pgtype.Timestamp
		if t.DueDate != nil && *t.DueDate != "" {
			parsed, ok := parseISO8601(*t.DueDate)
			if !ok {
				return nil, apperror.BadRequest("dueDate must be a valid ISO 8601 date string")
			}
			dueTS = pgtype.Timestamp{Time: parsed, Valid: true}
		}
		items = append(items, CreateTxInput{
			TaskID:         uuid.New(),
			Title:          sanitize.Text(t.Title),
			Description:    desc,
			Type:           taskType,
			Priority:       priority,
			DueDate:        dueTS,
			ProjectID:      projectID,
			WorkspaceID:    meta.WorkspaceID,
			OrganizationID: meta.OrganizationID,
			StatusID:       &statusID,
			SprintID:       sprintUUID,
			UserID:         userID,
		})
	}

	createdIDs, err := s.repo.BulkCreateTasksTx(ctx, projectID, statusID, sprintUUID, items)
	if err != nil {
		return nil, fmt.Errorf("bulk create tasks: %w", err)
	}
	hydrated, _ := s.hydrateTaskListByIDs(ctx, createdIDs)
	for i := range hydrated {
		t := &hydrated[i]
		if s.emitter != nil {
			s.emitter.EmitTaskCreated(t.ProjectID, t)
		}
		if s.activity != nil {
			_ = s.activity.LogTaskCreated(ctx, t.ID, t.Title, t.Slug, t, userID)
		}
		if s.automation != nil {
			if tid, pErr := uuid.Parse(t.ID); pErr == nil {
				if pid, ppErr := uuid.Parse(t.ProjectID); ppErr == nil {
					uid := userID
					s.automation.HandleTaskCreated(ctx, tid, pid, map[string]any{"title": t.Title}, &uid)
				}
			}
		}
	}
	return &BulkCreateResponse{
		Message: "Tasks created successfully",
		Count:   len(hydrated),
		Tasks:   hydrated,
	}, nil
}

func parseUUIDSlice(raw []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, apperror.BadRequest("Invalid UUID: " + s)
		}
		out = append(out, id)
	}
	return out, nil
}

func parseOptUUID(raw *string) (*uuid.UUID, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		return nil, apperror.BadRequest("Invalid UUID: " + *raw)
	}
	return &id, nil
}

func (s *service) BulkDeleteTasks(ctx context.Context, req BulkDeleteTasksRequest, userID uuid.UUID, isSuperAdmin bool) (*BulkDeleteResponse, error) {
	if len(req.TaskIDs) == 0 && !req.All {
		return nil, apperror.BadRequest(`No task IDs provided and "all" flag not set`)
	}
	explicitIDs, err := parseUUIDSlice(req.TaskIDs)
	if err != nil {
		return nil, err
	}
	excludedIDs, err := parseUUIDSlice(req.ExcludedIDs)
	if err != nil {
		return nil, err
	}
	projID, err := parseOptUUID(req.ProjectID)
	if err != nil {
		return nil, err
	}

	targetIDs, err := s.repo.ResolveBulkTaskIDs(ctx, req.All, explicitIDs, excludedIDs, projID, nil, nil, "", nil, nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("resolve bulk delete targets: %w", err)
	}

	deletable := make([]uuid.UUID, 0, len(targetIDs))
	failed := make([]FailedTaskItem, 0)
	foundSet := make(map[uuid.UUID]struct{}, len(targetIDs))

	for _, tid := range targetIDs {
		accessRow, acc, aErr := s.requireTaskAccess(ctx, tid.String(), userID, isSuperAdmin)
		if aErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: aErr.Error()})
			continue
		}
		foundSet[accessRow.ID] = struct{}{}
		if acc.isElevated {
			deletable = append(deletable, accessRow.ID)
		} else {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: "Insufficient permissions"})
		}
	}

	if !req.All {
		for _, id := range explicitIDs {
			if _, ok := foundSet[id]; !ok {
				alreadyFailed := false
				for _, f := range failed {
					if f.ID == id.String() {
						alreadyFailed = true
						break
					}
				}
				if !alreadyFailed {
					failed = append(failed, FailedTaskItem{ID: id.String(), Reason: "Task not found"})
				}
			}
		}
	}

	var deletedCount int64
	if len(deletable) > 0 {
		existingToDelete, _ := s.hydrateTaskListByIDs(ctx, deletable)
		deletedCount, err = s.repo.BulkDeleteByIDs(ctx, deletable)
		if err != nil {
			return nil, fmt.Errorf("bulk delete tasks: %w", err)
		}
		for i := range existingToDelete {
			t := &existingToDelete[i]
			if s.emitter != nil {
				s.emitter.EmitTaskDeleted(t.ProjectID, t.ID)
			}
			if s.activity != nil {
				_ = s.activity.LogTaskDeleted(ctx, t.ID, t.Title, t, userID)
			}
		}
	}

	return &BulkDeleteResponse{
		DeletedCount: deletedCount,
		FailedTasks:  failed,
	}, nil
}

func (s *service) BulkUpdateTasksStatus(ctx context.Context, req BulkUpdateTasksStatusRequest, userID uuid.UUID, isSuperAdmin bool) (*BulkUpdateStatusResponse, error) {
	if len(req.TaskIDs) == 0 && !req.All {
		return nil, apperror.BadRequest(`No task IDs provided and "all" flag not set`)
	}
	explicitIDs, err := parseUUIDSlice(req.TaskIDs)
	if err != nil {
		return nil, err
	}
	excludedIDs, err := parseUUIDSlice(req.ExcludedIDs)
	if err != nil {
		return nil, err
	}
	projID, err := parseOptUUID(req.ProjectID)
	if err != nil {
		return nil, err
	}
	wsID, err := parseOptUUID(req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	sprintID, err := parseOptUUID(req.SprintID)
	if err != nil {
		return nil, err
	}
	targetStatusID, err := parseOptUUID(req.StatusID)
	if err != nil {
		return nil, err
	}

	var globalTargetName string
	if targetStatusID != nil {
		st, stErr := s.repo.GetStatusByID(ctx, *targetStatusID)
		if stErr != nil {
			return nil, apperror.NotFound("Target status not found")
		}
		globalTargetName = st.Name
	}

	searchStr := ""
	if req.Search != nil {
		searchStr = *req.Search
	}

	targetIDs, err := s.repo.ResolveBulkTaskIDs(
		ctx, req.All, explicitIDs, excludedIDs, projID, wsID, sprintID,
		searchStr, parseCSV(req.Statuses), parseCSV(req.Priorities), parseCSV(req.Types), parseCSV(req.Assignees), parseCSV(req.Reporters),
	)
	if err != nil {
		return nil, fmt.Errorf("resolve bulk update targets: %w", err)
	}

	updatedIDs := make([]uuid.UUID, 0, len(targetIDs))
	failed := make([]FailedTaskItem, 0)

	for _, tid := range targetIDs {
		taskRow, acc, aErr := s.requireTaskAccess(ctx, tid.String(), userID, isSuperAdmin)
		if aErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: aErr.Error()})
			continue
		}
		if !acc.canChange {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: "Insufficient permissions to update this task"})
			continue
		}

		appliedStatus, sErr := s.repo.FindStatusInWorkflowByIDOrName(ctx, taskRow.ProjectID, targetStatusID)
		if sErr != nil {
			reason := `No "Done" status found for this project workflow`
			if targetStatusID != nil {
				name := globalTargetName
				if name == "" {
					name = "Unknown"
				}
				reason = fmt.Sprintf(`Status %q is not available for this project's workflow`, name)
			}
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: reason})
			continue
		}

		params := sqlc.UpdateTaskCoreByIDParams{
			ID:          tid,
			ProjectID:   taskRow.ProjectID,
			StatusID:    pgtype.UUID{Bytes: appliedStatus.ID, Valid: true},
			UpdatedByID: pgtype.UUID{Bytes: userID, Valid: true},
		}
		if uErr := s.repo.UpdateTaskTx(ctx, params, nil, nil, nil); uErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: uErr.Error()})
			continue
		}
		updatedIDs = append(updatedIDs, tid)
	}

	updatedTasks, _ := s.hydrateTaskListByIDs(ctx, updatedIDs)
	for i := range updatedTasks {
		t := &updatedTasks[i]
		statusName := ""
		statusID := ""
		if t.Status != nil {
			statusName = t.Status.Name
			statusID = t.Status.ID
		}
		if s.emitter != nil {
			s.emitter.EmitTaskUpdated(t.ProjectID, t.ID, t)
			if ext, ok := s.emitter.(ExtendedEventEmitter); ok && statusID != "" {
				ext.EmitTaskStatusChanged(t.ProjectID, t.ID, map[string]any{"newStatus": statusName, "statusId": statusID})
			}
		}
		if s.activity != nil && statusName != "" {
			_ = s.activity.LogTaskStatusChanged(ctx, t.ID, t.Title, "", statusName, userID)
		}
		if tid, pErr := uuid.Parse(t.ID); pErr == nil {
			if s.notifier != nil && statusName != "" {
				_ = s.notifier.NotifyTaskStatusChanged(ctx, tid, "", statusName, userID)
			}
			if s.automation != nil && statusID != "" {
				if pid, ppErr := uuid.Parse(t.ProjectID); ppErr == nil {
					s.automation.HandleTaskStatusChanged(ctx, tid, pid, map[string]any{"newStatus": statusName, "statusId": statusID}, userID)
				}
			}
		}
	}
	return &BulkUpdateStatusResponse{
		UpdatedCount: len(updatedTasks),
		UpdatedTasks: updatedTasks,
		FailedTasks:  failed,
	}, nil
}

func (s *service) BulkUpdateTasksFields(ctx context.Context, req BulkUpdateTasksFieldsRequest, userID uuid.UUID, isSuperAdmin bool) (*BulkUpdateStatusResponse, error) {
	if len(req.TaskIDs) == 0 && !req.All {
		return nil, apperror.BadRequest(`No task IDs provided and "all" flag not set`)
	}
	if req.Priority == nil && req.SprintID == nil && !req.ClearSprint && req.StatusID == nil {
		return nil, apperror.BadRequest("At least one field (priority, sprintId, clearSprint, or statusId) must be specified")
	}

	explicitIDs, err := parseUUIDSlice(req.TaskIDs)
	if err != nil {
		return nil, err
	}
	excludedIDs, err := parseUUIDSlice(req.ExcludedIDs)
	if err != nil {
		return nil, err
	}
	projID, err := parseOptUUID(req.ProjectID)
	if err != nil {
		return nil, err
	}
	wsID, err := parseOptUUID(req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	targetStatusID, err := parseOptUUID(req.StatusID)
	if err != nil {
		return nil, err
	}
	targetSprintID, err := parseOptUUID(req.SprintID)
	if err != nil {
		return nil, err
	}

	targetIDs, err := s.repo.ResolveBulkTaskIDs(
		ctx, req.All, explicitIDs, excludedIDs, projID, wsID, nil,
		"", nil, nil, nil, nil, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("resolve bulk update targets: %w", err)
	}

	updatedIDs := make([]uuid.UUID, 0, len(targetIDs))
	failed := make([]FailedTaskItem, 0)
	for _, tid := range targetIDs {
		taskRow, acc, aErr := s.requireTaskAccess(ctx, tid.String(), userID, isSuperAdmin)
		if aErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: aErr.Error()})
			continue
		}
		if !acc.canChange {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: "Insufficient permissions to update this task"})
			continue
		}

		params := sqlc.UpdateTaskCoreByIDParams{
			ID:          tid,
			ProjectID:   taskRow.ProjectID,
			UpdatedByID: pgtype.UUID{Bytes: userID, Valid: true},
		}
		if req.Priority != nil {
			params.Priority = sqlc.NullTaskPriority{TaskPriority: sqlc.TaskPriority(*req.Priority), Valid: true}
		}
		if req.ClearSprint {
			params.ClearSprintID = true
		} else if targetSprintID != nil {
			params.SprintID = pgtype.UUID{Bytes: *targetSprintID, Valid: true}
		}
		if targetStatusID != nil {
			appliedStatus, sErr := s.repo.FindStatusInWorkflowByIDOrName(ctx, taskRow.ProjectID, targetStatusID)
			if sErr != nil {
				failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: "Target status is not valid for this project workflow"})
				continue
			}
			params.StatusID = pgtype.UUID{Bytes: appliedStatus.ID, Valid: true}
		}

		if uErr := s.repo.UpdateTaskTx(ctx, params, nil, nil, nil); uErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: uErr.Error()})
			continue
		}
		updatedIDs = append(updatedIDs, tid)
	}

	updatedTasks, _ := s.hydrateTaskListByIDs(ctx, updatedIDs)
	for i := range updatedTasks {
		t := &updatedTasks[i]
		if s.emitter != nil {
			s.emitter.EmitTaskUpdated(t.ProjectID, t.ID, t)
		}
		if s.activity != nil {
			_ = s.activity.LogTaskUpdated(ctx, t.ID, t.Title, nil, t, userID)
		}
		if s.automation != nil {
			if tid, pErr := uuid.Parse(t.ID); pErr == nil {
				if pid, ppErr := uuid.Parse(t.ProjectID); ppErr == nil {
					s.automation.HandleTaskUpdated(ctx, tid, pid, map[string]any{"title": t.Title}, userID)
				}
			}
		}
	}
	return &BulkUpdateStatusResponse{
		UpdatedCount: len(updatedTasks),
		UpdatedTasks: updatedTasks,
		FailedTasks:  failed,
	}, nil
}

func (s *service) BulkAssignTasks(ctx context.Context, req BulkAssignTasksRequest, userID uuid.UUID, isSuperAdmin bool) (*BulkAssignResponse, error) {
	if len(req.TaskIDs) == 0 && !req.All {
		return nil, apperror.BadRequest(`No task IDs provided and "all" flag not set`)
	}
	if req.AssigneeIDs == nil {
		return nil, apperror.BadRequest("assigneeIds must be provided (can be empty array to clear assignments)")
	}

	assigneeUUIDs, err := parseUUIDSlice(req.AssigneeIDs)
	if err != nil {
		return nil, err
	}

	explicitIDs, err := parseUUIDSlice(req.TaskIDs)
	if err != nil {
		return nil, err
	}
	excludedIDs, err := parseUUIDSlice(req.ExcludedIDs)
	if err != nil {
		return nil, err
	}
	projID, err := parseOptUUID(req.ProjectID)
	if err != nil {
		return nil, err
	}
	wsID, err := parseOptUUID(req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	sprintID, err := parseOptUUID(req.SprintID)
	if err != nil {
		return nil, err
	}

	searchStr := ""
	if req.Search != nil {
		searchStr = *req.Search
	}
	targetIDs, err := s.repo.ResolveBulkTaskIDs(
		ctx, req.All, explicitIDs, excludedIDs, projID, wsID, sprintID,
		searchStr, parseCSV(req.Statuses), parseCSV(req.Priorities), parseCSV(req.Types), parseCSV(req.Assignees), parseCSV(req.Reporters),
	)
	if err != nil {
		return nil, fmt.Errorf("resolve bulk assign targets: %w", err)
	}

	allowed := make([]uuid.UUID, 0, len(targetIDs))
	projects := make(map[uuid.UUID]struct{})
	failed := make([]FailedTaskItem, 0)
	for _, tid := range targetIDs {
		task, acc, aErr := s.requireTaskAccess(ctx, tid.String(), userID, isSuperAdmin)
		if aErr != nil {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: aErr.Error()})
			continue
		}
		if !acc.canChange {
			failed = append(failed, FailedTaskItem{ID: tid.String(), Reason: "Insufficient permissions to update this task"})
			continue
		}
		allowed = append(allowed, tid)
		projects[task.ProjectID] = struct{}{}
	}

	if len(allowed) > 0 {
		if bErr := s.repo.BulkReplaceAssignees(ctx, allowed, slices.Collect(maps.Keys(projects)), assigneeUUIDs); bErr != nil {
			return nil, fmt.Errorf("bulk replace assignees: %w", bErr)
		}
	}

	updatedTasks, _ := s.hydrateTaskListByIDs(ctx, allowed)
	for i := range updatedTasks {
		t := &updatedTasks[i]
		if s.emitter != nil {
			s.emitter.EmitTaskUpdated(t.ProjectID, t.ID, t)
			if ext, ok := s.emitter.(ExtendedEventEmitter); ok && len(assigneeUUIDs) > 0 {
				ext.EmitTaskAssigned(t.ProjectID, t.ID, map[string]any{"assigneeId": assigneeUUIDs[0].String()})
			}
		}
		if s.activity != nil && len(assigneeUUIDs) > 0 {
			_ = s.activity.LogTaskAssigned(ctx, t.ID, t.Title, assigneeUUIDs[0].String(), userID)
		}
		if tid, pErr := uuid.Parse(t.ID); pErr == nil {
			if s.notifier != nil && len(assigneeUUIDs) > 0 {
				_ = s.notifier.NotifyTaskAssigned(ctx, tid, assigneeUUIDs, userID)
			}
			if s.automation != nil && len(assigneeUUIDs) > 0 {
				if pid, ppErr := uuid.Parse(t.ProjectID); ppErr == nil {
					s.automation.HandleTaskAssigned(ctx, tid, pid, assigneeUUIDs[0].String(), userID)
				}
			}
		}
	}
	return &BulkAssignResponse{
		AssignedCount: len(updatedTasks),
		UpdatedTasks:  updatedTasks,
		FailedTasks:   failed,
	}, nil
}
