package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/crypto"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type spyDisconnectHook struct {
	mu          sync.Mutex
	sessions    []string
	users       []string
	keptSession []string
}

func (s *spyDisconnectHook) DisconnectSession(userID, sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = append(s.sessions, userID+":"+sessionID)
}

func (s *spyDisconnectHook) DisconnectUserSessions(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = append(s.users, userID)
}

func (s *spyDisconnectHook) DisconnectOtherUserSessions(userID, keepSessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keptSession = append(s.keptSession, userID+":"+keepSessionID)
}

func TestMultiDeviceSessionsAndCrossDeviceRevocation(t *testing.T) {
	repo := newMemoryAuthRepo()
	jwtSecret := "test-jwt-secret-at-least-32-chars-long!"
	jwtRefreshSecret := "test-jwt-refresh-secret-at-least-32-chars!"
	tokenSvc := NewTokenService(jwtSecret, jwtRefreshSecret, 15*time.Minute, 7*24*time.Hour)
	authSvc := NewService(repo, tokenSvc, nil, nil, "http://localhost:3001")
	hook := &spyDisconnectHook{}
	authSvc.SetSessionDisconnectHook(hook)

	sessionChecker := NewSessionChecker(repo)
	authMw := middleware.RequireAuthWithSessions(tokenSvc, repo.GetUserByID, sessionChecker)
	handler := NewHandler(authSvc, jwtSecret, false, "http://localhost:3001")
	router := Routes(handler, authMw)

	pwdHash, err := crypto.HashPassword("StrongPass123!")
	require.NoError(t, err)
	user := &sqlc.User{
		ID:        uuid.New(),
		Email:     "devices@orbito.io",
		FirstName: "Multi",
		LastName:  "Device",
		Password:  pgtype.Text{String: pwdHash, Valid: true},
		Role:      sqlc.RoleMEMBER,
		Status:    sqlc.UserStatusACTIVE,
	}
	repo.users[user.ID] = user

	otherUser := &sqlc.User{
		ID:        uuid.New(),
		Email:     "other@orbito.io",
		FirstName: "Other",
		LastName:  "Tenant",
		Password:  pgtype.Text{String: pwdHash, Valid: true},
		Role:      sqlc.RoleMEMBER,
		Status:    sqlc.UserStatusACTIVE,
	}
	repo.users[otherUser.ID] = otherUser

	loginDevice := func(email, ua, xff string) ResponseDTO {
		body, _ := json.Marshal(LoginDTO{Email: email, Password: "StrongPass123!"})
		req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		req.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var res ResponseDTO
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
		return res
	}

	chromeLogin := loginDevice(user.Email, "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/128.0.0.0 Safari/537.36", "203.0.113.10")
	firefoxLogin := loginDevice(user.Email, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:130.0) Gecko/20100101 Firefox/130.0", "198.51.100.42")
	otherUserLogin := loginDevice(otherUser.Email, "Mozilla/5.0 Safari/605.1.15", "192.0.2.55")

	// List sessions from Chrome device: sees both sessions with isCurrent correctly flagged.
	listReq := httptest.NewRequest(http.MethodGet, "/sessions", nil)
	listReq.Header.Set("Authorization", "Bearer "+chromeLogin.AccessToken)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	require.Equal(t, http.StatusOK, listRec.Code, listRec.Body.String())

	var listRes SessionListResponseDTO
	require.NoError(t, json.Unmarshal(listRec.Body.Bytes(), &listRes))
	require.Len(t, listRes.Sessions, 2)

	var chromeSID, firefoxSID string
	for _, s := range listRes.Sessions {
		if s.IsCurrent {
			chromeSID = s.ID
			assert.Equal(t, "Chrome on Linux", s.DeviceName)
			require.NotNil(t, s.IPAddress)
			assert.Equal(t, "203.0.113.10", *s.IPAddress)
		} else {
			firefoxSID = s.ID
			assert.Equal(t, "Firefox on macOS", s.DeviceName)
			require.NotNil(t, s.IPAddress)
			assert.Equal(t, "198.51.100.42", *s.IPAddress)
		}
	}
	require.NotEmpty(t, chromeSID)
	require.NotEmpty(t, firefoxSID)

	// Cross-user isolation: otherUser cannot revoke user's Firefox session.
	crossReq := httptest.NewRequest(http.MethodDelete, "/sessions/"+firefoxSID, nil)
	crossReq.Header.Set("Authorization", "Bearer "+otherUserLogin.AccessToken)
	crossRec := httptest.NewRecorder()
	router.ServeHTTP(crossRec, crossReq)
	assert.Equal(t, http.StatusNotFound, crossRec.Code)

	// Chrome revokes Firefox session.
	delReq := httptest.NewRequest(http.MethodDelete, "/sessions/"+firefoxSID, nil)
	delReq.Header.Set("Authorization", "Bearer "+chromeLogin.AccessToken)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	require.Equal(t, http.StatusOK, delRec.Code, delRec.Body.String())

	// Firefox access token is immediately blocked across devices (401).
	ffMeReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	ffMeReq.Header.Set("Authorization", "Bearer "+firefoxLogin.AccessToken)
	ffMeRec := httptest.NewRecorder()
	router.ServeHTTP(ffMeRec, ffMeReq)
	assert.Equal(t, http.StatusUnauthorized, ffMeRec.Code)

	// Firefox refresh token is also rejected (401).
	ffRefBody, _ := json.Marshal(RefreshTokenDTO{RefreshToken: firefoxLogin.RefreshToken})
	ffRefReq := httptest.NewRequest(http.MethodPost, "/refresh", bytes.NewReader(ffRefBody))
	ffRefReq.Header.Set("Content-Type", "application/json")
	ffRefRec := httptest.NewRecorder()
	router.ServeHTTP(ffRefRec, ffRefReq)
	assert.Equal(t, http.StatusUnauthorized, ffRefRec.Code)

	// Chrome session continues working normally.
	chMeReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	chMeReq.Header.Set("Authorization", "Bearer "+chromeLogin.AccessToken)
	chMeRec := httptest.NewRecorder()
	router.ServeHTTP(chMeRec, chMeReq)
	assert.Equal(t, http.StatusOK, chMeRec.Code)

	// Refresh rotation & reuse detection on Chrome session:
	refBody, _ := json.Marshal(RefreshTokenDTO{RefreshToken: chromeLogin.RefreshToken})
	refReq := httptest.NewRequest(http.MethodPost, "/refresh", bytes.NewReader(refBody))
	refReq.Header.Set("Content-Type", "application/json")
	refRec := httptest.NewRecorder()
	router.ServeHTTP(refRec, refReq)
	require.Equal(t, http.StatusOK, refRec.Code, refRec.Body.String())
	var rotated ResponseDTO
	require.NoError(t, json.Unmarshal(refRec.Body.Bytes(), &rotated))
	assert.NotEqual(t, chromeLogin.RefreshToken, rotated.RefreshToken)

	// Replaying the spent refresh token revokes Chrome session immediately.
	replayReq := httptest.NewRequest(http.MethodPost, "/refresh", bytes.NewReader(refBody))
	replayReq.Header.Set("Content-Type", "application/json")
	replayRec := httptest.NewRecorder()
	router.ServeHTTP(replayRec, replayReq)
	assert.Equal(t, http.StatusUnauthorized, replayRec.Code)

	// Rotated access token is now revoked due to replay detection.
	blockedReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	blockedReq.Header.Set("Authorization", "Bearer "+rotated.AccessToken)
	blockedRec := httptest.NewRecorder()
	router.ServeHTTP(blockedRec, blockedReq)
	assert.Equal(t, http.StatusUnauthorized, blockedRec.Code)

	// Log in two fresh sessions and verify POST /sessions/revoke-others keeps only current session.
	sA := loginDevice(user.Email, "Chrome/128.0.0.0 Windows", "203.0.113.1")
	sB := loginDevice(user.Email, "Safari/605.1.15 iPhone", "203.0.113.2")

	revokeOthersReq := httptest.NewRequest(http.MethodPost, "/sessions/revoke-others", nil)
	revokeOthersReq.Header.Set("Authorization", "Bearer "+sA.AccessToken)
	revokeOthersRec := httptest.NewRecorder()
	router.ServeHTTP(revokeOthersRec, revokeOthersReq)
	require.Equal(t, http.StatusOK, revokeOthersRec.Code)
	var revOthersRes RevokeOtherSessionsResponseDTO
	require.NoError(t, json.Unmarshal(revokeOthersRec.Body.Bytes(), &revOthersRes))
	assert.Equal(t, int64(1), revOthersRes.RevokedCount)

	// sB blocked, sA still alive.
	reqB := httptest.NewRequest(http.MethodGet, "/me", nil)
	reqB.Header.Set("Authorization", "Bearer "+sB.AccessToken)
	recB := httptest.NewRecorder()
	router.ServeHTTP(recB, reqB)
	assert.Equal(t, http.StatusUnauthorized, recB.Code)

	reqA := httptest.NewRequest(http.MethodGet, "/me", nil)
	reqA.Header.Set("Authorization", "Bearer "+sA.AccessToken)
	recA := httptest.NewRecorder()
	router.ServeHTTP(recA, reqA)
	assert.Equal(t, http.StatusOK, recA.Code)

	// Password reset revokes all remaining sessions for user.
	require.NoError(t, repo.SetResetToken(context.Background(), user.ID, pgtype.Text{String: crypto.HashTokenSHA256("reset-tok-123"), Valid: true}, pgtype.Timestamp{Time: time.Now().Add(time.Hour), Valid: true}))
	require.NoError(t, authSvc.ResetPassword(context.Background(), ResetPasswordDTO{
		Token:           "reset-tok-123",
		Password:        "BrandNewPass99!",
		ConfirmPassword: "BrandNewPass99!",
	}))

	reqAfterReset := httptest.NewRequest(http.MethodGet, "/me", nil)
	reqAfterReset.Header.Set("Authorization", "Bearer "+sA.AccessToken)
	recAfterReset := httptest.NewRecorder()
	router.ServeHTTP(recAfterReset, reqAfterReset)
	assert.Equal(t, http.StatusUnauthorized, recAfterReset.Code)

	hook.mu.Lock()
	assert.NotEmpty(t, hook.sessions)
	assert.NotEmpty(t, hook.keptSession)
	assert.Contains(t, hook.users, user.ID.String())
	hook.mu.Unlock()
}

