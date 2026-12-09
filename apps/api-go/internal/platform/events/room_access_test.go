package events

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRoomDeliveryUsesCurrentAccess(t *testing.T) {
	project, member, outsider := uuid.New(), uuid.New(), uuid.New()
	memberHasAccess := true
	allow := func(_ context.Context, kind string, id uuid.UUID, users []uuid.UUID) ([]uuid.UUID, error) {
		if kind != "project" || id != project || !memberHasAccess {
			return nil, nil
		}
		for _, user := range users {
			if user == member {
				return []uuid.UUID{member}, nil
			}
		}
		return nil, nil
	}
	gw := NewGateway(nil, nil, allow, nil, nil)
	memberSocket, outsiderSocket := newEIOSession(gw, handshakeMeta{}), newEIOSession(gw, handshakeMeta{})
	_, memberRegistered := gw.registerAuthenticatedClient(memberSocket, member.String(), "member-session")
	_, outsiderRegistered := gw.registerAuthenticatedClient(outsiderSocket, outsider.String(), "outsider-session")
	require.True(t, memberRegistered)
	require.True(t, outsiderRegistered)
	room := "project:" + project.String()
	payload, err := json.Marshal(roomTarget{ProjectID: project.String()})
	require.NoError(t, err)
	gw.handleClientEvent(context.Background(), memberSocket, "join:project", payload)
	gw.handleClientEvent(context.Background(), outsiderSocket, "join:project", payload)
	require.Equal(t, []string{member.String()}, gw.GetOnlineUsersInRoom(room))
	require.Contains(t, memberSocket.drainOutbox()[0], "joined:project")
	require.Contains(t, outsiderSocket.drainOutbox()[0], "Room access denied")

	gw.EmitTaskCreated(project.String(), map[string]string{"title": "Team task"})
	require.Contains(t, memberSocket.drainOutbox()[0], "Team task")
	require.Empty(t, outsiderSocket.drainOutbox())

	memberHasAccess = false
	gw.EmitTaskCreated(project.String(), map[string]string{"title": "Next task"})
	require.Empty(t, memberSocket.drainOutbox())
	require.Empty(t, gw.GetOnlineUsersInRoom(room))
}
