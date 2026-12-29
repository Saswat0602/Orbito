'use client';

import * as React from 'react';
import { useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  FolderGit2,
  ListTodo,
  Briefcase,
  Users,
  Settings,
  Shield,
  Layers,
  Loader2,
  MessageSquare,
  Paperclip,
  CalendarRange,
} from 'lucide-react';

import { useAppSelector } from '@/lib/store/hooks';
import { useAuthRbac } from '@/lib/hooks/useAuthRbac';
import { useWorkspaceRbac } from '@/lib/hooks/useScopedRbac';
import { useGetWorkspacesQuery } from '@/lib/store/api/workspacesApi';
import { useGetProjectsQuery } from '@/lib/store/api/projectsApi';
import { useGlobalSearchQuery, type SearchResultItem } from '@/lib/store/api/searchApi';
import {
  CommandDialog,
  CommandInput,
  CommandList,
  CommandEmpty,
  CommandGroup,
  CommandItem,
  CommandSeparator,
} from '@/components/ui/command';

interface GlobalSearchDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function GlobalSearchDialog({ open, onOpenChange }: GlobalSearchDialogProps) {
  const router = useRouter();
  const { isSuperAdmin } = useAuthRbac();
  const authState = useAppSelector((state) => state.auth);

  const activeOrgId = authState.activeOrganizationId;
  const activeWorkspaceId = authState.activeWorkspaceId;
  const activeWorkspaceSlug = authState.activeWorkspaceSlug || '';
  const { canManageSettings } = useWorkspaceRbac(activeWorkspaceId);

  const [query, setQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');

  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedQuery(query.trim());
    }, 200);
    return () => clearTimeout(timer);
  }, [query]);

  const { data: workspaces = [] } = useGetWorkspacesQuery(
    activeOrgId ? { organizationId: activeOrgId } : undefined,
    { skip: !activeOrgId }
  );

  const { data: projects = [] } = useGetProjectsQuery(
    activeWorkspaceId ? { workspaceId: activeWorkspaceId } : undefined,
    { skip: !activeWorkspaceId }
  );

  const shouldSearchRemote = open && debouncedQuery.length >= 2;
  const { data: searchData, isFetching: isSearching } = useGlobalSearchQuery(
    {
      query: debouncedQuery,
      entityType: 'all',
      organizationId: activeOrgId || undefined,
      limit: 12,
    },
    { skip: !shouldSearchRemote }
  );

  const workspaceSlugById = useMemo(() => {
    const map = new Map<string, string>();
    for (const ws of workspaces) {
      map.set(ws.id, ws.slug);
    }
    return map;
  }, [workspaces]);

  const resolveResultUrl = (item: SearchResultItem): string | null => {
    const wsSlug = (item.workspaceId ? workspaceSlugById.get(item.workspaceId) : undefined) || activeWorkspaceSlug;
    const projSlug = item.projectKey || item.metadata?.slug || '';
    if (item.type === 'task' && wsSlug && projSlug) {
      return `/${wsSlug}/${projSlug}/tasks/${item.metadata?.key || item.id}`;
    }
    if (item.type === 'project' && wsSlug && projSlug) {
      return `/${wsSlug}/${projSlug}/tasks`;
    }
    if (item.type === 'sprint' && wsSlug && projSlug) {
      return `/${wsSlug}/${projSlug}/sprints/${item.id}`;
    }
    if ((item.type === 'comment' || item.type === 'attachment') && wsSlug && projSlug) {
      return `/${wsSlug}/${projSlug}/tasks/${item.metadata?.taskKey || item.metadata?.taskId || ''}`;
    }
    if (item.type === 'user' && wsSlug) {
      return `/${wsSlug}/members`;
    }
    return null;
  };

  const renderResultIcon = (type: string) => {
    switch (type) {
      case 'task':
        return <ListTodo className="h-4 w-4 text-sky-400 shrink-0" />;
      case 'project':
        return <FolderGit2 className="h-4 w-4 text-emerald-400 shrink-0" />;
      case 'sprint':
        return <CalendarRange className="h-4 w-4 text-amber-400 shrink-0" />;
      case 'comment':
        return <MessageSquare className="h-4 w-4 text-purple-400 shrink-0" />;
      case 'attachment':
        return <Paperclip className="h-4 w-4 text-zinc-400 shrink-0" />;
      case 'user':
        return <Users className="h-4 w-4 text-zinc-300 shrink-0" />;
      default:
        return <Layers className="h-4 w-4 text-zinc-400 shrink-0" />;
    }
  };

  const remoteResults = useMemo(
    () => (shouldSearchRemote ? (searchData?.results ?? []) : []),
    [shouldSearchRemote, searchData]
  );

  // Global Keyboard Shortcut: ⌘K or Ctrl+K
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.key === 'k' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        onOpenChange(!open);
      }
    };

    document.addEventListener('keydown', down);
    return () => document.removeEventListener('keydown', down);
  }, [open, onOpenChange]);

  const handleSelect = (url: string) => {
    onOpenChange(false);
    setQuery('');
    setDebouncedQuery('');
    router.push(url);
  };

  return (
    <CommandDialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          setQuery('');
          setDebouncedQuery('');
        }
        onOpenChange(nextOpen);
      }}
      title="Global Search"
      description="Search across tasks, projects, workspaces, and members"
      className="bg-zinc-900 border-zinc-800 text-zinc-100 max-w-xl rounded-md"
    >
      <CommandInput
        value={query}
        onValueChange={setQuery}
        placeholder="Search tasks, projects, sprints, or members... (⌘K)"
        className="text-xs h-11 border-b border-zinc-800 text-zinc-100 placeholder:text-zinc-500"
      />

      <CommandList className="max-h-80 p-1 overflow-y-auto">
        {isSearching && (
          <div className="flex items-center justify-center gap-2 py-4 text-xs text-zinc-400">
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
            <span>Searching...</span>
          </div>
        )}

        <CommandEmpty className="py-6 text-center text-xs text-zinc-500">
          {isSearching ? 'Searching...' : 'No matching items or commands found.'}
        </CommandEmpty>

        {remoteResults.length > 0 && (
          <>
            <CommandGroup
              heading={
                <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">
                  Search Results ({searchData?.total ?? remoteResults.length})
                </span>
              }
            >
              {remoteResults.map((item) => {
                const url = resolveResultUrl(item);
                if (!url) return null;
                return (
                  <CommandItem
                    key={`${item.type}-${item.id}`}
                    value={`${item.type}-${item.title}-${item.metadata?.key ?? ''}-${item.id}`}
                    onSelect={() => handleSelect(url)}
                    className="flex items-center justify-between px-3 py-2 text-xs text-zinc-200 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
                  >
                    <div className="flex items-center gap-2.5 truncate min-w-0">
                      {renderResultIcon(item.type)}
                      <div className="truncate">
                        <span className="font-medium truncate block">{item.title}</span>
                        {item.metadata?.key && (
                          <span className="text-[10px] text-zinc-500 font-mono">{item.metadata.key}</span>
                        )}
                      </div>
                    </div>
                    <span className="text-[10px] text-zinc-500 uppercase font-mono shrink-0 ml-2">
                      {item.type}
                    </span>
                  </CommandItem>
                );
              })}
            </CommandGroup>
            <CommandSeparator className="my-1 bg-zinc-800" />
          </>
        )}

        {/* Projects in Active Workspace */}
        {projects.length > 0 && activeWorkspaceSlug && (
          <CommandGroup
            heading={
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">
                Projects
              </span>
            }
          >
            {projects.map((proj) => (
              <CommandItem
                key={proj.id}
                value={`project-${proj.name}-${proj.slug}`}
                onSelect={() => handleSelect(`/${activeWorkspaceSlug}/${proj.slug}/tasks`)}
                className="flex items-center justify-between px-3 py-2 text-xs text-zinc-200 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
              >
                <div className="flex items-center gap-2.5 truncate">
                  <FolderGit2 className="h-4 w-4 text-zinc-400 shrink-0" />
                  <span className="font-medium truncate">{proj.name}</span>
                </div>
                <span className="text-[10px] text-zinc-500 font-mono">Tasks &rarr;</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {/* Workspaces */}
        {workspaces.length > 0 && (
          <>
            <CommandSeparator className="my-1 bg-zinc-800" />
            <CommandGroup
              heading={
                <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">
                  Workspaces
                </span>
              }
            >
              {workspaces.map((ws) => (
                <CommandItem
                  key={ws.id}
                  value={`workspace-${ws.name}-${ws.slug}`}
                  onSelect={() => handleSelect(`/${ws.slug}`)}
                  className="flex items-center justify-between px-3 py-2 text-xs text-zinc-200 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
                >
                  <div className="flex items-center gap-2.5 truncate">
                    <Briefcase className="h-4 w-4 text-zinc-400 shrink-0" />
                    <span className="font-medium truncate">{ws.name}</span>
                  </div>
                  <span className="text-[10px] text-zinc-500 font-mono">Overview &rarr;</span>
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        )}

        {/* Navigation & Tools */}
        <CommandSeparator className="my-1 bg-zinc-800" />
        <CommandGroup
          heading={
            <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">
              Quick Navigation
            </span>
          }
        >
          {activeWorkspaceSlug && (
            <>
              <CommandItem
                value="nav-workspace-overview"
                onSelect={() => handleSelect(`/${activeWorkspaceSlug}`)}
                className="flex items-center gap-2 px-3 py-2 text-xs text-zinc-300 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
              >
                <Layers className="h-4 w-4 text-zinc-400" />
                <span>Workspace Dashboard</span>
              </CommandItem>
              <CommandItem
                value="nav-workspace-projects"
                onSelect={() => handleSelect(`/${activeWorkspaceSlug}/projects`)}
                className="flex items-center gap-2 px-3 py-2 text-xs text-zinc-300 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
              >
                <FolderGit2 className="h-4 w-4 text-zinc-400" />
                <span>All Workspace Projects</span>
              </CommandItem>
              <CommandItem
                value="nav-workspace-members"
                onSelect={() => handleSelect(`/${activeWorkspaceSlug}/members`)}
                className="flex items-center gap-2 px-3 py-2 text-xs text-zinc-300 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
              >
                <Users className="h-4 w-4 text-zinc-400" />
                <span>Team Members</span>
              </CommandItem>
            </>
          )}

          {canManageSettings && activeWorkspaceSlug && (
            <CommandItem
              value="nav-workspace-settings"
              onSelect={() => handleSelect(`/${activeWorkspaceSlug}/settings`)}
              className="flex items-center gap-2 px-3 py-2 text-xs text-zinc-300 hover:bg-zinc-800 aria-selected:bg-zinc-800 rounded-sm cursor-pointer"
            >
              <Settings className="h-4 w-4 text-zinc-400" />
              <span>Workspace Settings</span>
            </CommandItem>
          )}

          {isSuperAdmin && (
            <>
              <CommandItem
                value="nav-admin-console"
                onSelect={() => handleSelect('/admin')}
                className="flex items-center gap-2 px-3 py-2 text-xs text-rose-300 hover:bg-rose-950/40 aria-selected:bg-rose-950/40 rounded-sm cursor-pointer"
              >
                <Shield className="h-4 w-4 text-rose-400" />
                <span>Administration Console</span>
              </CommandItem>
              <CommandItem
                value="nav-admin-users"
                onSelect={() => handleSelect('/admin/users')}
                className="flex items-center gap-2 px-3 py-2 text-xs text-rose-300 hover:bg-rose-950/40 aria-selected:bg-rose-950/40 rounded-sm cursor-pointer"
              >
                <Users className="h-4 w-4 text-rose-400" />
                <span>Global User Directory</span>
              </CommandItem>
            </>
          )}
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  );
}

