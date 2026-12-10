# Orbito Database Migrations, Sqlc Sync & Rollback Manual

> **Database:** PostgreSQL 16  
> **Schema Authority:** `prisma/schema.prisma` (`prisma/migrations/`)  
> **Go Codegen:** `apps/api-go/db/sqlc.yaml` (`sqlc generate`)

---

## 1. Migration Safety Rules

1. **Zero Destructive Commands in Staging/Production:**
   - **NEVER** run `prisma migrate reset` or `prisma db push` in staging or production.
   - **ALWAYS** take a backup snapshot (`pg_dump`) prior to applying migrations in staging/production.
   - **ALWAYS** use `npm run db:migrate:deploy` (`npx --yes prisma@6 migrate deploy --schema=prisma/schema.prisma`).
2. **Backward-Compatible Expand/Contract Pattern:**
   - New columns must provide a safe `DEFAULT` or be nullable (`?`) so running application pods survive pre/post-migration rollouts cleanly.
   - Every migration added to `prisma/migrations/` must also be listed chronologically under `schema:` in `apps/api-go/db/sqlc.yaml`, followed by `cd apps/api-go/db && sqlc generate`.

---

## 2. Standard Migration Workflow

### Authoring & Regenerating Queries
```bash
# 1. Edit prisma/schema.prisma and create timestamped SQL under prisma/migrations/<ts>_<name>/migration.sql
# 2. Register the migration path in apps/api-go/db/sqlc.yaml
# 3. Regenerate Go type-safe SQL bindings
cd apps/api-go/db && sqlc generate
```

### Pre-Deploy Backup & Apply
```bash
# 1. Snapshot target database before applying pending migrations
pg_dump -U root -h localhost -p 5433 -d orbito -F c -b -v -f "/tmp/orbito_pre_deploy_$(date +%Y%m%d_%H%M%S).dump"

# 2. Apply pending migrations safely
npm run db:migrate:deploy

# 3. Verify status
npx --yes prisma@6 migrate status --schema=prisma/schema.prisma
```

---

## 3. Rollback & Recovery Procedures

### Option A: Point-in-Time Snapshot Restore (Preferred for destructive/failed state)
```bash
pg_restore -U root -h localhost -p 5433 -d orbito --clean --if-exists -v "/tmp/orbito_pre_deploy.dump"
```

### Option B: Targeted Forward-Down Revert for Expand Migrations
For non-destructive additive migrations (`20261210120000`–`20261210150000`), revert schema cleanly if rolling back binaries before re-deploying:

```sql
-- Revert 20261210150000_automation_controls
DROP INDEX IF EXISTS "automation_rules_ws_status_idx";
DROP INDEX IF EXISTS "rule_executions_created_at_idx";
ALTER TABLE "automation_rules"
    DROP COLUMN IF EXISTS "max_runs_per_hour",
    DROP COLUMN IF EXISTS "consecutive_failures",
    DROP COLUMN IF EXISTS "paused_reason",
    DROP COLUMN IF EXISTS "paused_at";
ALTER TABLE "workspaces" DROP COLUMN IF EXISTS "automations_paused";
DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210150000_automation_controls';

-- Revert 20261210140000_background_job_outbox
DROP TABLE IF EXISTS "background_job_outbox";
DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210140000_background_job_outbox';

-- Revert 20261210130000_task_optimistic_version
ALTER TABLE "tasks" DROP COLUMN IF EXISTS "version";
DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210130000_task_optimistic_version';

-- Revert 20261210120000_user_sessions
DROP TABLE IF EXISTS "user_sessions";
DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210120000_user_sessions';
```

After manual revert SQL, run `npx --yes prisma@6 migrate status --schema=prisma/schema.prisma` to confirm pending state, then restore previous application binary.
