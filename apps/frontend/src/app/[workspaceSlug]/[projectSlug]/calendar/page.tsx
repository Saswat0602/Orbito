'use client';

import * as React from 'react';
import { useState } from 'react';
import { useParams } from 'next/navigation';
import { CalendarDays, Plus } from 'lucide-react';
import { useProjectRbac } from '@/lib/hooks/useScopedRbac';
import { useGetProjectBySlugQuery } from '@/lib/store/api/projectsApi';
import { useGetTasksQuery } from '@/lib/store/api/tasksApi';
import { TaskCalendarView, CreateTaskModal } from '@/features/tasks';
import { CalendarTimelineSkeleton } from '@/components/skeletons';
import { Button } from '@/components/ui/button';
import { QueryErrorState } from '@/components/ui/QueryErrorState';

export default function ProjectCalendarPage() {
  const params = useParams<{ workspaceSlug: string; projectSlug: string }>();
  const { workspaceSlug, projectSlug } = params;
  const [isCreateModalOpen, setIsCreateModalOpen] = useState(false);
  const [createCategory, setCreateCategory] = useState('TODO');

  const {
    data: project,
    isLoading: isProjectLoading,
    isError: isProjectError,
    error: projectError,
    refetch: refetchProject,
    isFetching: isFetchingProject,
  } = useGetProjectBySlugQuery(projectSlug || '', { skip: !projectSlug });
  const { canEdit } = useProjectRbac(project?.id, project);

  const {
    data: tasks = [],
    isLoading: isTasksLoading,
    isError: isTasksError,
    error: tasksError,
    refetch: refetchTasks,
    isFetching: isFetchingTasks,
  } = useGetTasksQuery(
    project?.id ? { projectId: project.id } : undefined,
    { skip: !project?.id }
  );

  const handleOpenCreateModal = (category = 'TODO') => {
    setCreateCategory(category);
    setIsCreateModalOpen(true);
  };

  if (isProjectLoading || isTasksLoading) {
    return <CalendarTimelineSkeleton view="calendar" />;
  }

  if (isProjectError || !project) {
    return (
      <QueryErrorState
        error={projectError}
        title="Unable to Load Project"
        onRetry={() => void refetchProject()}
        isRetrying={isFetchingProject}
        backHref={`/${workspaceSlug}`}
        backLabel="Back to Workspace"
      />
    );
  }

  if (isTasksError) {
    return (
      <QueryErrorState
        error={tasksError}
        title="Unable to Load Calendar Tasks"
        onRetry={() => void refetchTasks()}
        isRetrying={isFetchingTasks}
      />
    );
  }

  return (
    <div className="flex-1 flex flex-col min-h-0 bg-[#09090b] p-6 space-y-4 overflow-hidden">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <CalendarDays className="h-4 w-4 text-zinc-400" />
          <h2 className="text-sm font-semibold tracking-wide text-zinc-100">
            {project.name} &mdash; Calendar Schedule
          </h2>
          <span className="rounded bg-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
            {tasks.length} tasks
          </span>
        </div>

        {canEdit && (
          <Button
            variant="primary"
            size="sm"
            onClick={() => handleOpenCreateModal('TODO')}
            className="gap-1.5 text-xs h-8"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>New Task</span>
          </Button>
        )}
      </div>

      {/* Main Calendar Grid */}
      <div className="flex-1 min-h-0 overflow-hidden flex flex-col">
        <TaskCalendarView
          tasks={tasks}
          canEdit={canEdit}
          onOpenCreateTask={canEdit ? () => handleOpenCreateModal('TODO') : undefined}
        />
      </div>

      {/* Task Creation Modal */}
      <CreateTaskModal
        isOpen={isCreateModalOpen}
        onClose={() => setIsCreateModalOpen(false)}
        projectId={project.id}
        workspaceId={project.workspaceId}
        defaultCategory={createCategory}
      />
    </div>
  );
}

