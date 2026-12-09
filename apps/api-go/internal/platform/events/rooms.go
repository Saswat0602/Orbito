package events

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/shared/httpx"
)

type roomTarget struct {
	OrganizationID string `json:"organizationId"`
	WorkspaceID    string `json:"workspaceId"`
	ProjectID      string `json:"projectId"`
	TaskID         string `json:"taskId"`
}

func nowISO() string {
	return time.Now().UTC().Format(httpx.ISO8601Format)
}

func (g *Gateway) registerAuthenticatedClient(sess *eioSession, userID, nsSID string) (bool, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	select {
	case <-sess.closeCh:
		return false, false
	default:
	}
	if sess.nsSID != "" {
		return false, false
	}

	sess.nsSID = nsSID
	sess.userID = userID
	userSockets, exists := g.connectedUsers[userID]
	if !exists {
		userSockets = make(map[string]struct{})
		g.connectedUsers[userID] = userSockets
	}
	wasOffline := len(userSockets) == 0
	userSockets[sess.nsSID] = struct{}{}

	personalRoom := "user:" + userID
	g.addToRoomLocked(personalRoom, sess)
	return wasOffline, true
}

func (g *Gateway) unregisterClient(sess *eioSession) {
	if sess == nil {
		return
	}

	g.mu.Lock()
	userID := sess.userID
	nsSID := sess.nsSID
	if nsSID != "" {
		for room := range sess.rooms {
			g.removeFromRoomLocked(room, nsSID)
		}
		sess.rooms = make(map[string]struct{})
	}
	if userID != "" && nsSID != "" {
		if sockets, ok := g.connectedUsers[userID]; ok {
			delete(sockets, nsSID)
			if len(sockets) == 0 {
				delete(g.connectedUsers, userID)
				g.userLastSeen[userID] = nowISO()
			}
		}
	}
	sess.userID = ""
	sess.nsSID = ""
	g.mu.Unlock()

}

func (g *Gateway) addToRoomLocked(room string, sess *eioSession) {
	if room == "" || sess.nsSID == "" {
		return
	}
	members, ok := g.rooms[room]
	if !ok {
		members = make(map[string]*eioSession)
		g.rooms[room] = members
	}
	members[sess.nsSID] = sess
	if sess.rooms == nil {
		sess.rooms = make(map[string]struct{})
	}
	sess.rooms[room] = struct{}{}
}

func (g *Gateway) removeFromRoomLocked(room, nsSID string) {
	members, ok := g.rooms[room]
	if !ok {
		return
	}
	delete(members, nsSID)
	if len(members) == 0 {
		delete(g.rooms, room)
	}
}

func (g *Gateway) handleClientEvent(ctx context.Context, sess *eioSession, event string, payload json.RawMessage) {
	g.mu.RLock()
	userID, nsSID := sess.userID, sess.nsSID
	g.mu.RUnlock()
	user, err := uuid.Parse(userID)
	if err != nil {
		g.emitRoomError(sess, "Authentication required")
		return
	}

	var target roomTarget
	if len(payload) > 0 && json.Unmarshal(payload, &target) != nil {
		g.emitRoomError(sess, "Invalid room event")
		return
	}

	action, scope, _ := strings.Cut(event, ":")
	if action == "user" {
		g.handleTyping(ctx, sess, user, event, target.TaskID)
		return
	}
	prefix, field, rawID := target.room(scope)
	if prefix == "" || (action != "join" && action != "leave") {
		return
	}
	if action == "join" {
		g.joinAuthorizedRoom(ctx, sess, user, nsSID, scope, prefix, field, rawID)
		return
	}
	g.leaveResourceRoom(sess, nsSID, scope, prefix, field, rawID)
}

func (target roomTarget) room(scope string) (prefix, field, id string) {
	switch scope {
	case "organization":
		return "org:", "organizationId", target.OrganizationID
	case "workspace":
		return "workspace:", "workspaceId", target.WorkspaceID
	case "project":
		return "project:", "projectId", target.ProjectID
	case "task":
		return "task:", "taskId", target.TaskID
	default:
		return "", "", ""
	}
}

func (g *Gateway) emitRoomError(sess *eioSession, message string) {
	g.emitToSession(sess, "error", map[string]string{"message": message})
}

func (g *Gateway) joinAuthorizedRoom(ctx context.Context, sess *eioSession, user uuid.UUID, nsSID, scope, prefix, field, rawID string) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		g.emitRoomError(sess, "A valid resource ID is required")
		return
	}
	room := prefix + id.String()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	allowed, err := g.allowedRoomUsers(ctx, room, []uuid.UUID{user})
	if err != nil || len(allowed) != 1 || allowed[0] != user {
		g.emitRoomError(sess, "Room access denied")
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if sess.nsSID != nsSID {
		return
	}
	g.addToRoomLocked(room, sess)
	g.emitToSession(sess, "joined:"+scope, map[string]string{field: id.String()})
}

func (g *Gateway) leaveResourceRoom(sess *eioSession, nsSID, scope, prefix, field, rawID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if sess.nsSID != nsSID {
		return
	}
	var room string
	if rawID == "" && scope != "task" {
		for candidate := range sess.rooms {
			if strings.HasPrefix(candidate, prefix) {
				if room != "" {
					g.emitRoomError(sess, "Specify the room to leave")
					return
				}
				room = candidate
			}
		}
	} else if id, err := uuid.Parse(rawID); err == nil {
		room = prefix + id.String()
	}
	if _, joined := sess.rooms[room]; !joined {
		g.emitRoomError(sess, "Room is not joined")
		return
	}
	g.removeFromRoomLocked(room, nsSID)
	delete(sess.rooms, room)
	g.emitToSession(sess, "left:"+scope, map[string]string{field: strings.TrimPrefix(room, prefix)})
}

func (g *Gateway) handleTyping(ctx context.Context, sess *eioSession, user uuid.UUID, event, rawID string) {
	id, err := uuid.Parse(rawID)
	if err != nil || (event != "user:typing" && event != "user:stopped_typing") {
		return
	}
	room := "task:" + id.String()
	g.mu.RLock()
	_, joined := sess.rooms[room]
	g.mu.RUnlock()
	if !joined {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	allowed, err := g.allowedRoomUsers(ctx, room, []uuid.UUID{user})
	if err == nil && len(allowed) == 1 && allowed[0] == user {
		g.emitToRoom(room, event, map[string]any{
			"taskId": id.String(),
			"user":   map[string]string{"id": user.String()},
		})
	}
}

// GetConnectedUsersCount returns the number of distinct users with active sockets.
func (g *Gateway) GetConnectedUsersCount() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.connectedUsers)
}

// IsUserOnline returns true if the given user currently has at least one active socket.
func (g *Gateway) IsUserOnline(userID string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	sockets, ok := g.connectedUsers[userID]
	return ok && len(sockets) > 0
}

// GetUserLastSeen returns the last recorded disconnect timestamp for a user, if any.
func (g *Gateway) GetUserLastSeen(userID string) (string, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	ts, ok := g.userLastSeen[userID]
	return ts, ok
}

// GetOnlineUsersInRoom returns distinct authenticated user IDs currently joined to a room.
func (g *Gateway) GetOnlineUsersInRoom(room string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	members, ok := g.rooms[room]
	if !ok {
		return []string{}
	}
	seen := make(map[string]struct{}, len(members))
	out := make([]string, 0, len(members))
	for _, sess := range members {
		if sess.userID != "" {
			if _, dup := seen[sess.userID]; !dup {
				seen[sess.userID] = struct{}{}
				out = append(out, sess.userID)
			}
		}
	}
	return out
}
