import type { ScopeCapabilities } from '@orbito/types';
import { apiSlice } from './apiSlice';
import { ENDPOINTS } from '../../api/endpoint';

export const capabilitiesApi = apiSlice.injectEndpoints({
  endpoints: (builder) => ({
    getWorkspaceCapabilities: builder.query<ScopeCapabilities, string>({
      query: (workspaceId) => ENDPOINTS.workspaces.capabilities(workspaceId),
      providesTags: (_result, _error, workspaceId) => [
        { type: 'Workspace', id: workspaceId },
      ],
    }),
    getProjectCapabilities: builder.query<ScopeCapabilities, string>({
      query: (projectId) => ENDPOINTS.projects.capabilities(projectId),
      providesTags: (_result, _error, projectId) => [
        { type: 'Project', id: projectId },
      ],
    }),
  }),
});

export const {
  useGetWorkspaceCapabilitiesQuery,
  useGetProjectCapabilitiesQuery,
} = capabilitiesApi;

