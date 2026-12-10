'use client';

import * as React from 'react';
import Link from 'next/link';
import { AlertTriangle, Lock, RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';

interface QueryErrorStateProps {
  error?: unknown;
  title?: string;
  description?: string;
  onRetry?: () => void;
  isRetrying?: boolean;
  backHref?: string;
  backLabel?: string;
}

function resolveErrorDetails(error: unknown, fallbackTitle?: string, fallbackDesc?: string) {
  let status: number | undefined;
  let serverMessage: string | undefined;

  if (error && typeof error === 'object') {
    if ('status' in error && typeof (error as { status?: unknown }).status === 'number') {
      status = (error as { status: number }).status;
    }
    if ('data' in error) {
      const data = (error as { data?: unknown }).data;
      if (data && typeof data === 'object' && 'message' in data) {
        const msg = (data as { message?: unknown }).message;
        if (typeof msg === 'string' && msg.trim()) {
          serverMessage = msg;
        } else if (Array.isArray(msg) && msg.length > 0) {
          serverMessage = String(msg[0]);
        }
      }
    }
  }

  if (status === 403) {
    return {
      isForbidden: true,
      heading: fallbackTitle || 'Access Restricted',
      body:
        serverMessage ||
        fallbackDesc ||
        'You do not have permission to view this resource. Contact a workspace owner or manager for access.',
    };
  }
  if (status === 404) {
    return {
      isForbidden: false,
      heading: fallbackTitle || 'Resource Not Found',
      body:
        serverMessage ||
        fallbackDesc ||
        'The requested item does not exist, was archived, or is outside your current tenant scope.',
    };
  }
  return {
    isForbidden: false,
    heading: fallbackTitle || 'Unable to Load Content',
    body:
      serverMessage ||
      fallbackDesc ||
      'A temporary network or server issue interrupted this request. You can retry safely.',
  };
}

export function QueryErrorState({
  error,
  title,
  description,
  onRetry,
  isRetrying = false,
  backHref,
  backLabel = 'Go back',
}: QueryErrorStateProps) {
  const details = resolveErrorDetails(error, title, description);

  return (
    <div
      role="alert"
      className="flex-1 flex flex-col items-center justify-center bg-[#09090b] px-6 py-12 text-center"
    >
      <div className="max-w-md w-full rounded-md border border-zinc-800 bg-zinc-900/70 p-6 space-y-4">
        <div className="mx-auto flex h-11 w-11 items-center justify-center rounded-md border border-zinc-800 bg-zinc-950 text-zinc-400">
          {details.isForbidden ? (
            <Lock className="h-5 w-5 text-amber-400" />
          ) : (
            <AlertTriangle className="h-5 w-5 text-rose-400" />
          )}
        </div>
        <div className="space-y-1.5">
          <h2 className="text-sm font-semibold text-zinc-100">{details.heading}</h2>
          <p className="text-xs text-zinc-400 leading-relaxed">{details.body}</p>
        </div>
        <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
          {onRetry && !details.isForbidden && (
            <Button
              type="button"
              variant="primary"
              size="sm"
              disabled={isRetrying}
              onClick={onRetry}
              className="h-8 gap-1.5 text-xs"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${isRetrying ? 'animate-spin' : ''}`} />
              <span>{isRetrying ? 'Retrying...' : 'Retry'}</span>
            </Button>
          )}
          {backHref && (
            <Link href={backHref}>
              <Button variant="outline" size="sm" className="h-8 text-xs border-zinc-800">
                {backLabel}
              </Button>
            </Link>
          )}
        </div>
      </div>
    </div>
  );
}

