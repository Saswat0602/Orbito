package ai_chat

import (
	"time"

	"github.com/google/uuid"
)

const iso8601UTC = "2006-01-02T15:04:05.000Z"

// ChatMessage represents a single turn in an AI conversation.
type ChatMessage struct {
	Role    string `json:"role" validate:"required,oneof=user assistant"`
	Content string `json:"content" validate:"required"`
}

// ChatRequest matches NestJS ChatRequestDto.
type ChatRequest struct {
	Message               string        `json:"message" validate:"required"`
	History               []ChatMessage `json:"history" validate:"omitempty,dive"`
	WorkspaceID           string        `json:"workspaceId"`
	ProjectID             string        `json:"projectId"`
	SessionID             string        `json:"sessionId"`
	CurrentOrganizationID string        `json:"currentOrganizationId"`
}

// ChatResponse matches NestJS ChatResponseDto.
type ChatResponse struct {
	Message         string               `json:"message"`
	Success         bool                 `json:"success"`
	Error           *string              `json:"error,omitempty"`
	References      []ContextReference   `json:"references,omitempty"`
	ProposedActions []ProposedTaskAction `json:"proposedActions,omitempty"`
}

// ContextReference links AI summaries and answers back to accessible Orbito entities.
type ContextReference struct {
	ID          string `json:"id"`
	Type        string `json:"type"` // "project" | "task" | "sprint"
	Key         string `json:"key,omitempty"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle,omitempty"`
	URL         string `json:"url"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
}

// ProposedFieldDiff captures human-readable before/after values for previewing AI edits.
type ProposedFieldDiff struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// TaskChangeFields carries proposed or confirmed task field modifications.
type TaskChangeFields struct {
	Title       *string   `json:"title,omitempty"`
	Description *string   `json:"description,omitempty"`
	StatusID    *string   `json:"statusId,omitempty"`
	StatusName  *string   `json:"statusName,omitempty"`
	Priority    *string   `json:"priority,omitempty"`
	Type        *string   `json:"type,omitempty"`
	DueDate     *string   `json:"dueDate,omitempty"`
	AssigneeIDs *[]string `json:"assigneeIds,omitempty"`
	SprintID    *string   `json:"sprintId,omitempty"`
	SprintName  *string   `json:"sprintName,omitempty"`
}

// ProposedTaskAction represents a server-validated AI task change awaiting confirmation.
type ProposedTaskAction struct {
	ProposalID      string              `json:"proposalId"`
	ActionType      string              `json:"actionType"` // "UPDATE_TASK" | "CREATE_TASK"
	TaskID          string              `json:"taskId,omitempty"`
	TaskKey         string              `json:"taskKey,omitempty"`
	TaskTitle       string              `json:"taskTitle"`
	TaskURL         string              `json:"taskUrl,omitempty"`
	ProjectID       string              `json:"projectId"`
	ProjectName     string              `json:"projectName,omitempty"`
	Summary         string              `json:"summary"`
	ExpectedVersion *int32              `json:"expectedVersion,omitempty"`
	Changes         TaskChangeFields    `json:"changes"`
	Diffs           []ProposedFieldDiff `json:"diffs"`
}

// ConfirmedTaskAction represents a user-confirmed AI proposal submitted for execution.
type ConfirmedTaskAction struct {
	ProposalID      string           `json:"proposalId"`
	ActionType      string           `json:"actionType" validate:"required,oneof=UPDATE_TASK CREATE_TASK"`
	TaskID          string           `json:"taskId,omitempty"`
	ProjectID       string           `json:"projectId" validate:"omitempty,uuid"`
	ExpectedVersion *int32           `json:"expectedVersion,omitempty"`
	Changes         TaskChangeFields `json:"changes"`
}

// ApplyChangesRequest executes one or more confirmed AI task proposals under caller RBAC.
type ApplyChangesRequest struct {
	Actions []ConfirmedTaskAction `json:"actions" validate:"required,min=1,max=20,dive"`
}

// AppliedActionResult reports per-action outcomes for AI-assisted changes.
type AppliedActionResult struct {
	ProposalID string  `json:"proposalId"`
	ActionType string  `json:"actionType"`
	TaskID     string  `json:"taskId,omitempty"`
	Title      string  `json:"title,omitempty"`
	TaskURL    string  `json:"taskUrl,omitempty"`
	Success    bool    `json:"success"`
	Error      *string `json:"error,omitempty"`
}

// ApplyChangesResponse returns execution results across confirmed AI proposals.
type ApplyChangesResponse struct {
	Success bool                  `json:"success"`
	Results []AppliedActionResult `json:"results"`
}

// TestConnectionRequest matches NestJS TestConnectionDto.
type TestConnectionRequest struct {
	APIKey string `json:"apiKey"`
	Model  string `json:"model" validate:"required"`
	APIURL string `json:"apiUrl" validate:"required"`
}

// TestConnectionResponse matches NestJS TestConnectionResponseDto.
type TestConnectionResponse struct {
	Success bool    `json:"success"`
	Message *string `json:"message,omitempty"`
	Error   *string `json:"error,omitempty"`
}

// GenerateDescriptionRequest matches NestJS GenerateDescriptionDto.
type GenerateDescriptionRequest struct {
	Title    string  `json:"title" validate:"required"`
	TaskType *string `json:"taskType"`
}

// GenerateDescriptionResponse matches NestJS GenerateDescriptionResponseDto.
type GenerateDescriptionResponse struct {
	Description string  `json:"description"`
	Success     bool    `json:"success"`
	Error       *string `json:"error,omitempty"`
}

// CreateConversationRequest matches NestJS CreateConversationDto.
type CreateConversationRequest struct {
	Title     *string `json:"title"`
	SessionID *string `json:"sessionId"`
}

// RenameConversationRequest matches NestJS RenameConversationDto.
type RenameConversationRequest struct {
	Title string `json:"title" validate:"required"`
}

// UpdateMessagesRequest matches NestJS UpdateMessagesDto.
type UpdateMessagesRequest struct {
	Messages []ChatMessage `json:"messages" validate:"required"`
}

// PublicAIConfigResponse matches GET /api/ai-chat/config.
type PublicAIConfigResponse struct {
	Enabled         bool   `json:"enabled"`
	GreetingMessage string `json:"greetingMessage"`
	Tone            string `json:"tone"`
}

// MessageResponse represents a persisted chat_messages row.
type MessageResponse struct {
	ID             uuid.UUID `json:"id"`
	Role           string    `json:"role"`
	Content        string    `json:"content"`
	ConversationID uuid.UUID `json:"conversationId"`
	CreatedAt      string    `json:"createdAt"`
}

// ConversationResponse represents a persisted conversations row with messages.
type ConversationResponse struct {
	ID        uuid.UUID         `json:"id"`
	Title     string            `json:"title"`
	SessionID string            `json:"sessionId"`
	UserID    uuid.UUID         `json:"userId"`
	Messages  []MessageResponse `json:"messages"`
	CreatedAt string            `json:"createdAt"`
	UpdatedAt string            `json:"updatedAt"`
}

func formatTime(t time.Time) string {
	return t.UTC().Format(iso8601UTC)
}
