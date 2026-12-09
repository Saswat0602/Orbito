package events

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// RoomAuthorizer returns the users who can currently receive events for a resource room.
type RoomAuthorizer func(context.Context, string, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error)

func NewRoomAuthorizer(db *database.DB) RoomAuthorizer {
	if db == nil {
		return nil
	}
	return func(ctx context.Context, kind string, roomID uuid.UUID, users []uuid.UUID) ([]uuid.UUID, error) {
		return db.Queries().ListAuthorizedLiveRoomUsers(ctx, sqlc.ListAuthorizedLiveRoomUsersParams{
			RoomKind: kind, RoomID: roomID, UserIds: users,
		})
	}
}

func (g *Gateway) allowedRoomUsers(ctx context.Context, room string, users []uuid.UUID) ([]uuid.UUID, error) {
	kind, raw, found := strings.Cut(room, ":")
	id, err := uuid.Parse(raw)
	if !found || err != nil || g.roomAuthorizer == nil || len(users) == 0 {
		return nil, nil
	}
	return g.roomAuthorizer(ctx, kind, id, users)
}
