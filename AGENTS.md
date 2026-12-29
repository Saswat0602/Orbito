# AGENTS.md — Orbito Platform Architecture & Engineering Contract

> **Master Engineering & Operational Guidelines for Autonomous Agents and Engineers.**  
> Platform: **Orbito** (Enterprise Task, Project & Work Management System)  
> Monorepo: `@orbito/platform` powered by Turborepo  

---

## 1. System Overview & Technology Stack

Orbito is a multi-tenant, enterprise-grade project and work management platform engineered with modern full-stack TypeScript:
- **Frontend App (`apps/frontend/`)**: Next.js 16.5 App Router, React 19, Tailwind CSS v4, Lucide Icons, Redux Toolkit Query, Radix UI.
- **Backend API (`apps/api-go/`)**: Go 1.23+ (CI pins Go `1.23` with `golangci-lint v1.61.0`), Chi router, `pgx/v5`, `sqlc`, embedded `pressly/goose/v3` SQL migrations, PostgreSQL 16, Redis 7, `asynq` background queue + Postgres outbox.
- **Shared Packages (`packages/`)**:
  - `@orbito/types`: Shared enums, domain entities, DTOs, and RBAC contracts.
  - `@orbito/ui`: Shared design tokens and primitive UI elements.
- **Runtime Ports & Infrastructure**:
  - Frontend Web Server: `http://localhost:3001`
  - Backend REST API: `http://localhost:3000/api`
  - PostgreSQL Database: `localhost:5433` (Database: `orbito`)
  - Redis Cache & Queue: `localhost:6379`

---

## 2. Monorepo Structure & Directory Map

### 2.1 Frontend Architecture (`apps/frontend/src`)

- **`components/layout/`**: Application shell and top-level navigation.
  - `AppShell.tsx`: Global responsive wrapper combining Sidebar, Navbar, and `<main>` viewport.
  - `Navbar.tsx`: Sticky 52px top header featuring breadcrumbs (`Workspace / Project` or `Administration / Subpage`), global search shortcut (`⌘K`), role-gated `+ Invite` button, `NotificationPopover`, and `ThemeToggle`.
  - `Sidebar.tsx`: Collapsible navigation adjusting dynamically based on active project selection.
  - `WorkspaceProjectSwitcher.tsx`: Dual-scope selector allowing switching between Workspaces, specific Projects, or "All Projects (Overview)".
  - `NotificationPopover.tsx`: Popover showing real-time notifications, unread count badge, mark-all-read, and deep-link routing.
  - `GlobalSearchDialog.tsx`: Fast command palette (`⌘K`) for jumping to projects, tasks, members, and admin tools.
  - `ThemeToggle.tsx`: Dark/light mode switcher with subtle zinc borders and 4px radii.
- **`components/modals/`**: Controlled overlays and dialogues.
  - `InviteMemberModal.tsx`: Email invitation modal with role picker (`MEMBER`, `MANAGER`, `VIEWER`), expiration toggle, and copyable invite link.
- **`components/ui/`**: Obsidian-themed design primitives built on Radix UI.
  - Primitives: `button.tsx`, `card.tsx`, `dialog.tsx`, `dropdown-menu.tsx`, `popover.tsx`, `command.tsx`, `tabs.tsx`, `badge.tsx`, `input.tsx`, `select.tsx`, `table.tsx`, `sonner.tsx`, etc.
  - Aesthetics: Deep Obsidian (`#09090b`), dark zinc panels (`#18181b`), subtle 1px borders (`border-zinc-800`), 4px-6px radii (`rounded-md` / `rounded-sm`). **Zero bloated squircles or cartoon badges**.
- **`components/providers/`**: Context and store wrappers.
  - `StoreProvider.tsx`: Mounts Redux Toolkit store.
  - `AuthProvider.tsx`: Syncs authentication status, validates active cookies, and redirects expired sessions to `/login`.
- **`lib/`**: Frontend core logic and state.
  - **`lib/store/`**: Redux store setup (`index.ts`, `hooks.ts`).
    - `api/apiSlice.ts`: Core RTK Query slice with `async-mutex` synchronized token refresh on 401 errors.
    - Slices: `authApi.ts`, `workspacesApi.ts`, `projectsApi.ts`, `tasksApi.ts`, `sprintsApi.ts`, `notificationsApi.ts`, `invitationsApi.ts`, `adminApi.ts`, `organizationsApi.ts`, `timeEntriesApi.ts`.
  - **`lib/hooks/`**: Reusable custom hooks.
    - `useAuthRbac.ts`: Provides user identity, role booleans (`isSuperAdmin`, `isOwner`, `isManager`, `isMember`, `isViewer`), and capability checks.
  - **`lib/api/`**: Network endpoints contract.
    - `endpoint.ts`: Defines `API_BASE_URL` (`http://localhost:3000/api`) and route map `ENDPOINTS`.
- **`app/`**: Next.js App Router hierarchy.
  - `/[workspaceSlug]/page.tsx`: Workspace dashboard and project grid.
  - `/[workspaceSlug]/[projectSlug]/tasks/page.tsx`: Kanban board and list view.
  - `/[workspaceSlug]/[projectSlug]/sprints/page.tsx`: Sprint planning and active backlog.
  - `/[workspaceSlug]/members/page.tsx`: Workspace member directory and permissions.
  - `/admin/`: System admin dashboard, users table, organizations, settings, and queue monitor.
  - `/login/`, `/register/`, `/forgot-password/`: Authentication flows.

---

### 2.2 Backend Architecture (`apps/api-go`)

- **`cmd/`**:
  - `api/`: HTTP server, WebSocket gateway, background queue workers, cron scheduler.
  - `orbitoctl/`: CLI utility including embedded `goose` database migrations (`db migrate status|up|down|down-to|baseline`).
  - `seed/`: Idempotent development seed runner.
- **`db/`**:
  - `migrations/`: Authoritative embedded `pressly/goose/v3` SQL migrations (`.sql`).
  - `queries/`: Authoritative `sqlc` query files.
  - `sqlc.yaml`: Generates type-safe Go accessors into `internal/platform/database/sqlc/`.
- **`internal/modules/`**: Domain feature modules (each with `routes.go`, `handler.go`, `service.go`, `repository.go`, `dto.go`, and `*_test.go`).
  - `auth`, `users`, `organizations`, `organization_members`, `workspaces`, `workspace_members`, `projects`, `project_members`
  - `tasks`, `task_comments`, `task_statuses`, `task_watchers`, `task_attachments`, `task_dependencies`, `task_ranks`, `task_label`, `labels`, `workflows`, `sprints`, `gantt`, `time_entries`
  - `notifications`, `invitations`, `activity_log`, `inbox`, `automation`, `scheduler`, `ai_chat`, `search`, `settings`, `admin`, `email`, `public`, `storage_files`, `editor_images`, `health`
- **`internal/middleware/`**: JWT authentication, `RequireOrgRole`/`RequireWorkspaceRole`/`RequireProjectRole`, `ProjectContentRole` visibility helpers, rate limiting, security headers, CORS.
- **`internal/platform/`**: Database pool (`pgx/v5`), `sqlc` generated package, `crypto` (AES-256-GCM + SHA-256), `mailer` (TLS 1.2+), `queue` (`asynq` + Postgres outbox), `safehttp` (SSRF guard), `storage` (S3 / local disk with key sanitization).
- **`internal/config/`**: Fail-closed environment validation (production secrets, CORS, upload limits, SMTP, Redis, DB).

---

## 3. Core Architectural & Anti-Hallucination Rules

### Rule 1: Zero-Hallucination Protocol
- **Never speculate imports or APIs**: Always verify that a module or package exists in `package.json` or the workspace file tree before importing.
- **Chesterton's Fence**: Never delete or replace existing backend routes, middleware, or frontend state logic without understanding why it exists.
- **Type Safety**: Strictly zero `any`. Use `unknown` with type narrowing, generics, or schemas from `@orbito/types`.

### Rule 2: Strict Layer Separation
- **No Database Logic in UI**: Never execute database queries, Prisma calls, or raw fetch requests inside React components. All network requests must flow through RTK Query slices in `frontend/src/lib/store/api/`.
- **No Database Logic in Controllers**: Controllers handle only HTTP parsing, parameter validation (`ParseUUIDPipe`), and delegate immediately to domain Services.
- **No Dumping-Ground Files**: Do not create generic `utils.ts`, `helpers.ts`, or `common.ts` catch-all files. Co-locate utilities within their specific feature domain.

### Rule 3: Design & UI/UX Standards
- **Obsidian Monochrome**: Surfaces use `#09090b` (background), `zinc-900` (cards), and `zinc-800` (1px borders).
- **Geometric Precision**: All radii are 4px (`rounded-md` / `rounded-sm`). Avoid large rounded pills (`rounded-full` is restricted to avatars and indicator dots).
- **Context-Aware Navigation**: When viewing workspace overviews, project scope is cleared. When inside a project, navigation focuses strictly on project boards and sprints.

### Rule 4: Role-Based Access Control (RBAC)
- All privileged routes must be protected on backend:
  ```typescript
  @UseGuards(JwtAuthGuard, RolesGuard)
  @Roles(Role.SUPER_ADMIN, Role.OWNER)
  ```
- All privileged actions in UI must be checked via `useAuthRbac()`:
  - `SUPER_ADMIN`: Root console `/admin/*`.
  - `OWNER` / `MANAGER`: Workspace settings, member invites, sprint starting/closing.
  - `VIEWER`: Read-only. Must never see active edit or delete triggers.

---

## 4. Common Commands & Runbooks

- **Build Backend**: `npm run build:api-go && npm run ctl --workspace=@orbito/api-go`
- **Build Frontend**: `npm run build:frontend`
- **Database Migrations (`goose`)**:
  - Status: `npm run db:status`
  - Deploy pending: `npm run db:migrate:deploy`
  - Roll back one: `npm run db:migrate:down`
  - Existing DB baseline: `npm run db:migrate:baseline`
- **Regenerate `sqlc`**: `sqlc generate -f apps/api-go/db/sqlc.yaml`
- **Run Go Tests**: `go test -C apps/api-go -race -count=1 ./...`
- **Note on local `golangci-lint`**: CI pins Go `1.23` with `golangci-lint v1.61.0`. If running a newer local Go toolchain (e.g., `1.27.x`), use `GOTOOLCHAIN=local go vet ./...` locally or upgrade `golangci-lint`.
- **Start Dev Environment**:
  - Backend: `npm run dev:api-go` (port 3000)
  - Frontend: `npm run dev:frontend` (port 3001)

---

## 5. Workspace Skills Catalog (`.agents/skills/`)

Autonomous agents operating on Orbito must reference the dedicated runbooks in `.agents/skills/` for specialized workflows:

1. **`orbito-auth-and-rbac`** (`.agents/skills/orbito-auth-and-rbac/SKILL.md`):
   Dual-token JWT & httpOnly cookie session management, OIDC/SSO flow, rate limiting, and RBAC matrix enforcement.
2. **`orbito-reusable-components`** (`.agents/skills/orbito-reusable-components/SKILL.md`):
   Radix UI primitives, Obsidian monochrome design tokens (`#09090b`), 4px radii constraint, and idle/loading/empty/error state composition.
3. **`orbito-custom-hooks`** (`.agents/skills/orbito-custom-hooks/SKILL.md`):
   Extracting reusable stateful logic into `frontend/src/lib/hooks/` with strict return contracts, lifecycle hygiene, and zero `any`.
4. **`orbito-rtk-query-data-flow`** (`.agents/skills/orbito-rtk-query-data-flow/SKILL.md`):
   API endpoint injection into `apiSlice`, cache tag invalidation (`providesTags`/`invalidatesTags`), defensive `transformResponse`, and optimistic updates.
5. **`orbito-clean-code-standards`** (`.agents/skills/orbito-clean-code-standards/SKILL.md`):
   Anti-hallucination protocols, file size limits (max 1,200 lines, 75 lines/function), zero `any`, and strict layer separation.
6. **`orbito-fullstack-architecture`** (`.agents/skills/orbito-fullstack-architecture/SKILL.md`):
   End-to-end fullstack orchestration connecting Next.js App Router views, modals, RTK Query endpoints, NestJS services, and Prisma models.


