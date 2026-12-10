package events

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubSessionTokenValidator struct {
	tokens map[string]struct {
		sub   string
		email string
		role  string
		sid   string
	}
	revoked map[string]bool
}

func (s *stubSessionTokenValidator) ValidateToken(tokenStr string) (string, string, string, error) {
	rec, ok := s.tokens[tokenStr]
	if !ok || s.revoked[rec.sid] {
		return "", "", "", assert.AnError
	}
	return rec.sub, rec.email, rec.role, nil
}

func (s *stubSessionTokenValidator) ValidateAccessTokenWithSession(tokenStr string) (string, string, string, string, error) {
	rec, ok := s.tokens[tokenStr]
	if !ok {
		return "", "", "", "", assert.AnError
	}
	return rec.sub, rec.email, rec.role, rec.sid, nil
}

func TestGateway_DisconnectSessionAcrossDevices(t *testing.T) {
	userID := uuid.New()
	sidKeep := uuid.New().String()
	sidRevoke := uuid.New().String()

	val := &stubSessionTokenValidator{
		tokens: map[string]struct {
			sub   string
			email string
			role  string
			sid   string
		}{
			"tok-keep":   {sub: userID.String(), email: "u@orbito.io", role: "MEMBER", sid: sidKeep},
			"tok-revoke": {sub: userID.String(), email: "u@orbito.io", role: "MEMBER", sid: sidRevoke},
		},
		revoked: make(map[string]bool),
	}

	checker := func(_ context.Context, id uuid.UUID) (*sqlc.User, error) {
		return &sqlc.User{ID: id, Status: sqlc.UserStatusACTIVE}, nil
	}

	gw := NewGateway(val, checker, nil, []string{"http://localhost:3001"}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	gw.SetSessionTokenValidator(val)
	defer gw.Close()

	srv := httptest.NewServer(gw)
	defer srv.Close()

	hdrKeep := http.Header{}
	hdrKeep.Set("Cookie", "access_token=tok-keep")
	cKeep := dialWS(t, srv.URL, hdrKeep, "")
	connectNamespace(t, cKeep, "")
	assert.Contains(t, readWSMsg(t, cKeep), `"connected"`)
	assert.Contains(t, readWSMsg(t, cKeep), `"user:online"`)

	hdrRevoke := http.Header{}
	hdrRevoke.Set("Cookie", "access_token=tok-revoke")
	cRevoke := dialWS(t, srv.URL, hdrRevoke, "")
	connectNamespace(t, cRevoke, "")
	assert.Contains(t, readWSMsg(t, cRevoke), `"connected"`)

	// Revoke sidRevoke and disconnect only that device socket.
	val.revoked[sidRevoke] = true
	gw.DisconnectSession(userID.String(), sidRevoke)

	// Revoked socket must close immediately.
	_ = cRevoke.SetReadDeadline(time.Now().Add(time.Second))
	_, _, readErr := cRevoke.ReadMessage()
	assert.Error(t, readErr, "expected revoked session WebSocket to be closed immediately")

	// Other device's WebSocket stays open and still receives live notifications.
	gw.EmitNotification(userID.String(), map[string]string{"title": "Still active"})
	assert.Contains(t, readWSMsg(t, cKeep), `"Still active"`)

	// Reconnecting with the revoked session token is rejected.
	cRetry := dialWS(t, srv.URL, hdrRevoke, "")
	connectNamespace(t, cRetry, "")
	assert.Contains(t, readWSMsg(t, cRetry), `"error"`)
	require.Equal(t, "41/events", readWSMsg(t, cRetry))
}

