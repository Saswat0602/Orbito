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
};

function toTimeEntry(entry: ApiTimeEntry): TimeEntry {
  return { ...entry, duration: entry.duration ?? (entry.timeSpent ?? 0) * 60 };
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
    getActiveTimer: builder.query<ActiveTimerResponse, void>({
      query: () => ENDPOINTS.timeEntries.activeTimer,
      providesTags: ['TimeEntry'],
    }),
    startTimer: builder.mutation<{ message: string; startedAt: string }, { taskId: string }>({
      query: (body) => ({
        url: ENDPOINTS.timeEntries.startTimer,
        method: 'POST',
        body,
      }),
      invalidatesTags: ['TimeEntry'],
    }),
    stopTimer: builder.mutation<TimeEntry, void>({
      query: () => ({
        url: ENDPOINTS.timeEntries.stopTimer,
        method: 'POST',
      }),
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

