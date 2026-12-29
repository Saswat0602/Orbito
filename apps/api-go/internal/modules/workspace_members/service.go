package workspace_members

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
)

// Service defines business operations for workspace members.
type Service interface {
	AddMember(ctx context.Context, req AddWorkspaceMemberRequest, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error)
	FindAll(ctx context.Context, wsID *uuid.UUID, search string, page, limit int, currentUserID uuid.UUID) (*PaginatedWorkspaceMembersResponse, error)
	FindOne(ctx context.Context, id, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error)
	FindByUserAndWorkspace(ctx context.Context, userID, wsID, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error)
	UpdateRole(ctx context.Context, id uuid.UUID, newRole sqlc.Role, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error)
	Remove(ctx context.Context, id, currentUserID uuid.UUID) error
}

type service struct {
	repo Repository
}

// NewService creates a new workspace members service instance.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func textToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func tsToTime(t pgtype.Timestamp) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

func validateWorkspaceRole(role sqlc.Role) error {
	switch role {
	case sqlc.RoleOWNER, sqlc.RoleMANAGER, sqlc.RoleMEMBER, sqlc.RoleVIEWER:
		return nil
	default:
		return apperror.BadRequest("Invalid workspace member role")
	}
}

func (s *service) requireWorkspaceReadAccess(ctx context.Context, wsID, currentUserID uuid.UUID) error {
	globalRole, _ := s.repo.GetUserGlobalRole(ctx, currentUserID)
	if globalRole == sqlc.RoleSUPERADMIN {
		return nil
	}
	requester, err := s.repo.GetByUserAndWorkspace(ctx, currentUserID, wsID)
	if err != nil {
		return err
	}
	if requester != nil {
		return nil
	}
	meta, mErr := s.repo.GetWorkspaceTenantMeta(ctx, wsID)
	if mErr != nil {
		return mErr
	}
	if meta != nil && meta.OrganizationOwnerID == currentUserID {
		return nil
	}
	return apperror.Forbidden("You are not a member of this workspace")
}

func (s *service) checkElevatedWorkspaceAuthority(ctx context.Context, wsID, currentUserID uuid.UUID) (bool, error) {
	globalRole, _ := s.repo.GetUserGlobalRole(ctx, currentUserID)
	if globalRole == sqlc.RoleSUPERADMIN {
		return true, nil
	}
	meta, err := s.repo.GetWorkspaceTenantMeta(ctx, wsID)
	if err != nil {
		return false, err
	}
	if meta == nil {
		return false, apperror.NotFound("Workspace not found")
	}
	if meta.Archive || meta.OrgArchive {
		return false, apperror.Forbidden("Cannot modify members of an archived workspace or organization")
	}
	if meta.OrganizationOwnerID == currentUserID {
		return true, nil
	}
	requester, rErr := s.repo.GetByUserAndWorkspace(ctx, currentUserID, wsID)
	if rErr != nil || requester == nil {
		return false, apperror.Forbidden("You are not a member of this workspace")
	}
	if middleware.RoleRank[middleware.Role(requester.Role)] < middleware.RoleRank[middleware.RoleManager] {
		return false, apperror.Forbidden("Only workspace owners and admins can manage workspace members")
	}
	return requester.Role == sqlc.RoleOWNER, nil
}

func (s *service) AddMember(ctx context.Context, req AddWorkspaceMemberRequest, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error) {
	if err := validateWorkspaceRole(req.Role); err != nil {
		return nil, err
	}
	meta, err := s.repo.GetWorkspaceTenantMeta(ctx, req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return nil, apperror.NotFound("Workspace not found")
	}

	isOwnerLevel, err := s.checkElevatedWorkspaceAuthority(ctx, req.WorkspaceID, currentUserID)
	if err != nil {
		return nil, err
	}
	if req.Role == sqlc.RoleOWNER && !isOwnerLevel {
		return nil, apperror.Forbidden("Only workspace owners can assign the OWNER role")
	}

	inOrg, err := s.repo.CheckUserInWorkspaceOrg(ctx, req.UserID, meta.OrganizationID)
	if err != nil {
		return nil, err
	}
	if !inOrg {
		return nil, apperror.Forbidden("User must belong to the parent organization before joining this workspace")
	}

	existing, err := s.repo.GetByUserAndWorkspace(ctx, req.UserID, req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, apperror.Conflict("Member already exists")
	}

	m, err := s.repo.Create(ctx, sqlc.CreateWorkspaceMemberDirectParams{
		ID:          uuid.New(),
		Role:        req.Role,
		UserID:      req.UserID,
		WorkspaceID: req.WorkspaceID,
		CreatedByID: pgtype.UUID{Bytes: currentUserID, Valid: true},
		UpdatedByID: pgtype.UUID{Bytes: currentUserID, Valid: true},
	})
	if err != nil {
		return nil, err
	}

	return s.FindOne(ctx, m.ID, currentUserID)
}

func (s *service) FindAll(ctx context.Context, wsID *uuid.UUID, search string, page, limit int, currentUserID uuid.UUID) (*PaginatedWorkspaceMembersResponse, error) {
	if wsID == nil || *wsID == uuid.Nil {
		globalRole, _ := s.repo.GetUserGlobalRole(ctx, currentUserID)
		if globalRole != sqlc.RoleSUPERADMIN {
			return nil, apperror.BadRequest("workspaceId query parameter is required")
		}
	} else {
		if err := s.requireWorkspaceReadAccess(ctx, *wsID, currentUserID); err != nil {
			return nil, err
		}
	}

	var p int32 = 1
	if page > 1 && page <= 1000000 {
		p = int32(page)
	}
	var l int32 = 20
	if limit >= 1 && limit <= 100 {
		l = int32(limit)
	}
	offset := (p - 1) * l

	total, err := s.repo.Count(ctx, wsID, search)
	if err != nil {
		return nil, err
	}

	rows, err := s.repo.List(ctx, wsID, search, l, offset)
	if err != nil {
		return nil, err
	}

	items := make([]WorkspaceMemberResponse, 0, len(rows))
	for _, r := range rows {
		items = append(items, WorkspaceMemberResponse{
			ID:          r.ID,
			Role:        string(r.Role),
			JoinedAt:    tsToTime(r.JoinedAt),
			UserID:      r.UserID,
			WorkspaceID: r.WorkspaceID,
			User: &MemberUserDTO{
				ID:        r.UserUserID,
				Email:     r.UserEmail,
				FirstName: r.UserFirstName,
				LastName:  r.UserLastName,
				Avatar:    textToPtr(r.UserAvatar),
				Status:    string(r.UserStatus),
			},
			Workspace: &MemberWorkspaceDTO{
				ID:             r.WsID,
				Name:           r.WsName,
				Slug:           r.WsSlug,
				OrganizationID: r.WsOrgID,
			},
			CreatedAt: tsToTime(r.CreatedAt),
			UpdatedAt: tsToTime(r.UpdatedAt),
		})
	}

	totalPages := int((total + int64(l) - 1) / int64(l))
	return &PaginatedWorkspaceMembersResponse{
		Items:      items,
		TotalItems: total,
		Page:       int(p),
		Limit:      int(l),
		TotalPages: totalPages,
	}, nil
}

func (s *service) FindOne(ctx context.Context, id, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error) {
	r, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, apperror.NotFound("Workspace member not found")
	}
	if err := s.requireWorkspaceReadAccess(ctx, r.WorkspaceID, currentUserID); err != nil {
		return nil, err
	}

	return &WorkspaceMemberResponse{
		ID:          r.ID,
		Role:        string(r.Role),
		JoinedAt:    tsToTime(r.JoinedAt),
		UserID:      r.UserID,
		WorkspaceID: r.WorkspaceID,
		User: &MemberUserDTO{
			ID:        r.UserUserID,
			Email:     r.UserEmail,
			FirstName: r.UserFirstName,
			LastName:  r.UserLastName,
			Avatar:    textToPtr(r.UserAvatar),
			Status:    string(r.UserStatus),
		},
		Workspace: &MemberWorkspaceDTO{
			ID:             r.WsID,
			Name:           r.WsName,
			Slug:           r.WsSlug,
			OrganizationID: r.WsOrgID,
		},
		CreatedAt: tsToTime(r.CreatedAt),
		UpdatedAt: tsToTime(r.UpdatedAt),
	}, nil
}

func (s *service) FindByUserAndWorkspace(ctx context.Context, userID, wsID, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error) {
	if err := s.requireWorkspaceReadAccess(ctx, wsID, currentUserID); err != nil {
		return nil, err
	}
	r, err := s.repo.GetByUserAndWorkspace(ctx, userID, wsID)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, apperror.NotFound("Membership not found")
	}

	return &WorkspaceMemberResponse{
		ID:          r.ID,
		Role:        string(r.Role),
		JoinedAt:    tsToTime(r.JoinedAt),
		UserID:      r.UserID,
		WorkspaceID: r.WorkspaceID,
		User: &MemberUserDTO{
			ID:        r.UserUserID,
			Email:     r.UserEmail,
			FirstName: r.UserFirstName,
			LastName:  r.UserLastName,
			Avatar:    textToPtr(r.UserAvatar),
			Status:    string(r.UserStatus),
		},
		Workspace: &MemberWorkspaceDTO{
			ID:             r.WsID,
			Name:           r.WsName,
			Slug:           r.WsSlug,
			OrganizationID: r.WsOrgID,
		},
		CreatedAt: tsToTime(r.CreatedAt),
		UpdatedAt: tsToTime(r.UpdatedAt),
	}, nil
}

func (s *service) UpdateRole(ctx context.Context, id uuid.UUID, newRole sqlc.Role, currentUserID uuid.UUID) (*WorkspaceMemberResponse, error) {
	if err := validateWorkspaceRole(newRole); err != nil {
		return nil, err
	}
	member, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if member == nil {
		return nil, apperror.NotFound("Workspace member not found")
	}

	isOwnerLevel, err := s.checkElevatedWorkspaceAuthority(ctx, member.WorkspaceID, currentUserID)
	if err != nil {
		return nil, err
	}
	if (newRole == sqlc.RoleOWNER || member.Role == sqlc.RoleOWNER) && !isOwnerLevel {
		return nil, apperror.Forbidden("Only workspace owners can modify OWNER roles")
	}
	err = s.repo.WithTx(ctx, func(txRepo Repository) error {
		if lErr := txRepo.LockWorkspaceForUpdate(ctx, member.WorkspaceID); lErr != nil {
			return lErr
		}
		lockedMember, gErr := txRepo.GetByID(ctx, id)
		if gErr != nil {
			return gErr
		}
		if lockedMember == nil {
			return apperror.NotFound("Workspace member not found")
		}
		if lockedMember.Role == sqlc.RoleOWNER && newRole != sqlc.RoleOWNER {
			owners, cErr := txRepo.CountWorkspaceOwners(ctx, lockedMember.WorkspaceID)
			if cErr != nil {
				return cErr
			}
			if owners <= 1 {
				return apperror.BadRequest("Cannot demote the sole workspace owner")
			}
		}
		_, uErr := txRepo.UpdateRole(ctx, id, newRole, currentUserID)
		return uErr
	})
	if err != nil {
		return nil, err
	}

	return s.FindOne(ctx, id, currentUserID)
}

func (s *service) Remove(ctx context.Context, id, currentUserID uuid.UUID) error {
	member, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if member == nil {
		return apperror.NotFound("Workspace member not found")
	}

	isSelf := member.UserID == currentUserID
	if !isSelf {
		isOwnerLevel, err := s.checkElevatedWorkspaceAuthority(ctx, member.WorkspaceID, currentUserID)
		if err != nil {
			return err
		}
		if member.Role == sqlc.RoleOWNER && !isOwnerLevel {
			return apperror.Forbidden("Only workspace owners can remove an OWNER")
		}
	}
	return s.repo.WithTx(ctx, func(txRepo Repository) error {
		if lErr := txRepo.LockWorkspaceForUpdate(ctx, member.WorkspaceID); lErr != nil {
			return lErr
		}
		lockedMember, gErr := txRepo.GetByID(ctx, id)
		if gErr != nil {
			return gErr
		}
		if lockedMember == nil {
			return apperror.NotFound("Workspace member not found")
		}
		if lockedMember.Role == sqlc.RoleOWNER {
			owners, cErr := txRepo.CountWorkspaceOwners(ctx, lockedMember.WorkspaceID)
			if cErr != nil {
				return cErr
			}
			if owners <= 1 {
				return apperror.BadRequest("Cannot remove the sole workspace owner")
			}
		}
		if dErr := txRepo.DeleteUserProjectMembersInWorkspace(ctx, lockedMember.WorkspaceID, lockedMember.UserID); dErr != nil {
			return dErr
		}
		return txRepo.Delete(ctx, id)
	})
}
