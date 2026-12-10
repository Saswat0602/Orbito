'use client';

import * as React from 'react';
import { useState } from 'react';
import {
  Trash2,
  X,
  CheckCircle,
  ChevronDown,
  UserPlus,
  UserMinus,
  Flag,
  Layers,
  Loader2,
  AlertTriangle,
  RefreshCw,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog';
import { Avatar, AvatarFallback } from '@/components/ui/avatar';
import { toast } from 'sonner';
import {
  useBulkUpdateTasksStatusMutation,
  useBulkUpdateTasksFieldsMutation,
  useBulkAssignTasksMutation,
  useBulkDeleteTasksMutation,
} from '@/lib/store/api/tasksApi';

interface BulkMember {
  id: string;
  userId?: string;
  user?: {
    id: string;
    firstName?: string | null;
    lastName?: string | null;
    email: string;
    username?: string | null;
    avatar?: string | null;
  };
}

interface BulkStatus {
  id: string;
  name: string;
  color?: string | null;
  category?: string;
}

interface BulkSprint {
  id: string;
  name: string;
  status?: string;
}

interface FailedTaskRecord {
  id: string;
  reason: string;
}

interface BulkActionsBarProps {
  selectedCount: number;
  totalCount: number;
  selectedTaskIds: string[];
  projectId: string;
  availableStatuses?: BulkStatus[];
  availableMembers?: BulkMember[];
  availableSprints?: BulkSprint[];
  onSelectAll?: () => void;
  onUpdateSelection?: (nextIds: string[]) => void;
  onClearSelection: () => void;
  canManage?: boolean;
}

const PRIORITY_OPTIONS = [
  { value: 'HIGHEST', label: 'Highest' },
  { value: 'HIGH', label: 'High' },
  { value: 'MEDIUM', label: 'Medium' },
  { value: 'LOW', label: 'Low' },
  { value: 'LOWEST', label: 'Lowest' },
] as const;

function extractBulkErrorMessage(err: unknown, fallback: string): string {
  if (err && typeof err === 'object' && 'data' in err) {
    const data = (err as { data?: { message?: unknown } }).data;
    if (typeof data?.message === 'string' && data.message.trim()) {
      return data.message;
    }
  }
  return fallback;
}

export const BulkActionsBar: React.FC<BulkActionsBarProps> = ({
  selectedCount,
  totalCount,
  selectedTaskIds,
  projectId,
  availableStatuses = [],
  availableMembers = [],
  availableSprints = [],
  onSelectAll,
  onUpdateSelection,
  onClearSelection,
  canManage = true,
}) => {
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [failedState, setFailedState] = useState<{
    message: string;
    failedTasks: FailedTaskRecord[];
    retryFn: (() => Promise<void>) | null;
  } | null>(null);

  const [bulkUpdateStatus, { isLoading: isUpdatingStatus }] = useBulkUpdateTasksStatusMutation();
  const [bulkUpdateFields, { isLoading: isUpdatingFields }] = useBulkUpdateTasksFieldsMutation();
  const [bulkAssign, { isLoading: isAssigning }] = useBulkAssignTasksMutation();
  const [bulkDelete, { isLoading: isDeleting }] = useBulkDeleteTasksMutation();

  const isBusy = isUpdatingStatus || isUpdatingFields || isAssigning || isDeleting;

  if (!canManage || (selectedCount === 0 && !failedState)) return null;

  const handleBulkOutcome = (
    successCount: number,
    failedTasks: FailedTaskRecord[],
    noun: string,
    retryFn: () => Promise<void>
  ) => {
    if (failedTasks.length > 0) {
      const failedIds = failedTasks.map((f) => f.id);
      if (onUpdateSelection) {
        onUpdateSelection(failedIds);
      }
      const summary =
        successCount > 0
          ? `${successCount} ${noun} updated; ${failedTasks.length} failed`
          : `Failed to update ${failedTasks.length} selected ${noun}`;
      toast.error(`${summary}: ${failedTasks[0].reason}`);
      setFailedState({
        message: summary,
        failedTasks,
        retryFn,
      });
      return;
    }

    setFailedState(null);
    toast.success(`Updated ${successCount} ${successCount === 1 ? 'task' : noun}`);
    onClearSelection();
  };

  const runWithRecovery = async (
    action: () => Promise<{ succeeded: number; failed: FailedTaskRecord[] }>,
    noun: string,
    fallbackError: string
  ) => {
    setFailedState(null);
    const retryTarget = async () => runWithRecovery(action, noun, fallbackError);
    try {
      const { succeeded, failed } = await action();
      handleBulkOutcome(succeeded, failed, noun, retryTarget);
    } catch (err) {
      const msg = extractBulkErrorMessage(err, fallbackError);
      toast.error(msg);
      setFailedState({
        message: msg,
        failedTasks: [],
        retryFn: retryTarget,
      });
    }
  };

  const handleStatusSelect = (statusId: string) =>
    void runWithRecovery(
      async () => {
        const res = await bulkUpdateStatus({
          taskIds: selectedTaskIds,
          statusId,
          projectId,
        }).unwrap();
        return { succeeded: res.updatedCount, failed: res.failedTasks || [] };
      },
      'tasks',
      'Failed to update task statuses'
    );

  const handlePrioritySelect = (priority: string) =>
    void runWithRecovery(
      async () => {
        const res = await bulkUpdateFields({
          taskIds: selectedTaskIds,
          projectId,
          priority,
        }).unwrap();
        return { succeeded: res.updatedCount, failed: res.failedTasks || [] };
      },
      'tasks',
      'Failed to update task priority'
    );

  const handleSprintSelect = (sprintIdValue: string) =>
    void runWithRecovery(
      async () => {
        const res = await bulkUpdateFields({
          taskIds: selectedTaskIds,
          projectId,
          ...(sprintIdValue === 'none' ? { clearSprint: true } : { sprintId: sprintIdValue }),
        }).unwrap();
        return { succeeded: res.updatedCount, failed: res.failedTasks || [] };
      },
      'tasks',
      'Failed to move tasks across sprints'
    );

  const handleAssignSelect = (userId: string | null) =>
    void runWithRecovery(
      async () => {
        const res = await bulkAssign({
          taskIds: selectedTaskIds,
          assigneeIds: userId ? [userId] : [],
          projectId,
        }).unwrap();
        return { succeeded: res.assignedCount, failed: res.failedTasks || [] };
      },
      'tasks',
      'Failed to update task assignees'
    );

  const handleConfirmDelete = async () => {
    setFailedState(null);
    const retryTarget = async () => handleConfirmDelete();
    try {
      const res = await bulkDelete({
        taskIds: selectedTaskIds,
        projectId,
      }).unwrap();
      setShowDeleteConfirm(false);
      handleBulkOutcome(res.deletedCount, res.failedTasks || [], 'tasks', retryTarget);
    } catch (err) {
      const msg = extractBulkErrorMessage(err, 'Failed to delete selected tasks');
      toast.error(msg);
      setFailedState({
        message: msg,
        failedTasks: [],
        retryFn: retryTarget,
      });
    }
  };

  return (
    <>
      <div className="fixed bottom-8 left-1/2 -translate-x-1/2 z-50 flex flex-col items-center gap-2 max-w-[95vw]">
        {failedState && (
          <div
            role="alert"
            className="flex flex-wrap items-center gap-2.5 rounded-md border border-rose-800/70 bg-zinc-950/95 px-3 py-2 text-xs text-rose-200 shadow-xl backdrop-blur-md"
          >
            <AlertTriangle className="h-3.5 w-3.5 text-rose-400 shrink-0" />
            <span className="font-medium">{failedState.message}</span>
            {failedState.failedTasks[0]?.reason && (
              <span className="text-[11px] text-rose-300/80">
                ({failedState.failedTasks[0].reason})
              </span>
            )}
            {failedState.retryFn && selectedCount > 0 && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={isBusy}
                onClick={() => void failedState.retryFn?.()}
                className="h-6 px-2 gap-1 text-[11px] border-rose-700/70 bg-rose-950/50 text-rose-100 hover:bg-rose-900/70"
              >
                <RefreshCw className={`h-3 w-3 ${isBusy ? 'animate-spin' : ''}`} />
                <span>Retry</span>
              </Button>
            )}
            <button
              type="button"
              onClick={() => setFailedState(null)}
              className="p-0.5 text-zinc-400 hover:text-zinc-200 cursor-pointer"
              title="Dismiss error"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        {selectedCount > 0 && (
          <div className="bg-zinc-900/95 border border-zinc-800 rounded-md shadow-2xl backdrop-blur-md px-3 py-2 flex flex-wrap items-center gap-2 text-xs text-zinc-200">
            <div className="flex items-center gap-2 pr-2 border-r border-zinc-800">
              <span className="flex items-center justify-center bg-zinc-100 text-zinc-950 text-[11px] font-bold h-5 px-1.5 rounded-sm">
                {selectedCount}
              </span>
              <span className="font-medium text-zinc-300">
                {selectedCount === 1 ? 'task selected' : 'tasks selected'}
              </span>

              {onSelectAll && totalCount > selectedCount && (
                <button
                  type="button"
                  onClick={onSelectAll}
                  className="text-[11px] text-indigo-400 hover:text-indigo-300 font-medium ml-1 transition-colors cursor-pointer"
                >
                  Select all {totalCount}
                </button>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-1">
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={isBusy}
                    className="h-8 px-2.5 gap-1.5 text-xs text-zinc-300 hover:text-zinc-100 hover:bg-zinc-800 cursor-pointer"
                  >
                    {isUpdatingStatus ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin text-indigo-400" />
                    ) : (
                      <CheckCircle className="h-3.5 w-3.5 text-zinc-400" />
                    )}
                    <span>Status</span>
                    <ChevronDown className="h-3 w-3 opacity-60" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  align="center"
                  className="w-48 bg-zinc-900 border-zinc-800 text-zinc-200 p-1 rounded-md shadow-xl"
                >
                  <DropdownMenuLabel className="text-[10px] uppercase font-bold text-zinc-500 tracking-wider px-2 py-1">
                    Set Status To
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator className="bg-zinc-800" />
                  <div className="max-h-56 overflow-y-auto py-1 space-y-0.5">
                    {availableStatuses.map((status) => (
                      <DropdownMenuItem
                        key={status.id}
                        onClick={() => handleStatusSelect(status.id)}
                        className="flex items-center gap-2 px-2 py-1.5 rounded text-xs text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
                      >
                        <span
                          className="h-2 w-2 rounded-full shrink-0"
                          style={{ backgroundColor: status.color || '#a1a1aa' }}
                        />
                        <span className="truncate">{status.name}</span>
                      </DropdownMenuItem>
                    ))}
                    {availableStatuses.length === 0 && (
                      <div className="p-2 text-center text-xs text-zinc-500">
                        No statuses available
                      </div>
                    )}
                  </div>
                </DropdownMenuContent>
              </DropdownMenu>

              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={isBusy}
                    className="h-8 px-2.5 gap-1.5 text-xs text-zinc-300 hover:text-zinc-100 hover:bg-zinc-800 cursor-pointer"
                  >
                    <Flag className="h-3.5 w-3.5 text-zinc-400" />
                    <span>Priority</span>
                    <ChevronDown className="h-3 w-3 opacity-60" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  align="center"
                  className="w-40 bg-zinc-900 border-zinc-800 text-zinc-200 p-1 rounded-md shadow-xl"
                >
                  <DropdownMenuLabel className="text-[10px] uppercase font-bold text-zinc-500 tracking-wider px-2 py-1">
                    Set Priority
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator className="bg-zinc-800" />
                  {PRIORITY_OPTIONS.map((opt) => (
                    <DropdownMenuItem
                      key={opt.value}
                      onClick={() => handlePrioritySelect(opt.value)}
                      className="px-2 py-1.5 rounded text-xs text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
                    >
                      {opt.label}
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>

              {availableSprints.length > 0 && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={isBusy}
                      className="h-8 px-2.5 gap-1.5 text-xs text-zinc-300 hover:text-zinc-100 hover:bg-zinc-800 cursor-pointer"
                    >
                      <Layers className="h-3.5 w-3.5 text-zinc-400" />
                      <span>Sprint</span>
                      <ChevronDown className="h-3 w-3 opacity-60" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent
                    align="center"
                    className="w-52 bg-zinc-900 border-zinc-800 text-zinc-200 p-1 rounded-md shadow-xl"
                  >
                    <DropdownMenuLabel className="text-[10px] uppercase font-bold text-zinc-500 tracking-wider px-2 py-1">
                      Move to Sprint
                    </DropdownMenuLabel>
                    <DropdownMenuSeparator className="bg-zinc-800" />
                    <DropdownMenuItem
                      onClick={() => handleSprintSelect('none')}
                      className="px-2 py-1.5 rounded text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
                    >
                      Backlog (No Sprint)
                    </DropdownMenuItem>
                    {availableSprints.map((sp) => (
                      <DropdownMenuItem
                        key={sp.id}
                        onClick={() => handleSprintSelect(sp.id)}
                        className="px-2 py-1.5 rounded text-xs text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer truncate"
                      >
                        {sp.name}
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              )}

              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={isBusy}
                    className="h-8 px-2.5 gap-1.5 text-xs text-zinc-300 hover:text-zinc-100 hover:bg-zinc-800 cursor-pointer"
                  >
                    {isAssigning ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin text-indigo-400" />
                    ) : (
                      <UserPlus className="h-3.5 w-3.5 text-zinc-400" />
                    )}
                    <span>Assign</span>
                    <ChevronDown className="h-3 w-3 opacity-60" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  align="center"
                  className="w-56 bg-zinc-900 border-zinc-800 text-zinc-200 p-1 rounded-md shadow-xl"
                >
                  <DropdownMenuLabel className="text-[10px] uppercase font-bold text-zinc-500 tracking-wider px-2 py-1">
                    Assign To Member
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator className="bg-zinc-800" />
                  <DropdownMenuItem
                    onClick={() => handleAssignSelect(null)}
                    className="flex items-center gap-2 px-2 py-1.5 rounded text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
                  >
                    <UserMinus className="h-3.5 w-3.5" />
                    <span>Unassign all</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator className="bg-zinc-800" />
                  <div className="max-h-56 overflow-y-auto py-1 space-y-0.5">
                    {availableMembers.map((member) => {
                      const u = member.user;
                      const uid = u?.id || member.userId || member.id;
                      const displayName = u
                        ? `${u.firstName || ''} ${u.lastName || ''}`.trim() || u.username || u.email
                        : 'Member';
                      const initials = displayName.slice(0, 2).toUpperCase();

                      return (
                        <DropdownMenuItem
                          key={uid}
                          onClick={() => handleAssignSelect(uid)}
                          className="flex items-center gap-2.5 px-2 py-1.5 rounded text-xs text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
                        >
                          <Avatar className="h-5 w-5 rounded-sm border border-zinc-800">
                            <AvatarFallback className="text-[9px] bg-zinc-800 text-zinc-300">
                              {initials}
                            </AvatarFallback>
                          </Avatar>
                          <span className="truncate">{displayName}</span>
                        </DropdownMenuItem>
                      );
                    })}
                    {availableMembers.length === 0 && (
                      <div className="p-2 text-center text-xs text-zinc-500">
                        No members available
                      </div>
                    )}
                  </div>
                </DropdownMenuContent>
              </DropdownMenu>

              <Button
                variant="ghost"
                size="sm"
                onClick={() => setShowDeleteConfirm(true)}
                disabled={isBusy}
                className="h-8 px-2.5 gap-1.5 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-950/30 cursor-pointer"
                title="Delete selected tasks"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>Delete</span>
              </Button>

              <button
                type="button"
                onClick={() => {
                  setFailedState(null);
                  onClearSelection();
                }}
                className="p-1 rounded hover:bg-zinc-800 text-zinc-400 hover:text-zinc-200 cursor-pointer transition-colors ml-1"
                title="Clear selection"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>
        )}
      </div>

      <Dialog open={showDeleteConfirm} onOpenChange={setShowDeleteConfirm}>
        <DialogContent className="sm:max-w-md bg-zinc-950 border-zinc-800 text-zinc-200">
          <DialogHeader>
            <div className="flex items-center gap-3">
              <div className="h-10 w-10 rounded-md bg-rose-950/40 border border-rose-800/40 flex items-center justify-center text-rose-400 shrink-0">
                <AlertTriangle className="h-5 w-5" />
              </div>
              <div>
                <DialogTitle className="text-sm font-semibold text-zinc-100">
                  Delete {selectedCount} {selectedCount === 1 ? 'Task' : 'Tasks'}?
                </DialogTitle>
                <DialogDescription className="text-xs text-zinc-400 mt-1">
                  Are you sure you want to delete the selected {selectedCount === 1 ? 'task' : 'tasks'}? This action cannot be undone.
                </DialogDescription>
              </div>
            </div>
          </DialogHeader>

          <DialogFooter className="mt-4 gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => setShowDeleteConfirm(false)}
              className="border-zinc-800 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              size="sm"
              onClick={handleConfirmDelete}
              disabled={isDeleting}
              className="bg-rose-600 hover:bg-rose-700 text-white gap-1.5"
            >
              {isDeleting && <Loader2 className="h-3 w-3 animate-spin" />}
              <span>Delete Permanently</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
};
