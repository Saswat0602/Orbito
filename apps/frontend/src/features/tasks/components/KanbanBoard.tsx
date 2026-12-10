'use client';

import * as React from 'react';
import { useState, useMemo, useEffect, useRef } from 'react';
import {
  DndContext,
  DragOverlay,
  closestCorners,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  DragStartEvent,
  DragEndEvent,
} from '@dnd-kit/core';
import {
  SortableContext,
  verticalListSortingStrategy,
  useSortable,
} from '@dnd-kit/sortable';
import { Plus } from 'lucide-react';
import type { Task, TaskStatus } from '@orbito/types';
import { TaskCard } from './TaskCard';
import { Badge } from '@/components/ui/badge';
import {
  useUpdateTaskMutation,
  useReorderTaskMutation,
} from '@/lib/store/api/tasksApi';
import { toast } from 'sonner';

export const KANBAN_COLUMNS = [
  { key: 'TODO', label: 'To Do', color: 'border-zinc-700 text-zinc-300' },
  { key: 'IN_PROGRESS', label: 'In Progress', color: 'border-amber-500/60 text-amber-400' },
  { key: 'IN_REVIEW', label: 'In Review', color: 'border-sky-500/60 text-sky-400' },
  { key: 'DONE', label: 'Done', color: 'border-emerald-500/60 text-emerald-400' },
] as const;

type ColumnKey = (typeof KANBAN_COLUMNS)[number]['key'];

function isReviewStatusName(name?: string | null): boolean {
  return Boolean(name && name.toLowerCase().includes('review'));
}

function resolveTaskColumnKey(task: Task, hasReviewStatus: boolean): ColumnKey {
  if (hasReviewStatus && isReviewStatusName(task.status?.name)) {
    return 'IN_REVIEW';
  }
  const cat = task.status?.category;
  if (cat === 'IN_PROGRESS' || cat === 'DONE') {
    return cat;
  }
  return 'TODO';
}

function resolveTargetStatus(
  columnKey: ColumnKey,
  statuses: TaskStatus[],
  tasks: Task[],
  hasReviewStatus: boolean
): TaskStatus | undefined {
  if (statuses.length > 0) {
    if (columnKey === 'IN_REVIEW') {
      const reviewStatus = statuses.find((s) => isReviewStatusName(s.name));
      if (reviewStatus) return reviewStatus;
      return statuses.find((s) => s.category === 'IN_PROGRESS') ?? statuses[0];
    }
    if (columnKey === 'TODO') {
      const exactTodo = statuses.find(
        (s) => s.category === 'TODO' && s.name.toLowerCase().includes('to do')
      );
      if (exactTodo) return exactTodo;
    }
    if (columnKey === 'IN_PROGRESS') {
      const nonReviewInProgress = statuses.find(
        (s) => s.category === 'IN_PROGRESS' && !isReviewStatusName(s.name)
      );
      if (nonReviewInProgress) return nonReviewInProgress;
    }
    const matching = statuses.find((s) => s.category === columnKey);
    if (matching) return matching;
  }

  const fallbackTask = tasks.find((t) => resolveTaskColumnKey(t, hasReviewStatus) === columnKey);
  return fallbackTask?.status;
}

function numericRank(task: Task): number {
  if (task.rank === undefined || task.rank === null || task.rank === '') {
    return Number.MAX_SAFE_INTEGER;
  }
  const n = Number(task.rank);
  return Number.isFinite(n) ? n : Number.MAX_SAFE_INTEGER;
}

function sortTasksByBoardRank(items: Task[]): Task[] {
  return [...items].sort((a, b) => {
    const ra = numericRank(a);
    const rb = numericRank(b);
    if (ra !== rb) return ra - rb;
    return (a.taskNumber ?? 0) - (b.taskNumber ?? 0);
  });
}

function computeOptimisticRank(afterTask: Task | undefined, beforeTask: Task | undefined): number {
  const afterRank = afterTask && numericRank(afterTask) !== Number.MAX_SAFE_INTEGER ? numericRank(afterTask) : null;
  const beforeRank = beforeTask && numericRank(beforeTask) !== Number.MAX_SAFE_INTEGER ? numericRank(beforeTask) : null;
  if (afterRank === null && beforeRank === null) return 1.0;
  if (afterRank === null && beforeRank !== null) return beforeRank - 1.0;
  if (afterRank !== null && beforeRank === null) return afterRank + 1.0;
  return ((afterRank ?? 0) + (beforeRank ?? 0)) / 2.0;
}

function isHttpConflictError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  return 'status' in err && (err as { status?: unknown }).status === 409;
}

interface KanbanColumnProps {
  id: string;
  label: string;
  color: string;
  tasks: Task[];
  onAddTask?: (columnKey: string) => void;
}

const KanbanColumn = React.memo(function KanbanColumn({
  id,
  label,
  color,
  tasks,
  onAddTask,
}: KanbanColumnProps) {
  const { setNodeRef } = useSortable({
    id,
    data: {
      type: 'Column',
      columnKey: id,
    },
  });

  const taskIds = useMemo(() => tasks.map((t) => t.id), [tasks]);

  return (
    <div
      ref={setNodeRef}
      className="flex flex-col flex-1 min-w-[280px] max-w-[360px] rounded-md border border-zinc-850 bg-zinc-950/40 p-3 h-full"
    >
      {/* Column Header */}
      <div className="flex items-center justify-between pb-3 px-1 border-b border-zinc-850 mb-3">
        <div className="flex items-center gap-2">
          <span className={`h-2 w-2 rounded-full border ${color}`} />
          <h3 className="text-xs font-bold uppercase tracking-wider text-zinc-300">
            {label}
          </h3>
          <Badge variant="outline" className="text-[10px] px-1.5 py-0 font-mono text-zinc-400 border-zinc-800">
            {tasks.length}
          </Badge>
        </div>

        {onAddTask && (
          <button
            type="button"
            onClick={() => onAddTask(id)}
            className="p-1 rounded text-zinc-500 hover:text-zinc-200 hover:bg-zinc-800 transition-colors cursor-pointer"
            title={`Add task to ${label}`}
          >
            <Plus className="h-4 w-4" />
          </button>
        )}
      </div>

      {/* Column Task List */}
      <SortableContext items={taskIds} strategy={verticalListSortingStrategy}>
        <div className="flex-1 overflow-y-auto space-y-2.5 pr-1 min-h-[150px]">
          {tasks.map((task) => (
            <TaskCard key={task.id} task={task} canDrag={Boolean(onAddTask)} />
          ))}

          {tasks.length === 0 && (
            <div className="h-28 flex flex-col items-center justify-center rounded-md border border-dashed border-zinc-850 p-4 text-center">
              <span className="text-[11px] text-zinc-600">No tasks in {label}</span>
              {onAddTask && (
                <button
                  type="button"
                  onClick={() => onAddTask(id)}
                  className="mt-2 text-[10px] text-zinc-400 hover:text-zinc-200 underline cursor-pointer"
                >
                  Create one
                </button>
              )}
            </div>
          )}
        </div>
      </SortableContext>
    </div>
  );
});

interface KanbanBoardProps {
  tasks: Task[];
  projectId: string;
  statuses?: TaskStatus[];
  canEdit?: boolean;
  onAddTask?: (columnKey: string) => void;
}

export const KanbanBoard = React.memo(function KanbanBoard({
  tasks,
  projectId,
  statuses = [],
  canEdit = false,
  onAddTask,
}: KanbanBoardProps) {
  const [activeTask, setActiveTask] = useState<Task | null>(null);
  const [optimisticTasks, setOptimisticTasks] = useState<Task[]>(tasks);
  const pendingMovesRef = useRef(0);

  useEffect(() => {
    if (pendingMovesRef.current === 0) {
      setOptimisticTasks(tasks);
    }
  }, [tasks]);

  const [updateTask] = useUpdateTaskMutation();
  const [reorderTask] = useReorderTaskMutation();

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: {
        distance: 5,
      },
    }),
    useSensor(KeyboardSensor)
  );
  const disabledSensors = useSensors();

  const hasReviewStatus = useMemo(
    () =>
      statuses.some((s) => isReviewStatusName(s.name)) ||
      optimisticTasks.some((t) => isReviewStatusName(t.status?.name)),
    [statuses, optimisticTasks]
  );

  // Group and deterministically sort tasks by Lexorank ascending inside each column
  const columns = useMemo(() => {
    const map: Record<ColumnKey, Task[]> = {
      TODO: [],
      IN_PROGRESS: [],
      IN_REVIEW: [],
      DONE: [],
    };

    optimisticTasks.forEach((t) => {
      const colKey = resolveTaskColumnKey(t, hasReviewStatus);
      map[colKey].push(t);
    });

    (Object.keys(map) as ColumnKey[]).forEach((key) => {
      map[key] = sortTasksByBoardRank(map[key]);
    });

    return map;
  }, [optimisticTasks, hasReviewStatus]);

  const handleDragStart = (event: DragStartEvent) => {
    if (!canEdit) return;
    const { active } = event;
    const task = optimisticTasks.find((t) => t.id === active.id);
    if (task) {
      setActiveTask(task);
    }
  };

  const handleDragEnd = async (event: DragEndEvent) => {
    if (!canEdit) {
      setActiveTask(null);
      return;
    }
    const { active, over } = event;
    setActiveTask(null);

    if (!over) return;

    const activeId = String(active.id);
    const overId = String(over.id);
    if (activeId === overId) return;

    const currentTask = optimisticTasks.find((t) => t.id === activeId);
    if (!currentTask) return;

    const sourceColumnKey = resolveTaskColumnKey(currentTask, hasReviewStatus);
    const overColumnMatch = KANBAN_COLUMNS.find((col) => col.key === overId);

    let targetColumnKey: ColumnKey = sourceColumnKey;
    const overTask = overColumnMatch ? undefined : optimisticTasks.find((t) => t.id === overId);
    if (overColumnMatch) {
      targetColumnKey = overColumnMatch.key;
    } else if (overTask) {
      targetColumnKey = resolveTaskColumnKey(overTask, hasReviewStatus);
    }

    const fullTargetList = columns[targetColumnKey] || [];
    const targetWithoutActive = fullTargetList.filter((t) => t.id !== activeId);

    let insertIndex = targetWithoutActive.length;
    if (overTask) {
      const idxWithoutActive = targetWithoutActive.findIndex((t) => t.id === overId);
      if (idxWithoutActive !== -1) {
        const sourceIdx = fullTargetList.findIndex((t) => t.id === activeId);
        const overOriginalIdx = fullTargetList.findIndex((t) => t.id === overId);
        const movingDownSameColumn =
          targetColumnKey === sourceColumnKey && sourceIdx !== -1 && sourceIdx < overOriginalIdx;
        insertIndex = movingDownSameColumn ? idxWithoutActive + 1 : idxWithoutActive;
      }
    }

    const afterTask = insertIndex > 0 ? targetWithoutActive[insertIndex - 1] : undefined;
    const beforeTask = insertIndex < targetWithoutActive.length ? targetWithoutActive[insertIndex] : undefined;
    const afterTaskId = afterTask ? afterTask.id : null;
    const beforeTaskId = beforeTask ? beforeTask.id : null;

    const columnChanged = targetColumnKey !== sourceColumnKey;
    const targetStatus = columnChanged
      ? resolveTargetStatus(targetColumnKey, statuses, optimisticTasks, hasReviewStatus)
      : currentTask.status;

    if (columnChanged && !targetStatus?.id) {
      toast.error(`No workflow status configured for ${targetColumnKey}`);
      return;
    }

    const statusChanged = Boolean(columnChanged && targetStatus?.id && targetStatus.id !== currentTask.statusId);
    const previousSnapshot = optimisticTasks;
    const nextRank = computeOptimisticRank(afterTask, beforeTask);

    setOptimisticTasks((prev) =>
      prev.map((item) =>
        item.id === activeId
          ? {
              ...item,
              rank: nextRank,
              statusId: statusChanged && targetStatus ? targetStatus.id : item.statusId,
              status: statusChanged && targetStatus ? targetStatus : item.status,
            }
          : item
      )
    );

    pendingMovesRef.current += 1;
    try {
      if (statusChanged && targetStatus) {
        await updateTask({
          id: activeId,
          updates: {
            statusId: targetStatus.id,
            expectedVersion: currentTask.version,
          },
        }).unwrap();
      }

      await reorderTask({
        taskId: activeId,
        payload: {
          scopeType: 'PROJECT',
          scopeId: projectId,
          viewType: 'BOARD',
          afterTaskId,
          beforeTaskId,
        },
      }).unwrap();

      if (statusChanged && targetStatus) {
        toast.success(`Task moved to ${targetStatus.name}`);
      }
    } catch (err) {
      setOptimisticTasks(previousSnapshot);
      if (isHttpConflictError(err)) {
        toast.error('Another teammate modified this task or board order. Reverted to latest.');
      } else {
        toast.error('Failed to move task; reverted position');
      }
    } finally {
      pendingMovesRef.current = Math.max(0, pendingMovesRef.current - 1);
    }
  };

  return (
    <DndContext
      sensors={canEdit ? sensors : disabledSensors}
      collisionDetection={closestCorners}
      onDragStart={handleDragStart}
      onDragEnd={handleDragEnd}
    >
      <div className="flex-1 flex gap-4 overflow-x-auto pb-4 items-start select-none">
        {KANBAN_COLUMNS.map((col) => (
          <KanbanColumn
            key={col.key}
            id={col.key}
            label={col.label}
            color={col.color}
            tasks={columns[col.key] || []}
            onAddTask={canEdit ? onAddTask : undefined}
          />
        ))}
      </div>

      <DragOverlay>
        {activeTask ? <TaskCard task={activeTask} isOverlay /> : null}
      </DragOverlay>
    </DndContext>
  );
});
