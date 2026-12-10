package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// SessionRepository defines persistence operations for per-device user login sessions.
type SessionRepository interface {
	CreateUserSession(ctx context.Context, params sqlc.CreateUserSessionParams) (*sqlc.UserSession, error)
	GetUserSessionByID(ctx context.Context, id uuid.UUID) (*sqlc.UserSession, error)
	IsUserSessionActive(ctx context.Context, sessionID, userID uuid.UUID) (bool, error)
	TouchUserSessionActivity(ctx context.Context, params sqlc.TouchUserSessionActivityParams) error
	ListActiveUserSessionsByUserID(ctx context.Context, userID uuid.UUID) ([]sqlc.ListActiveUserSessionsByUserIDRow, error)
	RotateUserSessionToken(ctx context.Context, params sqlc.RotateUserSessionTokenParams) (*sqlc.UserSession, error)
	RevokeUserSessionByID(ctx context.Context, sessionID, userID uuid.UUID) (bool, error)
	RevokeOtherUserSessionsByUserID(ctx context.Context, userID, currentSessionID uuid.UUID) (int64, error)
	RevokeAllUserSessionsByUserID(ctx context.Context, userID uuid.UUID) error
}

func (r *pgRepository) CreateUserSession(ctx context.Context, params sqlc.CreateUserSessionParams) (*sqlc.UserSession, error) {
	row, err := r.queries.CreateUserSession(ctx, params)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) GetUserSessionByID(ctx context.Context, id uuid.UUID) (*sqlc.UserSession, error) {
	row, err := r.queries.GetUserSessionByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) IsUserSessionActive(ctx context.Context, sessionID, userID uuid.UUID) (bool, error) {
	return r.queries.IsUserSessionActive(ctx, sqlc.IsUserSessionActiveParams{
		ID:     sessionID,
		UserID: userID,
	})
}

func (r *pgRepository) TouchUserSessionActivity(ctx context.Context, params sqlc.TouchUserSessionActivityParams) error {
	return r.queries.TouchUserSessionActivity(ctx, params)
}

func (r *pgRepository) ListActiveUserSessionsByUserID(ctx context.Context, userID uuid.UUID) ([]sqlc.ListActiveUserSessionsByUserIDRow, error) {
	return r.queries.ListActiveUserSessionsByUserID(ctx, userID)
}

func (r *pgRepository) RotateUserSessionToken(ctx context.Context, params sqlc.RotateUserSessionTokenParams) (*sqlc.UserSession, error) {
	row, err := r.queries.RotateUserSessionToken(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) RevokeUserSessionByID(ctx context.Context, sessionID, userID uuid.UUID) (bool, error) {
	_, err := r.queries.RevokeUserSessionByID(ctx, sqlc.RevokeUserSessionByIDParams{
		ID:     sessionID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *pgRepository) RevokeOtherUserSessionsByUserID(ctx context.Context, userID, currentSessionID uuid.UUID) (int64, error) {
	return r.queries.RevokeOtherUserSessionsByUserID(ctx, sqlc.RevokeOtherUserSessionsByUserIDParams{
		UserID: userID,
		ID:     currentSessionID,
	})
}

func (r *pgRepository) RevokeAllUserSessionsByUserID(ctx context.Context, userID uuid.UUID) error {
	return r.queries.RevokeAllUserSessionsByUserID(ctx, userID)
}

// NewSessionChecker constructs a middleware SessionChecker backed by SessionRepository.
func NewSessionChecker(repo SessionRepository) func(ctx context.Context, sessionID, userID uuid.UUID, ipAddress string) (bool, error) {
	if repo == nil {
		return nil
	}
	return func(ctx context.Context, sessionID, userID uuid.UUID, ipAddress string) (bool, error) {
		active, err := repo.IsUserSessionActive(ctx, sessionID, userID)
		if err != nil || !active {
			return false, err
		}
		_ = repo.TouchUserSessionActivity(ctx, sqlc.TouchUserSessionActivityParams{
			ID:        sessionID,
			UserID:    userID,
			IpAddress: ipAddress,
		})
		return true, nil
	}
}

func nullableText(val string) pgtype.Text {
	if val == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: val, Valid: true}
}

