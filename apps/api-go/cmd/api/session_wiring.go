package main

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/modules/auth"
)

type sessionAwareEventTokenValidator struct {
	tokens         *auth.TokenService
	sessionChecker middleware.SessionChecker
}

func (a *sessionAwareEventTokenValidator) ValidateToken(tokenStr string) (string, string, string, error) {
	sub, email, role, sid, err := a.tokens.ValidateAccessTokenWithSession(tokenStr)
	if err != nil {
		return "", "", "", err
	}
	if a.sessionChecker != nil {
		userID, uErr := uuid.Parse(sub)
		sidUUID, sErr := uuid.Parse(sid)
		if uErr != nil || sid == "" || sErr != nil {
			return "", "", "", context.Canceled
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		active, cErr := a.sessionChecker(ctx, sidUUID, userID, "")
		if cErr != nil || !active {
			return "", "", "", context.Canceled
		}
	}
	return sub, email, role, nil
}

func (a *sessionAwareEventTokenValidator) ValidateAccessTokenWithSession(tokenStr string) (string, string, string, string, error) {
	return a.tokens.ValidateAccessTokenWithSession(tokenStr)
}

func buildEventTokenValidator(tokenSvc *auth.TokenService, sessionChecker middleware.SessionChecker) interface {
	ValidateToken(tokenStr string) (string, string, string, error)
	ValidateAccessTokenWithSession(tokenStr string) (string, string, string, string, error)
} {
	return &sessionAwareEventTokenValidator{
		tokens:         tokenSvc,
		sessionChecker: sessionChecker,
	}
}

