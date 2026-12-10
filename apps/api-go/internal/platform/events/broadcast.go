package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (g *Gateway) encodeSocketEvent(eventName string, payload any) (string, bool) {
	raw, err := json.Marshal([]any{eventName, payload})
	if err != nil {
		if g.log != nil {
			g.log.Error("failed to marshal socket event", slog.String("event", eventName), slog.String("error", err.Error()))
		}
		return "", false
	}
	return "42" + namespaceEvents + "," + string(raw), true
}

func (g *Gateway) emitToSession(sess *eioSession, eventName string, payload any) {
	pkt, ok := g.encodeSocketEvent(eventName, payload)
	if !ok {
		return
	}
	sess.enqueue(pkt)
}

func (g *Gateway) emitToRoom(room, eventName string, data any) {
	accessRoom := room
	if strings.HasPrefix(room, "user:") {
		accessRoom = ""
	}
	g.emitToRoomWithAccess(room, accessRoom, eventName, data)
}

func (g *Gateway) emitToRoomWithAccess(room, accessRoom, eventName string, data any) {
	pkt, ok := g.encodeSocketEvent(eventName, map[string]any{
		"event":     eventName,
		"data":      data,
		"timestamp": nowISO(),
	})
	if !ok {
		return
	}

	g.mu.RLock()
	members := g.rooms[room]
	users := make(map[string]uuid.UUID, len(members))
	ids := make([]uuid.UUID, 0, len(members))
	for sid, sess := range members {
		if id, err := uuid.Parse(sess.userID); err == nil {
			users[sid] = id
			ids = append(ids, id)
		}
	}
	g.mu.RUnlock()
	if len(ids) == 0 {
		return
	}

	allowed := make(map[uuid.UUID]bool, len(ids))
	if accessRoom != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		visible, err := g.allowedRoomUsers(ctx, accessRoom, ids)
		if err != nil {
			return
		}
		for _, id := range visible {
			allowed[id] = true
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	for sid, id := range users {
		if sess := g.rooms[room][sid]; sess != nil {
			if accessRoom == "" || allowed[id] {
				sess.enqueue(pkt)
			} else if accessRoom == room {
				g.removeFromRoomLocked(room, sid)
				delete(sess.rooms, room)
			}
		}
	}
}

// EmitTaskCreated broadcasts task:created to the project room.
func (g *Gateway) EmitTaskCreated(projectID string, task any) {
	g.emitToRoom("project:"+projectID, "task:created", task)
}

// EmitTaskUpdated broadcasts task:updated to both project and task rooms.
func (g *Gateway) EmitTaskUpdated(projectID, taskID string, updates any) {
	payload := map[string]any{"taskId": taskID, "updates": updates}
	g.emitToRoom("project:"+projectID, "task:updated", payload)
	g.emitToRoom("task:"+taskID, "task:updated", payload)
}

// EmitTaskDeleted broadcasts task:deleted to the project room.
func (g *Gateway) EmitTaskDeleted(projectID, taskID string) {
	g.emitToRoom("project:"+projectID, "task:deleted", map[string]any{"taskId": taskID})
}

// EmitTaskReordered broadcasts task:reordered to the project room so boards sync in real time.
func (g *Gateway) EmitTaskReordered(projectID string, payload any) {
	if projectID == "" {
		return
	}
	g.emitToRoom("project:"+projectID, "task:reordered", payload)
}

// EmitTaskStatusChanged broadcasts task:status_changed to the project room.
func (g *Gateway) EmitTaskStatusChanged(projectID, taskID string, statusChange any) {
	g.emitToRoom("project:"+projectID, "task:status_changed", map[string]any{
		"taskId":       taskID,
		"statusChange": statusChange,
	})
}

// EmitTaskAssigned broadcasts task:assigned to the project room and directly to the assignee if present.
func (g *Gateway) EmitTaskAssigned(projectID, taskID string, assignment any) {
	payload := map[string]any{"taskId": taskID, "assignment": assignment}
	g.emitToRoom("project:"+projectID, "task:assigned", payload)
	if m, ok := assignment.(map[string]any); ok {
		if assigneeID, okStr := m["assigneeId"].(string); okStr && assigneeID != "" {
			g.emitToRoomWithAccess("user:"+assigneeID, "project:"+projectID, "task:assigned", payload)
		}
	}
}

// EmitCommentAdded broadcasts comment:added to both project and task rooms.
func (g *Gateway) EmitCommentAdded(projectID, taskID string, comment any) {
	payload := map[string]any{"taskId": taskID, "comment": comment}
	g.emitToRoom("project:"+projectID, "comment:added", payload)
	g.emitToRoom("task:"+taskID, "comment:added", payload)
}

// EmitTimeEntryStarted broadcasts time:started to the project room.
func (g *Gateway) EmitTimeEntryStarted(projectID, taskID string, timeEntry any) {
	g.emitToRoom("project:"+projectID, "time:started", map[string]any{
		"taskId":    taskID,
		"timeEntry": timeEntry,
	})
}

// EmitTimeEntryStopped broadcasts time:stopped to the project room.
func (g *Gateway) EmitTimeEntryStopped(projectID, taskID string, timeEntry any) {
	g.emitToRoom("project:"+projectID, "time:stopped", map[string]any{
		"taskId":    taskID,
		"timeEntry": timeEntry,
	})
}

// EmitProjectUpdated broadcasts project details only to the project room.
func (g *Gateway) EmitProjectUpdated(workspaceID, projectID string, updates any) {
	g.emitToRoom("project:"+projectID, "project:updated", map[string]any{
		"workspaceId": workspaceID,
		"projectId":   projectID,
		"updates":     updates,
	})
}

// EmitSprintStarted broadcasts sprint:started to the project room.
func (g *Gateway) EmitSprintStarted(projectID string, sprint any) {
	g.emitToRoom("project:"+projectID, "sprint:started", sprint)
}

// EmitSprintCompleted broadcasts sprint:completed to the project room.
func (g *Gateway) EmitSprintCompleted(projectID string, sprint any) {
	g.emitToRoom("project:"+projectID, "sprint:completed", sprint)
}

// EmitNotification broadcasts a real-time notification to the target user's personal room.
func (g *Gateway) EmitNotification(userID string, notification any) {
	g.emitToRoom("user:"+userID, "notification", notification)
}

// EmitUserTyping broadcasts user:typing to the task room.
func (g *Gateway) EmitUserTyping(taskID string, user any) {
	g.emitToRoom("task:"+taskID, "user:typing", map[string]any{
		"taskId": taskID,
		"user":   user,
	})
}

// EmitUserStoppedTyping broadcasts user:stopped_typing to the task room.
func (g *Gateway) EmitUserStoppedTyping(taskID string, user any) {
	g.emitToRoom("task:"+taskID, "user:stopped_typing", map[string]any{
		"taskId": taskID,
		"user":   user,
	})
}
