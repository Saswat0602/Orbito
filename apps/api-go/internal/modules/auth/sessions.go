package auth

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

// SessionDisconnectHook terminates active real-time WebSocket connections when sessions are revoked.
type SessionDisconnectHook interface {
	DisconnectSession(userID, sessionID string)
	DisconnectUserSessions(userID string)
	DisconnectOtherUserSessions(userID, keepSessionID string)
}

var (
	serviceDisconnectMu    sync.RWMutex
	serviceDisconnectHooks = make(map[*Service]SessionDisconnectHook)
)

// SessionDTO represents an active device session safe for client presentation.
type SessionDTO struct {
	ID           string  `json:"id"`
	DeviceName   string  `json:"deviceName"`
	UserAgent    *string `json:"userAgent,omitempty"`
	IPAddress    *string `json:"ipAddress,omitempty"`
	LastActiveAt string  `json:"lastActiveAt"`
	ExpiresAt    string  `json:"expiresAt"`
	CreatedAt    string  `json:"createdAt"`
	IsCurrent    bool    `json:"isCurrent"`
}

// SessionListResponseDTO wraps active device sessions for the authenticated user.
type SessionListResponseDTO struct {
	Sessions []SessionDTO `json:"sessions"`
}

// RevokeOtherSessionsResponseDTO summarizes how many other device sessions were revoked.
type RevokeOtherSessionsResponseDTO struct {
	RevokedCount int64  `json:"revokedCount"`
	Message      string `json:"message"`
}

// SetSessionDisconnectHook registers a WebSocket disconnect hook invoked upon session revocation.
func (s *Service) SetSessionDisconnectHook(hook SessionDisconnectHook) {
	if s == nil {
		return
	}
	serviceDisconnectMu.Lock()
	if hook == nil {
		delete(serviceDisconnectHooks, s)
	} else {
		serviceDisconnectHooks[s] = hook
	}
	serviceDisconnectMu.Unlock()
}

func (s *Service) disconnectHook() SessionDisconnectHook {
	if s == nil {
		return nil
	}
	serviceDisconnectMu.RLock()
	hook := serviceDisconnectHooks[s]
	serviceDisconnectMu.RUnlock()
	return hook
}

func (s *Service) sessionRepo() SessionRepository {
	if s == nil || s.repo == nil {
		return nil
	}
	sr, _ := s.repo.(SessionRepository)
	return sr
}

// ListSessions returns active, non-revoked login sessions belonging to userID.
func (s *Service) ListSessions(ctx context.Context, userID uuid.UUID, currentSessionID string) (*SessionListResponseDTO, error) {
	sr := s.sessionRepo()
	if sr == nil {
		return &SessionListResponseDTO{Sessions: []SessionDTO{}}, nil
	}
	rows, err := sr.ListActiveUserSessionsByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list user sessions: %w", err)
	}

	items := make([]SessionDTO, 0, len(rows))
	for _, row := range rows {
		deviceName := "Unknown device"
		if row.DeviceName.Valid && row.DeviceName.String != "" {
			deviceName = row.DeviceName.String
		} else if row.UserAgent.Valid && row.UserAgent.String != "" {
			deviceName = ParseDeviceName(row.UserAgent.String)
		}
		var uaPtr, ipPtr *string
		if row.UserAgent.Valid && row.UserAgent.String != "" {
			v := row.UserAgent.String
			uaPtr = &v
		}
		if row.IpAddress.Valid && row.IpAddress.String != "" {
			v := row.IpAddress.String
			ipPtr = &v
		}
		items = append(items, SessionDTO{
			ID:           row.ID.String(),
			DeviceName:   deviceName,
			UserAgent:    uaPtr,
			IPAddress:    ipPtr,
			LastActiveAt: formatPGTime(row.LastActiveAt),
			ExpiresAt:    formatPGTime(row.ExpiresAt),
			CreatedAt:    formatPGTime(row.CreatedAt),
			IsCurrent:    currentSessionID != "" && row.ID.String() == currentSessionID,
		})
	}
	return &SessionListResponseDTO{Sessions: items}, nil
}

// RevokeSession immediately revokes one owned session by ID and closes its WebSockets.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	sr := s.sessionRepo()
	if sr == nil {
		return apperror.NotFound("Session not found")
	}
	revoked, err := sr.RevokeUserSessionByID(ctx, sessionID, userID)
	if err != nil {
		return fmt.Errorf("failed to revoke session: %w", err)
	}
	if !revoked {
		return apperror.NotFound("Session not found")
	}
	if hook := s.disconnectHook(); hook != nil {
		hook.DisconnectSession(userID.String(), sessionID.String())
	}
	return nil
}

// RevokeOtherSessions revokes all active sessions for userID except currentSessionID.
func (s *Service) RevokeOtherSessions(ctx context.Context, userID, currentSessionID uuid.UUID) (*RevokeOtherSessionsResponseDTO, error) {
	if currentSessionID == uuid.Nil {
		return nil, apperror.BadRequest("Unable to identify current session")
	}
	sr := s.sessionRepo()
	if sr == nil {
		return &RevokeOtherSessionsResponseDTO{RevokedCount: 0, Message: "No other active sessions found"}, nil
	}
	count, err := sr.RevokeOtherUserSessionsByUserID(ctx, userID, currentSessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to revoke other sessions: %w", err)
	}
	if hook := s.disconnectHook(); hook != nil {
		hook.DisconnectOtherUserSessions(userID.String(), currentSessionID.String())
	}
	return &RevokeOtherSessionsResponseDTO{
		RevokedCount: count,
		Message:      "All other sessions have been signed out",
	}, nil
}

func (s *Service) issueSessionTokens(ctx context.Context, user *sqlc.User) (string, string, error) {
	sr := s.sessionRepo()
	if sr == nil {
		accessToken, err := s.tokenSvc.MintAccessToken(user.ID, user.Email, string(user.Role))
		if err != nil {
			return "", "", fmt.Errorf("failed to generate access token: %w", err)
		}
		refreshToken, err := s.tokenSvc.MintRefreshToken(user.ID, user.Email, string(user.Role))
		if err != nil {
			return "", "", fmt.Errorf("failed to generate refresh token: %w", err)
		}
		_ = s.repo.UpdateRefreshToken(ctx, user.ID, pgtype.Text{String: refreshToken, Valid: true})
		return accessToken, refreshToken, nil
	}

	sessionID := uuid.New()
	accessToken, err := s.tokenSvc.MintAccessTokenWithSession(user.ID, user.Email, string(user.Role), sessionID.String())
	if err != nil {
		return "", "", fmt.Errorf("failed to generate access token: %w", err)
	}
	refreshToken, err := s.tokenSvc.MintRefreshTokenWithSession(user.ID, user.Email, string(user.Role), sessionID.String())
	if err != nil {
		return "", "", fmt.Errorf("failed to generate refresh token: %w", err)
	}

	meta := GetRequestMeta(ctx)
	expiresAt := time.Now().UTC().Add(s.tokenSvc.RefreshTTL())
	_, err = sr.CreateUserSession(ctx, sqlc.CreateUserSessionParams{
		ID:               sessionID,
		UserID:           user.ID,
		RefreshTokenHash: HashRefreshToken(refreshToken),
		UserAgent:        nullableText(meta.UserAgent),
		DeviceName:       nullableText(meta.DeviceName),
		IpAddress:        nullableText(meta.IPAddress),
		ExpiresAt:        pgtype.Timestamp{Time: expiresAt, Valid: true},
	})
	if err != nil {
		return "", "", fmt.Errorf("failed to create user session: %w", err)
	}

	return accessToken, refreshToken, nil
}

func (s *Service) refreshSessionToken(ctx context.Context, user *sqlc.User, sid uuid.UUID, rawRefreshToken string) (string, string, error) {
	sr := s.sessionRepo()
	if sr == nil {
		return "", "", apperror.Unauthorized("Invalid refresh token")
	}

	session, err := sr.GetUserSessionByID(ctx, sid)
	if err != nil || session == nil || session.UserID != user.ID {
		return "", "", apperror.Unauthorized("Invalid refresh token")
	}
	if session.RevokedAt.Valid || !session.ExpiresAt.Valid || !time.Now().UTC().Before(session.ExpiresAt.Time.UTC()) {
		return "", "", apperror.Unauthorized("Session expired or revoked")
	}

	incomingHash := HashRefreshToken(rawRefreshToken)
	if incomingHash != session.RefreshTokenHash {
		if session.PreviousTokenHash.Valid && incomingHash == session.PreviousTokenHash.String {
			// Refresh token replay detected: immediately revoke this compromised device session.
			_, _ = sr.RevokeUserSessionByID(ctx, sid, user.ID)
			if hook := s.disconnectHook(); hook != nil {
				hook.DisconnectSession(user.ID.String(), sid.String())
			}
		}
		return "", "", apperror.Unauthorized("Invalid refresh token")
	}

	accessToken, err := s.tokenSvc.MintAccessTokenWithSession(user.ID, user.Email, string(user.Role), sid.String())
	if err != nil {
		return "", "", fmt.Errorf("failed to generate access token: %w", err)
	}
	newRefreshToken, err := s.tokenSvc.MintRefreshTokenWithSession(user.ID, user.Email, string(user.Role), sid.String())
	if err != nil {
		return "", "", fmt.Errorf("failed to generate refresh token: %w", err)
	}

	meta := GetRequestMeta(ctx)
	expiresAt := time.Now().UTC().Add(s.tokenSvc.RefreshTTL())
	rotated, err := sr.RotateUserSessionToken(ctx, sqlc.RotateUserSessionTokenParams{
		ID:                       sid,
		UserID:                   user.ID,
		ExpectedRefreshTokenHash: incomingHash,
		NewRefreshTokenHash:      HashRefreshToken(newRefreshToken),
		UserAgent:                meta.UserAgent,
		DeviceName:               meta.DeviceName,
		IpAddress:                meta.IPAddress,
		ExpiresAt:                pgtype.Timestamp{Time: expiresAt, Valid: true},
	})
	if err != nil || rotated == nil {
		return "", "", apperror.Unauthorized("Invalid refresh token")
	}

	return accessToken, newRefreshToken, nil
}

func (s *Service) revokeCurrentSessionOnLogout(ctx context.Context, userID uuid.UUID) {
	sidStr := ctxhelper.GetSessionID(ctx)
	if sidStr != "" {
		if sid, err := uuid.Parse(sidStr); err == nil && sid != uuid.Nil {
			if sr := s.sessionRepo(); sr != nil {
				_, _ = sr.RevokeUserSessionByID(ctx, sid, userID)
				if hook := s.disconnectHook(); hook != nil {
					hook.DisconnectSession(userID.String(), sid.String())
				}
				return
			}
		}
	}
	_ = s.repo.UpdateRefreshToken(ctx, userID, pgtype.Text{Valid: false})
}

func (s *Service) revokeAllSessionsForUser(ctx context.Context, userID uuid.UUID) {
	if sr := s.sessionRepo(); sr != nil {
		_ = sr.RevokeAllUserSessionsByUserID(ctx, userID)
	}
	_ = s.repo.UpdateRefreshToken(ctx, userID, pgtype.Text{Valid: false})
	if hook := s.disconnectHook(); hook != nil {
		hook.DisconnectUserSessions(userID.String())
	}
}

func formatPGTime(ts pgtype.Timestamp) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(httpx.ISO8601Format)
}
