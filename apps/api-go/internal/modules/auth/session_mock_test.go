package auth

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

func (m *memoryAuthRepo) CreateUserSession(_ context.Context, params sqlc.CreateUserSessionParams) (*sqlc.UserSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	row := &sqlc.UserSession{
		ID:               params.ID,
		UserID:           params.UserID,
		RefreshTokenHash: params.RefreshTokenHash,
		UserAgent:        params.UserAgent,
		DeviceName:       params.DeviceName,
		IpAddress:        params.IpAddress,
		LastActiveAt:     pgtype.Timestamp{Time: now, Valid: true},
		ExpiresAt:        params.ExpiresAt,
		CreatedAt:        pgtype.Timestamp{Time: now, Valid: true},
		UpdatedAt:        pgtype.Timestamp{Time: now, Valid: true},
	}
	m.sessions[row.ID] = row
	cp := *row
	return &cp, nil
}

func (m *memoryAuthRepo) GetUserSessionByID(_ context.Context, id uuid.UUID) (*sqlc.UserSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.sessions[id]
	if !ok {
		return nil, nil
	}
	cp := *row
	return &cp, nil
}

func (m *memoryAuthRepo) IsUserSessionActive(_ context.Context, sessionID, userID uuid.UUID) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.sessions[sessionID]
	if !ok || row.UserID != userID || row.RevokedAt.Valid {
		return false, nil
	}
	return row.ExpiresAt.Valid && row.ExpiresAt.Time.UTC().After(time.Now().UTC()), nil
}

func (m *memoryAuthRepo) TouchUserSessionActivity(_ context.Context, params sqlc.TouchUserSessionActivityParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.sessions[params.ID]
	if !ok || row.UserID != params.UserID || row.RevokedAt.Valid {
		return nil
	}
	now := time.Now().UTC()
	if row.LastActiveAt.Valid && now.Sub(row.LastActiveAt.Time.UTC()) < time.Minute {
		return nil
	}
	row.LastActiveAt = pgtype.Timestamp{Time: now, Valid: true}
	if params.IpAddress != "" {
		row.IpAddress = pgtype.Text{String: params.IpAddress, Valid: true}
	}
	row.UpdatedAt = pgtype.Timestamp{Time: now, Valid: true}
	return nil
}

func (m *memoryAuthRepo) ListActiveUserSessionsByUserID(_ context.Context, userID uuid.UUID) ([]sqlc.ListActiveUserSessionsByUserIDRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now().UTC()
	rows := make([]sqlc.ListActiveUserSessionsByUserIDRow, 0)
	for _, s := range m.sessions {
		if s.UserID != userID || s.RevokedAt.Valid {
			continue
		}
		if !s.ExpiresAt.Valid || !s.ExpiresAt.Time.UTC().After(now) {
			continue
		}
		rows = append(rows, sqlc.ListActiveUserSessionsByUserIDRow{
			ID:           s.ID,
			UserID:       s.UserID,
			UserAgent:    s.UserAgent,
			DeviceName:   s.DeviceName,
			IpAddress:    s.IpAddress,
			LastActiveAt: s.LastActiveAt,
			ExpiresAt:    s.ExpiresAt,
			CreatedAt:    s.CreatedAt,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].LastActiveAt.Time.After(rows[j].LastActiveAt.Time)
	})
	return rows, nil
}

func (m *memoryAuthRepo) RotateUserSessionToken(_ context.Context, params sqlc.RotateUserSessionTokenParams) (*sqlc.UserSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.sessions[params.ID]
	if !ok || row.UserID != params.UserID || row.RevokedAt.Valid {
		return nil, nil
	}
	if !row.ExpiresAt.Valid || !row.ExpiresAt.Time.UTC().After(time.Now().UTC()) {
		return nil, nil
	}
	if row.RefreshTokenHash != params.ExpectedRefreshTokenHash {
		return nil, nil
	}
	now := time.Now().UTC()
	row.PreviousTokenHash = pgtype.Text{String: row.RefreshTokenHash, Valid: true}
	row.RefreshTokenHash = params.NewRefreshTokenHash
	if params.UserAgent != "" {
		row.UserAgent = pgtype.Text{String: params.UserAgent, Valid: true}
	}
	if params.DeviceName != "" {
		row.DeviceName = pgtype.Text{String: params.DeviceName, Valid: true}
	}
	if params.IpAddress != "" {
		row.IpAddress = pgtype.Text{String: params.IpAddress, Valid: true}
	}
	row.LastActiveAt = pgtype.Timestamp{Time: now, Valid: true}
	row.ExpiresAt = params.ExpiresAt
	row.UpdatedAt = pgtype.Timestamp{Time: now, Valid: true}
	cp := *row
	return &cp, nil
}

func (m *memoryAuthRepo) RevokeUserSessionByID(_ context.Context, sessionID, userID uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.sessions[sessionID]
	if !ok || row.UserID != userID || row.RevokedAt.Valid {
		return false, nil
	}
	now := time.Now().UTC()
	row.RevokedAt = pgtype.Timestamp{Time: now, Valid: true}
	row.UpdatedAt = pgtype.Timestamp{Time: now, Valid: true}
	return true, nil
}

func (m *memoryAuthRepo) RevokeOtherUserSessionsByUserID(_ context.Context, userID, currentSessionID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	var count int64
	for _, row := range m.sessions {
		if row.UserID == userID && row.ID != currentSessionID && !row.RevokedAt.Valid {
			row.RevokedAt = pgtype.Timestamp{Time: now, Valid: true}
			row.UpdatedAt = pgtype.Timestamp{Time: now, Valid: true}
			count++
		}
	}
	return count, nil
}

func (m *memoryAuthRepo) RevokeAllUserSessionsByUserID(_ context.Context, userID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, row := range m.sessions {
		if row.UserID == userID && !row.RevokedAt.Valid {
			row.RevokedAt = pgtype.Timestamp{Time: now, Valid: true}
			row.UpdatedAt = pgtype.Timestamp{Time: now, Valid: true}
		}
	}
	return nil
}

