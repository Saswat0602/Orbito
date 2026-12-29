package auth

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/orbito/api-go/internal/middleware"
)

// Routes sets up Chi routing for all auth module endpoints.
func Routes(h *Handler, authMiddleware func(http.Handler) http.Handler) chi.Router {
	r := chi.NewRouter()
	r.Use(h.sessionContextMiddleware)

	// Public routes (rate-limited per client key)
	r.With(middleware.UserRateLimit(20, time.Minute)).Post("/login", h.Login)
	r.With(middleware.UserRateLimit(10, time.Minute)).Post("/register", h.Register)
	r.Get("/registration-status", h.GetRegistrationStatus)
	r.With(middleware.UserRateLimit(30, time.Minute)).Post("/refresh", h.RefreshToken)
	r.With(middleware.UserRateLimit(5, time.Minute)).Post("/forgot-password", h.ForgotPassword)
	r.Get("/verify-reset-token/{token}", h.VerifyResetToken)
	r.With(middleware.UserRateLimit(10, time.Minute)).Post("/reset-password", h.ResetPassword)
	r.Get("/setup/required", h.SetupRequired)
	r.Post("/setup", h.Setup)

	// SSO / OIDC routes
	r.Get("/oidc/config", h.OIDCConfig)
	r.Get("/oidc/login", h.OIDCLogin)
	r.Get("/oidc/callback", h.OIDCCallback)
	r.Post("/oidc/exchange", h.OIDCExchange)

	// Authenticated routes
	r.Group(func(sub chi.Router) {
		if authMiddleware != nil {
			sub.Use(authMiddleware)
		}
		sub.Post("/logout", h.Logout)
		sub.Get("/me", h.GetMe)
		sub.Get("/profile", h.GetMe)
		sub.Get("/sessions", h.ListSessions)
		sub.Post("/sessions/revoke-others", h.RevokeOtherSessions)
		sub.Delete("/sessions/{id}", h.RevokeSession)
	})

	return r
}
