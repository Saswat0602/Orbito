# Orbito Database Migrations (`goose` + `sqlc`) & Rollback Manual

> **Database:** PostgreSQL 16  
> **Migration Authority:** `apps/api-go/db/migrations/*.sql` (embedded in `orbitoctl` via `//go:embed`)  
> **Go Codegen:** `apps/api-go/db/sqlc.yaml` (`schema: "migrations"`)

---

## 1. Migration Safety Rules

1. **Zero Destructive Commands in Staging/Production:**
   - **NEVER** drop tables or run destructive resets in staging/production.
   - **ALWAYS** take a backup snapshot (`pg_dump`) prior to applying migrations in staging/production.
   - **ALWAYS** deploy via `npm run db:migrate:deploy` (or `./apps/api-go/bin/orbitoctl db migrate up` inside containers — zero Node/Prisma dependency).
2. **Backward-Compatible Expand/Contract Pattern:**
   - Add new columns as nullable or with safe `DEFAULT` values so rolling deployments remain compatible.
   - Every migration file must include both `-- +goose Up` and reversible `-- +goose Down` SQL.
   - The base migration (`20261106114254_init_the_orbit.sql`) intentionally refuses automatic `-- +goose Down` to prevent wiping a live database; restore from a `pg_dump` snapshot instead.
3. **Keep `sqlc` In Sync:**
   - After adding or editing a migration under `apps/api-go/db/migrations/`, run `make -C apps/api-go generate` (`sqlc generate -f db/sqlc.yaml`).

---

## 2. Standard Migration Workflow

### Authoring a New Migration
```bash
# 1. Create a timestamped SQL migration file in apps/api-go/db/migrations/
./apps/api-go/bin/orbitoctl db migrate create add_example_index

# 2. Fill in -- +goose Up and -- +goose Down SQL
# 3. Regenerate Go type-safe SQL bindings
make -C apps/api-go generate
```

### Pre-Deploy Backup, Apply & Verify
```bash
# 1. Snapshot target database before applying pending migrations
pg_dump -U root -h localhost -p 5433 -d orbito -F c -b -v -f "/tmp/orbito_pre_deploy_$(date +%Y%m%d_%H%M%S).dump"

# 2. Apply pending embedded migrations
npm run db:migrate:deploy

# 3. Verify zero pending migrations
npm run db:status
```

### One-Time Baseline for Existing Prisma-Migrated Databases
Databases previously migrated with Prisma already contain the first 5 migrations (`20261106114254_init_the_orbit` through `20261210150000_automation_controls`) in `_prisma_migrations`. Stamp them into `goose_db_version` **once** before running `up` so `init_the_orbit` is not re-executed:

```bash
npm run db:migrate:baseline
npm run db:migrate:deploy   # applies newer goose-only migrations (e.g. 20261228120000)
npm run db:status
```

`baseline` is idempotent, refuses empty databases (checks `public.users` exists), and only stamps completed rows found in `_prisma_migrations`.

---

## 3. Rollback & Recovery Procedures

### Option A: Revert Recent Migrations with `goose`
```bash
# Step back one migration
npm run db:migrate:down

# Or roll back to a specific version (e.g., before all post-init expand migrations)
./apps/api-go/bin/orbitoctl db migrate down-to 20261106114254

# Verify current version
./apps/api-go/bin/orbitoctl db migrate version
```

### Option B: Point-in-Time Snapshot Restore (Destructive / Failed State)
```bash
pg_restore -U root -h localhost -p 5433 -d orbito --clean --if-exists -v "/tmp/orbito_pre_deploy.dump"
```
