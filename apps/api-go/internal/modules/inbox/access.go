package inbox

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

type AccessPolicy interface {
	ProjectRole(context.Context, sqlc.GetInboxProjectAccessParams) (string, error)
	ReplyTarget(context.Context, sqlc.GetInboxReplyTargetParams) (sqlc.GetInboxReplyTargetRow, error)
}

type accessPolicy struct {
	queries *sqlc.Queries
}

func NewAccessPolicy(db *database.DB) AccessPolicy {
	if db == nil {
		return nil
	}
	return &accessPolicy{queries: db.Queries()}
}

func (p *accessPolicy) ProjectRole(ctx context.Context, params sqlc.GetInboxProjectAccessParams) (string, error) {
	return p.queries.GetInboxProjectAccess(ctx, params)
}

func (p *accessPolicy) ReplyTarget(ctx context.Context, params sqlc.GetInboxReplyTargetParams) (sqlc.GetInboxReplyTargetRow, error) {
	return p.queries.GetInboxReplyTarget(ctx, params)
}

func (h *Handler) requireProject(minRole middleware.Role, resourceParam string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role, err := h.projectRequestRole(r, resourceParam)
			if err == nil && middleware.RoleRank[role] < middleware.RoleRank[minRole] {
				err = apperror.Forbidden("Insufficient project permissions")
			}
			if err != nil {
				httpx.RespondError(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) projectRequestRole(r *http.Request, resourceParam string) (middleware.Role, error) {
	actor, err := uuid.Parse(ctxhelper.GetUserID(r.Context()))
	if err != nil {
		return "", apperror.Unauthorized("Authentication required")
	}
	project, err := httpx.URLParamUUID(r, "projectId")
	if err != nil {
		return "", err
	}
	params := sqlc.GetInboxProjectAccessParams{ActorID: actor, ProjectID: project, ResourceType: resourceParam}
	if resourceParam != "" {
		params.ResourceID, err = httpx.URLParamUUID(r, resourceParam)
		if err != nil {
			return "", err
		}
	}
	return h.projectRole(r.Context(), params)
}

func (h *Handler) projectRole(ctx context.Context, params sqlc.GetInboxProjectAccessParams) (middleware.Role, error) {
	if h.access == nil {
		return "", apperror.Internal("Inbox authorization is unavailable")
	}
	role, err := h.access.ProjectRole(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && role == "") {
		return "", apperror.NotFound("Inbox resource not found")
	}
	if err != nil {
		return "", apperror.Internal("Failed to verify inbox access", err)
	}
	return middleware.Role(role), nil
}

func (h *Handler) authorizeReply(r *http.Request, commentID uuid.UUID) error {
	actor, err := uuid.Parse(ctxhelper.GetUserID(r.Context()))
	if err != nil {
		return apperror.Unauthorized("Authentication required")
	}
	taskID, err := httpx.URLParamUUID(r, "taskId")
	if err != nil {
		return err
	}
	if h.access == nil {
		return apperror.Internal("Inbox authorization is unavailable")
	}
	target, err := h.access.ReplyTarget(r.Context(), sqlc.GetInboxReplyTargetParams{TaskID: taskID, CommentID: commentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NotFound("Task comment not found")
	}
	if err != nil {
		return apperror.Internal("Failed to verify reply access", err)
	}
	minimum := middleware.RoleMember
	if target.AuthorID != actor {
		minimum = middleware.RoleManager
	}
	role, err := h.projectRole(r.Context(), sqlc.GetInboxProjectAccessParams{ActorID: actor, ProjectID: target.ProjectID})
	if err == nil && middleware.RoleRank[role] < middleware.RoleRank[minimum] {
		return apperror.Forbidden("Insufficient project permissions")
	}
	return err
}
