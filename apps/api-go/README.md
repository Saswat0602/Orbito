# Orbito Go Backend (`@orbito/api-go`)

High-performance Go backend for the Orbito platform, built with `go-chi/chi/v5`, `jackc/pgx/v5`, `sqlc`, `hibiken/asynq`, `robfig/cron/v3`, and `log/slog`.

## Architecture

- **HTTP & WebSockets:** `cmd/api` mounts all REST routes under `/api/*`, Socket.IO v4 (`/socket.io/*`), and local/S3 file streaming (`/uploads/*`).
- **Domain Modules (`internal/modules/`):** 36 modular packages following `Handler -> Service -> Repository (sqlc)` separation.
- **Platform Layer (`internal/platform/`):**
  - `database`: `pgxpool` connection pool + typed `sqlc` queries (`db/queries/*.sql`).
  - `crypto`: AES-256-GCM cookie encryption, scrypt field encryption, and bcrypt cost 12.
  - `events`: Socket.IO v4 real-time gateway (`/events`).
  - `queue`: Hybrid `asynq` (Redis) + in-memory fallback worker runtime (`bulk-task-import`, `automation`, `email-sync`).
  - `safehttp`: SSRF-safe outbound HTTP client with private CIDR blocking and host allowlisting.
  - `storage`: AWS S3 + local filesystem fallback with presigned URLs.
- **CLI (`cmd/orbitoctl`):** Operational utility (`orbitoctl version`, `orbitoctl db ...`).

## Turborepo & Make Commands

From the monorepo root:

```bash
npm run dev:api-go       # Hot-reload dev server via air
npm run build:api-go     # Build bin/api binary
npm run lint:api-go      # Run golangci-lint
npm run test:api-go      # Run Go test suite with -race
npm run test:parity      # Run parity test suite (apps/api-go/test/parity)
```

From `apps/api-go`:

```bash
make generate            # Regenerate sqlc Go code from db/queries/*.sql
make fmt vet lint        # Format, vet, and lint all Go packages
make test                # Run all tests with -race
make parity-test         # Run parity tests (unit + optional live dual-server)
make build ctl           # Build bin/api and bin/orbitoctl
```

### Live Dual-Server Parity Testing

```bash
PARITY_NEST_URL=http://localhost:3000 \
PARITY_GO_URL=http://localhost:3002 \
PARITY_AUTH_TOKEN=<jwt> \
make parity-test
```

## Key Environment Variables

| Variable | Required | Default | Description |
|:---|:---|:---|:---|
| `PORT` | No | `3000` | HTTP + Socket.IO listen port |
| `APP_ENV` | No | `development` | `development`, `test`, or `production` |
| `DATABASE_URL` | Yes | — | PostgreSQL 16 connection string |
| `JWT_SECRET` | Yes | — | HS256 access token secret (>= 32 chars in prod) |
| `JWT_REFRESH_SECRET` | Yes | — | HS256 refresh token secret |
| `ENCRYPTION_KEY` | Yes | — | Key used for AES-256-GCM cookies & scrypt fields |
| `REDIS_HOST` / `REDIS_PORT` | No | `localhost` / `6379` | Redis for `asynq` workers (falls back to memory if unavailable) |
| `CORS_ORIGINS` | No | `http://localhost:3001` | Allowed frontend origins |
| `AI_ALLOWED_HOSTS` | No | `api.openai.com,*.anthropic.com,openrouter.ai` | SSRF host allowlist for AI Chat |
| `UPLOAD_DEST` | No | `./uploads` | Local fallback upload directory |

## Production Containerization

Build the distroless production image (`<30MB` runtime):

```bash
docker build -f apps/api-go/deploy/Dockerfile -t orbito/api-go:latest apps/api-go
```

Or boot the full production stack:

```bash
docker compose -f docker-compose.prod.yml up -d --build
```

