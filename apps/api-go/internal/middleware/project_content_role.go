package middleware

import "github.com/orbito/api-go/internal/platform/database/sqlc"

// ProjectContentRole resolves the role for task content. A direct project role takes precedence over inheritance.
func ProjectContentRole(visibility sqlc.ProjectVisibility, project, workspace, organization sqlc.NullRole, privileged bool) Role {
	if privileged {
		return RoleOwner
	}
	if project.Valid {
		return Role(project.Role)
	}
	if visibility == sqlc.ProjectVisibilityINTERNAL && workspace.Valid {
		return Role(workspace.Role)
	}
	if visibility == sqlc.ProjectVisibilityPUBLIC && (workspace.Valid || organization.Valid) {
		return RoleViewer
	}
	return ""
}
