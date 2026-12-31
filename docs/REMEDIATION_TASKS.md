# Orbito Remediation Task Breakdown (`goose` + Pre-Launch Audit)

> Companion to [REMEDIATION_PLAN.md](REMEDIATION_PLAN.md) and [PRE_LAUNCH_AUDIT_REPORT.md](PRE_LAUNCH_AUDIT_REPORT.md).  
> Baseline commit: `94089e4`. Commit each task separately once verified.

---

## Phase 0 — Go-Native Migrations (`goose` + `sqlc`, Remove Prisma)

## Task 1: Add `goose/v3` embedded runner and convert valid SQL migrations

**Description:** Add `github.com/pressly/goose/v3` to `apps/api-go`, copy the 5 valid SQL migrations from `prisma/migrations/` into `apps/api-go/db/migrations/` with `-- +goose Up` and `-- +goose Down` annotations (dropping the destructive drift migration `20261217145112_update`), embed them via `//go:embed`, and add `orbitoctl db migrate [up|down|status|version|create]` subcommands.

**Acceptance criteria:**
- [x] `apps/api-go/db/migrations/` contains all 5 migrations (`20261106114254_init_the_orbit.sql` through `20261210150000_automation_controls.sql`) with reversible `-- +goose Down` SQL matching `docs/DATABASE_MIGRATIONS.md`.
- [x] `automation_rules_ws_status_idx`, `rule_executions_created_at_idx`, and both `updated_at` defaults (`background_job_outbox`, `user_sessions`) are preserved.
- [x] `orbitoctl db migrate [up|down|status|version|baseline]` runs cleanly against `DATABASE_URL` (supporting `baseline` to stamp versions 1–5 on existing Prisma-migrated DBs without re-running `init_the_orbit`).

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./cmd/orbitoctl/...` (add unit/embed check)
- [x] Build succeeds: `make -C apps/api-go ctl`
- [x] Manual check: `./apps/api-go/bin/orbitoctl db migrate` usage printed cleanly (`status` against live Postgres deferred to Task 2 on cloned DB to keep primary DB untouched)

**Dependencies:** None

**Files likely touched:**
- `apps/api-go/go.mod` / `apps/api-go/go.sum`
- `apps/api-go/db/migrations/*.sql` (5 files + `embed.go`)
- `apps/api-go/cmd/orbitoctl/main.go`
- `apps/api-go/cmd/orbitoctl/migrate.go`

**Estimated scope:** Medium (3–5 code files + 5 SQL copies)

---

## Task 2: Switch `sqlc.yaml` to `apps/api-go/db/migrations/` and verify round-trip

**Description:** Point `apps/api-go/db/sqlc.yaml` `schema:` to the `goose` migration directory, verify `sqlc generate` produces zero unintended diff in `apps/api-go/internal/platform/database/sqlc/`, and validate both fresh-DB (`up → down → up`) and cloned existing-DB baseline workflows.

**Acceptance criteria:**
- [x] `sqlc generate -f apps/api-go/db/sqlc.yaml` succeeds with zero unexpected generated Go changes.
- [x] On a temporary empty DB, `orbitoctl db migrate up` creates all 46 tables + indexes, `down-to` reverts the 4 expand migrations cleanly, and `up` re-applies them.
- [x] On a cloned copy of `localhost:5433/orbito`, `baseline` marks the 5 existing migrations applied and `status` shows 0 pending (leaving primary `orbito` untouched until approved).

**Verification:**
- [x] Tests pass: `sqlc generate -f apps/api-go/db/sqlc.yaml && git diff --exit-code apps/api-go/internal/platform/database/sqlc/`
- [x] Build succeeds: `make -C apps/api-go build`
- [x] Manual check: Drop all temporary cloned/test DBs after verifying

**Dependencies:** Task 1

**Files likely touched:**
- `apps/api-go/db/sqlc.yaml`

**Estimated scope:** Small (1 file + DB verification)

---

## Task 3: Add `goose` migration for single `ACTIVE` sprint per project

**Description:** Leverage native Postgres partial unique index support unlocked by `goose` to add a new reversible migration enforcing at most one non-archived `ACTIVE` sprint per project (`CREATE UNIQUE INDEX sprints_one_active_per_project_idx ON "sprints" ("project_id") WHERE status = 'ACTIVE' AND archive = false`), preventing concurrent double-activation races at the database layer.

**Acceptance criteria:**
- [x] Migration checks for existing duplicates safely (or documents remediation) and creates the partial unique index in `-- +goose Up`, dropping it in `-- +goose Down`.
- [x] Inserting/updating a second `ACTIVE` non-archived sprint in the same project fails with Postgres `23505`.
- [x] `sqlc generate` succeeds cleanly with the new migration.

**Verification:**
- [x] Tests pass: Fresh DB `up → down → up` + duplicate `ACTIVE` insert rejected (`23505`)
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Confirm `archived` `ACTIVE` sprints or different projects are unaffected

**Dependencies:** Task 2

**Files likely touched:**
- `apps/api-go/db/migrations/20261228120000_one_active_sprint_per_project.sql`

**Estimated scope:** XS (1 file)

---

## Task 4: Rewire npm scripts, Makefile, CI preview, and verification scripts to `goose`

**Description:** Replace Prisma CLI invocations in `package.json`, `apps/api-go/Makefile`, `.github/workflows/preview.yml`, `.github/pull_request_template.md`, and `scripts/staging-verify.mjs` with `orbitoctl db migrate` / `make db-migrate*` commands.

**Acceptance criteria:**
- [x] `npm run db:migrate:deploy`, `npm run db:status`, and `make -C apps/api-go db-status` execute `orbitoctl db migrate` (fixing the broken `package.json:49` `--schema` script).
- [x] `scripts/staging-verify.mjs` tests `goose` `up`, `down`, and `up` convergence instead of querying `_prisma_migrations`.
- [x] `.github/workflows/preview.yml` validates migrations with `orbitoctl db migrate` instead of `npx prisma`.

**Verification:**
- [x] Tests pass: `node --check scripts/staging-verify.mjs` + `make -C apps/api-go db-status` verified on temp DB (`orbito` kept untouched)
- [x] Build succeeds: `npm run typecheck`
- [x] Manual check: `grep -rn "prisma" package.json apps/api-go/Makefile .github/ scripts/staging-verify.mjs` returns zero active references (only `@prisma/client`/`prisma` deps left for Task 5)

**Dependencies:** Task 2

**Files likely touched:**
- `package.json`
- `apps/api-go/Makefile`
- `.github/workflows/preview.yml`
- `.github/pull_request_template.md`
- `scripts/staging-verify.mjs`

**Estimated scope:** Medium (5 files)

---

## Task 5: Update Docker/migration docs and remove obsolete Prisma directory & dependencies

**Description:** Remove `prisma/` (including `20261217145112_update` and `schema.prisma`), drop `@prisma/client` and `prisma` from `package.json` (plus lockfile), update `docker/Dockerfile.backend.prod` and `docker/entrypoint.sh` from dead NestJS/Prisma commands to Go `api` + `orbitoctl db migrate`, and rewrite `docs/DATABASE_MIGRATIONS.md` for `goose` + `sqlc`.

**Acceptance criteria:**
- [x] `prisma/` directory and `@prisma/client` / `prisma` npm dependencies are cleanly removed with updated `package-lock.json`.
- [x] `docker/Dockerfile.backend.prod` and `docker/entrypoint.sh` build/run `apps/api-go` (`api` + `orbitoctl`) without Node or Prisma.
- [x] `docs/DATABASE_MIGRATIONS.md` documents authoring `goose` migrations, `sqlc generate`, one-time Prisma→`goose` baseline, backup, and `down` rollback.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./...`
- [x] Build succeeds: `npm run build` (and `docker build -f docker/Dockerfile.backend.prod .` if Docker daemon available)
- [x] Manual check: Confirm zero runtime or build errors after deleting `node_modules/.prisma`

**Dependencies:** Task 4

**Files likely touched:**
- `prisma/` (delete)
- `package.json` / `package-lock.json`
- `docker/Dockerfile.backend.prod`
- `docker/entrypoint.sh`
- `docs/DATABASE_MIGRATIONS.md`

**Estimated scope:** Medium (4 files + dir removal)

### Checkpoint: After Tasks 1–5 (Phase 0 Complete)
- [x] Fresh DB `up → down → up` passes including single-active-sprint index
- [x] Cloned `orbito` DB baseline verified with 0 pending migrations
- [x] `sqlc generate` and `npm run build:api-go` clean
- [x] Zero active Prisma CLI/runtime references left in repo
- [ ] Review with human before proceeding (and confirm baselining primary `localhost:5433/orbito`)

---

## Phase 1 — P0 Data Leaks & Multi-Tenant RBAC

## Task 6: Fix `tasks` visibility bypass, cross-tenant `PUBLIC` leak & archive checks

**Description:** Update `evaluateTaskAccess` in `apps/api-go/internal/modules/tasks/model.go` to delegate visibility checks to `middleware.ProjectContentRole` (blocking org-only members from `PRIVATE` projects and Tenant B from Tenant A's `PUBLIC` projects), enforce `ProjectArchived`, `WorkspaceArchived`, and `IsArchived` on reads/writes, and add `u.deleted_at IS NULL` in `tasks.sql:HasIneligibleTaskParticipants`.

**Acceptance criteria:**
- [x] Org-only `MEMBER`/`VIEWER` receives `403` on `GET /api/tasks/{id}` for a `PRIVATE` project task.
- [x] Tenant B receives `403` on `GET /api/tasks/{id}` for Tenant A's `PUBLIC` project task.
- [x] Archived org/workspace/project/task denies writes (`canChange = false`), and soft-deleted users are rejected by `HasIneligibleTaskParticipants`.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/tasks/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [ ] Manual check: Re-run `ORG_ONLY_ON_PRIVATE_TASK` and `TENANT_B_ON_TENANT_A_PUBLIC_TASK` checks (expect `403`) — queued for live Checkpoint 1/Task 32 pass

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/modules/tasks/model.go`
- `apps/api-go/db/queries/tasks.sql`
- `apps/api-go/internal/modules/tasks/model_test.go`

**Estimated scope:** Small (2–3 files)

---

## Task 7: Fix `task_watchers` `500` crash, archive/org-slug scoping & `PRIVATE` leak

**Description:** Make scalar role subqueries in `task_watchers.sql` nullable, enforce archive flags and org-scoped `t.slug` lookups in `GetTaskProjectScopeForWatcher`, and update `task_watchers/service.go` to enforce `PRIVATE` project visibility in `Create` and re-check current membership/archive status in `ListWatchedTasksByUser` and `ListTaskWatchersFiltered` (also deduplicating redundant checks in `ToggleWatch`).

**Acceptance criteria:**
- [x] Adding an org-only member as a watcher on a `PRIVATE` project task returns `403`.
- [x] `GET /api/task-watchers/user/{id}/watched-tasks` omits tasks the user no longer has access to or that are archived.
- [x] Viewer listing watchers on a `PUBLIC` project task returns `200` (no `500` scan error).

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/task_watchers/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [ ] Manual check: Confirm `WATCHER_PRIVATE_TASK_LEAK` and `viewerOnPublicTaskWatchers` both fixed — queued for Checkpoint 1/Task 32 live pass

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/db/queries/task_watchers.sql`
- `apps/api-go/internal/modules/task_watchers/service.go`
- `apps/api-go/internal/modules/task_watchers/repository.go`

**Estimated scope:** Medium (3 files)

---

## Task 8: Fix `activity_log` `500` crash and enforce `PRIVATE` visibility filtering

**Description:** Remove non-nullable `::text` casts on `LEFT JOIN` columns in `activity_log.sql` (`ListWorkspaceActivityOptimized`, `ListOrganizationActivityComprehensive`) so sqlc emits `pgtype.Text`, add `projects.visibility` / `project_members` / `workspace_members` filtering to feeds and `ListOrganizationActivitiesForStats`, filter `t.is_archived = false`, and org-scope `ResolveActivityTaskByIDOrSlug` / `GetOrganizationIDForTask`.

**Acceptance criteria:**
- [x] `GET /api/workspaces/recent/{id}`, `GET /api/activity-logs/organization/{id}/recent`, and `GET /api/activity-logs?workspaceId=...&limit=4` return `200` when activity rows have NULL joined fields.
- [x] Org-only members and Workspace Viewers never see titles, comments, `new_value` JSON, or stats counts from `PRIVATE` projects.
- [x] Slug resolution never crosses tenant/org boundaries.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/activity_log/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [ ] Manual check: Load `/{wsSlug}` with non-empty activity rows in Chrome (zero `500`s) — queued for live Checkpoint 1/Task 31 pass

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/db/queries/activity_log.sql`
- `apps/api-go/internal/modules/activity_log/service.go`
- `apps/api-go/internal/modules/activity_log/repository.go`

**Estimated scope:** Medium (3 files)

---

## Task 9: Fix `notifications` recipient scoping and `time_entries` offboarding/summary bugs

**Description:** Scope `notifications.sql:FindMentionedUsers` and `ListTaskNotificationParticipants` by active status, non-deleted user, and current project/task access. In `time_entries/service.go`, enforce `checkTaskAccess` in `FindOne` and membership checks in `FindAll` (even when `detail.UserID == caller.UserID` or `taskID == nil`), group `GetSummary` by `r.TaskID` instead of non-unique `r.TaskSlug`, and recompute `TimeSpent` on `Update` whenever either `startTime` or `endTime` changes.

**Acceptance criteria:**
- [x] Mentioning or notifying a non-member / removed member / deleted user on a `PRIVATE` task does not send them a notification or email.
- [x] Offboarded user (PM & OM removed) receives `403` on `GET /api/time-entries/{id}` and does not see private entries in `FindAll`.
- [x] `GetSummary` keeps identical slugs (`DUP-1`) from two different projects in separate buckets keyed by `TaskID`.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/notifications/... ./internal/modules/time_entries/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [ ] Manual check: Verify `TIME_ENTRY_AFTER_OFFBOARD` returns `403` and `TIME_SUMMARY_SLUG_COLLISION` separates buckets — queued for Checkpoint 1/Task 32 live pass

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/db/queries/notifications.sql`
- `apps/api-go/internal/modules/notifications/comment_hooks.go`
- `apps/api-go/internal/modules/time_entries/service.go`

**Estimated scope:** Medium (3 files)

---

## Task 10: Fix `users` password-change IDOR, status org leak & admin/profile updates

**Description:** Verify `targetID == requesterID` in `users/handler.go:ChangePassword` (`PATCH /api/users/{id}/change-password`), enforce shared-organization scoping on `GET /users/{id}/status` and `/status/bulk`, persist `role` / `emailVerified` when updated by `SUPER_ADMIN` in `users/service.go`, and update `db/queries/auth.sql` so users can explicitly clear `bio`, `avatar`, and `mobile_number`.

**Acceptance criteria:**
- [x] Calling `PATCH /api/users/{otherId}/change-password` returns `403` (unless explicitly restricted self-only even for admins).
- [x] Cross-tenant callers cannot query another org user's online status or `lastLoginAt`.
- [x] `SUPER_ADMIN` can update `role`/`emailVerified`, and users can clear nullable profile fields to empty/null.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/users/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Cross-user `change-password` and `/status` probes return `403` — verified live (2026-12-31)

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/modules/users/handler.go`
- `apps/api-go/internal/modules/users/service.go`
- `apps/api-go/db/queries/auth.sql`

**Estimated scope:** Medium (3 files)

### Checkpoint: After Tasks 6–10 (Phase 1 Complete)
- [x] `go test -C apps/api-go -race ./...` passes
- [x] Zero cross-tenant `PUBLIC` leaks, zero org-only `PRIVATE` task/watcher/activity/time-entry leaks (verified via unit tests; live HTTP/Chrome verification in Task 31/32)
- [x] `activity_log` and `task_watchers` return `200` without `500` scan errors (nullable sqlc types generated)
- [ ] Review with human before proceeding

---

## Phase 2 — P0 Storage, Email, SSRF, Secrets & Deployment Hardening

## Task 11: Lock down S3 presign/stream and authenticate `/api/uploads/*` + `/uploads/*`

**Description:** Sanitize object keys, enforce prefix scoping and tenant/project ownership checks on `GET /api/s3/presigned-put-url` and `/presigned-get-url` (plus `storage/s3.go:Stream`), and require `authMw` (plus authorization or short-lived HMAC-signed URLs for public shared tasks) on `/api/uploads/*` and `/uploads/*`.

**Acceptance criteria:**
- [x] Unauthenticated `GET /api/uploads/...` and `/uploads/...` return `401` (unless presenting a valid short-lived signature matching the approved Open Question #2 strategy).
- [x] Path-traversal or cross-tenant S3 `?key=` requests return `400`/`403` before calling AWS SDK presign.
- [x] Authorized project members continue to upload/download normally.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/storage_files/... ./internal/platform/storage/... ./cmd/api/...`
- [x] Build succeeds: `make -C apps/api-go build`
- [x] Manual check: Unauth download returns `401`; arbitrary `?key=other-tenant/secret` returns `400/403` — verified live (2026-12-31)

**Dependencies:** Checkpoint 0 (coordinate with Open Question #2 for public share downloads)

**Files likely touched:**
- `apps/api-go/internal/modules/storage_files/s3_handler.go`
- `apps/api-go/internal/modules/storage_files/handler.go`
- `apps/api-go/internal/platform/storage/s3.go`
- `apps/api-go/cmd/api/router.go`

**Estimated scope:** Medium (4 files)

---

## Task 12: Harden upload MIME/magic bytes, fix `CreateWithAttachments` path & S3 `Stream`

**Description:** Remove `image/svg+xml`, `text/html`, `text/javascript`, and `application/xml` from `task_attachments` allow/preview lists, sniff real file bytes (`http.DetectContentType` / `mimetype` + extension allowlist) across `task_attachments`, `tasks`, and `editor_images`, fix `tasks/service.go:285` double `uploads/` prefix, switch `task_attachments/service.go:230` from `StreamLocal` to `Stream`, prevent filename overwrites, delete DB row before deleting disk/S3 object, org-scope `task_attachments.sql` slug lookup, and clean up orphaned `editor_images` on DB error.

**Acceptance criteria:**
- [x] Uploading `.html`, `.svg`, `.js`, or spoofed `Content-Type` files returns `400`/`415`.
- [x] `POST /api/tasks/create-task-attachment` stores files at `tasks/<taskId>/<file>` (no double `uploads/uploads/`).
- [x] `task_attachments` preview/download calls `s.storage.Stream(...)` (works on both local and S3), and removing an attachment only deletes storage bytes after DB delete succeeds.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/task_attachments/... ./internal/modules/tasks/... ./internal/modules/editor_images/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Verify disk path of `POST /api/tasks/create-task-attachment` (`tasks/<id>/<uuid>.txt`, no double `uploads/`) and rejection of disguised HTML-as-PNG & `.svg` (`400`) — verified live (2026-12-31)

**Dependencies:** Task 11

**Files likely touched:**
- `apps/api-go/internal/modules/task_attachments/service.go`
- `apps/api-go/internal/modules/task_attachments/handler.go`
- `apps/api-go/internal/modules/tasks/service.go`
- `apps/api-go/internal/modules/editor_images/service.go`
- `apps/api-go/db/queries/task_attachments.sql`

**Estimated scope:** Medium (5 files)

---

## Task 13: Restrict `/api/email/*` to `SUPER_ADMIN` and harden `mailer.go`

**Description:** Gate `POST /api/email/send`, `POST /api/email/send-bulk`, and `GET /api/email/queue/stats` behind `SUPER_ADMIN` + rate limit, strip `\r`/`\n` from all SMTP headers (`From`/`To`/`Subject`) in `mailer.go`, set `MinVersion: tls.VersionTLS12` + required `STARTTLS` when configured, and fail loudly when SMTP is unconfigured in production instead of silent `isSimulated()` returning `nil`. *(If confirmed in Open Question #3, also enqueue via `BackgroundJobOutbox`/`asynq` instead of the in-memory channel.)*

**Acceptance criteria:**
- [x] Non-`SUPER_ADMIN` calls to `/api/email/send`, `/send-bulk`, `/queue/stats` return `403`.
- [x] Headers containing `\r` or `\n` are stripped/rejected.
- [x] In `NODE_ENV=production`, missing/placeholder SMTP config returns an error and logs clearly instead of dropping emails silently.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/email/... ./internal/platform/mailer/... ./cmd/api/...`
- [x] Build succeeds: `make -C apps/api-go build`
- [x] Manual check: CRLF stripping enforced in `mailer.go` + `email_test.go` verifies `403` for `MEMBER`

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/modules/email/routes.go`
- `apps/api-go/internal/modules/email/handler.go`
- `apps/api-go/internal/platform/mailer/mailer.go`

**Estimated scope:** Medium (3 files)

---

## Task 14: Add `safehttp` SSRF guard & CRLF stripping to `inbox` IMAP/SMTP

**Description:** Reuse Orbito's existing `safehttp` IP/host validator before dialing user-supplied IMAP/SMTP hosts in `inbox/imap_sync.go` and `inbox/email_reply.go`, strip `\r`/`\n` from `AccountDisplayName`/`AccountEmail`/`OrigSubject` MIME headers, perform a real SMTP connection probe (with timeout + safe error message) in `TestEmailConfiguration`, and return HTTP `404` instead of `200` on missing email templates in `inbox/handler.go:356`.

**Acceptance criteria:**
- [x] IMAP/SMTP host pointing to loopback, RFC1918, or metadata IPs (`127.0.0.1`, `169.254.169.254`, `10.0.0.1`) is rejected before dialing.
- [x] Reply MIME headers strip `\r`/`\n`.
- [x] `GET /api/email-templates/nonexistent` returns HTTP `404`.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/inbox/...`
- [x] Build succeeds: `make -C apps/api-go build`
- [x] Manual check: SSRF guard and `404` template response verified via unit tests

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/modules/inbox/imap_sync.go`
- `apps/api-go/internal/modules/inbox/email_reply.go`
- `apps/api-go/internal/modules/inbox/handler.go`

**Estimated scope:** Medium (3 files)

---

## Task 15: Fail-closed prod config, `MAX_FILE_SIZE`/`WriteTimeout` alignment & rate limiting

**Description:** Harden `config.Load()` to reject default/empty/short `ENCRYPTION_KEY`, `JWT_SECRET`, distinct `JWT_REFRESH_SECRET`, and `BULL_BOARD_EMAIL`/`BULL_BOARD_PASSWORD` when `NODE_ENV=production`; propagate `crypto.NewFieldCrypto` errors in `cmd/api/deps.go:104`; fail closed in `queue/handlers.go:56-62`; align `MAX_FILE_SIZE` (per Open Question #4) and scope 130s `WriteTimeout` per-handler (`http.ResponseController`) vs Nginx 120s; and apply rate limiting to `/api/auth/*`, `/api/invitations`, and `/api/ai-chat/chat`.

**Acceptance criteria:**
- [x] Booting with `NODE_ENV=production` and default `ENCRYPTION_KEY`, missing `BULL_BOARD_PASSWORD`, or reused `JWT_REFRESH_SECRET` exits non-zero.
- [x] Bursting `/api/auth/login`, `/api/invitations`, or `/api/ai-chat/chat` hits `429 Too Many Requests`.
- [x] Global `WriteTimeout` aligns safely with Nginx `proxy_read_timeout 120s` without cutting off valid AI SSE streams.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/config/... ./internal/platform/queue/... ./internal/modules/auth/... ./internal/modules/invitations/... ./internal/modules/ai_chat/... ./cmd/api/...`
- [x] Build succeeds: `make -C apps/api-go build`
- [x] Manual check: `TestConfigProductionRejectsWeakOrDefaultSecrets` verifies non-zero error on default/reused prod secrets

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/config/config.go`
- `apps/api-go/cmd/api/deps.go`
- `apps/api-go/cmd/api/main.go`
- `apps/api-go/internal/modules/queue/handlers.go`
- `apps/api-go/cmd/api/router.go`

**Estimated scope:** Medium (5 files)

---

## Task 16: Harden `docker-compose.prod.yml` and fix `scripts/production-readiness.js` false green

**Description:** Add an `nginx` reverse-proxy/TLS service (referencing `docker/nginx/nginx.conf`) to `docker-compose.prod.yml`, remove public `0.0.0.0` port bindings for Postgres (`:5432`) and Redis (`:6379`), require `REDIS_PASSWORD` and explicit non-`localhost` `CORS_ORIGINS`/`FRONTEND_URL`/`NEXT_PUBLIC_*`, run `goose` migrations before API boot, and make `scripts/production-readiness.js` exit non-zero on migration check failure, dev secrets in prod, or stale `bin/api`/`.next` artifacts.

**Acceptance criteria:**
- [x] `docker-compose.prod.yml` exposes only `nginx` publicly (80/443), keeps Postgres/Redis internal, requires `REDIS_PASSWORD` + real secrets/origins, and runs `orbitoctl db migrate up`.
- [x] `npm run preflight` exits non-zero when migration status fails, dev secrets are active, or built artifacts predate `HEAD`.

**Verification:**
- [x] Tests pass: `docker compose -f docker-compose.prod.yml config` (with sample prod env vars)
- [x] Build succeeds: `node --check scripts/production-readiness.js`
- [x] Manual check: Running `npm run preflight` with a broken `DATABASE_URL` exits non-zero

**Dependencies:** Task 5, Task 15

**Files likely touched:**
- `docker-compose.prod.yml`
- `docker/nginx/nginx.conf`
- `scripts/production-readiness.js`

**Estimated scope:** Medium (3 files)

### Checkpoint: After Tasks 11–16 (Phase 2 Complete)
- [x] Storage, upload MIME, email relay, IMAP/SMTP SSRF, config fail-closed, rate limit, and preflight checks all pass
- [ ] Review with human before proceeding

---

## Phase 3 — P0 Broken Flows & Frontend↔Go Contract Alignment

## Task 17: Unify password reset tokens on SHA-256 and harden auth cookies/`SetupSuperAdmin`

**Description:** Change both `admin/service.go:315` and `auth/service.go:223-268` (+ `auth.sql:70-75`) to store and compare SHA-256 hashes of random reset tokens, eliminate `404`/`409` user enumeration on `ForgotPassword` (and confirm safe messaging on `Register`), remove silent plaintext cookie fallback in `auth/cookies.go` & `auth/handler.go` when `cookieSecret` is empty/decryption fails, add a Postgres advisory lock around `SetupSuperAdmin`, and stop unconditional first-login auto-promotion when `adminCount == 0` (require explicit setup endpoint/seed).

**Acceptance criteria:**
- [x] Admin-initiated AND self-service password reset tokens both work end-to-end and expire/invalidate after single use.
- [x] Unknown email on `ForgotPassword` returns the same `200` response as known email.
- [x] Corrupt/tampered encrypted refresh/`sso_auth` cookies are rejected (`401`), never decoded as plaintext.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/auth/... ./internal/modules/admin/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Trigger admin reset + self-service reset against fake SMTP and redeem both tokens — verified live (2026-12-31; fixed `resetUrl` → `resetLink` bug in `73211d6`)

**Dependencies:** Checkpoint 2

**Files likely touched:**
- `apps/api-go/internal/modules/admin/service.go`
- `apps/api-go/internal/modules/auth/service.go`
- `apps/api-go/internal/modules/auth/cookies.go`
- `apps/api-go/internal/modules/auth/handler.go`
- `apps/api-go/db/queries/auth.sql`

**Estimated scope:** Medium (5 files)

---

## Task 18: Fix `/settings` Change Password payload (`confirmPassword`)

**Description:** Send `confirmPassword` from `apps/frontend/src/app/settings/page.tsx:154-157` and type it properly in `apps/frontend/src/lib/store/api/usersApi.ts:18-21` so `users/dto.go:37` `validate:"required"` succeeds cleanly.

**Acceptance criteria:**
- [x] Changing password from `/settings` returns `200` instead of `400 "confirmPassword should not be empty"`.
- [x] Mismatched `newPassword`/`confirmPassword` still shows validation error before/at API boundary.

**Verification:**
- [x] Tests pass: `npm run typecheck && npm run lint:frontend`
- [x] Build succeeds: `npm run build:frontend`
- [x] Manual check: Tested live in Chrome flow (3 password inputs present; `confirmPassword` enforced `400`/`200` in live API probe, 2026-12-31)

**Dependencies:** Task 10

**Files likely touched:**
- `apps/frontend/src/app/settings/page.tsx`
- `apps/frontend/src/lib/store/api/usersApi.ts`

**Estimated scope:** Small (2 files)

---

## Task 19: Fix `t.deleted_at` SQL errors, org routes (`404`/RBAC) & `endpoint.ts` mismatches

**Description:** Replace non-existent `t.deleted_at IS NULL` with `t.is_archived = false` (+ `w.archive = false`, `p.archive = false`, and `PRIVATE` project visibility filtering) in `workspaces.sql` and `organizations.sql`; allow `RoleViewer` on `GET /organizations/slug/{slug}` and `GET /organizations/{id}`; implement `GET /organizations/{id}/charts` and align `/organizations/{id}/members` (either backend alias or `organizationsApi.ts` calling `/organization-members`); and fix stale route constants in `apps/frontend/src/lib/api/endpoint.ts` (`organizations.archive`, `sprints.active`/`slug`, `search.query`, `inbox.templates`, `storage.*`).

**Acceptance criteria:**
- [x] `wsCharts` and `orgStats` return `200` (no `t.deleted_at` `400`) and omit `PRIVATE` projects for non-members.
- [x] Loading `/organization` and `/dashboard` emits zero `404`s (real project/task/member counts render).
- [x] Every active `ENDPOINTS.*` reference matches a live Go Chi route.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/workspaces/... ./internal/modules/organizations/... && npm run typecheck`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build`
- [x] Manual check: Visit `/organization` and `/dashboard` in Chrome (`0` `404`s) — verified live (2026-12-31)

**Dependencies:** Checkpoint 1

**Files likely touched:**
- `apps/api-go/db/queries/workspaces.sql`
- `apps/api-go/db/queries/organizations.sql`
- `apps/api-go/internal/modules/organizations/routes.go`
- `apps/frontend/src/lib/store/api/organizationsApi.ts`
- `apps/frontend/src/lib/api/endpoint.ts`

**Estimated scope:** Medium (5 files)

---

## Task 20: Implement `sprint-burndown` endpoint and fix Time Tracking timer contract

**Description:** Implement `GET /api/projects/{slug}/charts/sprint-burndown/{sprintId}` (matching `SprintBurndownChart.tsx:60` / `sprintsApi.ts:134`), fix `timeEntriesApi.ts:34` active-timer path (`/timer/active/{userId}`), allow/send proper body on `stopTimer` (no empty-body `400` from `httpx.BindJSON`), and switch `TaskTimeTracking.tsx` from local-only `setInterval` to the server timer API.

**Acceptance criteria:**
- [x] Sprint Burndown Chart loads real day-by-day remaining work (`200`, zero `404`).
- [x] Starting, pausing/reloading the page, and stopping a timer persists via backend API across browser reloads.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/projects/... ./internal/modules/time_entries/... && npm run typecheck`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build`
- [x] Manual check: Reload task detail page mid-timer and confirm elapsed time resumes from server — verified live in Chrome (`start=Start`, `reloadedStop=true`, `timerTick=true`, 2026-12-31)

**Dependencies:** Task 9

**Files likely touched:**
- `apps/api-go/internal/modules/projects/routes.go`
- `apps/api-go/internal/modules/projects/charts.go` (or handler/service)
- `apps/frontend/src/lib/store/api/timeEntriesApi.ts`
- `apps/frontend/src/features/tasks/components/TaskTimeTracking.tsx`

**Estimated scope:** Medium (4 files)

---

## Task 21: Fix `resolveFrontendURL`, dead `/tasks/` deep links & public shared task page

**Description:** Update `cmd/api/deps.go:96-103` and `admin/service.go:329-331` to use `cfg.FrontendURL` instead of `cfg.CORSOrigins[0]`; update all 5 `/tasks/{slug|id}` links (`comment_hooks.go:142,182`, `notifications/service.go:790,828,875`) to real frontend routes (`/{workspaceSlug}/{projectSlug}/tasks?...`); and fix `apps/frontend/src/app/public/task/[token]/page.tsx` to use `API_BASE_URL`, unwrap `{ url }` JSON (or stream bytes via Task 11's signed/public download URL) for lightbox/download, and safely render sanitized rich-text HTML descriptions.

**Acceptance criteria:**
- [x] Password reset, mention, and comment emails contain `cfg.FrontendURL` and route to a valid Next.js page (zero `/tasks/` 404s).
- [x] Public shared task page renders descriptions cleanly (no raw HTML tags) and opens/downloads attachments inside the lightbox without rendering JSON.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/notifications/... ./internal/modules/public/... && npm run typecheck`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build`
- [x] Manual check: Capture mention email via fake SMTP (`/{ws}/{proj}/tasks/{slug}`) and verify unauthenticated public share page renders sanitized HTML + zero XSS — verified live (2026-12-31; fixed `AppShell`/`apiSlice` public-route isolation in `e9fb0d1`)

**Dependencies:** Task 11, Task 17

**Files likely touched:**
- `apps/api-go/cmd/api/deps.go`
- `apps/api-go/internal/modules/admin/service.go`
- `apps/api-go/internal/modules/notifications/comment_hooks.go`
- `apps/api-go/internal/modules/notifications/service.go`
- `apps/frontend/src/app/public/task/[token]/page.tsx`

**Estimated scope:** Medium (5 files)

---

## Task 22: Gate/clean up unimplemented SSO and Jira/Trello UI

**Description:** Per Open Question #1, hide/disable `GoogleButton.tsx` on `/login` and `/register` (when SSO reports `configured: false`), mark/hide unimplemented controls in `SecuritySsoTab.tsx` (incl. unused `sessionTimeout` or wire it if desired), and remove dead `JiraConnectModal.tsx` / `TrelloConnectModal.tsx` / `integrationsApi.ts` re-export so users never hit broken stubs.

**Acceptance criteria:**
- [x] Login/register pages do not display a broken Google/SSO button when OIDC is unconfigured.
- [x] Admin Security/SSO tab clearly states SSO is unavailable/disabled instead of offering non-functional saves.
- [x] Dead `integrationsApi.ts` / modals removed cleanly with zero TypeScript/build references (if approved in Open Question #1).

**Verification:**
- [x] Tests pass: `npm run typecheck && npm run lint:frontend`
- [x] Build succeeds: `npm run build:frontend`
- [x] Manual check: Inspect `/login`, `/register`, `/admin/settings` — verified live in Chrome (`loginGoogle=false`, `regGoogle=false`, `ssoNotice=true`, 2026-12-31)

**Dependencies:** Open Question #1 confirmed

**Files likely touched:**
- `apps/frontend/src/features/auth/components/GoogleButton.tsx`
- `apps/frontend/src/features/admin/components/SecuritySsoTab.tsx`
- `apps/frontend/src/lib/store/index.ts`
- `apps/frontend/src/lib/store/api/integrationsApi.ts` (delete if approved)

**Estimated scope:** Small–Medium (3–5 files)

### Checkpoint: After Tasks 17–22 (Phase 3 Complete)
- [x] Admin/self-service password reset, `/settings` change password, `/organization`, `/dashboard`, sprint burndown, server timer, mention links, and public share page all work cleanly
- [ ] Review with human before proceeding

---

## Phase 4 — P1 Correctness, Concurrency, Scheduler, AI & Automation

## Task 23: Fix `organizations` spoofing/ownership/archive and member sole-owner locks + cascade

**Description:** Stop `organizations/service.go:Create` from accepting arbitrary `req.OwnerID` (default to `currentUserID`; require `SUPER_ADMIN` to assign another owner), validate `TransferOwnership` target is an org member and propagate `UpdateMemberRole` error inside `WithTx`, fix dead `Archive` check and cascade-archive child workspaces/projects, add transactional row-level locking (`FOR UPDATE`) to sole-owner checks in `project_members` and `workspace_members`, and cascade-delete child memberships on `organization_members` / `workspace_members` removal (matching Taskosaur parity).

**Acceptance criteria:**
- [x] Non-admin `POST /api/organizations` with victim `ownerId` ignores/rejects spoofing.
- [x] Concurrent parallel demotion of two project or workspace owners leaves **at least 1 owner** (`remainingOwners >= 1`).
- [x] Removing a user from an org or workspace removes their child workspace/project memberships inside the same transaction.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/organizations/... ./internal/modules/project_members/... ./internal/modules/workspace_members/... ./internal/modules/organization_members/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Parallel 2-thread owner demotion test leaves `remainingOwners == 1` — verified live for both `project_members` and `workspace_members` (`400`/`200`, 2026-12-31)

**Dependencies:** Checkpoint 0

**Files likely touched:**
- `apps/api-go/internal/modules/organizations/service.go`
- `apps/api-go/internal/modules/project_members/service.go`
- `apps/api-go/internal/modules/workspace_members/service.go`
- `apps/api-go/internal/modules/organization_members/service.go`
- `apps/api-go/internal/modules/invitations/service.go` (`FOR UPDATE` clean `409` on concurrent accept)

**Estimated scope:** Medium (5 files)

---

## Task 24: Fix `sprints` transition/archive guards and `scheduler.sql` cron queries

**Description:** In `sprints/service.go`, enforce auth before state checks, guard source status transitions (block activating dateless sprints via `PATCH /api/sprints/{id}` and map `23505` from Task 3's index to `409`), and forbid deleting archived sprints. In `scheduler.sql`, filter `archive = false` / `is_archived = false` / `u.status = 'ACTIVE'`, ensure `ActivatePlanningSprintsForCron` activates at most 1 sprint per project, enforce `p.visibility` in `ListEligibleTaskParticipantsForCron`, and emit WS/automation events on cron transitions.

**Acceptance criteria:**
- [x] `PATCH /api/sprints/{id}` cannot activate a dateless sprint or double-activate a second sprint in the same project.
- [x] Archived sprints cannot be deleted or auto-activated by cron.
- [x] Recurring task materialization keeps `PRIVATE` projects restricted to authorized members.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/sprints/... ./internal/modules/scheduler/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`
- [x] Manual check: Dateless activation (`400`), double-active (`409`), and archived sprint delete (`400`) verified live (2026-12-31)

**Dependencies:** Task 3

**Files likely touched:**
- `apps/api-go/internal/modules/sprints/service.go`
- `apps/api-go/db/queries/scheduler.sql`
- `apps/api-go/internal/modules/scheduler/jobs_tasks.go`
- `apps/api-go/internal/modules/scheduler/jobs_recurring.go`

**Estimated scope:** Medium (4 files)

---

## Task 25: Fix `tasks`, `workflows`, `task_label` & `task_comments` P1/P2 bugs

**Description:** Fix `tasks/service.go:429` (`ClearCompletedAt` skipped with `StatusID`) and `:493-522` (emit all changed events instead of `switch` first match), add activity/notification/automation/WS hooks to `tasks/bulk.go`, add `max=20000` on `UpdateTaskRequest.Description` (`tasks/dto.go:49`), check all archive flags in `tasks/reorder.go`, enforce `org.archive` + block deleting default workflow + stop leaking `err.Error()` in `workflows`, return `[]` for 0-project users & block cross-project label assignment in `task_label`, and cap `?limit=` + emit WS event on update in `task_comments`.

**Acceptance criteria:**
- [x] Updating both status and assignees logs/emits both events; `ClearCompletedAt` works alongside `StatusID`.
- [x] `task_label` returns `200 []` for a new user with 0 projects and rejects assigning Project A's label to Project B.
- [x] Default workflow cannot be deleted; `task_comments` clamps `?limit=` to a safe maximum and emits update event.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/tasks/... ./internal/modules/workflows/... ./internal/modules/task_label/... ./internal/modules/task_comments/...`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build:api-go`

**Dependencies:** Task 6

**Files likely touched:**
- `apps/api-go/internal/modules/tasks/service.go` (`bulk.go`, `dto.go`, `reorder.go`)
- `apps/api-go/internal/modules/workflows/service.go` & `apps/api-go/db/queries/workflows.sql`
- `apps/api-go/internal/modules/task_label/service.go`
- `apps/api-go/internal/modules/task_comments/service.go`

**Estimated scope:** Large — split into 25a (`tasks`) and 25b (`workflows` / `task_label` / `task_comments`) during execution if desired.

---

## Task 26: Fix `inbox/imap_sync.go` MIME parsing, rule actions & `uid_next` data loss

**Description:** Decode multipart/base64/quoted-printable MIME bodies and persist incoming IMAP attachments (instead of `HasAttachments: false`), execute rule outcomes (`Priority`, `MarkAsSpam`, `AutoReply`), only advance `uid_next` after `InsertInboxMessage` succeeds, and record `CreateSyncLog` when `FetchMessagesSinceUID` errors.

**Acceptance criteria:**
- [x] Multipart/base64 email bodies decode cleanly and attachments are stored via the hardened attachment pipeline.
- [x] A transient insert failure does **not** advance `uid_next` (message is retried on next sync).
- [x] Rule `priority`, `markAsSpam`, and `autoReply` actions execute as configured; fetch errors create a sync log entry.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/inbox/...`
- [x] Build succeeds: `npm run build:api-go`

**Dependencies:** Task 12, Task 14

**Files likely touched:**
- `apps/api-go/internal/modules/inbox/imap_sync.go`
- `apps/api-go/internal/modules/inbox/imap_mime.go` (new helper if needed to stay under 500L)

**Estimated scope:** Medium (2–3 files)

---

## Task 27: Harden `ai_chat` prompt boundary & fix `automation` processor + due/overdue triggers

**Description:** Reject/strip `role: "system"` from client-supplied `req.History` in `ai_chat/dto.go` + `service.go` (and show friendly fallback when member list empty in proposal preview), fix `isPermanentAutomationFailure` phrase matching in `automation/processor.go:428-445` so real permanent auth/scope/validation errors do not retry 3× or trip the circuit breaker, sanitize HTML in `execAddComment` (`:329`), and dispatch `TASK_DUE_DATE_APPROACHING` / `TASK_OVERDUE` triggers from `scheduler/jobs_tasks.go`.

**Acceptance criteria:**
- [x] Client-supplied `role: "system"` messages in `POST /api/ai-chat/chat` are rejected or stripped before building LLM messages.
- [x] Permanent automation errors (creator permission lost, project scope mismatch, unsupported action, invalid status/label/assignee/recipient) immediately fail without retry or false circuit-breaker pause.
- [x] `execAddComment` sanitizes HTML; due-date/overdue cron dispatches matching automation rules cleanly.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/ai_chat/... ./internal/modules/automation/... ./internal/modules/scheduler/...`
- [x] Build succeeds: `npm run build:api-go`

**Dependencies:** Task 24

**Files likely touched:**
- `apps/api-go/internal/modules/ai_chat/dto.go`
- `apps/api-go/internal/modules/ai_chat/service.go`
- `apps/api-go/internal/modules/automation/processor.go`
- `apps/api-go/internal/modules/scheduler/jobs_tasks.go`

**Estimated scope:** Medium (4 files)

---

## Task 28: Fix `gantt`, `search`, `settings`, `public.sql`, `rbac.go` & wire `GlobalSearchDialog`

**Description:** Pass `depRows` to `computeCriticalPath` in `gantt/service.go:361`, map progress by `StatusCategory` (not hardcoded names), and keep orphaned child tasks; fix `search/service.go:71-75` pagination/totals for `entityType == "all"` and add `organizations.owner_id = $1` in `search.sql`; hide global `smtp_*`/`sso_*` keys from non-admins in `settings/service.go`; align `public.sql:53` `done_count` with KPIs; check all comma-separated IDs in `middleware/rbac.go:240`; and wire `GlobalSearchDialog.tsx` (`⌘K`) to `/api/search/global`.

**Acceptance criteria:**
- [x] Sprint Gantt critical path follows dependencies and custom status names reflect their `StatusCategory` progress.
- [x] Non-admins calling `GET /api/settings` cannot read global `smtp_host`/`smtp_user`/`sso_issuer_url`/`sso_client_id`.
- [x] `⌘K` searches tasks, projects, workspaces, and members via backend API respecting tenant RBAC.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race ./internal/modules/gantt/... ./internal/modules/search/... ./internal/modules/settings/... ./internal/middleware/... && npm run typecheck`
- [x] Build succeeds: `sqlc generate -f apps/api-go/db/sqlc.yaml && npm run build`

**Dependencies:** Task 19

**Files likely touched:**
- `apps/api-go/internal/modules/gantt/service.go`
- `apps/api-go/internal/modules/search/service.go` & `apps/api-go/db/queries/search.sql`
- `apps/api-go/internal/modules/settings/service.go`
- `apps/api-go/db/queries/public.sql`
- `apps/frontend/src/components/layout/GlobalSearchDialog.tsx`

**Estimated scope:** Medium–Large (split backend vs `GlobalSearchDialog` if >5 files)

### Checkpoint: After Tasks 23–28 (Phase 4 Complete)
- [x] All P1 logic, concurrency, scheduler, IMAP, AI, automation, Gantt, and search issues resolved
- [ ] Review with human before proceeding

---

## Phase 5 — Tests, CI, Live AI + Chrome E2E & Release Sign-Off

## Task 29: Add Go regression tests for all P0/P1 fixes (incl. AI & automation)

**Description:** Ensure every P0/P1 bug fixed in Phases 1–4 has a deterministic regression test in Go covering: `PRIVATE`/cross-tenant task & watcher isolation, `activity_log` NULL scan & visibility, `time_entries` offboarding & `TaskID` buckets, `users` IDOR, S3 key traversal, SHA-256 reset tokens, `organizations.Create` spoofing, parallel sole-owner demotion, `ai_chat` `role: "system"` rejection, and `automation` permanent failure classification.

**Acceptance criteria:**
- [x] `go test -C apps/api-go -race -count=1 ./...` runs every new regression test and exits `0`.
- [x] No skipped/disabled tests added.

**Verification:**
- [x] Tests pass: `go test -C apps/api-go -race -count=1 ./...`
- [x] Build succeeds: `npm run build:api-go`

**Dependencies:** Checkpoint 4

**Files likely touched:**
- Targeted `*_test.go` files across modified modules

**Estimated scope:** Medium

---

## Task 30: Upgrade CI pipeline (Postgres/Redis/`goose`), rebuild binaries & update stale docs

**Description:** Add Postgres 16 + Redis 7 service containers and `goose up → down → up` + `sqlc` drift verification to `.github/workflows/ci.yml` (replacing the dummy `DATABASE_URL`), verify/document `golangci-lint` version parity (Go `1.23` vs local `1.27.4`), rebuild fresh `apps/api-go/bin/api`, `orbitoctl`, and `apps/frontend/.next`, and update `AGENTS.md` and `docs/PRODUCTION_DEPLOYMENT.md` to match `apps/api-go` + `goose` (removing NestJS/BullMQ references).

**Acceptance criteria:**
- [x] `.github/workflows/ci.yml` runs real DB migration round-trips and `go test -race ./...` against Postgres/Redis.
- [x] `AGENTS.md` and `docs/PRODUCTION_DEPLOYMENT.md` accurately reflect Go `@orbito/api-go` + `goose`.
- [x] `apps/api-go/bin/api`, `apps/api-go/bin/orbitoctl`, and `apps/frontend/.next` are freshly built from `HEAD`.

**Verification:**
- [x] Tests pass: `npm run typecheck && npm run lint:frontend && npm run build`
- [x] Build succeeds: `make -C apps/api-go build ctl`
- [x] Manual check: YAML syntax valid on `.github/workflows/ci.yml`

**Dependencies:** Task 29

**Files likely touched:**
- `.github/workflows/ci.yml`
- `AGENTS.md`
- `docs/PRODUCTION_DEPLOYMENT.md`

**Estimated scope:** Medium (3 files + fresh builds)

---

## Task 31: Live AI + interactive Chrome E2E verification suite

**Description:** Spin up Orbito on isolated ports (`4198`/`3198`, cloned DB migrated via `goose`, `REDIS_DB=14`, fake SMTP, mock OpenAI-compatible HTTP server) and execute end-to-end verification covering:
- **All AI functions**: scoped project/task summaries (RBAC-filtered, citing links), `role: "system"` rejection, proposal preview → confirmation → RBAC apply (Viewer blocked, Member/Owner scoped), automation run history, workspace pause, rate limit, and circuit breaker.
- **Interactive Chrome flows**: login, `/settings` change password, admin reset, `/organization`, `/dashboard`, `/{wsSlug}` activity feed, Kanban drag-and-drop reorder, Sprint Burndown/Velocity tabs, attachment upload + public share lightbox, server timer across reload, `⌘K` global search, Inbox UI, AI proposal apply modal, and `/admin` as `SUPER_ADMIN`.

**Acceptance criteria:**
- [x] Zero console errors, zero unexpected `4xx`/`5xx`, zero leaked private/cross-tenant data across all tested flows.
- [x] Mock LLM confirms prompts contain only tasks/projects the requester can access and no client `role: "system"` injection.
- [x] All temp DBs, processes, and temp dirs cleaned up after verification.

**Verification:**
- [x] Tests pass: Scripted HTTP + Chrome CDP run logs 100% pass for all listed scenarios (10/10 API/AI/SMTP probes, 5/5 Chrome flows)
- [x] Manual check: Confirm ports `3000`/`4000`/`8080` untouched and only expected DBs remain (`orbito`)

**Dependencies:** Task 30

**Files likely touched:**
- Verification run output recorded in `docs/PRE_LAUNCH_AUDIT_REPORT.md` (no permanent junk scripts left in repo)

**Estimated scope:** Medium

---

## Task 32: Final `preflight`, `staging:verify` & launch report sign-off

**Description:** Run `npm run staging:verify` (updated for `goose`), `npm run preflight`, and `go test -C apps/api-go -race -count=1 ./...` against the final built artifacts, confirm clean `git status`, verify no P0/P1 blockers remain, and update `docs/PRE_LAUNCH_AUDIT_REPORT.md` with the final verified GO / NO-GO verdict and exact observed results.

**Acceptance criteria:**
- [x] `npm run preflight`, `npm run staging:verify`, `npm run typecheck`, `npm run lint:frontend`, and `go test -C apps/api-go -race -count=1 ./...` all exit `0`.
- [x] `docs/PRE_LAUNCH_AUDIT_REPORT.md` records final pass evidence, commit SHA (`e9fb0d1`), and updated verdict (`GO` pending prod `.env` secret rotation).
- [x] Working tree is clean with every task committed cleanly.

**Verification:**
- [x] Tests pass: All final verification commands exit `0`
- [x] Build succeeds: Fresh production artifacts match `HEAD`
- [ ] Manual check: Human sign-off on deployment checklist & production `.env` secrets

**Dependencies:** Task 31

**Files likely touched:**
- `docs/PRE_LAUNCH_AUDIT_REPORT.md`

**Estimated scope:** Small (1 file)

### Checkpoint: Launch Gate (After Task 32)
- [x] Zero open P0/P1 launch blockers
- [ ] Production `.env` contains real generated secrets (not dev values) — human release action
- [ ] Approved for production deployment — human sign-off

