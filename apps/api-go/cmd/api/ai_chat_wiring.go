package main

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/modules/ai_chat"
	"github.com/orbito/api-go/internal/modules/tasks"
)

type aiChatTaskAdapter struct {
	tasksSvc tasks.Service
}

func newAiChatTaskAdapter(tasksSvc tasks.Service) ai_chat.TaskMutator {
	return &aiChatTaskAdapter{tasksSvc: tasksSvc}
}

func (a *aiChatTaskAdapter) CreateTask(ctx context.Context, in ai_chat.TaskCreateInput, userID uuid.UUID, isSuperAdmin bool) (*ai_chat.TaskMutationResult, error) {
	req := tasks.CreateTaskRequest{
		ProjectID:   in.ProjectID,
		Title:       in.Title,
		Description: in.Description,
		Type:        in.Type,
		Priority:    in.Priority,
		DueDate:     in.DueDate,
		StatusID:    in.StatusID,
		SprintID:    in.SprintID,
		AssigneeIDs: in.AssigneeIDs,
	}
	res, err := a.tasksSvc.Create(ctx, req, userID, isSuperAdmin)
	if err != nil {
		return nil, err
	}
	return mapTaskMutationResult(res), nil
}

func (a *aiChatTaskAdapter) UpdateTask(ctx context.Context, taskID string, in ai_chat.TaskUpdateInput, userID uuid.UUID, isSuperAdmin bool) (*ai_chat.TaskMutationResult, error) {
	req := tasks.UpdateTaskRequest{
		Title:           in.Title,
		Description:     in.Description,
		Type:            in.Type,
		Priority:        in.Priority,
		DueDate:         in.DueDate,
		StatusID:        in.StatusID,
		SprintID:        in.SprintID,
		AssigneeIDs:     in.AssigneeIDs,
		ExpectedVersion: in.ExpectedVersion,
	}
	res, err := a.tasksSvc.Update(ctx, taskID, req, userID, isSuperAdmin)
	if err != nil {
		return nil, err
	}
	return mapTaskMutationResult(res), nil
}

func mapTaskMutationResult(res *tasks.TaskResponse) *ai_chat.TaskMutationResult {
	if res == nil {
		return nil
	}
	taskURL := ""
	if res.Project != nil && res.Project.Workspace != nil && res.Project.Workspace.Slug != "" && res.Project.Slug != "" {
		target := res.Slug
		if target == "" {
			target = res.ID
		}
		taskURL = fmt.Sprintf("/%s/%s/tasks/%s", res.Project.Workspace.Slug, res.Project.Slug, target)
	}
	return &ai_chat.TaskMutationResult{
		ID:      res.ID,
		Title:   res.Title,
		Slug:    res.Slug,
		TaskURL: taskURL,
	}
}

