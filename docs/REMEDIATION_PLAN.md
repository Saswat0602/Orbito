# Remediation Plan: Goose + `sqlc` Migration Switch & Pre-Launch Audit Fixes

## Overview

This plan sequences the remaining work to take Orbito (`HEAD 94089e4`) from **NO-GO** in [PRE_LAUNCH_AUDIT_REPORT.md](PRE_LAUNCH_AUDIT_REPORT.md) to a verified production launch. It starts by replacing Prisma Migrate (which has zero runtime usage and already suffers from schema drift and broken NestJS wiring) with Go-native **`goose` + `sqlc`**, then fixes every P0 security/leak/crash blocker, repairs P0 broken user flows and frontend↔Go route contracts, resolves P1 correctness/concurrency/AI/scheduler bugs, and concludes with regression tests, CI Postgres/Redis + migration checks, live AI/Chrome verification, and a rebuilt release candidate.

> **Task List Location:** Detailed tasks, acceptance criteria, verification commands, dependencies, and checkpoints live in [REMEDIATION_TASKS.md](REMEDIATION_TASKS.md). (Stored in `docs/` rather than recreating `tasks/`, which was intentionally removed in `94089e4`.)

---

## Architecture Decisions

1. **Go-native SQL migrations via `pressly/goose/v3` + `sqlc` (remove Prisma):**
   - Neither `apps/api-go/` nor `apps/frontend/src/` imports `@prisma/client` at runtime.
   - Only 5 valid migrations exist (`20261106114254_init_the_orbit` through `20261210150000_automation_controls`), plus the bad drift migration `20261217145112_update` (dropped in Task 1 — we keep `automation_rules_ws_status_idx`, `rule_executions_created_at_idx`, and both `updated_at` defaults).
   - Embed migrations directly inside `apps/api-go/db/migrations/` using `//go:embed` and expose `orbitoctl db migrate [up|down|status|version|create]` in the existing `apps/api-go/cmd/orbitoctl/` CLI so production containers need zero Node/Prisma CLI tooling.
   - Point `apps/api-go/db/sqlc.yaml` directly at `apps/api-go/db/migrations/` (removing manual per-file migration lists only after confirming `sqlc` directory parsing with `-- +goose Up`/`Down`).
   - Add an explicit Postgres partial unique index enforcing at most one `ACTIVE` non-archived sprint per project (`WHERE status = 'ACTIVE' AND archive = false`), which Prisma could not cleanly model.
2. **Baseline strategy for existing databases:**
   - Fresh DBs run all migrations `up` from scratch.
   - Existing DBs (`localhost:5433/orbito`, staging) already have the 5 migrations in `_prisma_migrations`; provide a documented one-time baseline command (`goose` version rows inserted or `up-to` after verifying schema) so `init_the_orbit` is never re-executed on a populated DB.
3. **Strict single-source RBAC & visibility rules:**
   - Reuse `middleware.ProjectContentRole` everywhere (tasks, watchers, activity logs, notifications, stats/charts, scheduler) so `PRIVATE` project isolation and cross-tenant `PUBLIC` isolation never diverge again.
   - Enforce `is_archived = false` (tasks) and `archive = false` (projects/workspaces/orgs) consistently across reads, writes, summaries, and crons.
4. **Fail-closed security posture in production:**
   - Reject default/short secrets, empty `BULL_BOARD_PASSWORD`, missing `SMTP` config (no silent `isSimulated()`), and unauthenticated storage/email routes when `NODE_ENV=production`.
   - Unify password reset tokens on SHA-256 hashes (fixing admin resets and removing plaintext tokens).
5. **Commit cadence:**
   - One focused, verified commit per completed task (matching project preference).

---

## Dependency Graph

```mermaid
flowchart TD
    P0["Phase 0: Goose + sqlc Switch (Tasks 1-5)"]
    P1["Phase 1: P0 Data Leaks & RBAC (Tasks 6-10)"]
    P2["Phase 2: P0 Upload, Email, SSRF, Secrets & Docker (Tasks 11-16)"]
    P3["Phase 3: P0 Broken Flows & FE/Go Contracts (Tasks 17-22)"]
    P4["Phase 4: P1 Correctness, Concurrency, AI & Scheduler (Tasks 23-28)"]
    P5["Phase 5: Tests, CI, Live AI + Chrome E2E & Sign-off (Tasks 29-32)"]

    P0 --> P1
    P0 --> P2
    P1 --> P3
    P2 --> P3
    P0 --> P4
    P1 --> P4
    P3 --> P5
    P4 --> P5
```

- **Must be sequential:** Tasks 1 → 2 → 3 → 4 → 5 (migration schema/tooling foundation). Tasks 11 → 12 (storage auth/scoping before upload MIME/path fixes). Task 29–32 after functional changes land.
- **Safe to parallelize after Checkpoint 0:**
  - Backend leak fixes (Tasks 6, 7, 8, 9, 10) touch distinct modules (note: each edits its own `*.sql`, so regenerate `sqlc` sequentially if run together).
  - Security hardening (Tasks 13, 14, 15, 16) are mostly independent once Task 5 completes.
  - Frontend fixes (Task 18, Task 22) can run alongside independent Go tasks once API contracts in Tasks 19–21 are agreed.

---

## Ordered Task Index

### Phase 0 — Go-Native Migrations (`goose` + `sqlc`, Remove Prisma)
- [x] **Task 1**: Add `goose/v3` embedded runner in `orbitoctl` and convert the 5 valid SQL migrations (dropping `20261217145112_update`)
- [x] **Task 2**: Point `sqlc.yaml` to `apps/api-go/db/migrations/` and verify zero-diff codegen + fresh/baseline DB flow
- [x] **Task 3**: Add partial unique index migration for single `ACTIVE` sprint per project
- [x] **Task 4**: Rewire `package.json`, `apps/api-go/Makefile`, `.github/workflows/preview.yml`, and verification scripts to `goose`
- [x] **Task 5**: Rewire `docker-compose.prod.yml` / Dockerfiles / `docs/DATABASE_MIGRATIONS.md` and remove obsolete Prisma files/deps
- [x] **Checkpoint 0**: Migration cutover verified (fresh DB up→down→up, existing DB baseline, `sqlc generate`, Go build/tests)

### Phase 1 — P0 Data Leaks & Multi-Tenant RBAC
- [x] **Task 6**: Fix `tasks/model.go` `evaluateTaskAccess` (`ProjectContentRole` + archive checks) and `tasks.sql` deleted-user filter
- [x] **Task 7**: Fix `task_watchers` nullable enum roles (`500`), archive/org-slug scoping, and `PRIVATE` visibility leaks
- [x] **Task 8**: Fix `activity_log.sql` nullable `LEFT JOIN` scans (`500`) and add `PRIVATE` visibility filtering to feeds/stats
- [x] **Task 9**: Fix `notifications` mention/participant scoping and `time_entries` offboarding access + `TaskID` summary grouping
- [x] **Task 10**: Fix `users` password-change IDOR, status org leak, `SUPER_ADMIN` update fields, and nullable profile clearing
- [x] **Checkpoint 1**: All P0 cross-tenant / `PRIVATE` leak and `500` crash checks pass

### Phase 2 — P0 Storage, Email, SSRF, Secrets & Deployment Hardening
- [x] **Task 11**: Lock down S3 presign/stream key scoping and authenticate `/api/uploads/*` + `/uploads/*`
- [x] **Task 12**: Harden attachment MIME allowlist + magic-byte sniffing, fix `CreateWithAttachments` path, switch `StreamLocal` → `Stream`
- [x] **Task 13**: Gate `/api/email/*` to `SUPER_ADMIN` + strip CRLF in `mailer.go` + enforce TLS 1.2 & no silent prod simulation
- [x] **Task 14**: Add `safehttp` SSRF guard & CRLF stripping to `inbox` IMAP/SMTP + real SMTP check + `404` on missing template
- [x] **Task 15**: Fail-closed prod config validation (`config.go`, `deps.go`, `queue`), align `MAX_FILE_SIZE`/`WriteTimeout`, add rate limiting
- [x] **Task 16**: Harden `docker-compose.prod.yml` (Nginx/TLS, internal DB/Redis, required secrets) and fix `preflight` false green
- [x] **Checkpoint 2**: Security hardening checks pass with zero unauthenticated/open-relay/SSRF/default-secret paths

### Phase 3 — P0 Broken Flows & Frontend↔Go Contract Alignment
- [x] **Task 17**: Unify password reset tokens on SHA-256, remove user enumeration, drop plaintext cookie fallback, lock `SetupSuperAdmin`
- [x] **Task 18**: Fix `/settings` Change Password (`confirmPassword` in `settings/page.tsx` + `usersApi.ts`)
- [x] **Task 19**: Fix `workspaces.sql`/`organizations.sql` (`t.deleted_at` → `is_archived`), org `RoleViewer` read access, org charts/members routes & `endpoint.ts`
- [x] **Task 20**: Add `sprint-burndown` API route, fix `timeEntriesApi` active timer & empty-body `stopTimer`, wire `TaskTimeTracking.tsx`
- [x] **Task 21**: Fix `resolveFrontendURL`, all 5 `/tasks/` deep links, and `public/task/[token]/page.tsx` (URL, JSON unwrap, HTML description)
- [x] **Task 22**: Gate/remove unimplemented Taskosaur UI (`GoogleButton`, `SecuritySsoTab`, dead `Jira`/`Trello` sync assets)
- [x] **Checkpoint 3**: Every broken `400`/`404`/`500` flow verified fixed end-to-end

### Phase 4 — P1 Correctness, Concurrency, Scheduler, AI & Automation
- [x] **Task 23**: Fix `organizations.Create` `ownerId` spoofing, `TransferOwnership`, `Archive` cascade, and transactional sole-owner locks + cascade member deletion
- [x] **Task 24**: Fix `sprints/service.go` transition/archive/lock guards and `scheduler.sql` archive/visibility/single-active-sprint cron queries
- [x] **Task 25**: Fix `tasks` (`ClearCompletedAt`, multi-event emit, bulk hooks, `max=20000`, reorder archive), `workflows`, `task_label`, and `task_comments`
- [x] **Task 26**: Fix `inbox/imap_sync.go` MIME/attachments, rule actions, `uid_next` advancement, and sync error logging
- [x] **Task 27**: Harden `ai_chat` (block client `role: "system"`, fallback labels) and `automation/processor.go` (error strings, `sanitize.HTML`, due/overdue triggers)
- [x] **Task 28**: Fix `gantt` sprint critical path & `StatusCategory`, `search` pagination/`owner_id`, `settings` global keys, `public.sql`, and wire `GlobalSearchDialog`
- [x] **Checkpoint 4**: All P1 logic, race, AI, scheduler, and parity bugs resolved

### Phase 5 — Tests, CI, Live AI + Chrome E2E & Release Sign-Off
- [x] **Task 29**: Add targeted Go unit/integration regression tests for P0/P1 fixes (incl. AI & automation)
- [x] **Task 30**: Add Postgres + Redis + `goose` checks to CI, rebuild `bin/api` & `.next`, update `AGENTS.md` / `PRODUCTION_DEPLOYMENT.md`
- [x] **Task 31**: Run live AI verification (mock OpenAI-compatible server + RBAC proposal/automation checks) and interactive Chrome smoke suite
- [x] **Task 32**: Run full isolated-port security/RBAC/concurrency suite, `staging:verify`, `preflight`, and update `PRE_LAUNCH_AUDIT_REPORT.md`
- [x] **Checkpoint 5 (Launch Gate)**: Zero open P0s, CI & live tests green, ready for production release (pending human prod `.env` secret rotation & push)

---

## Risks and Mitigations

| Risk | Impact | Mitigation |
| :--- | :--- | :--- |
| Running `goose up` on an already-populated DB re-runs `init_the_orbit` | High | Task 2 includes an explicit one-time baseline SQL/command for `_prisma_migrations` → `goose_db_version`, tested on a cloned copy of `orbito` first (never touch the primary DB until verified). |
| `sqlc` parses `-- +goose Down` statements as schema mutations | Med | Test `sqlc generate` in Task 2 and diff `apps/api-go/internal/platform/database/sqlc/` expecting zero unintended diff. |
| Authenticating `/api/uploads/*` breaks public shared task attachments | High | In Task 11 + Task 21, issue short-lived signed download URLs (or proxy via `/api/public/tasks/{token}/attachments/{id}/file`) for shared tasks before enforcing auth on `/api/uploads/*`. |
| Local Go `1.27.4` vs `golangci-lint v1.61.0` fails `lint:api-go` | Low | Pin/document matching toolchain version (upgrade `golangci-lint` or run with Go `1.23` in CI — tracked in Task 30). |
| Rebuilding `.next` invalidates a running `next dev` server | Low | Restart dev server or test production build on an isolated port (`3198`). |
| Removing `integrationsApi.ts` / Jira/Trello Prisma tables unintentionally destroys future work | Med | Confirm Open Question #1 before deleting tables; hiding UI/modals leaves tables safe if desired. |

---

## Open Questions (Confirm Before Starting Affected Tasks)

1. **Unimplemented Taskosaur features (`jira-sync`, `trello-sync`, OIDC/SSO):** For launch, should Task 22 **hide `GoogleButton`/`SecuritySsoTab` and remove dead Jira/Trello modals & `integrationsApi.ts`** (keeping DB tables untouched), or drop the unused DB tables too?
2. **Public shared task file downloads (Task 11):** Prefer **short-lived HMAC-signed URLs** returned by `/api/public/tasks/{token}/attachments/{id}`, or **streaming bytes directly** from that public endpoint while requiring session cookie auth on `/api/uploads/*`?
3. **Production `email` queue durability (Task 13):** Is gating `/api/email/*` to `SUPER_ADMIN` + CRLF stripping enough for launch, or should Task 13 also move the in-memory channel (`make(chan emailJob, 1000)`) onto the existing `BackgroundJobOutbox` / `asynq` queue?
4. **File size limit (Task 15):** Should global upload limit align to **10 MB** or **50 MB** (`task_attachments/service.go:19` currently says `50MB`, `config.go:56` says `10MB`)?
5. **Local `orbito` DB baseline:** Confirm we should leave your primary `localhost:5433/orbito` DB untouched until Task 2 passes cleanly on a cloned DB, then baseline `goose_db_version` on `orbito`?

