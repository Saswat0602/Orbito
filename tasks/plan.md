# Implementation Plan: Go Twin Backend (`apps/api-go`)

## Overview
This plan specifies the implementation breakdown for building a high-performance Go twin backend (`apps/api-go`) of the existing NestJS backend in `@orbito/platform`. The Go application serves as a drop-in replacement that connects to the identical PostgreSQL 16 database, preserves all existing user credentials, bcrypt password hashes, and JWT/cookie sessions without user logout, mirrors all 386 API endpoints across 39 modules with exact JSON request/response shapes, implements Socket.IO real-time events on `/events`, and runs background workers and scheduled crons.

## Architecture Decisions
- **HTTP Routing:** `go-chi/chi/v5` for lightweight, standard-library-compatible HTTP routing and composable middleware.
- **Database Engine & ORM:** `jackc/pgx/v5` connection pool with `sqlc` compiled directly against PostgreSQL 16 schema (`backend/prisma/migrations/20261106114254_init_the_orbit/migration.sql`), ensuring zero reflection overhead and compile-time SQL verification without altering Prisma schema.
- **Structured Logging:** Go `log/slog` outputting structured JSON with request correlation IDs and user IDs.
- **Validation:** `go-playground/validator/v10` mirroring NestJS `class-validator` rules, formatting validation failures as an array of strings in 400 responses.
- **Authentication & Security:** HS256 JWTs via `golang-jwt/jwt/v5`, native `bcrypt` with cost 12, AES-256-GCM cookie encryption with SHA-256 key derivation matching `cookie-crypto.utils.ts`, and scrypt field encryption matching `encryption.util.ts`.
- **Real-Time Gateway:** Socket.IO v4 protocol engine supporting the `/events` namespace and existing frontend rooms.
- **Background Tasks:** Redis-backed job processing via `hibiken/asynq` with fallback handling, paired with `robfig/cron/v3` for scheduled cron jobs.

## Task List Summary

### Phase 0: Foundations & Project Scaffolding
- [x] Task 1: Scaffolding, `go.mod`, Turbo Integration, Makefile, Air, Linter & Dockerfile
- [x] Task 2: Typed Configuration & Environment Validation (`internal/config`)
- [x] Task 3: Platform Logger (`slog`), Request ID & Ingress Middleware
- [x] Task 4: Platform Database (`pgx/v5`) & sqlc Setup (`db/sqlc.yaml`, migration DDL)
- [x] Task 5: Platform Crypto (AES-256-GCM cookie crypto, scrypt field encryption, bcrypt) & Unit Test Parity
- [x] Task 6: Shared HTTP & Error Framework (`httpx`, `apperror` mapper, 5-field pagination)

### Checkpoint: Foundations Complete
- [x] Platform database connects to Postgres, crypto test vectors match TypeScript, middleware logs JSON with correlation ID

### Phase 1: Core System & Authentication
- [x] Task 7: Health Module (`GET /api/health`, readiness check)
- [x] Task 8: Settings Module (`/api/settings` key-value store & registration status)
- [x] Task 9: Mailer Platform & Email Module (`/api/email/send`, stats, SMTP client)
- [x] Task 10: Auth Core & JWT Strategy (claims, token minting, `RequireAuth` middleware)
- [x] Task 11: Auth Module: Registration & Login (`/api/auth/register`, `/api/auth/login`, cookies, `/me`, `/profile`)
- [x] Task 12: Auth Module: Token Refresh & Logout (`/api/auth/refresh`, `/api/auth/logout`, user status check)
- [x] Task 13: Auth Module: Password Reset & Setup (`/forgot-password`, `/verify-reset-token`, `/reset-password`, `/setup`)
- [x] Task 14: Auth SSO / OIDC Services & Endpoints (`/api/auth/oidc/config`, `/login`, `/callback`, `/exchange`)
- [x] Task 15: Users Module (`/api/users` CRUD, `/status`, `/change-password`, profile avatar)
- [x] Task 16: Admin Module (`/api/admin/dashboard`, `/users`, `/organizations`, `/config`, `/test-smtp`)

### Checkpoint: Core System & Auth Verified
- [x] Existing users can log in with existing passwords, receive valid JWTs and encrypted cookies, access `/me` and admin routes

### Phase 2: Multi-Tenancy, Hierarchy & Member RBAC
- [x] Task 17: RBAC Core Middleware (Hierarchy rank comparison, Scope resolver for ORG/WORKSPACE/PROJECT)
- [x] Task 18: Organizations Module (`/api/organizations` CRUD, transfer ownership, default org)
- [x] Task 19: Organization Members Module (`/api/organization-members` list, update role, remove)
- [x] Task 20: Workspaces Module (`/api/workspaces` CRUD, `/charts` metrics aggregation, archive)
- [x] Task 21: Workspace Members Module (`/api/workspace-members` list, role update, remove)
- [x] Task 22: Invitations Module (`/api/invitations` create token, verify, accept, revoke, resend)

### Checkpoint: Multi-Tenancy & RBAC Verified
- [x] Tenancy boundary enforced, role ranks strictly checked, workspace charts calculate correct aggregates

### Phase 3: Project Domain & Agile Foundations
- [x] Task 23: Projects Module (`/api/projects` CRUD, slug/key, visibility, custom task prefixes, stats)
- [x] Task 24: Project Members Module (`/api/project-members` list, add, role update, remove)
- [x] Task 25: Workflows Module (`/api/workflows` CRUD, default workflow generation)
- [x] Task 26: Task Statuses Module (`/api/task-statuses` custom status columns, categories, transitions)
- [x] Task 27: Labels Module (`/api/labels` global and workspace labels CRUD)
- [x] Task 28: Sprints Module (`/api/sprints` planning, active, complete, burndown metrics)

### Checkpoint: Project Domain & Workflows Verified
- [x] Projects, workflows, statuses, labels, and sprints function with exact status transition validation

### Phase 4: Task Execution Engine & Agile Work Management
- [x] Task 29: Task Ranks Module & Lexorank Algorithm (`internal/modules/task_ranks`)
- [x] Task 30: Tasks Core CRUD & Slugs (`/api/tasks` create, get by id/slug/key, update, delete, archive)
- [x] Task 31: Tasks Listing, Filtering & Grouping (`/api/tasks` list, `/grouped`, `/by-status`, `/today`, `/all-tasks`)
- [x] Task 32: Tasks Bulk Operations (`/api/tasks/bulk-create`, `/bulk-delete`, `/bulk-status-update`, `/bulk-assign`)
- [x] Task 33: Tasks Reordering & Status Transitions (`/api/tasks/:id/reorder`, `/status`, `/assignees`, `/priority`)
- [x] Task 34: Task Recurrence Engine & Cron (`/api/tasks/:id/recurrence`, complete occurrence, daily generation)
- [x] Task 35: Task Dependencies Module (`/api/task-dependencies` blocking, blocked-by relations)
- [x] Task 36: Task Watchers & Labels Association (`/api/task-watchers`, `/api/task-label`)
- [x] Task 37: Task Comments Module (`/api/task-comments` CRUD, user mentions `@name`)
- [x] Task 38: Task Attachments Module (`/api/task-attachments` file upload, preview, download, stats)
- [x] Task 39: Time Entries Module (`/api/time-entries` timer start/stop, log, summary, IDOR checks)
- [x] Task 40: Gantt Module (`/api/gantt` project timeline, sprint schedule, resource allocation)

### Checkpoint: Task Execution Engine Verified
- [x] Kanban boards, task detail drawers, list views, bulk actions, reordering, and timers match NestJS responses

### Phase 5: Real-Time Collaboration & Audit
- [x] Task 41: Real-Time Events Gateway (Socket.IO v4 protocol engine at `/events`, room management)
- [x] Task 42: WebSocket Event Dispatcher & Presence (`user:online`, `typing`, `task:created/updated`, etc.)
- [x] Task 43: Notifications Module (`/api/notifications` list, unread count, mark-read, delete)
- [x] Task 44: Activity Log Module (`/api/activity-log` audit trail capture, project & org stats)

### Checkpoint: Real-Time & Event Dispatching Verified
- [x] Frontend establishes live WebSocket connection, receives real-time room broadcasts and notifications

### Phase 6: Async Workers, Storage, Integrations & Public Access
- [x] Task 45: Queue Engine & Background Processors (`asynq`/Redis worker runtime, `bulk-task-import`, `automation`)
- [x] Task 46: Scheduled Jobs Engine (Robfig cron: hourly reminders, 9am overdue alerts, midnight recurring tasks)
- [x] Task 47: Storage & File Management (`/uploads/upload/:folder`, `/uploads/:folder/:filename`, `/s3/presigned-*`)
- [x] Task 48: Editor Images & Media Assets (`/api/editor-images/upload`)
- [x] Task 49: Search Module (`/api/search/global`, `/advanced`, `/suggestions`, `/quick`)
- [x] Task 50: Project Inbox & Email Sync (`/api/inbox` project email accounts, rules, IMAP processor)
- [ ] Task 51: Trello Sync Module & Scheduler (`/api/trello-sync` credentials, board import, sync loop) — deferred per user request
- [ ] Task 52: Jira Sync Module (`/api/jira-sync` safe outbound HTTP, credentials, project import, webhook sync) — deferred per user request
- [x] Task 53: AI Chat Module (`/api/ai-chat` conversations, chat endpoint, tools, test-connection)
- [x] Task 54: Public Module (`/api/public` shared tasks, calendar, sprints, public project view)

### Checkpoint: Full Platform Feature Parity Verified
- [x] Background crons run, files upload and serve, inbox & AI chat integrations work, and public shares resolve without authentication (Trello/Jira sync deferred)

### Phase 7: Verification, Parity Diffing & Production Readiness
- [x] Task 55: Automated Parity Test Harness (Dual HTTP request fuzzer comparing NestJS vs Go responses)
- [x] Task 56: Production Containerization & CI/CD Pipeline (`deploy/Dockerfile`, GitHub Actions workflow)

### Checkpoint: Final Acceptance & Ready for Production Cutover
- [x] Parity test harness, distroless Docker image, Turborepo CI/CD wiring, and NestJS backend removal complete (Jira/Trello deferred)

## Risks and Mitigations
| Risk | Impact | Mitigation |
|:---|:---|:---|
| **Cookie Decryption Discrepancy** | High | Test vectors verified against Node.js `cookie-crypto.utils.ts` in Task 5 unit tests before auth integration. |
| **Password Hash Incompatibility** | High | Standard bcrypt cost 12 verified with unit tests against hashes created by NestJS. |
| **Lexorank Calculation Drift** | Medium | Direct port of string midpoint math in `task_ranks` with dedicated unit test suite. |
| **Database Connection Exhaustion** | Medium | `pgxpool` configured with `MaxConns: 50`, `MinConns: 10`, `MaxConnIdleTime: 30m`. |
| **Outbound SSRF in Integrations** | High | Safe network dialer pinning DNS and blocking loopback, RFC 1918, and metadata IPs (`169.254.169.254`). |

## Open Questions
- None. All architectural constraints, contracts, ports, and protocols have been verified.
