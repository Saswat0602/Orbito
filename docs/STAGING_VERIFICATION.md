# Orbito Staging Release Verification & Runbook

This runbook documents the repeatable staging gate executed before promoting Orbito releases.

---

## 1. Automated Verification Commands

```bash
# 1. Compile shared packages, Go API binary, Go race suite, frontend lint & production build
npm run build:types
cd apps/api-go && go vet ./... && go test -race ./... && cd ../..
npm run build:api-go
npm run typecheck
npm run lint --workspace=@orbito/frontend
npm run build:frontend

# 2. Pre-flight check (artifacts, env keys, Docker definitions, DB migration sync)
npm run preflight

# 3. Full staging concurrent load, RBAC, session revocation, Redis outage & migration/rollback harness
npm run staging:verify -- --with-migrations --with-redis-outage
```

---

## 2. Verification Matrix (All 10 Audit Items)

| # | Audit Area | Automated API/Load Check | Browser UI Check |
|---|---|---|---|
| 1 | Workspace & project RBAC | `staging:verify` cross-tenant `403`/`404` & `VIEWER` read-only assertions | Verified Viewer lacks create/edit/invite/settings actions |
| 2 | Background workflow & label scoping | `go test -race ./internal/modules/{automation,inbox,task_label,tasks}/...` | Cross-tenant label/status blocked in API & background workers |
| 3 | Multi-device session management | Multi-login session list, selective revoke (`DELETE /api/auth/sessions/:id`), immediate `401` on revoked token | `/settings` Active Sessions UI lists devices & revokes cleanly |
| 4 | Multi-user collaboration & rank locks | 8 concurrent `PATCH /tasks/:id` CAS (`1` `200`, others `409`) & 12 concurrent Kanban reorders with monotonic rank assertion | Concurrent drag-reorder + `409 Conflict` `"Reload latest"` recovery |
| 5 | Reliable queues & Redis outbox recovery | Docker Redis pause (`docker pause`) -> graceful degraded queue response -> unpause -> health recovery | `/admin/queues` and async operations recover without crashes |
| 6 | Deployment, migrations & rollback | Isolated DB migration deploy -> `pg_dump` -> SQL rollback -> `pg_restore` / re-deploy convergence + `npm run preflight` | Full standalone `apps/api-go/bin/api` + Next.js prod build verified on `3000`/`3001` |
| 7 | Everyday usability | Bulk field edit (`POST /api/tasks/bulk-update`) partial success/failure reporting | `CreateTaskModal` draft retention, `BulkActionsBar`, `QueryErrorState` Retry |
| 8 | AI summaries & deep links | Scoped AI prompt exclusion + `References` canonical URL checks (`scoped_changes_test.go`) | Copilot drawer renders clickable Next `<Link>` pills to referenced tasks |
| 9 | AI-assisted task changes | `POST /api/ai-chat/apply-changes` `VIEWER` -> `403`, `MANAGER` -> `200` + task deep link | Proposed change diff preview (`Before -> After`) with Confirm & Apply |
| 10 | Automation controls & run history | Workspace pause (`PATCH /api/automation/controls`), 60/min cap, hourly limit, depth 3, 5-failure auto-pause, history filter | Workspace `AutomationsTab` Pause All banner, hourly limit input, `ExecutionHistoryPanel` |

