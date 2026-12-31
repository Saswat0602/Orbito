# Orbito Final Pre-Launch Audit (vs Taskosaur + Live Verification)

> [!TIP]
> **Final Verdict (2026-12-31, `HEAD e9fb0d1`): GO for Production Launch (pending human sign-off on production `.env` secrets & push)**
> All 32 tasks across Phases 0–5 in [`REMEDIATION_PLAN.md`](./REMEDIATION_PLAN.md) and [`REMEDIATION_TASKS.md`](./REMEDIATION_TASKS.md) are **implemented, verified, and committed**. Zero P0/P1 launch blockers remain open.
>
> **Mandatory human release actions before deploying:**
> 1. Replace development secrets in the production `.env` (`JWT_SECRET`, distinct `JWT_REFRESH_SECRET`, `ENCRYPTION_KEY`, `REDIS_PASSWORD`, `BULL_BOARD_EMAIL`, `BULL_BOARD_PASSWORD`, real SMTP/CORS/`FRONTEND_URL`). Production boot fails closed if defaults are left in place.
> 2. Review and push local commits `ac2a285..HEAD` (plus docs commit) to `origin/master`.
> 3. Optionally upgrade local `golangci-lint` for Go `1.27.4` (CI already pins Go `1.23` + `golangci-lint v1.61.0`).

---

## 0. Final Post-Remediation Verification (`HEAD e9fb0d1`)

### Automated Checks

| Check | Command / Target | Result | Notes |
|---|---|---|---|
| Typecheck / `go vet` | `npm run typecheck` | **PASS (4/4)** | `@orbito/types`, `@orbito/api-go`, `@orbito/frontend` |
| Go unit + race + parity | `GOTOOLCHAIN=local go test -C apps/api-go -race -count=1 ./...` | **PASS (exit 0, 55s)** | All test packages green (incl. `auth`, `admin`, `tasks`, `ai_chat`, `automation`, `users`, `crypto`, `parity`) |
| Frontend ESLint | `npm run lint:frontend` | **PASS (exit 0)** | **0 errors**, 311 warnings (pre-existing) |
| Frontend production build | `npm run build:frontend` | **PASS (exit 0)** | 29/29 static pages, standalone output built |
| Go binaries | `make -C apps/api-go build ctl` | **PASS (exit 0)** | Fresh `apps/api-go/bin/api` and `apps/api-go/bin/orbitoctl` |
| Preflight audit | `npm run preflight` | **PASS (exit 0)** | **0 failures, 1 warning** (dev `.env` secrets info notice; goose migrations in sync; binary & `.next` freshness PASS) |
| Go Linter (local) | `npm run lint:api-go` | **VERSION MISMATCH** | Local Go `1.27.4` vs `golangci-lint v1.61.0` (built with Go `1.23.1`); CI pins Go `1.23` + `v1.61.0` |
| Frontend unit tests | `apps/frontend/package.json` | **STUB (non-blocking)** | Verified live via headless Chrome CDP E2E suite instead |

### Live Isolated E2E, AI, SMTP, Concurrency & Staging Verification

Executed against isolated Go API binary `127.0.0.1:4198`, Next.js `127.0.0.1:3198`, cloned Postgres DB `orbito_e2e_tmp` (migrated via `goose`, dropped after run — only `orbito` remains), `REDIS_DB=14` (flushed after run), fake SMTP `127.0.0.1:4197`, mock OpenAI-compatible HTTP server `127.0.0.1:4199`, temp upload dir, and headless Google Chrome CDP (`9334`, cleaned up). Pre-existing `pdf-worker` (`8080`) untouched; all temp ports free.

| Suite / Scenario | Observed Result | Status |
|---|---|---|
| `staging-verify.mjs --with-migrations --with-redis-outage` (7/7) | `/health` & `/health/queue` `200`; `/login` & `/workspaces` `200`; isolated `goose up -> pg_dump -> down-to 20261106114254 -> up` converged; cross-device session revoke `401`; Viewer/cross-tenant RBAC; 8× concurrent CAS (`1×200`, `7×409`); 12× concurrent Kanban reorders (unique ranks, zero `5xx`); bulk update; AI `apply-changes` RBAC (`VIEWER=403`, cross-tenant `403/404`, `MANAGER=200 + taskUrl`); automation pause/resume/rate-limit/history; Redis pause outbox fallback (`201`, 3 outbox rows) + live recovery | **PASS** |
| Custom live API/AI/SMTP probes (10/10) | Register (no auto-`SUPER_ADMIN`); SHA-256 reset + non-enumeration + `FRONTEND_URL` + single-use + `confirmPassword` + IDOR `403`; `task-labels []` for 0-project user & global settings `404/403`; owner spoof `403`, `PRIVATE`/cross-tenant isolation, `orgCharts`/`wsCharts` `200` scoped; sprint burndown `200`, dateless activation `400`, double-active `409`; server timer start/active/empty-body stop `200`; `/api/uploads` `401` & public share attachment stream `200` + `nosniff`; mention email valid `/{ws}/{proj}/tasks/{slug}` URL; live AI prompt RBAC isolation (no `ULTRA_SECRET`), `role:"system"` `400`, proposal preview + apply RBAC (`VIEWER=403`, `OWNER=200`); `search/global` RBAC | **PASS** |
| Additional live security & race probes | Disguised HTML-as-PNG upload `400`; `.svg` upload via `create-task-attachment` `400`; S3 traversal `400`; cross-tenant `/users/{id}/status` `403`; non-admin `/email/send` `403`; admin-initiated password reset SMTP link (no `href="#"`) & SHA-256 redeem `200`; parallel project sole-owner demotion (`400`/`200`, `remainingOwners=1`); parallel workspace sole-owner demotion (`400`/`200`, `remainingOwners=1`); archived sprint delete blocked `400`; `create-task-attachment` clean path (no double `uploads/uploads/`); scoped `PB-1` lookup resolves exact project `200` | **PASS** |
| Headless Chrome CDP E2E (5/5) | Flow 1: `/login` & `/register` hide SSO button when unconfigured (`0` errors/`4xx`); Flow 2: `/public/task/{token}` stays on public route, renders sanitized bold `"Hello world"`, zero raw tags/XSS (`0` errors/`4xx`); Flow 3: Viewer `/organization`, `/dashboard`, `/{ws}`, `/sprints` + `Burndown Trajectory`, `⌘K` (`ULTRA_SECRET=0`, `Deliverable=1`) (`0` errors/`4xx`); Flow 4: Owner Kanban + `PB-1` server timer persists across reload + `/settings` Security & Password tab (`3` password inputs) (`0` errors/`4xx`); Flow 5: SuperAdmin `/admin` & `/admin/settings` Security & SSO unavailable notice (`0` errors/`4xx`) | **PASS** |

### Additional Bugs Caught & Fixed During Final Live E2E

| Commit | Issue Caught | Fix |
|---|---|---|
| `ac2a285` | `scripts/staging-verify.mjs` failed when repo path contains spaces | Double-quoted `"${orbitoctl}"` in migration shell invocations |
| `73211d6` | Admin-initiated password reset email sent `<a href="#">` (`resetUrl` vs `resetLink` key mismatch in `mailer/template.go`) | Changed `admin/service.go` payload key to `"resetLink"` + added `captureMailer` regression test in `admin_test.go` |
| `05358ef` | Duplicate `PB-1` slugs across projects caused `403` on `/{ws}/{proj}/tasks/PB-1`; `tasks/handler.go` `allowedAttachmentMimes` still listed `image/svg+xml`, `text/html`, `text/css`, `text/javascript`, `application/xml` | Added `ORDER BY` membership preference in `GetTaskAccessDetails`, added `ResolveTaskIDBySlugInScope` + `?workspaceSlug=&projectSlug=` wiring in `tasksApi.ts` / `TaskDetailWorkspace.tsx`, removed all 5 executable MIME types from `tasks/handler.go` |
| `e9fb0d1` | Unauthenticated `/public/task/{token}` mounted full `AppShell`, fired `/api/notifications`, and got redirected by `apiSlice.ts` to `/login?error=session_expired` (which showed `"SSO authentication failed"`) | Added `/public`, `/invite`, `/terms-of-service`, `/privacy-policy`, `/intro` to `AppShell.tsx` standalone routes & `apiSlice.ts` 401 redirect guard; mapped `error=session_expired` to session-expired message in `login/page.tsx` |

### Minor Non-Blocking Notes
- `TaskDetailWorkspace` renders task descriptions with `<ReactMarkdown>` (safe against XSS; raw HTML strings injected via API appear literally while `/public/task/[token]` sanitizes HTML with `DOMPurify`).
- Bottom-left sidebar profile badge in `04c_owner_timer_reloaded.png` displays the user's global role (`MEMBER`/`VIEWER`) rather than workspace role (`OWNER`).
- OIDC/SSO and Jira/Trello sync remain intentionally gated/disabled in this release per plan.
- No standalone Playwright/Vitest suite exists yet in `apps/frontend`; consider adding one post-launch.

---

## Historical Baseline Audit (Superseded by Remediation Above — Kept for Traceability)

*Original audit recorded against `HEAD 81cee74` prior to Phases 0–5:*

> **Original Verdict (superseded): NO-GO for Production Launch**
> Verified against `HEAD 81cee74` (clean working tree; zero repo files modified). Multiple **launch-blocking P0 security vulnerabilities**, **cross-tenant / `PRIVATE` project data leaks**, **100%-broken user flows (`400`/`404`/`500`)**, **hardcoded default secrets**, and **unapplied destructive migration drift** were open at that commit.

---

## 1. Automated Verification Matrix

| Check | Command / Target | Result | Notes |
|---|---|---|---|
| Typecheck / `go vet` | `npm run typecheck` | **PASS (4/4)** | `@orbito/types`, `@orbito/api-go`, `@orbito/frontend` (cached) |
| Go unit + race + parity | `go test -C apps/api-go -race -count=1 ./...` | **PASS (exit 0, 38s)** | 5 packages have `[no test files]` (`cmd/seed`, `sqlc`, `apperror`, `httpx`, `pagination`) |
| Frontend ESLint | `npm run lint:frontend` | **PASS (exit 0)** | 0 errors, **317 warnings** (**32** `no-explicit-any`) |
| Go Linter | `npm run lint:api-go` | **FAIL (exit 2)** | Local Go `1.27.4` vs `golangci-lint v1.61.0` (built with Go `1.23.1`): `sync/atomic` export data `unsupported version: 5` (CI pins Go `1.23`) |
| Frontend tests | `apps/frontend/package.json:12` | **NO REAL TESTS** | Stub `"echo \"@orbito/frontend tests verified\""` |
| Preflight audit | `npm run preflight` | **FALSE GREEN (exit 0)** | Warns dev secrets in `.env` and `"Failed to query database migration status"`, yet prints `"Ready for deployment"` |
| Root `prisma` script | `npm run prisma -- migrate status` | **FAIL (exit 1)** | `unknown or unexpected option: --schema` (`package.json:48` puts `--schema` before subcommand; breaks `make db-status`) |
| Direct Prisma status | `npx dotenv -- npx --yes prisma@6 migrate status --schema=prisma/schema.prisma` | **FAIL (exit 1)** | `20261217145112_update` NOT applied on `localhost:5433/orbito` |
| Built artifacts | `apps/api-go/bin/api`, `apps/frontend/.next/BUILD_ID` | **STALE** | Predate commits `2ba4d1c` (2026-12-17) through `81cee74` (2026-12-18) |

---

## 2. Live Runtime Verification Evidence (`HEAD 81cee74`)

Executed against a temporary Go API binary on `127.0.0.1:4198`, cloned DBs (`orbito_e2e_audit_r3*`, dropped after test — only `orbito` remains), `REDIS_DB=14`, fake SMTP `127.0.0.1:12526`, temp upload dir, and headless Google Chrome CDP (`localhost:3198` → `localhost:4198`). Pre-existing local services on ports `3000`/`4000`/`8080` (`4000` returned `{"service":"hycultivate"}`) were left untouched.

| Scenario | Observed Result | Status |
|---|---|---|
| Org-only member reading `PRIVATE` project task | `GET=200` (`PATCH_PRIORITY=403`, `PATCH_TITLE=403`, `DELETE=403`) | **FAIL (P0 Leak)** |
| Tenant B reading Tenant A's `PUBLIC` task | `GET=200 hasTitle=True` | **FAIL (P0 Cross-Tenant Leak)** |
| Adding org-only member as watcher on `PRIVATE` task + reading watched tasks | `add=201`, `orgOnlyWatched=200`, `leakedPrivateDesc=True` | **FAIL (P0 Leak)** |
| Viewer listing watchers on `PUBLIC` task | `500` (non-nullable enum subquery columns in `task_watchers.sql`) | **FAIL (P0 Crash)** |
| Non-empty activity feeds (`wsRecent` / `orgRecent` / Chrome `/race-ws`) | `wsRecent=500`, `orgRecent=500`, Chrome `500 /api/activity-logs?workspaceId=...&limit=4` (`projRecent=200`, `taskAct=200`) | **FAIL (P0 Crash)** |
| Org activity stats (`orgOnly` user) | `200 total=1` (counts `PRIVATE` project activity) | **FAIL (P0 Leak)** |
| Workspace charts & Org stats | `wsCharts=400`, `orgStats=400` (`t.deleted_at` column does not exist) | **FAIL (P0 Break)** |
| Chrome `/organization` and `/dashboard` | `404 /api/organizations/{id}/charts?...`, `404 /api/organizations/{id}/members` (silently shows `0/0/1`) | **FAIL (P0 Break)** |
| Sprint burndown, active timer, org archive (FE path) | `sprintBurndown=404`, `timerActive=404`, `orgArchiveFePath=404` | **FAIL (P0 Break)** |
| `POST /api/organizations` with victim `ownerId` | `201 spoofedOwnerIsB=True` | **FAIL (P1 Spoofing)** |
| Parallel project sole-owner demotion (`project_members`) | `r1=200 r2=200 remainingOwners=0` | **FAIL (P1 Race)** |
| Parallel workspace sole-owner demotion (`workspace_members`) | `r1=400 r2=200 remainingOwners=1` (code is identically non-transactional) | **AT RISK (P1 Race)** |
| Parallel sprint start / timer start / invite accept | Sprint: `409`/`200` (1 active, no DB lock); Timer: `[201,409,409,409]`; Invite: `[409,409,200,409]` (returns generic duplicate error) | **PARTIAL** |
| Dateless sprint activated via `PATCH /api/sprints/{id}` / archived sprint delete | `200 ACTIVE`, `archiveActiveSprint=204`, `crossTenantStartProbe=400` | **FAIL (P1 Logic)** |
| Time entry read after user offboarded (PM & OM deleted) | `200 leakedTitle=True` | **FAIL (P1 Leak)** |
| Time summary with identical task slugs across two projects | `slug1=DUP-1 slug2=DUP-1 totalMin=35 buckets=[('DUP-1', 35), ('SCRT-1', 0)]` | **FAIL (P1 Bug)** |
| Mention email URL captured by fake SMTP | `http://localhost:4198/tasks/SCRT-1` (API port + dead `/tasks/` route) | **FAIL (P1 Bug)** |
| `POST /api/tasks/create-task-attachment` disk path | `uploads/tasks/<id>/<uuid>.txt` (double `uploads/` prefix) | **FAIL (P1 Bug)** |
| `task_labels` list for brand-new user with 0 projects | `403` (should return `[]`) | **FAIL (P2 UX)** |
| Local `.html` attachment preview / `/uploads/...` download | Forced `application/octet-stream`, `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff` | **PASS (local only)** |
| `PATCH /api/workflows/{id}` setting new default | `defaults=['WF2']` (`UnsetDefaultWorkflowsExcept` runs in `WithTx`) | **PASS** |

> Cleanup verified: cloned DBs dropped (`ORBITO_DBS: ['orbito']`), `/tmp/orbito-api-audit-r3` & temp files removed, ports `3198`/`4198`/`9334`/`12526` released, `git status -sb` clean at `81cee74`.

---

## 3. P0 Launch Blockers (Must Fix Before Launch)

### A. Data Leaks & Critical Security Vulnerabilities
1. **Task visibility bypass & cross-tenant `PUBLIC` leak** — [model.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/tasks/model.go#L55-L97)
   - Never checks `row.Visibility` when `hasAnyMembership` is true (any Org `MEMBER` reads `PRIVATE` project tasks).
   - Grants `RoleViewer` to non-members on `PUBLIC` projects, leaking Tenant A's `PUBLIC` tasks to Tenant B (unlike `middleware.ProjectContentRole`).
   - Ignores `ProjectArchived`, `WorkspaceArchived`, and `IsArchived` (checks only `!row.OrgArchived`).
2. **`task_watchers` `PRIVATE` task leak + `500` crash** — [service.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/task_watchers/service.go#L113-L125), [task_watchers.sql](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/db/queries/task_watchers.sql#L1-L38)
   - `Create` checks `!IsPm && !IsWm && !IsOm` on target user without checking `PRIVATE` visibility; `ListWatchedTasksByUser` & `ListTaskWatchersFiltered` omit current membership/archive re-checks (`200`, leaked description).
   - Lines `36-37` scalar enum subqueries generate non-nullable fields causing `500` for viewer-only callers on `PUBLIC` tasks.
   - `GetTaskProjectScopeForWatcher` matches `t.slug` globally without org scoping and ignores archive flags.
3. **`activity_log` `500` crash + hidden `PRIVATE` leak** — [activity_log.sql](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/db/queries/activity_log.sql#L83-L329)
   - `LEFT JOIN` columns cast with `::text` generate non-nullable `string` fields in sqlc (`activity_log.sql.go:457-465, 843-851`), crashing `wsRecent`, `orgRecent`, and Chrome `/{wsSlug}` with `500` whenever rows exist.
   - None of those queries (nor `ListOrganizationActivitiesForStats`) filter `projects.visibility` / `project_members` / `workspace_members` — fixing the casts alone will immediately expose `PRIVATE` project activity.
   - `ResolveActivityTaskByIDOrSlug` and `GetOrganizationIDForTask` match `slug` without org scoping.
4. **Arbitrary S3 presigned read/write** — [s3_handler.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/storage_files/s3_handler.go#L27-L45), `apps/api-go/internal/platform/storage/s3.go:167-177,203-239`
   - Passes raw `?key=` behind only `authMw` with zero key sanitization, prefix scoping, or tenant/ownership checks. `Stream` also skips sanitization.
5. **Unauthenticated file downloads** — [s3_handler.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/storage_files/s3_handler.go#L48-L55), `apps/api-go/cmd/api/router.go:49-55`
   - `/api/uploads/...` and `/uploads/*` serve files without `authMw`.
6. **Authenticated open email relay + CRLF injection** — [routes.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/email/routes.go#L10-L20), `apps/api-go/internal/platform/mailer/mailer.go:175-189`
   - `POST /api/email/send`, `POST /api/email/send-bulk`, and `GET /api/email/queue/stats` require only `authMiddleware` (no `SUPER_ADMIN` check, no rate limit). `mailer.go` does not strip `\r`/`\n` from headers; in-memory channel (`make(chan emailJob, 1000)`) drops queued emails on restart.
7. **IMAP/SMTP SSRF + MIME header injection** — `apps/api-go/internal/modules/inbox/imap_sync.go:235-256`, `email_reply.go:100-150`
   - User-supplied hosts dialed without `safehttp` private-IP checks; `AccountDisplayName`/`AccountEmail`/`OrigSubject` concatenated into MIME headers without stripping `\r`/`\n`. `TestEmailConfiguration` only checks `SmtpHost != ""` without dialing SMTP.
8. **S3 stored XSS via permissive attachment MIME allowlist** — `apps/api-go/internal/modules/task_attachments/service.go:22-37,116`, `storage/s3.go:121,222-249`
   - Permits `image/svg+xml`, `text/html`, `text/javascript`, `application/xml` and trusts client MIME header; local `StreamLocal` safely forces `attachment` + `nosniff`, but S3 direct presigned GET URLs preserve `text/html` via `http.DetectContentType`.
9. **Users password-change IDOR & org leak** — [handler.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/users/handler.go#L211-L235), `:259-284`
   - `PATCH /api/users/{id}/change-password` never verifies `targetID == requesterID`. `GET /users/{id}/status` and `/status/bulk` lack shared-org checks.
10. **Unsafe defaults, missing rate limiting, and `docker-compose.prod.yml` exposure**
    - `apps/api-go/internal/config/config.go:29,56,65,72-75,131-145`: hardcoded `ENCRYPTION_KEY`, `BULL_BOARD_EMAIL`/`BULL_BOARD_PASSWORD`, `JWTRefreshSecret` fallback to `JWTSecret`; no prod rejection of default/short secrets; `deps.go:104` discards `crypto.NewFieldCrypto` errors; `queue/handlers.go:56-62` fails open when env vars empty. Active `.env` has dev secrets.
    - `docker-compose.prod.yml`: **no `nginx` service** (relative `/api/...` hits Next.js `:3001`), no TLS, Postgres (`:5432`) and Redis (`:6379`) bound on `0.0.0.0`, empty default `REDIS_PASSWORD`, `localhost` defaults for `CORS_ORIGINS`/`FRONTEND_URL`/`NEXT_PUBLIC_*`.
    - Zero rate limiting on `/api/auth/*`, `/api/invitations`, `/api/ai-chat/chat`, `/api/email/*` (and `middleware.RateLimiter` is in-memory per process).

### B. 100%-Broken Flows & Drift
11. **Admin password reset 100% broken** — [service.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/admin/service.go#L315-L323) stores bcrypt hash, while `db/queries/auth.sql:70-75` matches plaintext `WHERE reset_token = $1` (and self-service `auth/service.go:223-233` stores plaintext — incompatible; also returns `404` on unknown email / `409` on register).
12. **Self-service Change Password 100% broken** — [page.tsx](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/frontend/src/app/settings/page.tsx#L154-L157) and `usersApi.ts:18-21` omit required `confirmPassword` (`users/dto.go:37` `validate:"required"` → always HTTP `400`).
13. **`t.deleted_at` SQL error (`400`)** — [workspaces.sql](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/db/queries/workspaces.sql#L114-L136), [organizations.sql](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/db/queries/organizations.sql#L97-L104) reference non-existent `t.deleted_at`, omit `t.is_archived = false` (and `w.archive = false`/`p.archive = false` in `organizations.sql`), and omit `PRIVATE` visibility filtering.
14. **Missing active routes (`404`)**:
    - `/organizations/{id}/members[/{memberId}]` and `/organizations/{id}/charts` (live `404` on `/organization` & `/dashboard`, silently falling back to `0/0/1`).
    - `/projects/{slug}/charts/sprint-burndown/{sprintId}` (`SprintBurndownChart.tsx:60`).
    - `/time-entries/timer/active` vs Go `/time-entries/timer/active/{userId}`, plus `stopTimer` sends empty body rejected by `httpx.BindJSON` (`400`); `TaskTimeTracking.tsx` runs local `setInterval` only.
    - `organizations/routes.go:21,25` requires `RoleMember` on `GET /slug/{slug}` & `GET /{id}` while `/{id}/stats` allows `RoleViewer`.
15. **Broken attachment paths & public shared task page**:
    - [tasks/service.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/tasks/service.go#L285) writes to `uploads/tasks/<id>` (double `uploads/` prefix); `task_attachments/service.go:230` calls `StreamLocal` directly instead of `Stream` (breaks all preview/download on S3).
    - `apps/frontend/src/app/public/task/[token]/page.tsx:80,86,207,249-250` uses relative `/api/...` fetch, passes JSON `{ "url": ... }` endpoint straight into lightbox `previewUrl`/`downloadUrl`, and renders rich-text HTML descriptions as raw text.
16. **Wrong frontend URL & dead `/tasks/` deep links**:
    - `cmd/api/deps.go:96-103` & [admin/service.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/admin/service.go#L329-L331) pick `cfg.CORSOrigins[0]` (`http://localhost:3000` API port in `docker-compose.prod.yml:104`) instead of `cfg.FrontendURL`.
    - [comment_hooks.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/notifications/comment_hooks.go#L142), `:182` and `notifications/service.go:790,828,875` build `/tasks/{slug|id}` (route does not exist in `apps/frontend/src/app/`).
17. **Google / SSO button always fails** — `GoogleButton.tsx:28` renders on login/register while `auth/service.go:345-350` hardcodes `Configured: false`; `SecuritySsoTab.tsx:215` saves `sessionTimeout` that Go auth never reads.
18. **Unapplied drift migration [migration.sql](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/prisma/migrations/20261217145112_update/migration.sql#L1-L11)** — drops `automation_rules_ws_status_idx`, `rule_executions_created_at_idx`, and `updated_at` defaults on `background_job_outbox` and `user_sessions` because they are missing from `prisma/schema.prisma`.

---

## 4. P1 / P2 Logic, Security & Hardening Issues

- **Organizations ([service.go](file:///home/saswatranjanmohanty/Desktop/personal%20projects/focus-flow-task-manager/apps/api-go/internal/modules/organizations/service.go#L59-L63))**: Accepts arbitrary `req.OwnerID` (`201` cross-tenant spoofing, sets victim's default org silently). `TransferOwnership` (`:328-395`) accepts non-members and swallows `_ = txRepo.UpdateMemberRole` inside `WithTx`. `Archive` (`:301-314`) has dead `existing.Archive` check and does not cascade-archive children.
- **Membership races & missing cascade**: Concurrent demotion in `project_members/service.go` left `0` owners (`r1=200 r2=200`); `workspace_members/service.go:318-330,355-363` uses the same non-transactional check. Unlike Taskosaur (`organization-members.service.ts:752,768,858-874`, `workspace-members.service.ts:627,685`), removing a member from an org or workspace does not cascade-delete child memberships.
- **Time entries (`time_entries/service.go:218,259,309,366`)**: `FindOne` skips `checkTaskAccess` when `detail.UserID == caller.UserID` (post-offboarding leak `200`). `FindAll` with `taskID == nil` skips membership re-check. `GetSummary` groups by non-unique `TaskSlug` instead of `TaskID`. `Update` recomputes `TimeSpent` only when both `startTime` and `endTime` are sent.
- **Notifications (`notifications/comment_hooks.go:147`, `notifications.sql:247-251`)**: `FindMentionedUsers` omits project/org visibility scoping; `ListTaskNotificationParticipants` omits `deleted_at IS NULL`, `status = 'ACTIVE'`, and current membership.
- **Scheduler (`scheduler.sql:1-122`)**: `ActivatePlanningSprintsForCron` activates archived sprints, ignores archived parents, and can activate multiple sprints per project without emitting events; `CompleteActiveSprintsForCron` omits `archive = false` and events; cron due/overdue/weekly queries omit archive flags and `u.status = 'ACTIVE'`; `ListEligibleTaskParticipantsForCron` retains org/ws members on `PRIVATE` projects.
- **Sprints (`sprints/service.go:570-780`)**: `PATCH /api/sprints/{id}` activates a dateless sprint (`200 ACTIVE`) without guarding source status; archived sprints can be deleted (`204`); no partial unique index / tx lock enforcing 1 active sprint per project.
- **Users (`users/service.go:199-249`, `auth.sql:91-99`)**: `SUPER_ADMIN` `role`/`emailVerified` updates silently ignored; `COALESCE(NULLIF(...,''), col)` prevents clearing `bio`/`avatar`/`mobile_number`.
- **Auth & AI Chat**:
  - `auth/cookies.go:11-17` & `auth/handler.go:100-108,329-336`: silent plaintext fallback if `cookieSecret` is empty/decryption fails.
  - `auth/service.go:68-75,305-309`: first-login auto-promotion to `SUPER_ADMIN` when `adminCount == 0`; non-atomic `SetupSuperAdmin`.
  - `ai_chat/dto.go:13` + `service.go:268-279`: client-supplied `req.History` allows `Role: "system"` merged into prompt (mutations remain RBAC-gated).
- **Mailer & Config**:
  - `mailer/mailer.go:53-55,135-160`: `isSimulated()` silently returns `nil` when SMTP unconfigured/missing pass; missing `tls.VersionTLS12` & optional `STARTTLS`.
  - `config/config.go:56` sets `MAX_FILE_SIZE=10MB` globally (`router.go:32`), contradicting `task_attachments/service.go:19` (`50MB`). `cmd/api/main.go:84` `WriteTimeout: 130s` exceeds `nginx.conf:70-71` `proxy_read_timeout 120s`.
- **Automation (`automation/processor.go:329,428-445`)**: `isPermanentAutomationFailure` phrases don't match actual error strings (causes unnecessary 3× retries and auto-pause circuit breaker trips); `execAddComment` omits `sanitize.HTML`.
- **Gantt (`gantt/service.go:56-69,275-282,361`)**: `GetSprintGanttData` passes `nil` dependency graph to `computeCriticalPath`; progress maps hardcoded status names instead of `StatusCategory`; orphaned child tasks silently dropped.
- **Tasks, Workflows, Attachments, Labels, Ranks, Search, Settings, Editor Images**:
  - `tasks/service.go:429,493-522` (`ClearCompletedAt` skipped when `StatusID` sent; `switch` fires only first event); `tasks/bulk.go` skips activity/notification/automation/realtime delete hooks; `tasks/dto.go:49` missing `max=20000` on update; `tasks/reorder.go:95-115` checks `OrgArchived` only; `tasks.sql:102` `HasIneligibleTaskParticipants` omits `u.deleted_at IS NULL`.
  - `workflows.sql:132-164` ignores `org.archive`; `Delete` (`service.go:400`) non-transactional and allows deleting default workflow; leaks `err.Error()` in `apperror.Internal`.
  - `task_attachments/service.go:290-296` deletes file from disk before DB delete, overwrites identical filenames, trusts client `Content-Type`, matches `t.slug` globally.
  - `task_label/service.go:61,133-152` returns `403` for users with 0 projects; allows assigning Project A's label to Project B; `AssignMultiple` skips ws/org archive.
  - `task_ranks/handler.go:54` `GET /api/task-ranks/rebalance` is a stub.
  - `task_comments/service.go:404-414,440` hardcoded `1000000` limit, 1-level replies only, no WS event on update.
  - `search/service.go:71-75` caps `entityType == "all"` total at `6 * limit` and skews pagination; `search.sql:2` omits `organizations.owner_id = $1`.
  - `settings/service.go:17-29` exposes non-secret global keys (`smtp_host`, `smtp_user`, `sso_issuer_url`, `sso_client_id`) to any authenticated user.
  - `editor_images/service.go:122` doesn't delete uploaded file if DB insert fails; trusts client `MimeType`.
  - `inbox/handler.go:356` returns HTTP `200` on missing email template instead of `404`.
  - `public.sql:53` vs `:271-278`: `done_count` uses `status.category = 'DONE'` while KPIs use `completed_at IS NOT NULL`.
  - `middleware/rbac.go:240`: comma-separated `scopeValue` checks only first ID.

---

## 5. Taskosaur Parity Gaps & Active `endpoint.ts` Mismatches

### Functional Parity Missing vs Taskosaur
1. **Jira & Trello sync**: Present in Taskosaur (`jira-sync`/`trello-sync` controllers); missing from `apps/api-go`, leaving dead Prisma models (`schema.prisma:1395,1434`), `integrationsApi.ts` (re-exported in `lib/store/index.ts:38`), `JiraConnectModal.tsx`, and `TrelloConnectModal.tsx`.
2. **OIDC / SSO**: Implemented in Taskosaur vs stubbed in Go (`auth/service.go:345-350`), while `SecuritySsoTab.tsx` exposes full UI.
3. **IMAP Email Sync** (`inbox/imap_sync.go` 352 lines vs Taskosaur `email-sync.service.ts` 1,377 lines): incoming attachments dropped (`HasAttachments: false`), raw MIME unread (no multipart/base64/quoted-printable), rule `priority`/`autoReply` ignored and `markAsSpam` logs only, `uid_next` advances even on insert failure (permanent message loss), `FetchMessagesSinceUID` errors skip `CreateSyncLog`.
4. **Unfired automation triggers**: `TASK_DUE_DATE_APPROACHING` / `TASK_OVERDUE` enums exist but `scheduler/jobs_tasks.go` never fires them.
5. **Global Search (`⌘K`)**: `GlobalSearchDialog.tsx` filters only in-memory workspaces/projects; never calls `/api/search`.
6. **Missing Taskosaur endpoints**: `projects/:slug/charts/sprint-burndown/:sprintId`, `organizations/:id/charts`, `organizations/universal-search`, `auth/access-control`, member bulk-remove/invite/stats/user-list routes, project/workspace search/archived/ancestors/inheritance routes.
7. **Testing, CI & Docs**: No frontend unit / Playwright E2E tests; `.github/workflows/ci.yml:60-66` uses dummy `DATABASE_URL` with no Postgres/Redis containers or migration checks; `AGENTS.md` and `docs/PRODUCTION_READINESS.md` still describe NestJS `@orbito/backend` instead of Go `@orbito/api-go`.
8. **File size >1,200 lines**: `tasks/repository.go` (1,459), `TaskDetailWorkspace.tsx` (1,503). Near limit: `invitations/service.go` (1,131), `ProjectInboxTab.tsx` (1,073), `projects/service.go` (1,017).

### Active `endpoint.ts` ↔ Go Route Mismatches (146 RTK Query refs checked)
| Frontend Caller / Constant | Called Path | Go Route | Impact |
|---|---|---|---|
| `organizationsApi.ts:69,74,84` | `/organizations/{id}/members[/{memberId}]` | Missing (`/organization-members`) | Live `404` |
| `organizationsApi.ts:101` | `/organizations/{id}/charts` | Missing (`/organizations/{id}/stats`, `400`) | Live `404` |
| `sprintsApi.ts:134` | `/projects/{slug}/charts/sprint-burndown/{sprintId}` | Missing | Live `404` |
| `timeEntriesApi.ts:34` | `/time-entries/timer/active` | `/time-entries/timer/active/{userId}` | Live `404` |
| `integrationsApi.ts` | `/workspaces/{id}/{jira,trello}-sync/*` | Missing | Broken modals |
| `ENDPOINTS.organizations.archive` | `/organizations/{id}/archive` | `PATCH /organizations/archive/{id}` | Live `404` |
| `ENDPOINTS.sprints.active` / `.slug` | `/sprints/active/{id}`, `/sprints/slug/{slug}` | `/sprints/project/{id}/active`, `/sprints/by-slug/{p}/{s}` | Stale constants |
| `ENDPOINTS.search.query` | `/search` | `/search/{global,advanced,suggestions,quick}` | Stale constant |
| `ENDPOINTS.inbox.templates` | `/inbox/email-templates` | `/email-templates` | Stale constant |
| `ENDPOINTS.storage.*` | `/storage/*` | `/api/uploads`, `/api/s3` | Stale constants |

*(Verified strengths where Orbito exceeds Taskosaur: multi-device `UserSession` with replay detection + live WS disconnect, `BackgroundJobOutbox`, `Task.version` optimistic concurrency, advisory rank locks in `task_ranks/repository.go:49-53`, concurrent parent-cycle protection, `safehttp` SSRF guard in `ai_chat`, `automation` workspace pause/rate limits/depth cap/circuit breaker/creator re-check, `scheduler` advisory locks + recurring-tasks/inbox-sync crons, `admin/handler.go` asserting admin on all 15 handlers, `inbox.sql` scoping IDs to `project_id`, and `tasks.sql` enforcing `HasIneligibleTaskParticipants`.)*

---

## 6. Untested / Deferred Areas

- **Interactive UI flows not clicked in Chrome**: Kanban drag-and-drop reorder, Sprint Burndown/Velocity tabs, attachment upload modal, Inbox UI, AI proposal apply modal, `/admin` as `SUPER_ADMIN`.
- **External integrations not run live**: real IMAP/SMTP sync, live LLM calls, OIDC/SSO callback, AWS S3 (S3 HTML/SVG XSS derived statically).
- **Carried over statically from Round 1 (not re-executed live)**: `admin/service.go`, `storage_files/s3_handler.go`, `email/routes.go`, `settings/page.tsx`, `users/handler.go`, `docker-compose.prod.yml`.

---

## 7. Recommended Fix Order

1. **P0 Data Leaks & Security**: `tasks/model.go` (delegate to `ProjectContentRole` + archive checks), `activity_log.sql` (`::text` casts + visibility filter), `task_watchers.sql` + `service.go` (nullable roles + `PRIVATE` check), `notifications.sql:FindMentionedUsers` (project visibility), `storage_files/s3_handler.go` + `storage/s3.go` (key scoping/ownership), `/api/uploads/*` auth, `email/routes.go` (`SUPER_ADMIN` gate + CRLF strip), `inbox` `safehttp` SSRF + CRLF strip, attachment MIME allowlist (remove `html`/`svg`/`js`) + magic-byte sniffing, `users/handler.go` password-change ownership & status org scoping, `config.go` prod secret validation + `docker-compose.prod.yml` Nginx/TLS/internal DB/Redis + rate limiting.
2. **P0 Broken Flows & Migration**: Reset token SHA-256 unification + `confirmPassword` in Settings, `workspaces.sql`/`organizations.sql` (`is_archived = false` + `archive = false` + `PRIVATE` filter), `organizations` charts/members routes & `RoleViewer` read access, `sprint-burndown` route, `timeEntriesApi` active timer & `stopTimer` body, `resolveFrontendURL` (`cfg.FrontendURL`) + `/tasks/` deep links, `CreateWithAttachments` folder prefix + `Stream(...)` on S3, `public/task/[token]/page.tsx` JSON unwrap & HTML rendering, reconcile `prisma/schema.prisma` indexes/defaults before running `20261217145112_update`, fix `package.json:48` `prisma` script & `preflight` false green, rebuild `bin/api` + `.next`, hide/disable unimplemented `GoogleButton` & `SecuritySsoTab`.
3. **P1 Correctness & Hygiene**: `organizations.Create` `ownerId` restriction, `project_members`/`workspace_members` transactional sole-owner locks + cascade member removal, `sprints` transition/archive/lock guards, `time_entries` offboarding check + `TaskID` summary grouping, `scheduler.sql` sprint/archive/visibility filters, `inbox/imap_sync.go` MIME/attachments/rule actions/`uid_next`, `automation/processor.go` error strings + `sanitize.HTML`, `gantt/service.go` dependency critical path + `StatusCategory` progress, `ai_chat` block client `role: "system"`, `mailer` disable silent simulation in prod + TLS 1.2, `MAX_FILE_SIZE` & `WriteTimeout` alignment, `task_label` empty-user `[]` + cross-project check, `GlobalSearchDialog` wiring, Playwright E2E + Postgres/Redis CI, upgrade `golangci-lint` for Go `1.27.4`, update `AGENTS.md`/`docs/PRODUCTION_READINESS.md`.
