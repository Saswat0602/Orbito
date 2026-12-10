package middleware

import (
	"context"

	"github.com/google/uuid"
)

// ScopeCapabilities represents effective UI and API permissions in a workspace or project.
type ScopeCapabilities struct {
	Role              string `json:"role"`
	CanView           bool   `json:"canView"`
	CanEdit           bool   `json:"canEdit"`
	CanCollaborate    bool   `json:"canCollaborate"`
	CanModerate       bool   `json:"canModerate"`
	CanManageMembers  bool   `json:"canManageMembers"`
	CanManageSettings bool   `json:"canManageSettings"`
	CanDelete         bool   `json:"canDelete"`
}

// ComputeScopeCapabilities derives boolean capability flags from an effective scoped role.
func ComputeScopeCapabilities(role Role, isSuperAdmin bool) ScopeCapabilities {
	effective := role
	if isSuperAdmin {
		effective = RoleSuperAdmin
	}
	rank := RoleRank[effective]
	return ScopeCapabilities{
		Role:              string(effective),
		CanView:           rank >= RoleRank[RoleViewer],
		CanEdit:           rank >= RoleRank[RoleMember],
		CanCollaborate:    rank >= RoleRank[RoleMember],
		CanModerate:       rank >= RoleRank[RoleManager],
		CanManageMembers:  rank >= RoleRank[RoleManager],
		CanManageSettings: rank >= RoleRank[RoleManager],
		CanDelete:         rank >= RoleRank[RoleOwner],
	}
}

// ResolveEffectiveWorkspaceRole returns the caller's role in a workspace, respecting SUPER_ADMIN and org ownership.
func ResolveEffectiveWorkspaceRole(
	ctx context.Context,
	resolver RBACResolver,
	workspaceID, orgID, orgOwnerID, userID uuid.UUID,
	isSuperAdmin bool,
) Role {
	if isSuperAdmin {
		return RoleSuperAdmin
	}
	if orgOwnerID != uuid.Nil && orgOwnerID == userID {
		return RoleOwner
	}
	if resolver != nil && workspaceID != uuid.Nil {
		if wsRole, err := resolver.GetWorkspaceMemberRole(ctx, userID, workspaceID); err == nil && wsRole != "" {
			return wsRole
		}
	}
	if resolver != nil && orgID != uuid.Nil {
		if orgRole, err := resolver.GetOrgMemberRole(ctx, userID, orgID); err == nil && orgRole == RoleOwner {
			return RoleOwner
		}
	}
	return ""
}

// ResolveEffectiveProjectRole resolves the caller's effective role inside a project using Orbito's visibility matrix.
func ResolveEffectiveProjectRole(
	ctx context.Context,
	resolver RBACResolver,
	projectID, workspaceID, orgID, orgOwnerID uuid.UUID,
	visibility string,
	userID uuid.UUID,
	isSuperAdmin bool,
) Role {
	if isSuperAdmin {
		return RoleSuperAdmin
	}
	if orgOwnerID != uuid.Nil && orgOwnerID == userID {
		return RoleOwner
	}
	if resolver == nil {
		return ""
	}
	if role, err := resolver.GetProjectMemberRole(ctx, userID, projectID); err == nil && role != "" {
		return role
	}
	if workspaceID != uuid.Nil {
		if wsRole, err := resolver.GetWorkspaceMemberRole(ctx, userID, workspaceID); err == nil && wsRole != "" {
			if visibility == "INTERNAL" || wsRole == RoleOwner || wsRole == RoleManager {
				return wsRole
			}
			if visibility == "PUBLIC" {
				return RoleViewer
			}
		}
	}
	if visibility == "PUBLIC" && orgID != uuid.Nil {
		if orgRole, err := resolver.GetOrgMemberRole(ctx, userID, orgID); err == nil && orgRole != "" {
			return RoleViewer
		}
	}
	return ""
}

