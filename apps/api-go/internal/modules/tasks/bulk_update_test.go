package tasks

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type bulkMultiRepo struct {
	stubRepo
	rows   map[uuid.UUID]*sqlc.GetTaskAccessDetailsRow
	fulls  map[uuid.UUID]*sqlc.GetTaskFullByIDRow
	sprint uuid.UUID
}

func (r *bulkMultiRepo) ResolveBulkTaskIDs(_ context.Context, _ bool, explicitIDs, _ []uuid.UUID, _, _, _ *uuid.UUID, _ string, _, _, _, _, _ []string) ([]uuid.UUID, error) {
	return explicitIDs, nil
}

func (r *bulkMultiRepo) GetTaskAccessDetails(_ context.Context, id string, _ uuid.UUID) (*sqlc.GetTaskAccessDetailsRow, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	row, ok := r.rows[uid]
	if !ok {
		return nil, apperror.NotFound("Task not found")
	}
	return row, nil
}

func (r *bulkMultiRepo) GetTaskFullByID(_ context.Context, id uuid.UUID) (*sqlc.GetTaskFullByIDRow, error) {
	if row, ok := r.fulls[id]; ok {
		return row, nil
	}
	return nil, apperror.NotFound("Task not found")
}

func TestBulkUpdateFields_PartialFailureAndSuccess(t *testing.T) {
	projectID := uuid.New()
	userID := uuid.New()
	okTask := uuid.New()
	viewerTask := uuid.New()
	sprintID := uuid.New()

	repo := &bulkMultiRepo{
		sprint: sprintID,
		rows: map[uuid.UUID]*sqlc.GetTaskAccessDetailsRow{
			okTask: {
				ID:          okTask,
				ProjectID:   projectID,
				Visibility:  sqlc.ProjectVisibilityPRIVATE,
				ProjectRole: sqlc.NullRole{Role: sqlc.RoleMANAGER, Valid: true},
			},
			viewerTask: {
				ID:          viewerTask,
				ProjectID:   projectID,
				Visibility:  sqlc.ProjectVisibilityPRIVATE,
				ProjectRole: sqlc.NullRole{Role: sqlc.RoleVIEWER, Valid: true},
			},
		},
		fulls: map[uuid.UUID]*sqlc.GetTaskFullByIDRow{
			okTask: {
				ID:        okTask,
				ProjectID: projectID,
				Title:     "Editable task",
				Type:      sqlc.TaskTypeTASK,
				Priority:  sqlc.TaskPriorityHIGH,
				Version:   2,
			},
		},
	}

	svc := NewService(repo, nil, nil, nil, "")
	high := "HIGH"
	sid := sprintID.String()

	res, err := svc.BulkUpdateTasksFields(context.Background(), BulkUpdateTasksFieldsRequest{
		TaskIDs:   []string{okTask.String(), viewerTask.String()},
		ProjectID: strPtr(projectID.String()),
		Priority:  &high,
		SprintID:  &sid,
	}, userID, false)
	require.NoError(t, err)
	assert.Equal(t, 1, res.UpdatedCount)
	require.Len(t, res.UpdatedTasks, 1)
	assert.Equal(t, okTask.String(), res.UpdatedTasks[0].ID)
	require.Len(t, res.FailedTasks, 1)
	assert.Equal(t, viewerTask.String(), res.FailedTasks[0].ID)
	assert.Contains(t, res.FailedTasks[0].Reason, "Insufficient permissions")

	// Empty update payload is rejected cleanly with 400 BadRequest.
	_, err = svc.BulkUpdateTasksFields(context.Background(), BulkUpdateTasksFieldsRequest{
		TaskIDs: []string{okTask.String()},
	}, userID, false)
	require.Error(t, err)
	assert.Equal(t, http.StatusBadRequest, apperror.Map(err).StatusCode)
}

func strPtr(v string) *string { return &v }

