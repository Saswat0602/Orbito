package events

import (
	"net/http"
	"strings"
	"sync"

	"github.com/orbito/api-go/internal/middleware"
)

// SessionTokenValidator extracts user and device session IDs from Socket.IO handshake tokens.
type SessionTokenValidator interface {
	ValidateAccessTokenWithSession(tokenStr string) (sub string, email string, role string, sid string, err error)
}

type gatewaySessionControl struct {
	mu               sync.Mutex
	sessionValidator SessionTokenValidator
	eioToAuthSID     map[string]string
	authToEIO        map[string]map[*eioSession]struct{}
}

var gatewayControls sync.Map // map[*Gateway]*gatewaySessionControl

func (g *Gateway) sessionControl(create bool) *gatewaySessionControl {
	if g == nil {
		return nil
	}
	if existing, ok := gatewayControls.Load(g); ok {
		return existing.(*gatewaySessionControl)
	}
	if !create {
		return nil
	}
	ctrl := &gatewaySessionControl{
		eioToAuthSID: make(map[string]string),
		authToEIO:    make(map[string]map[*eioSession]struct{}),
	}
	actual, _ := gatewayControls.LoadOrStore(g, ctrl)
	return actual.(*gatewaySessionControl)
}

func (g *Gateway) releaseSessionControl() {
	if g == nil {
		return
	}
	gatewayControls.Delete(g)
}

// SetSessionTokenValidator configures access-token session-ID extraction for live socket revocation.
func (g *Gateway) SetSessionTokenValidator(validator SessionTokenValidator) {
	ctrl := g.sessionControl(true)
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	ctrl.sessionValidator = validator
	ctrl.mu.Unlock()
}

func (g *Gateway) recordSessionRequestAuth(sess *eioSession, r *http.Request) {
	if sess == nil || r == nil {
		return
	}
	ctrl := g.sessionControl(false)
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	validator := ctrl.sessionValidator
	ctrl.mu.Unlock()
	if validator == nil {
		return
	}

	tokenStr := extractHandshakeTokenFromRequest(r)
	if tokenStr == "" {
		return
	}
	_, _, _, authSID, err := validator.ValidateAccessTokenWithSession(tokenStr)
	if err != nil || authSID == "" {
		return
	}

	ctrl.mu.Lock()
	ctrl.eioToAuthSID[sess.sid] = authSID
	set, ok := ctrl.authToEIO[authSID]
	if !ok {
		set = make(map[*eioSession]struct{})
		ctrl.authToEIO[authSID] = set
	}
	set[sess] = struct{}{}
	ctrl.mu.Unlock()
}

func (g *Gateway) cleanupSessionControl(sess *eioSession) {
	if sess == nil {
		return
	}
	ctrl := g.sessionControl(false)
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	if authSID, ok := ctrl.eioToAuthSID[sess.sid]; ok {
		delete(ctrl.eioToAuthSID, sess.sid)
		if set, exists := ctrl.authToEIO[authSID]; exists {
			delete(set, sess)
			if len(set) == 0 {
				delete(ctrl.authToEIO, authSID)
			}
		}
	}
	ctrl.mu.Unlock()
}

// DisconnectSession immediately closes active Socket.IO connections belonging to a revoked login session.
func (g *Gateway) DisconnectSession(userID, sessionID string) {
	if g == nil || sessionID == "" {
		return
	}
	ctrl := g.sessionControl(false)
	if ctrl == nil {
		return
	}

	ctrl.mu.Lock()
	var targets []*eioSession
	if set, ok := ctrl.authToEIO[sessionID]; ok {
		targets = make([]*eioSession, 0, len(set))
		for s := range set {
			targets = append(targets, s)
		}
	}
	ctrl.mu.Unlock()

	for _, s := range targets {
		if userID != "" {
			g.mu.RLock()
			match := s.userID == "" || s.userID == userID
			g.mu.RUnlock()
			if !match {
				continue
			}
		}
		s.close()
	}
}

// DisconnectUserSessions closes all active Socket.IO connections for userID.
func (g *Gateway) DisconnectUserSessions(userID string) {
	if g == nil || userID == "" {
		return
	}
	g.mu.RLock()
	members := g.rooms["user:"+userID]
	targets := make([]*eioSession, 0, len(members))
	for _, s := range members {
		targets = append(targets, s)
	}
	g.mu.RUnlock()

	for _, s := range targets {
		s.close()
	}
}

// DisconnectOtherUserSessions closes all active Socket.IO connections for userID except keepSessionID.
func (g *Gateway) DisconnectOtherUserSessions(userID, keepSessionID string) {
	if g == nil || userID == "" {
		return
	}
	g.mu.RLock()
	members := g.rooms["user:"+userID]
	candidates := make([]*eioSession, 0, len(members))
	for _, s := range members {
		candidates = append(candidates, s)
	}
	g.mu.RUnlock()

	ctrl := g.sessionControl(false)
	var targets []*eioSession
	if ctrl == nil {
		targets = candidates
	} else {
		ctrl.mu.Lock()
		for _, s := range candidates {
			authSID := ctrl.eioToAuthSID[s.sid]
			if keepSessionID == "" || authSID != keepSessionID {
				targets = append(targets, s)
			}
		}
		ctrl.mu.Unlock()
	}

	for _, s := range targets {
		s.close()
	}
}

func extractHandshakeTokenFromRequest(r *http.Request) string {
	if tok := middleware.ExtractAccessToken(r); tok != "" {
		return tok
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

