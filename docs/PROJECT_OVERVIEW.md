# Orbito Platform — Project Overview & Directory Guide

## What This Project Is All About

- **Multi-tenant enterprise project & work management platform** built as a Turborepo monorepo (`@orbito/platform`).
- **Full-stack TypeScript + Go architecture**:
  - High-performance Go backend (`@orbito/api-go`) serving REST APIs and real-time Socket.IO events on port `3000`.
  - Next.js 16 App Router frontend (`@orbito/frontend`) with React 19, Tailwind CSS v4, Radix UI, and RTK Query on port `3001`.
- **Core product capabilities**:
  - **Multi-tenant hierarchy**: Organizations → Workspaces (nested/hierarchical) → Projects → Sprints → Tasks & Subtasks.
  - **Multiple project views**: Kanban boards (LexoRank drag-and-drop), interactive lists, sprint backlogs, Gantt timelines, and calendars.
  - **Custom workflows & automations**: Per-organization workflows, task statuses, status transitions, trigger/action automation rules, and recurring tasks.
  - **Collaboration & notifications**: Task comments, watchers, attachments, time tracking, activity logs, real-time room updates (`/events`), and in-app/email notifications.
  - **Project email inbox**: IMAP/SMTP inbox polling, rule-based routing, and converting incoming emails into tasks with email replies.
  - **External sync & sharing**: Trello and Jira sync integrations, plus rate-limited public share links for tasks, projects, calendars, and sprints.
  - **Conversational AI assistant**: Built-in AI chat (`/api/ai-chat/*`) with multi-provider support, SSRF-hardened outbound HTTP (`safehttp`), and confirmed change previews.
  - **Enterprise security & RBAC**: Dual-token JWT (`httpOnly` cookies with refresh-token rotation), multi-device session revocation, OIDC/SSO, AES-256-GCM field/cookie encryption, and scoped RBAC (`SUPER_ADMIN`, `OWNER`, `MANAGER`, `MEMBER`, `VIEWER`).
- **Persistence & async runtime**:
  - PostgreSQL 16 (Prisma schema & migrations as single DB authority; `sqlc` + `pgx/v5` in Go).
  - Redis 7 + `asynq` background worker queues (with durable PostgreSQL outbox fallback) and `robfig/cron/v3` scheduled jobs.

---

## Monorepo Root & Configuration

- `package.json`: Root Turborepo workspace coordinator (`dev`, `build`, `lint`, `typecheck`, `test`, `db:migrate`, `db:seed`, `docker:*`).
- `turbo.json`: Turborepo task pipeline definitions and caching rules across apps and packages.
- `docker-compose.dev.yml` & `docker-compose.prod.yml`: Local development and production multi-container stacks (PostgreSQL, Redis, migrations, Go API, Next.js frontend).
- `.env` / `.env.example`: Environment variables for database, Redis, JWT/encryption keys, OIDC/SSO, SMTP, S3, and frontend/backend URLs.
- `AGENTS.md` & `README.md`: Engineering guidelines, architecture contracts, and quick-start documentation.

---

## Backend (`apps/api-go`)

### Entrypoints & Tooling (`apps/api-go/cmd/` & `db/`)
- `cmd/api/`: Main Go HTTP + Socket.IO server (`main.go`, `deps.go`, `router.go`, and route wiring files `routes_core.go`, `routes_tenancy.go`, `routes_work.go`, `routes_async.go`, `routes_integrations.go`, `ai_chat_wiring.go`, `session_wiring.go`).
- `cmd/orbitoctl/`: Admin/operations CLI (`version`, `health`, `db ping`, `db status`).
- `cmd/seed/`: Idempotent database seeder (`all`, `admin`, `demo`, `clear` modes) for login users, starter org, workflow, workspace, project, sprint, and sample tasks.
- `db/`: `sqlc.yaml` configuration and typed SQL queries (`db/queries/*.sql`) compiled into Go code.
- `deploy/`: Multi-stage production `Dockerfile` for the Go API.
- `test/parity/`: Automated parity test suite verifying Go API behavior.

### Core Internals (`apps/api-go/internal/`)
- `config/`: Environment variable loading and validation.
- `middleware/`: Auth, RBAC, project content role, active session validation, rate limiting, CORS, body limits, request IDs, secure headers, structured logging, and panic recovery.
- `platform/database/`: `pgxpool` connection lifecycle, transaction helper (`WithTx`), and `sqlc` generated query package.
- `platform/crypto/`: `bcrypt` password hashing (cost 12) and AES-256-GCM cookie/field encryption.
- `platform/events/`: Real-time Socket.IO `/events` room broadcasting.
- `platform/queue/`: `asynq` Redis worker runtime with durable PostgreSQL outbox fallback.
- `platform/mailer/` & `platform/storage/`: Outbound email delivery and local/S3 file storage.
- `platform/safehttp/` & `platform/logger/`: SSRF-protected HTTP client and structured logger.
- `shared/`: Reusable helpers (`apperror`, `ctxhelper`, `httpx`, `pagination`, `sanitize`, `slugify`).

### Domain Modules (`apps/api-go/internal/modules/`)
- **Identity, Auth & Tenancy**:
  - `auth/`: Email/password login, registration, JWT access/refresh rotation, OIDC/SSO callback, password resets, and multi-device session management.
  - `users/`: User profiles, directories, and status updates.
  - `organizations/` & `organization_members/`: Multi-tenant organization CRUD, ownership transfer, and member roles.
  - `workspaces/` & `workspace_members/`: Hierarchical workspace CRUD, archiving, and workspace membership.
  - `projects/` & `project_members/`: Project CRUD, task prefixes, visibility, and project membership.
  - `invitations/`: Workspace/organization invitation tokens, verification, and acceptance.
- **Work Management & Agile**:
  - `tasks/`: Core task/subtask CRUD, task numbering, archiving, optimistic concurrency, and recurring tasks.
  - `workflows/` & `task_statuses/`: Custom workflows, status columns, and allowed status transitions.
  - `sprints/`: Sprint planning, active/completed lifecycle, and sprint metrics.
  - `task_ranks/`: LexoRank ordering per view (`LIST`, `BOARD`, `GANTT`) with advisory locks.
  - `task_comments/`, `task_attachments/`, `task_dependencies/`, `task_watchers/`, `task_label/`, `labels/`: Comments, file attachments, blocking dependencies, watchers, and project/workspace labels.
  - `time_entries/`: Time logging and tracked duration entries on tasks.
  - `gantt/`: Timeline/Gantt scheduling data endpoints.
  - `search/`: Global cross-entity search across projects, tasks, and users.
  - `public/`: Unauthenticated rate-limited endpoints for public shared tasks, projects, calendars, and sprints.
- **Automation, Integrations, AI & Operations**:
  - `automation/`: Trigger/action automation rules, rate limits, circuit breakers, and run history.
  - `inbox/`: Project email inbox sync (IMAP/SMTP), rule evaluation, and email-to-task conversion.
  - `email/` & `editor_images/` & `storage_files/`: Email template/sending services, rich-text editor image uploads, and media asset serving.
  - `notifications/` & `activity_log/`: User notification feeds/unread counts and entity audit trails.
  - `ai_chat/`: Conversational AI assistant endpoints and chat history persistence.
  - `scheduler/`: Cron-based recurring task and inbox polling jobs.
  - `admin/`, `settings/`, `health/`: System admin metrics/controls, global & user settings, and liveness/readiness health probes.

---

## Frontend (`apps/frontend/src/`)

### App Router Pages (`apps/frontend/src/app/`)
- `login/`, `register/`, `forgot-password/`, `reset-password/`: Authentication flows (including `DevSeededAccounts` quick-login panel on `/login`).
- `setup/`, `intro/`: Initial instance/workspace onboarding routes.
- `dashboard/`, `organization/`, `workspaces/`, `notifications/`, `settings/`: Top-level dashboard, org/workspace switching, notifications, and personal/org settings.
- `[workspaceSlug]/`: Workspace overview (`page.tsx`), `projects/`, `members/`, `activities/`, and `settings/`.
- `[workspaceSlug]/[projectSlug]/`: Project overview (`page.tsx`), `tasks/` (Kanban & list), `sprints/`, `timeline/` (Gantt), `calendar/`, `members/`, and `settings/`.
- `admin/`: Super-admin console (`organizations/`, `users/`, `queues/`, `settings/`).
- `invite/`, `public/`: Invitation acceptance pages and public shared views.
- `privacy-policy/`, `terms-of-service/`: Legal/static pages.

### Components (`apps/frontend/src/components/`)
- `layout/`: Application shell (`AppShell`, `Navbar`, `Sidebar`, `WorkspaceProjectSwitcher`, `GlobalSearchDialog`, `NotificationPopover`, `ThemeToggle`).
- `auth/`: Auth headers, `RoleGuard`, `ActiveSessionsCard`, and `DevSeededAccounts` + `seededUsers.ts`.
- `modals/`: Controlled modals (e.g., task creation, sprint start, member invitations).
- `ui/`: Obsidian-themed Radix UI primitives (`button`, `card`, `dialog`, `table`, `tabs`, `select`, etc.).
- `providers/`: Redux `StoreProvider` and `AuthProvider` session sync.
- `common/` & `skeletons/`: Shared reusable UI blocks and loading skeletons.

### Frontend Core Logic (`apps/frontend/src/lib/`)
- `store/`: Redux Toolkit store and RTK Query API slices (`apiSlice` with `async-mutex` 401 token refresh, plus domain API slices).
- `hooks/`: Custom React hooks (including `useAuthRbac`).
- `api/` & `api.ts` & `constants.ts`: Backend API base URL and endpoint route constants.
- `rbac.ts`: Client-side permission and role helpers.
- `socket.ts`: Socket.IO client connecting to the Go `/events` namespace.
- `context/`, `utils/`, `browser-automation/`, `mcp-server.ts`: React context providers, typed utilities, and automation/MCP helpers.

---

## Shared Packages (`packages/`)

- `packages/types/` (`@orbito/types`): Shared TypeScript enums (`Role`, `UserStatus`, `TaskPriority`, etc.), domain entities, DTOs, and RBAC contracts.
- `packages/ui/` (`@orbito/ui`): Shared design tokens and reusable UI primitives.
- `packages/tsconfig/` (`@orbito/tsconfig`): Shared TypeScript compiler configurations.
- `packages/eslint-config/` (`@orbito/eslint-config`): Shared ESLint rule presets.

---

## Database, Docker, Scripts & Docs

- `prisma/`: `schema.prisma` (47 models across users, tenancy, projects, workflows, tasks, sprints, inbox, syncs, AI chat, sessions, and job outbox) and SQL `migrations/` — single source of truth for PostgreSQL schema.
- `docker/`: Dockerfiles (`Dockerfile.dev`, `Dockerfile.backend.prod`, `Dockerfile.frontend.prod`, `Dockerfile.prod`), `nginx/` reverse-proxy config, and container entrypoints.
- `scripts/`: `production-readiness.js` preflight checks and `staging-verify.mjs` staging verification harness.
- `docs/`: Architecture, CI/CD, database migrations, deployment, environment variables, operations, security, staging verification, and Go migration docs.
