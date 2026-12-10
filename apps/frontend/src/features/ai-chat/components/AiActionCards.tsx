'use client';

import React, { useState } from 'react';
import Link from 'next/link';
import {
  ArrowRight,
  CheckCircle2,
  ExternalLink,
  FolderKanban,
  GitPullRequestDraft,
  Loader2,
  Timer,
  XCircle,
  AlertTriangle,
} from 'lucide-react';
import { toast } from 'sonner';
import type {
  AiAppliedActionResult,
  AiContextReference,
  AiProposedTaskAction,
} from '@/types';
import { useApplyAiChangesMutation } from '@/lib/store/api/aiChatApi';

interface AiReferenceLinksProps {
  references: AiContextReference[];
  onNavigate?: () => void;
}

export function AiReferenceLinks({ references, onNavigate }: AiReferenceLinksProps) {
  if (!references || references.length === 0) {
    return null;
  }

  return (
    <div className="max-w-[88%] rounded-md border border-zinc-800/80 bg-zinc-950/70 p-2.5 space-y-1.5">
      <div className="text-[10px] font-mono uppercase tracking-wider text-zinc-500">
        Linked Workspace Items ({references.length})
      </div>
      <div className="flex flex-wrap gap-1.5">
        {references.map((ref) => (
          <Link
            key={`${ref.type}-${ref.id}`}
            href={ref.url}
            onClick={onNavigate}
            className="inline-flex items-center gap-1.5 rounded-sm border border-zinc-800 bg-zinc-900/90 px-2 py-1 text-[11px] text-zinc-200 hover:border-zinc-600 hover:bg-zinc-800 transition-colors"
            title={ref.subtitle || ref.title}
          >
            {ref.type === 'project' ? (
              <FolderKanban className="w-3 h-3 text-zinc-400 shrink-0" />
            ) : ref.type === 'sprint' ? (
              <Timer className="w-3 h-3 text-zinc-400 shrink-0" />
            ) : (
              <GitPullRequestDraft className="w-3 h-3 text-zinc-400 shrink-0" />
            )}
            {ref.key && (
              <span className="font-mono text-[10px] text-zinc-400">{ref.key}</span>
            )}
            <span className="truncate max-w-[180px]">{ref.title}</span>
            <ExternalLink className="w-2.5 h-2.5 text-zinc-500 shrink-0" />
          </Link>
        ))}
      </div>
    </div>
  );
}

interface ProposalState {
  status: 'pending' | 'applied' | 'dismissed' | 'error';
  result?: AiAppliedActionResult;
  error?: string;
}

function extractApiError(err: unknown): string {
  const errObj = err as { data?: { message?: string | string[] }; message?: string };
  const msg = errObj?.data?.message;
  if (Array.isArray(msg)) {
    return msg.join(', ');
  }
  return msg || errObj?.message || 'Permission denied or task update conflict.';
}

interface AiProposedChangesCardProps {
  proposals: AiProposedTaskAction[];
  onNavigate?: () => void;
}

export function AiProposedChangesCard({ proposals, onNavigate }: AiProposedChangesCardProps) {
  const [applyChanges, { isLoading }] = useApplyAiChangesMutation();
  const [states, setStates] = useState<Record<string, ProposalState>>({});
  const [applyingId, setApplyingId] = useState<string | null>(null);

  if (!proposals || proposals.length === 0) {
    return null;
  }

  const handleConfirmSingle = async (proposal: AiProposedTaskAction) => {
    setApplyingId(proposal.proposalId);
    try {
      const response = await applyChanges({
        actions: [
          {
            proposalId: proposal.proposalId,
            actionType: proposal.actionType,
            taskId: proposal.taskId,
            projectId: proposal.projectId,
            expectedVersion: proposal.expectedVersion,
            changes: proposal.changes,
          },
        ],
      }).unwrap();

      const resItem = response.results.find((r) => r.proposalId === proposal.proposalId) || response.results[0];
      if (resItem && resItem.success) {
        setStates((prev) => ({
          ...prev,
          [proposal.proposalId]: { status: 'applied', result: resItem },
        }));
        toast.success(`Applied change: ${proposal.taskTitle}`);
      } else {
        const message = resItem?.error || 'Failed to apply AI proposed change';
        setStates((prev) => ({
          ...prev,
          [proposal.proposalId]: { status: 'error', error: message },
        }));
        toast.error(message);
      }
    } catch (err: unknown) {
      const message = extractApiError(err);
      setStates((prev) => ({
        ...prev,
        [proposal.proposalId]: { status: 'error', error: message },
      }));
      toast.error(message);
    } finally {
      setApplyingId(null);
    }
  };

  const handleDismiss = (proposalId: string) => {
    setStates((prev) => ({
      ...prev,
      [proposalId]: { status: 'dismissed' },
    }));
  };

  return (
    <div className="max-w-[88%] rounded-md border border-zinc-700/80 bg-zinc-900/95 p-3 space-y-2.5">
      <div className="flex items-center justify-between gap-2 border-b border-zinc-800 pb-2">
        <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-200">
          Proposed Changes Awaiting Confirmation
        </span>
        <span className="text-[10px] font-mono text-zinc-400">
          RBAC Enforced
        </span>
      </div>

      <div className="space-y-2.5">
        {proposals.map((proposal) => {
          const state = states[proposal.proposalId]?.status || 'pending';
          const result = states[proposal.proposalId]?.result;
          const error = states[proposal.proposalId]?.error;
          const isBusy = isLoading && applyingId === proposal.proposalId;

          return (
            <div
              key={proposal.proposalId}
              className="rounded-sm border border-zinc-800 bg-[#09090b] p-2.5 space-y-2"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="text-[10px] font-mono uppercase px-1.5 py-0.5 rounded-sm border border-zinc-700 bg-zinc-900 text-zinc-300">
                      {proposal.actionType === 'CREATE_TASK' ? 'Create' : 'Update'}
                    </span>
                    {proposal.taskKey && (
                      <span className="text-[10px] font-mono text-zinc-400">
                        {proposal.taskKey}
                      </span>
                    )}
                    <span className="text-xs font-medium text-zinc-100 truncate">
                      {proposal.taskTitle}
                    </span>
                  </div>
                  {proposal.projectName && (
                    <p className="text-[11px] text-zinc-500 mt-0.5">
                      Project: {proposal.projectName}
                    </p>
                  )}
                </div>

                {proposal.taskUrl && (
                  <Link
                    href={proposal.taskUrl}
                    onClick={onNavigate}
                    className="text-[10px] text-zinc-400 hover:text-zinc-200 inline-flex items-center gap-1 shrink-0"
                  >
                    View
                    <ExternalLink className="w-2.5 h-2.5" />
                  </Link>
                )}
              </div>

              <div className="space-y-1 border-t border-zinc-800/70 pt-1.5">
                {proposal.diffs.map((diff) => (
                  <div
                    key={`${proposal.proposalId}-${diff.field}`}
                    className="flex items-center justify-between gap-2 text-[11px]"
                  >
                    <span className="text-zinc-400 shrink-0">{diff.label}</span>
                    <div className="flex items-center gap-1.5 min-w-0 font-mono">
                      <span className="text-zinc-500 line-through truncate max-w-[110px]">
                        {diff.before}
                      </span>
                      <ArrowRight className="w-3 h-3 text-zinc-500 shrink-0" />
                      <span className="text-zinc-100 truncate max-w-[130px]">
                        {diff.after}
                      </span>
                    </div>
                  </div>
                ))}
              </div>

              {state === 'applied' && (
                <div className="flex items-center justify-between gap-2 rounded-sm border border-emerald-800/60 bg-emerald-950/30 px-2 py-1.5 text-[11px] text-emerald-300">
                  <span className="inline-flex items-center gap-1.5">
                    <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                    Applied cleanly
                  </span>
                  {result?.taskUrl && (
                    <Link
                      href={result.taskUrl}
                      onClick={onNavigate}
                      className="underline hover:text-emerald-200 inline-flex items-center gap-1"
                    >
                      Open Task
                      <ExternalLink className="w-2.5 h-2.5" />
                    </Link>
                  )}
                </div>
              )}

              {state === 'dismissed' && (
                <div className="flex items-center gap-1.5 text-[11px] text-zinc-500">
                  <XCircle className="w-3.5 h-3.5 shrink-0" />
                  Dismissed without applying
                </div>
              )}

              {state === 'error' && error && (
                <div className="flex items-start gap-1.5 rounded-sm border border-rose-800/60 bg-rose-950/30 px-2 py-1.5 text-[11px] text-rose-300">
                  <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  <span>{error}</span>
                </div>
              )}

              {(state === 'pending' || state === 'error') && (
                <div className="flex items-center justify-end gap-2 pt-1">
                  <button
                    type="button"
                    disabled={isBusy}
                    onClick={() => handleDismiss(proposal.proposalId)}
                    className="px-2.5 py-1 rounded-sm border border-zinc-800 bg-zinc-900 text-[11px] text-zinc-300 hover:bg-zinc-800 disabled:opacity-50 transition-colors cursor-pointer"
                  >
                    Dismiss
                  </button>
                  <button
                    type="button"
                    disabled={isBusy}
                    onClick={() => handleConfirmSingle(proposal)}
                    className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-sm bg-zinc-100 text-zinc-950 text-[11px] font-medium hover:bg-white disabled:opacity-50 transition-colors cursor-pointer"
                  >
                    {isBusy && <Loader2 className="w-3 h-3 animate-spin" />}
                    {state === 'error' ? 'Retry Apply' : 'Confirm & Apply'}
                  </button>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

