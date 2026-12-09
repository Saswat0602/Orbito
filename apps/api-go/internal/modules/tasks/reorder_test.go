package tasks

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/modules/task_ranks"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/stretchr/testify/require"
)

type taskReorderRepo struct {
	Repository
	tasks map[string]*sqlc.GetTaskAccessDetailsRow
}

func (r taskReorderRepo) GetTaskAccessDetails(_ context.Context, id string, _ uuid.UUID) (*sqlc.GetTaskAccessDetailsRow, error) {
	return r.tasks[id], nil
}

type taskReorderWriter struct {
	task_ranks.Service
	wrote bool
	req   task_ranks.ReorderRequest
}

func (w *taskReorderWriter) Reorder(_ context.Context, _ uuid.UUID, req task_ranks.ReorderRequest) error {
	w.wrote, w.req = true, req
	return nil
}

func TestReorderRequiresWriteAccessAndVisibleAnchors(t *testing.T) {
	project, otherProject, user, taskID, anchorID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	member := sqlc.NullRole{Role: sqlc.RoleMEMBER, Valid: true}
	viewer := sqlc.NullRole{Role: sqlc.RoleVIEWER, Valid: true}
	anchor := "next-task"
	for _, tc := range []struct {
		name          string
		sourceRole    sqlc.NullRole
		scope, attach uuid.UUID
		anchorRole    sqlc.NullRole
		status        int
	}{
		{"authorized member and visible anchor", member, project, project, viewer, http.StatusOK},
		{"viewer cannot mutate order", viewer, project, project, viewer, http.StatusForbidden},
		{"rank scope must contain the task", member, otherProject, project, viewer, http.StatusForbidden},
		{"anchor must be in the ordering scope", member, project, otherProject, viewer, http.StatusBadRequest},
		{"anchor must be visible", member, project, project, sqlc.NullRole{}, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := taskReorderRepo{tasks: map[string]*sqlc.GetTaskAccessDetailsRow{
				taskID.String(): {ID: taskID, ProjectID: project, ProjectRole: tc.sourceRole, Visibility: sqlc.ProjectVisibilityPRIVATE},
				anchor:          {ID: anchorID, ProjectID: tc.attach, ProjectRole: tc.anchorRole, Visibility: sqlc.ProjectVisibilityPRIVATE},
			}}
			writer := &taskReorderWriter{}
			svc := NewService(repo, writer, nil, nil, "")
			err := svc.ReorderTask(context.Background(), taskID.String(), task_ranks.ReorderRequest{
				ScopeType: "PROJECT", ScopeID: tc.scope.String(), ViewType: "BOARD", BeforeTaskID: &anchor,
			}, user, false)
			if tc.status != http.StatusOK {
				require.Error(t, err)
				require.Equal(t, tc.status, apperror.Map(err).StatusCode)
				require.False(t, writer.wrote)
				return
			}
			require.NoError(t, err)
			require.True(t, writer.wrote)
			require.NotNil(t, writer.req.BeforeTaskID)
			require.Equal(t, anchorID.String(), *writer.req.BeforeTaskID)
		})
	}
}
