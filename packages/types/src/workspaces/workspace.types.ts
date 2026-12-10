import type { Role } from '../enums';
import type { ScopeCapabilities } from '../common/common.types';
import type { UserSummary } from '../users/user.types';
import type { OrganizationSummary } from '../organizations/organization.types';

export interface WorkspaceSummary {
  id: string;
  name: string;
  slug: string;
  organizationId: string;
}

export interface Workspace extends WorkspaceSummary {
  description?: string | null;
  isPersonal: boolean;
  parentId?: string | null;
  depth: number;
  createdAt: string;
  updatedAt: string;
  organization?: OrganizationSummary;
  children?: WorkspaceSummary[];
  currentUserRole?: Role | string;
  capabilities?: ScopeCapabilities;
}

export interface WorkspaceMember {
  id: string;
  workspaceId: string;
  userId: string;
  role: Role;
  joinedAt: string;
  user?: Omit<UserSummary, 'username' | 'role'> & Partial<Pick<UserSummary, 'username' | 'role'>>;
}

export interface WorkspaceTreeNode extends WorkspaceSummary {
  children: WorkspaceTreeNode[];
}

export interface CreateWorkspaceRequest {
  name: string;
  organizationId: string;
  description?: string;
  slug?: string;
}

export interface UpdateWorkspaceRequest {
  id: string;
  name?: string;
  description?: string;
}
