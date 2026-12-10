package tasks

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/modules/task_ranks"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type versionedTaskRepo struct {
	stubRepo
	currentVersion int32
	lastParams     sqlc.UpdateTaskCoreByIDParams
}

func (v *versionedTaskRepo) UpdateTaskTx(_ context.Context, params sqlc.UpdateTaskCoreByIDParams, _ *string, _, _ *[]uuid.UUID) error {
	v.lastParams = params
	if params.ExpectedVersion.Valid && params.ExpectedVersion.Int32 != v.currentVersion {
		return apperror.Conflict("Task was modified concurrently")
	}
	v.currentVersion++
	if v.fullRow != nil {
		v.fullRow.Version = v.currentVersion
	}
	return nil
}

type reorderEmitSpy struct {
	reorderedProject string
	reorderedPayload any
}

func (e *reorderEmitSpy) EmitTaskCreated(string, any)          {}
func (e *reorderEmitSpy) EmitTaskUpdated(string, string, any)  {}
func (e *reorderEmitSpy) EmitTaskDeleted(string, string)       {}
func (e *reorderEmitSpy) EmitTaskReordered(projectID string, payload any) {
	e.reorderedProject = projectID
	e.reorderedPayload = payload
}

type rankSvcWithReader struct {
	task_ranks.Service
	wrote bool
	rank  float64
}

func (r *rankSvcWithReader) Reorder(_ context.Context, _ uuid.UUID, _ task_ranks.ReorderRequest) error {
	r.wrote = true
	return nil
}

func (r *rankSvcWithReader) GetCurrentRank(_ context.Context, _ uuid.UUID, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType) (*float64, error) {
	v := r.rank
	return &v, nil
}

func TestOptimisticConcurrencyUpdateAndReorderBroadcast(t *testing.T) {
	taskID := uuid.New()
	projectID := uuid.New()
	userID := uuid.New()
	statusID := uuid.New()

	repo := &versionedTaskRepo{
		currentVersion: 2,
		stubRepo: stubRepo{
			accessRow: &sqlc.GetTaskAccessDetailsRow{
				ID:          taskID,
				ProjectID:   projectID,
				StatusID:    statusID,
				Visibility:  sqlc.ProjectVisibilityPRIVATE,
				ProjectRole: sqlc.NullRole{Role: sqlc.RoleMANAGER, Valid: true},
			},
			fullRow: &sqlc.GetTaskFullByIDRow{
				ID:        taskID,
				ProjectID: projectID,
				StatusID:  statusID,
				Title:     "Initial",
				Type:      sqlc.TaskTypeTASK,
				Priority:  sqlc.TaskPriorityMEDIUM,
				Version:   2,
				BoardRank: pgtype.Float8{Float64: 1.5, Valid: true},
			},
		},
	}

	emitter := &reorderEmitSpy{}
	rankSvc := &rankSvcWithReader{rank: 2.5}
	svc := NewService(repo, rankSvc, nil, emitter, "http://localhost:3001")

	// Stale expectedVersion = 1 must reject with 409 Conflict without mutating.
	staleVer := int32(1)
	newTitle := "Stale edit"
	_, err := svc.Update(context.Background(), taskID.String(), UpdateTaskRequest{
		Title:           &newTitle,
		ExpectedVersion: &staleVer,
	}, userID, false)
	require.Error(t, err)
	assert.Equal(t, http.StatusConflict, apperror.Map(err).StatusCode)
	assert.Equal(t, int32(2), repo.currentVersion)

	// Matching expectedVersion = 2 succeeds and increments version to 3, returning Rank + Version.
	currVer := int32(2)
	freshTitle := "Concurrent-safe edit"
	res, err := svc.Update(context.Background(), taskID.String(), UpdateTaskRequest{
		Title:           &freshTitle,
		ExpectedVersion: &currVer,
	}, userID, false)
	require.NoError(t, err)
	assert.True(t, repo.lastParams.ExpectedVersion.Valid)
	assert.Equal(t, int32(2), repo.lastParams.ExpectedVersion.Int32)
	assert.Equal(t, int32(3), res.Version)
	require.NotNil(t, res.Rank)
	assert.Equal(t, 1.5, *res.Rank)

	// Reorder broadcasts task:reordered event to the project room with new rank.
	err = svc.ReorderTask(context.Background(), taskID.String(), task_ranks.ReorderRequest{
		ScopeType: "PROJECT",
		ScopeID:   projectID.String(),
		ViewType:  "BOARD",
	}, userID, false)
	require.NoError(t, err)
	assert.True(t, rankSvc.wrote)
	assert.Equal(t, projectID.String(), emitter.reorderedProject)
	payload, ok := emitter.reorderedPayload.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, taskID.String(), payload["taskId"])
	assert.Equal(t, projectID.String(), payload["projectId"])
	require.NotNil(t, payload["rank"])
	assert.Equal(t, 2.5, *payload["rank"].(*float64))
}

