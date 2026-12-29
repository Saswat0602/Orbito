import { apiSlice } from './apiSlice';
import type {
  User,
  AuthResponse,
  LoginRequest,
  RegisterRequest,
  ForgotPasswordRequest,
  ResetPasswordRequest,
} from '@orbito/types';
import { ENDPOINTS } from '../../api/endpoint';
import type {
  MessageResponse,
  VerifyResetTokenResponse,
  RegistrationStatusResponse,
} from '@/types';

export interface SetupRequiredResponse {
  required: boolean;
  canSetup: boolean;
  message?: string;
}

export interface SetupAdminRequest {
  email: string;
  password: string;
  firstName: string;
  lastName: string;
  username?: string;
}

export type {
  LoginRequest,
  RegisterRequest,
  ForgotPasswordRequest,
  ResetPasswordRequest,
  MessageResponse,
  VerifyResetTokenResponse,
  RegistrationStatusResponse,
};

export const authApi = apiSlice.injectEndpoints({
  endpoints: (builder) => ({
    login: builder.mutation<AuthResponse, LoginRequest>({
      query: (credentials) => ({
        url: ENDPOINTS.auth.login,
        method: 'POST',
        body: credentials,
      }),
      invalidatesTags: ['Auth', 'User'],
    }),
    register: builder.mutation<AuthResponse, RegisterRequest>({
      query: (userData) => ({
        url: ENDPOINTS.auth.register,
        method: 'POST',
        body: userData,
      }),
      invalidatesTags: ['Auth', 'User'],
    }),
    logout: builder.mutation<{ message: string }, void>({
      query: () => ({
        url: ENDPOINTS.auth.logout,
        method: 'POST',
      }),
      invalidatesTags: ['Auth', 'User'],
    }),
    getMe: builder.query<User, void>({
      query: () => ENDPOINTS.auth.me,
      providesTags: ['User'],
    }),
    getProfile: builder.query<User, void>({
      query: () => ENDPOINTS.auth.profile,
      providesTags: ['User'],
    }),
    forgotPassword: builder.mutation<MessageResponse, ForgotPasswordRequest>({
      query: (body) => ({
        url: ENDPOINTS.auth.forgotPassword,
        method: 'POST',
        body,
      }),
    }),
    resetPassword: builder.mutation<MessageResponse, ResetPasswordRequest>({
      query: (body) => ({
        url: ENDPOINTS.auth.resetPassword,
        method: 'POST',
        body,
      }),
    }),
    verifyResetToken: builder.query<VerifyResetTokenResponse, string>({
      query: (token) => `${ENDPOINTS.auth.verifyResetToken}/${token}`,
    }),
    getRegistrationStatus: builder.query<RegistrationStatusResponse, void>({
      query: () => ENDPOINTS.auth.registrationStatus,
    }),
    getOidcConfig: builder.query<boolean, void>({
      query: () => '/auth/oidc/config',
      transformResponse: (res: boolean | { configured?: boolean }) =>
        typeof res === 'boolean' ? res : Boolean(res?.configured),
    }),
    exchangeSso: builder.mutation<AuthResponse, void>({
      query: () => ({
        url: '/auth/oidc/exchange',
        method: 'POST',
      }),
      invalidatesTags: ['Auth', 'User'],
    }),
    getSetupRequired: builder.query<SetupRequiredResponse, void>({
      query: () => ENDPOINTS.auth.setupRequired,
    }),
    setupSuperAdmin: builder.mutation<AuthResponse, SetupAdminRequest>({
      query: (body) => ({
        url: ENDPOINTS.auth.setup,
        method: 'POST',
        body,
      }),
      invalidatesTags: ['Auth', 'User'],
    }),
    getSessions: builder.query<UserSessionListResponse, void>({
      query: () => ENDPOINTS.auth.sessions,
      providesTags: ['Session'],
    }),
    revokeSession: builder.mutation<{ message: string }, string>({
      query: (sessionId) => ({
        url: ENDPOINTS.auth.sessionById(sessionId),
        method: 'DELETE',
      }),
      invalidatesTags: ['Session'],
    }),
    revokeOtherSessions: builder.mutation<RevokeOtherSessionsResponse, void>({
      query: () => ({
        url: ENDPOINTS.auth.revokeOtherSessions,
        method: 'POST',
        body: {},
      }),
      invalidatesTags: ['Session'],
    }),
  }),
});

export interface UserSessionItem {
  id: string;
  deviceName: string;
  userAgent?: string;
  ipAddress?: string;
  lastActiveAt: string;
  expiresAt: string;
  createdAt: string;
  isCurrent: boolean;
}

export interface UserSessionListResponse {
  sessions: UserSessionItem[];
}

export interface RevokeOtherSessionsResponse {
  revokedCount: number;
  message: string;
}

export const {
  useLoginMutation,
  useRegisterMutation,
  useLogoutMutation,
  useGetMeQuery,
  useGetProfileQuery,
  useForgotPasswordMutation,
  useResetPasswordMutation,
  useVerifyResetTokenQuery,
  useGetRegistrationStatusQuery,
  useGetOidcConfigQuery,
  useExchangeSsoMutation,
  useGetSetupRequiredQuery,
  useSetupSuperAdminMutation,
  useGetSessionsQuery,
  useRevokeSessionMutation,
  useRevokeOtherSessionsMutation,
} = authApi;
