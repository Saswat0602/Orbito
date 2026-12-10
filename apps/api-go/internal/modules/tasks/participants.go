package tasks

import (
	"context"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

func changedTaskParticipants(assignees, reporters *[]uuid.UUID) []uuid.UUID {
	var ids []uuid.UUID
	if assignees != nil {
		ids = append(ids, (*assignees)...)
	}
	if reporters != nil {
		ids = append(ids, (*reporters)...)
	}
	return ids
}

func validateTaskParticipants(ctx context.Context, q *sqlc.Queries, projectIDs, userIDs []uuid.UUID) error {
	if len(userIDs) == 0 {
		return nil
	}
	ineligible, err := q.HasIneligibleTaskParticipants(ctx, sqlc.HasIneligibleTaskParticipantsParams{
		ProjectIds: projectIDs,
		UserIds:    userIDs,
	})
	if ineligible {
		return apperror.BadRequest("Assignees and reporters must be active members of the project, workspace, or organization")
	}
	return err
}
