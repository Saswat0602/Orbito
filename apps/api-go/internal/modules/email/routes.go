package email

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/orbito/api-go/internal/shared/httpx"
)

func requireSuperAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctxhelper.GetUserRole(r.Context()) != string(middleware.RoleSuperAdmin) {
			httpx.RespondError(w, r, apperror.Forbidden("Only SUPER_ADMIN may access email dispatch endpoints"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Routes configures the Chi router for the email endpoints (SUPER_ADMIN only).
func Routes(h *Handler, authMiddleware func(http.Handler) http.Handler) chi.Router {
	r := chi.NewRouter()

	r.Group(func(sub chi.Router) {
		if authMiddleware != nil {
			sub.Use(authMiddleware)
		}
		sub.Use(requireSuperAdmin)
		sub.Post("/send", h.SendEmail)
		sub.Post("/send-bulk", h.SendBulkEmail)
		sub.Get("/queue/stats", h.GetQueueStats)
	})

	return r
}
