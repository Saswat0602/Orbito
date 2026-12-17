'use client';

import * as React from 'react';
import { useState } from 'react';
import {
  CheckCircle2,
  XCircle,
  Clock,
  RefreshCw,
  ChevronLeft,
  ChevronRight,
  Activity,
} from 'lucide-react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Skeleton } from '@/components/ui/skeleton';
import { QueryErrorState } from '@/components/ui/QueryErrorState';
import { useGetAutomationExecutionsQuery } from '@/lib/store/api/automationApi';

interface ExecutionHistoryPanelProps {
  workspaceId: string;
  selectedRuleId?: string | null;
  selectedRuleName?: string | null;
  onClearRuleFilter?: () => void;
}

type StatusFilter = 'all' | 'true' | 'false';

export function ExecutionHistoryPanel({
  workspaceId,
  selectedRuleId,
  selectedRuleName,
  onClearRuleFilter,
}: ExecutionHistoryPanelProps) {
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [page, setPage] = useState(1);
  const limit = 15;

  const { data, isLoading, isFetching, isError, error, refetch } = useGetAutomationExecutionsQuery(
    {
      workspaceId,
      ruleId: selectedRuleId || undefined,
      success: statusFilter === 'all' ? undefined : statusFilter,
      page,
      limit,
    },
    { skip: !workspaceId }
  );

  const items = data?.items ?? [];
  const total = data?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / limit));

  const handleFilterChange = (next: StatusFilter) => {
    setStatusFilter(next);
    setPage(1);
  };

  return (
    <div className="space-y-4 max-w-4xl">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div className="flex items-center gap-2 flex-wrap">
          <div className="inline-flex rounded-sm border border-zinc-800 bg-zinc-950 p-0.5">
            {(
              [
                { key: 'all', label: 'All Runs' },
                { key: 'true', label: 'Succeeded' },
                { key: 'false', label: 'Failed' },
              ] as const
            ).map((tab) => (
              <button
                key={tab.key}
                type="button"
                onClick={() => handleFilterChange(tab.key)}
                className={`px-2.5 py-1 text-xs rounded-sm transition-colors cursor-pointer ${
                  statusFilter === tab.key
                    ? 'bg-zinc-100 text-zinc-950 font-semibold shadow-xs'
                    : 'text-zinc-400 hover:text-zinc-200 hover:bg-zinc-900/70'
                }`}
              >
                {tab.label}
              </button>
            ))}
          </div>

          {selectedRuleId && (
            <div className="flex items-center gap-1.5 rounded-sm border border-zinc-700 bg-zinc-900 px-2 py-1 text-xs text-zinc-200">
              <span className="truncate max-w-[180px]">
                Rule: {selectedRuleName || selectedRuleId.slice(0, 8)}
              </span>
              {onClearRuleFilter && (
                <button
                  type="button"
                  onClick={onClearRuleFilter}
                  className="text-zinc-400 hover:text-zinc-100 text-[11px] underline cursor-pointer"
                >
                  Clear
                </button>
              )}
            </div>
          )}
        </div>

        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => refetch()}
          disabled={isFetching}
          className="h-7 text-xs gap-1.5 self-start sm:self-auto"
        >
          <RefreshCw className={`h-3 w-3 ${isFetching ? 'animate-spin' : ''}`} />
          <span>Refresh</span>
        </Button>
      </div>

      {isLoading ? (
        <div className="space-y-2.5">
          {Array.from({ length: 4 }).map((_, idx) => (
            <Card key={idx} className="border-zinc-800 bg-zinc-900/60 p-3.5 space-y-2">
              <div className="flex items-center justify-between">
                <Skeleton className="h-4 w-48" />
                <Skeleton className="h-4 w-20" />
              </div>
              <Skeleton className="h-3 w-2/3" />
            </Card>
          ))}
        </div>
      ) : isError ? (
        <QueryErrorState
          title="Could not load run history"
          error={error}
          onRetry={() => refetch()}
        />
      ) : items.length === 0 ? (
        <Card className="border-zinc-800 bg-zinc-900/60 p-8 text-center space-y-2">
          <div className="h-9 w-9 rounded-md border border-zinc-800 bg-zinc-950 flex items-center justify-center text-zinc-400 mx-auto">
            <Activity className="h-4 w-4" />
          </div>
          <h4 className="text-sm font-semibold text-zinc-200">
            No automation executions recorded
          </h4>
          <p className="text-xs text-zinc-500 max-w-sm mx-auto">
            Executions appear here whenever automation triggers fire, succeed, fail, or hit safety limits.
          </p>
        </Card>
      ) : (
        <div className="space-y-2.5">
          {items.map((item) => (
            <Card
              key={item.id}
              className="border-zinc-800 bg-zinc-900/80 p-3.5 space-y-2"
            >
              <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0 flex-wrap">
                  {item.success ? (
                    <CheckCircle2 className="h-4 w-4 text-emerald-400 shrink-0" />
                  ) : (
                    <XCircle className="h-4 w-4 text-rose-400 shrink-0" />
                  )}
                  <span className="text-xs font-semibold text-zinc-100 truncate">
                    {item.ruleName}
                  </span>
                  <Badge
                    variant={item.success ? 'outline' : 'destructive'}
                    className="text-[10px] font-mono uppercase"
                  >
                    {item.success ? 'Succeeded' : 'Failed'}
                  </Badge>
                  <span className="text-[10px] font-mono text-zinc-400 px-1.5 py-0.5 rounded-sm bg-zinc-950 border border-zinc-800">
                    {item.triggerType.replace(/_/g, ' ')} -&gt; {item.actionType.replace(/_/g, ' ')}
                  </span>
                </div>

                <div className="flex items-center gap-3 text-[11px] text-zinc-400 font-mono shrink-0">
                  <span className="inline-flex items-center gap-1">
                    <Clock className="h-3 w-3 text-zinc-500" />
                    {item.executionTime}ms
                  </span>
                  <span>{new Date(item.createdAt).toLocaleString()}</span>
                </div>
              </div>

              {item.errorMessage && (
                <div className="rounded-sm border border-rose-900/60 bg-rose-950/30 px-2.5 py-1.5 text-xs text-rose-300 font-mono break-words">
                  {item.errorMessage}
                </div>
              )}
            </Card>
          ))}

          {totalPages > 1 && (
            <div className="flex items-center justify-between pt-2 text-xs text-zinc-400">
              <span>
                Page {page} of {totalPages} ({total} total runs)
              </span>
              <div className="flex items-center gap-1.5">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  className="h-7 px-2 text-xs"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                  className="h-7 px-2 text-xs"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

