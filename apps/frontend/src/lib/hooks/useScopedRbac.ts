'use client';

import type { Project, Role as RoleType, ScopeCapabilities, User, Workspace } from '@orbito/types';
import { useAppSelector } from '../store/hooks';
import {
  useGetProjectCapabilitiesQuery,
  useGetWorkspaceCapabilitiesQuery,
} from '../store/api/capabilitiesApi';
import { getRoleBadgeStyle, Role } from '../rbac';

export interface ScopedRbacState {
  user: User | null;
  role: RoleType | string;
  capabilities: ScopeCapabilities | undefined;
  isLoading: boolean;
  isSuperAdmin: boolean;
  isOwner: boolean;
  isManager: boolean;
  isMember: boolean;
  isViewer: boolean;
  canView: boolean;
  canEdit: boolean;
  canCollaborate: boolean;
  canModerate: boolean;
  canManageMembers: boolean;
  canManageSettings: boolean;
  canDelete: boolean;
  canManage: boolean;
  roleBadge: { label: string; className: string };
}

function buildScopedRbacState(
  user: ScopedRbacState['user'],
  resolvedCaps: ScopeCapabilities | undefined,
  isLoading: boolean
): ScopedRbacState {
  const isSuperAdmin = user?.role === Role.SUPER_ADMIN;
  const effectiveRole = resolvedCaps?.role || (isSuperAdmin ? Role.SUPER_ADMIN : Role.VIEWER);

  // Fail-closed until capabilities resolve (only SUPER_ADMIN bypasses pre-fetch)
  const canView = resolvedCaps ? resolvedCaps.canView : isSuperAdmin;
  const canEdit = resolvedCaps ? resolvedCaps.canEdit : isSuperAdmin;
  const canCollaborate = resolvedCaps ? resolvedCaps.canCollaborate : isSuperAdmin;
  const canModerate = resolvedCaps ? resolvedCaps.canModerate : isSuperAdmin;
  const canManageMembers = resolvedCaps ? resolvedCaps.canManageMembers : isSuperAdmin;
  const canManageSettings = resolvedCaps ? resolvedCaps.canManageSettings : isSuperAdmin;
  const canDelete = resolvedCaps ? resolvedCaps.canDelete : isSuperAdmin;
  const canManage = canManageMembers || canManageSettings;

  const isOwner = canDelete || effectiveRole === Role.OWNER || isSuperAdmin;
  const isManager = canManageSettings || canManageMembers || isOwner;
  const isMember = canEdit || canCollaborate || isManager;
  const isViewer = !isMember;

  return {
    user,
    role: effectiveRole,
    capabilities: resolvedCaps,
    isLoading,
    isSuperAdmin,
    isOwner,
    isManager,
    isMember,
    isViewer,
    canView,
    canEdit,
    canCollaborate,
    canModerate,
    canManageMembers,
    canManageSettings,
    canDelete,
    canManage,
    roleBadge: getRoleBadgeStyle(effectiveRole),
  };
}

/**
 * Resolves effective permissions for the current user within a workspace.
 * Prefers embedded `workspace.capabilities` when present and falls back to `/workspaces/:id/capabilities`.
 */
export function useWorkspaceRbac(
  workspaceId?: string | null,
  workspace?: Pick<Workspace, 'id' | 'capabilities'> | null
): ScopedRbacState {
  const user = useAppSelector((state) => state.auth.user);
  const embeddedCaps =
    workspace && (!workspaceId || workspace.id === workspaceId)
      ? workspace.capabilities
      : undefined;
  const targetId = workspaceId || workspace?.id || '';

  const { currentData: fetchedCaps, isFetching } = useGetWorkspaceCapabilitiesQuery(targetId, {
    skip: !targetId || Boolean(embeddedCaps),
    refetchOnMountOrArgChange: true,
  });

  const resolvedCaps = embeddedCaps ?? fetchedCaps;
  return buildScopedRbacState(user, resolvedCaps, Boolean(targetId && !resolvedCaps && isFetching));
}

/**
 * Resolves effective permissions for the current user within a project.
 * Prefers embedded `project.capabilities` when present and falls back to `/projects/:id/capabilities`.
 */
export function useProjectRbac(
  projectId?: string | null,
  project?: Pick<Project, 'id' | 'capabilities'> | null
): ScopedRbacState {
  const user = useAppSelector((state) => state.auth.user);
  const embeddedCaps =
    project && (!projectId || project.id === projectId) ? project.capabilities : undefined;
  const targetId = projectId || project?.id || '';

  const { currentData: fetchedCaps, isFetching } = useGetProjectCapabilitiesQuery(targetId, {
    skip: !targetId || Boolean(embeddedCaps),
    refetchOnMountOrArgChange: true,
  });

  const resolvedCaps = embeddedCaps ?? fetchedCaps;
  return buildScopedRbacState(user, resolvedCaps, Boolean(targetId && !resolvedCaps && isFetching));
}
