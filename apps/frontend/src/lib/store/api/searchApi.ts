import { apiSlice } from './apiSlice';
import { ENDPOINTS } from '../../api/endpoint';

export interface GlobalSearchRequest {
  query: string;
  entityType?: 'all' | 'tasks' | 'projects' | 'users' | 'comments' | 'attachments' | 'sprints';
  organizationId?: string;
  workspaceId?: string;
  projectId?: string;
  page?: number;
  limit?: number;
}

export interface SearchResultMetadata {
  key?: string;
  taskId?: string;
  taskKey?: string;
  slug?: string;
  type?: string;
  priority?: string;
  status?: string;
  email?: string;
  username?: string;
  role?: string;
}

export interface SearchResultItem {
  id: string;
  type: string;
  title: string;
  description?: string;
  projectId?: string;
  projectKey?: string;
  organizationId?: string;
  workspaceId?: string;
  relevanceScore: number;
  createdAt: string;
  updatedAt: string;
  metadata?: SearchResultMetadata;
}

export interface GlobalSearchResponse {
  results: SearchResultItem[];
  total: number;
  page: number;
  limit: number;
  totalPages: number;
  searchTime: number;
}

export const searchApi = apiSlice.injectEndpoints({
  endpoints: (builder) => ({
    globalSearch: builder.query<GlobalSearchResponse, GlobalSearchRequest>({
      query: (body) => ({
        url: ENDPOINTS.search.query,
        method: 'POST',
        body,
      }),
    }),
  }),
});

export const { useGlobalSearchQuery } = searchApi;
