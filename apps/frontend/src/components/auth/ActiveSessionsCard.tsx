'use client';

import * as React from 'react';
import { Monitor, Smartphone, Globe, LogOut, RefreshCw, AlertTriangle } from 'lucide-react';
import { toast } from 'sonner';
import {
  useGetSessionsQuery,
  useRevokeSessionMutation,
  useRevokeOtherSessionsMutation,
  UserSessionItem,
} from '@/lib/store/api/authApi';
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';

function formatRelativeTime(isoString: string): string {
  if (!isoString) return 'Unknown';
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) return 'Unknown';
  const diffSec = Math.max(0, Math.floor((Date.now() - date.getTime()) / 1000));
  if (diffSec < 60) return 'Just now';
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDays = Math.floor(diffHr / 24);
  if (diffDays < 30) return `${diffDays}d ago`;
  return date.toLocaleDateString();
}

function getDeviceIcon(deviceName: string): React.ReactNode {
  const lower = deviceName.toLowerCase();
  if (lower.includes('ios') || lower.includes('android') || lower.includes('iphone')) {
    return <Smartphone className="h-4 w-4 text-zinc-400" />;
  }
  return <Monitor className="h-4 w-4 text-zinc-400" />;
}

export function ActiveSessionsCard() {
  const { data, isLoading, isError, refetch, isFetching } = useGetSessionsQuery();
  const [revokeSession, { isLoading: isRevoking }] = useRevokeSessionMutation();
  const [revokeOtherSessions, { isLoading: isRevokingOthers }] = useRevokeOtherSessionsMutation();
  const [revokingId, setRevokingId] = React.useState<string | null>(null);

  const sessions: UserSessionItem[] = data?.sessions ?? [];
  const otherSessionCount = sessions.filter((s) => !s.isCurrent).length;

  const handleRevokeOne = async (session: UserSessionItem) => {
    setRevokingId(session.id);
    try {
      await revokeSession(session.id).unwrap();
      toast.success(`Signed out "${session.deviceName}"`);
    } catch {
      toast.error('Failed to revoke device session');
    } finally {
      setRevokingId(null);
    }
  };

  const handleRevokeOthers = async () => {
    try {
      const res = await revokeOtherSessions().unwrap();
      toast.success(
        res.revokedCount > 0
          ? `Signed out ${res.revokedCount} other session${res.revokedCount === 1 ? '' : 's'}`
          : 'No other active sessions to sign out'
      );
    } catch {
      toast.error('Failed to revoke other sessions');
    }
  };

  return (
    <Card className="border-zinc-800 bg-zinc-900/80 max-w-2xl">
      <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div>
          <CardTitle className="text-base text-zinc-100">Active Devices & Sessions</CardTitle>
          <CardDescription className="text-xs text-zinc-400">
            Review devices signed in to your account and revoke access immediately across sessions.
          </CardDescription>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void refetch()}
            disabled={isFetching}
            className="h-8 gap-1.5 text-xs border-zinc-800 bg-zinc-950 text-zinc-300"
          >
            <RefreshCw className={`h-3 w-3 ${isFetching ? 'animate-spin' : ''}`} />
            <span>Refresh</span>
          </Button>
          {otherSessionCount > 0 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isRevokingOthers}
              onClick={() => void handleRevokeOthers()}
              className="h-8 gap-1.5 text-xs border-rose-900/60 bg-rose-950/30 text-rose-300 hover:bg-rose-950/60"
            >
              <LogOut className="h-3 w-3" />
              <span>{isRevokingOthers ? 'Signing out...' : 'Sign out others'}</span>
            </Button>
          )}
        </div>
      </CardHeader>

      <CardContent>
        {isLoading ? (
          <div className="space-y-2.5">
            {[1, 2].map((idx) => (
              <div
                key={idx}
                className="h-14 rounded-md border border-zinc-800 bg-zinc-950/60 animate-pulse"
              />
            ))}
          </div>
        ) : isError ? (
          <div className="flex items-center justify-between gap-3 rounded-md border border-rose-900/50 bg-rose-950/20 p-3 text-xs text-rose-300">
            <div className="flex items-center gap-2">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              <span>Could not load active sessions.</span>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void refetch()}
              className="h-7 text-xs border-rose-800/60 text-rose-200"
            >
              Retry
            </Button>
          </div>
        ) : sessions.length === 0 ? (
          <p className="text-xs text-zinc-500 py-2">
            No active tracked device sessions found. Your next sign-in will appear here.
          </p>
        ) : (
          <div className="space-y-2.5">
            {sessions.map((session) => {
              const rowBusy = isRevoking && revokingId === session.id;
              return (
                <div
                  key={session.id}
                  data-testid={`session-row-${session.id}`}
                  className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-md border border-zinc-800 bg-zinc-950/70 px-3.5 py-2.5"
                >
                  <div className="flex items-start gap-3 min-w-0">
                    <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-sm border border-zinc-800 bg-zinc-900">
                      {getDeviceIcon(session.deviceName)}
                    </div>
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-xs font-medium text-zinc-100 truncate">
                          {session.deviceName || 'Unknown device'}
                        </span>
                        {session.isCurrent && (
                          <Badge className="rounded-sm border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0 text-[10px] font-medium text-emerald-400">
                            Current device
                          </Badge>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-2 text-[11px] text-zinc-500">
                        <span className="inline-flex items-center gap-1">
                          <Globe className="h-3 w-3" />
                          <span>{session.ipAddress || 'IP unavailable'}</span>
                        </span>
                        <span>•</span>
                        <span>Last active {formatRelativeTime(session.lastActiveAt)}</span>
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center justify-end shrink-0">
                    {session.isCurrent ? (
                      <span className="text-[11px] text-zinc-500 px-2">Active now</span>
                    ) : (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={rowBusy}
                        onClick={() => void handleRevokeOne(session)}
                        className="h-7 px-2.5 text-xs border-zinc-800 bg-zinc-900 text-zinc-300 hover:border-rose-800/70 hover:bg-rose-950/40 hover:text-rose-200"
                      >
                        {rowBusy ? 'Revoking...' : 'Revoke'}
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

