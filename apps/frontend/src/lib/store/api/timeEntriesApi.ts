import { apiSlice } from './apiSlice';
import type { TimeEntry } from '@orbito/types';
import { ENDPOINTS } from '../../api/endpoint';
import type {
  CreateTimeEntryRequest,
  ActiveTimerResponse,
} from '@/types';

export type {
  CreateTimeEntryRequest,
  ActiveTimerResponse,
};

type ApiTimeEntry = Omit<TimeEntry, 'duration'> & {
  duration?: number;
  timeSpent?: number;
  startTime?: string | null;
};

function toTimeEntry(entry: ApiTimeEntry): TimeEntry {
  return { ...entry, duration: entry.duration ?? (entry.timeSpent ?? 0) * 60 };
}

function toActiveTimerResponse(entry: ApiTimeEntry | null | undefined): ActiveTimerResponse {
  if (!entry || !entry.startTime) {
    return { active: false };
  }
  const startedMs = Date.parse(entry.startTime);
  const elapsedSeconds = Number.isNaN(startedMs)
    ? 0
    : Math.max(0, Math.floor((Date.now() - startedMs) / 1000));
  return {
    active: true,
    taskId: entry.taskId,
    startedAt: entry.startTime,
    elapsedSeconds,
  };
}

export const timeEntriesApi = apiSlice.injectEndpoints({
  endpoints: (builder) => ({
    getTimeEntries: builder.query<TimeEntry[], { taskId?: string } | void>({
      query: (params) => ({
        url: ENDPOINTS.timeEntries.list,
        params: params || undefined,
      }),
      transformResponse: (response: ApiTimeEntry[]) => response.map(toTimeEntry),
      providesTags: ['TimeEntry'],
    }),
    getActiveTimer: builder.query<ActiveTimerResponse, string>({
      query: (userId) => `${ENDPOINTS.timeEntries.activeTimer}/${encodeURIComponent(userId)}`,
      transformResponse: (response: ApiTimeEntry | null) => toActiveTimerResponse(response),
      providesTags: ['TimeEntry'],
    }),
    startTimer: builder.mutation<{ message: string; activeTimer?: ApiTimeEntry }, { taskId: string; description?: string }>({
      query: (body) => ({
        url: ENDPOINTS.timeEntries.startTimer,
        method: 'POST',
        body,
      }),
      invalidatesTags: ['TimeEntry'],
    }),
    stopTimer: builder.mutation<TimeEntry, { description?: string } | void>({
      query: (body) => ({
        url: ENDPOINTS.timeEntries.stopTimer,
        method: 'POST',
        body: body ?? {},
      }),
      transformResponse: toTimeEntry,
      invalidatesTags: ['TimeEntry', 'Task'],
    }),
    createTimeEntry: builder.mutation<TimeEntry, CreateTimeEntryRequest>({
      query: (body) => ({
        url: ENDPOINTS.timeEntries.create,
        method: 'POST',
        body,
      }),
      transformResponse: toTimeEntry,
      invalidatesTags: ['TimeEntry', 'Task'],
    }),
  }),
});

export const {
  useGetTimeEntriesQuery,
  useGetActiveTimerQuery,
  useStartTimerMutation,
  useStopTimerMutation,
  useCreateTimeEntryMutation,
} = timeEntriesApi;

