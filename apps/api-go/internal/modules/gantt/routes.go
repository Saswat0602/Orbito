package gantt

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/orbito/api-go/internal/middleware"
)

// Routes registers endpoints matching NestJS GanttController.
func Routes(h *Handler, authMw func(http.Handler) http.Handler, rbacResolver ...middleware.RBACResolver) http.Handler {
	r := chi.NewRouter()
	r.Use(authMw)

	var resolver middleware.RBACResolver
	if len(rbacResolver) > 0 {
		resolver = rbacResolver[0]
	}
	if resolver != nil {
		r.With(middleware.RequireProjectRole(resolver, middleware.RoleViewer, "projectId")).Get("/project/{projectId}/resources", h.GetResourceAllocation)
		r.With(middleware.RequireProjectRole(resolver, middleware.RoleViewer, "projectId")).Get("/project/{projectId}", h.GetProjectGanttData)
	} else {
		r.Get("/project/{projectId}/resources", h.GetResourceAllocation)
		r.Get("/project/{projectId}", h.GetProjectGanttData)
	}
	r.Get("/sprint/{sprintId}", h.GetSprintGanttData)

	return r
}
