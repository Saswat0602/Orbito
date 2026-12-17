'use client';

import * as React from 'react';
import { useState, useEffect, useMemo } from 'react';
import { Plus, Sparkles, Loader2, AlertTriangle } from 'lucide-react';
import { toast } from 'sonner';
import type { TaskPriority, TaskRecurrence, TaskStatus, TaskType } from '@orbito/types';
import { Modal } from '@/components/ui/Modal';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { DualModeEditor } from '@/components/common/DualModeEditor';
import { TaskRecurrenceSelector } from './TaskRecurrenceSelector';
import {
  useCreateTaskMutation,
  useGetTaskStatusesByProjectQuery,
} from '@/lib/store/api/tasksApi';
import { useGetSprintsQuery } from '@/lib/store/api/sprintsApi';
import { useGetWorkspaceMembersQuery } from '@/lib/store/api/workspacesApi';
import { useAppSelector } from '@/lib/store/hooks';
import { useGenerateDescriptionMutation } from '@/lib/store/api/aiChatApi';

interface CreateTaskModalProps {
  isOpen: boolean;
  onClose: () => void;
  projectId: string;
  workspaceId?: string;
  defaultCategory?: string;
  defaultSprintId?: string;
  statuses?: TaskStatus[];
}

function matchDefaultStatusId(statuses: TaskStatus[], category: string): string {
  if (statuses.length === 0) return '';
  if (category === 'IN_REVIEW') {
    const rev = statuses.find((s) => s.name.toLowerCase().includes('review'));
    if (rev) return rev.id;
    const inProg = statuses.find((s) => s.category === 'IN_PROGRESS');
    if (inProg) return inProg.id;
  }
  if (category === 'TODO') {
    const exactTodo = statuses.find(
      (s) => s.category === 'TODO' && s.name.toLowerCase().includes('to do')
    );
    if (exactTodo) return exactTodo.id;
  }
  const byCategory = statuses.find((s) => s.category === category);
  return (byCategory ?? statuses[0]).id;
}

function extractApiErrorMessage(err: unknown, fallback: string): string {
  if (err && typeof err === 'object' && 'data' in err) {
    const data = (err as { data?: unknown }).data;
    if (data && typeof data === 'object' && 'message' in data) {
      const msg = (data as { message?: unknown }).message;
      if (typeof msg === 'string' && msg.trim()) return msg;
      if (Array.isArray(msg) && msg.length > 0) return String(msg[0]);
    }
  }
  return fallback;
}

export function CreateTaskModal({
  isOpen,
  onClose,
  projectId,
  workspaceId,
  defaultCategory = 'TODO',
  defaultSprintId,
  statuses: propStatuses,
}: CreateTaskModalProps) {
  const activeWorkspaceId = useAppSelector((state) => state.auth.activeWorkspaceId);
  const resolvedWorkspaceId = workspaceId || activeWorkspaceId || '';

  const [createTask, { isLoading }] = useCreateTaskMutation();
  const [generateDescription, { isLoading: isGeneratingDesc }] = useGenerateDescriptionMutation();

  const { data: fetchedStatuses = [] } = useGetTaskStatusesByProjectQuery(projectId, {
    skip: !isOpen || !projectId || Boolean(propStatuses && propStatuses.length > 0),
  });
  const resolvedStatuses = useMemo(
    () => (propStatuses && propStatuses.length > 0 ? propStatuses : fetchedStatuses),
    [propStatuses, fetchedStatuses]
  );

  const { data: sprints = [] } = useGetSprintsQuery(
    { projectId },
    { skip: !isOpen || !projectId }
  );
  const { data: members = [] } = useGetWorkspaceMembersQuery(resolvedWorkspaceId, {
    skip: !isOpen || !resolvedWorkspaceId,
  });

  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [taskType, setTaskType] = useState<TaskType>('TASK' as TaskType);
  const [priority, setPriority] = useState<TaskPriority>('MEDIUM' as TaskPriority);
  const [statusId, setStatusId] = useState('');
  const [assigneeId, setAssigneeId] = useState('unassigned');
  const [sprintId, setSprintId] = useState(defaultSprintId || 'none');
  const [dueDate, setDueDate] = useState('');
  const [recurrenceConfig, setRecurrenceConfig] = useState<Partial<TaskRecurrence> | null>(null);
  const [submitError, setSubmitError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) return;
    setSubmitError(null);
    const defaultStatus = matchDefaultStatusId(resolvedStatuses, defaultCategory);
    if (defaultStatus) {
      setStatusId(defaultStatus);
    }
  }, [isOpen, defaultCategory, resolvedStatuses]);

  useEffect(() => {
    if (!isOpen) return;
    setSprintId(defaultSprintId || 'none');
  }, [isOpen, defaultSprintId]);

  const handleGenerateAiDescription = async () => {
    if (!title.trim()) {
      toast.error('Please enter a task title first');
      return;
    }
    try {
      const result = await generateDescription({ title: title.trim() }).unwrap();
      if (result.description) {
        setDescription(result.description);
        toast.success('Description generated with AI');
      }
    } catch {
      toast.error('Failed to generate description. Ensure AI is enabled in settings.');
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim() || !projectId) {
      setSubmitError('Task title is required.');
      return;
    }
    setSubmitError(null);

    try {
      await createTask({
        title: title.trim(),
        description: description.trim() || undefined,
        type: taskType,
        priority,
        projectId,
        statusId: statusId || undefined,
        sprintId: sprintId && sprintId !== 'none' ? sprintId : undefined,
        assigneeIds: assigneeId && assigneeId !== 'unassigned' ? [assigneeId] : undefined,
        dueDate: dueDate ? new Date(dueDate).toISOString() : undefined,
        isRecurring: Boolean(recurrenceConfig),
        recurrenceConfig: recurrenceConfig || undefined,
      }).unwrap();

      toast.success('Task created successfully');
      setTitle('');
      setDescription('');
      setPriority('MEDIUM' as TaskPriority);
      setTaskType('TASK' as TaskType);
      setAssigneeId('unassigned');
      setDueDate('');
      setRecurrenceConfig(null);
      setSubmitError(null);
      onClose();
    } catch (err) {
      const msg = extractApiErrorMessage(err, 'Failed to create task. Your draft has been kept so you can retry.');
      setSubmitError(msg);
      toast.error(msg);
    }
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      title="Create New Task"
      description="Add an issue or backlog item with status, owner, sprint, and schedule."
      className="max-w-2xl"
    >
      <form onSubmit={handleSubmit} className="space-y-5 pt-1">
        {submitError && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-rose-800/70 bg-rose-950/30 px-3 py-2 text-xs text-rose-200"
          >
            <AlertTriangle className="h-4 w-4 text-rose-400 shrink-0 mt-0.5" />
            <span>{submitError}</span>
          </div>
        )}

        <div className="space-y-1.5">
          <Label htmlFor="task-title" className="text-xs text-zinc-300">
            Title
          </Label>
          <Input
            id="task-title"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="e.g. Implement refresh token rotation"
            required
            className="bg-zinc-950 border-zinc-800 text-xs text-zinc-100"
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
          <div className="space-y-1.5">
            <Label htmlFor="task-status" className="text-xs text-zinc-300">
              Status
            </Label>
            <Select value={statusId} onValueChange={setStatusId} disabled={resolvedStatuses.length === 0}>
              <SelectTrigger
                id="task-status"
                className="w-full bg-zinc-950 border-zinc-800 text-zinc-200 text-xs h-9"
              >
                <SelectValue placeholder="Default status" />
              </SelectTrigger>
              <SelectContent className="bg-zinc-900 border-zinc-800 text-zinc-200">
                {resolvedStatuses.map((st) => (
                  <SelectItem key={st.id} value={st.id} className="text-xs">
                    {st.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="task-type" className="text-xs text-zinc-300">
              Type
            </Label>
            <Select value={taskType} onValueChange={(val) => setTaskType(val as TaskType)}>
              <SelectTrigger
                id="task-type"
                className="w-full bg-zinc-950 border-zinc-800 text-zinc-200 text-xs h-9"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="bg-zinc-900 border-zinc-800 text-zinc-200">
                <SelectItem value="TASK" className="text-xs">Task</SelectItem>
                <SelectItem value="BUG" className="text-xs">Bug</SelectItem>
                <SelectItem value="STORY" className="text-xs">Story</SelectItem>
                <SelectItem value="EPIC" className="text-xs">Epic</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="task-priority" className="text-xs text-zinc-300">
              Priority
            </Label>
            <Select
              value={priority}
              onValueChange={(val) => setPriority(val as TaskPriority)}
            >
              <SelectTrigger
                id="task-priority"
                className="w-full bg-zinc-950 border-zinc-800 text-zinc-200 text-xs h-9"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="bg-zinc-900 border-zinc-800 text-zinc-200">
                <SelectItem value="LOWEST" className="text-xs">Lowest</SelectItem>
                <SelectItem value="LOW" className="text-xs">Low</SelectItem>
                <SelectItem value="MEDIUM" className="text-xs">Medium</SelectItem>
                <SelectItem value="HIGH" className="text-xs">High</SelectItem>
                <SelectItem value="HIGHEST" className="text-xs">Highest</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
          <div className="space-y-1.5">
            <Label htmlFor="task-assignee" className="text-xs text-zinc-300">
              Assignee
            </Label>
            <Select value={assigneeId} onValueChange={setAssigneeId}>
              <SelectTrigger
                id="task-assignee"
                className="w-full bg-zinc-950 border-zinc-800 text-zinc-200 text-xs h-9"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="bg-zinc-900 border-zinc-800 text-zinc-200">
                <SelectItem value="unassigned" className="text-xs">Unassigned</SelectItem>
                {members.map((m) => {
                  const uid = m.user?.id || m.userId || m.id;
                  const label = m.user
                    ? `${m.user.firstName || ''} ${m.user.lastName || ''}`.trim() || m.user.username || m.user.email
                    : 'Member';
                  return (
                    <SelectItem key={uid} value={uid} className="text-xs">
                      {label}
                    </SelectItem>
                  );
                })}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="task-sprint" className="text-xs text-zinc-300">
              Sprint
            </Label>
            <Select value={sprintId} onValueChange={setSprintId}>
              <SelectTrigger
                id="task-sprint"
                className="w-full bg-zinc-950 border-zinc-800 text-zinc-200 text-xs h-9 whitespace-nowrap"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="bg-zinc-900 border-zinc-800 text-zinc-200">
                <SelectItem value="none" className="text-xs">Backlog (No Sprint)</SelectItem>
                {sprints.map((sp) => (
                  <SelectItem key={sp.id} value={sp.id} className="text-xs">
                    {sp.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5 items-start">
          <div className="space-y-1.5">
            <Label htmlFor="task-due-date" className="text-xs text-zinc-300">
              Due Date
            </Label>
            <Input
              id="task-due-date"
              type="date"
              value={dueDate}
              onChange={(e) => setDueDate(e.target.value)}
              className="bg-zinc-950 border-zinc-800 text-xs text-zinc-100 h-9 [color-scheme:dark]"
            />
          </div>

          <div className="space-y-1.5">
            <Label className="text-xs text-zinc-300">Repeat Task</Label>
            <div>
              <TaskRecurrenceSelector
                initialConfig={recurrenceConfig}
                onChange={setRecurrenceConfig}
              />
            </div>
          </div>
        </div>

        <div className="space-y-1.5">
          <div className="flex items-center justify-between">
            <Label htmlFor="task-desc" className="text-xs text-zinc-300">
              Description
            </Label>
            <button
              type="button"
              onClick={handleGenerateAiDescription}
              disabled={isGeneratingDesc || !title.trim()}
              className="flex items-center gap-1 text-[11px] font-medium text-violet-400 hover:text-violet-300 disabled:opacity-40 disabled:hover:text-violet-400 cursor-pointer transition-colors"
              title="Auto-draft description using AI"
            >
              {isGeneratingDesc ? (
                <Loader2 className="w-3 h-3 animate-spin text-violet-400" />
              ) : (
                <Sparkles className="w-3 h-3 text-violet-400" />
              )}
              <span>{isGeneratingDesc ? 'Generating...' : 'Generate with AI'}</span>
            </button>
          </div>
          <DualModeEditor
            value={description}
            onChange={setDescription}
            placeholder="Technical specifications, requirements, or links... (Type @ to mention)"
            minRows={3}
          />
        </div>

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-zinc-800">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onClose}
            className="text-xs"
          >
            Cancel
          </Button>
          <Button
            type="submit"
            variant="primary"
            size="sm"
            isLoading={isLoading}
            className="text-xs gap-1.5"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>Create Task</span>
          </Button>
        </div>
      </form>
    </Modal>
  );
}
