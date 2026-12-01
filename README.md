# Orbito Platform

> **Production-Grade Enterprise Task & Project Management with Conversational AI Task Execution**

Orbito is a high-performance project management platform engineered with **Clean Architecture** and **Turborepo**. It combines a high-throughput **Go backend (`@orbito/api-go`)** with a **Next.js 16 frontend (`@orbito/frontend`)**, real-time WebSockets (`/events`), background workers, and PostgreSQL 16 + Redis 7.

---

## Key Features

- **Conversational AI Task Execution**: Built-in AI assistant (`/api/ai-chat/*`) with multi-provider support, SSRF-hardened outbound HTTP (`safehttp`), and task description generation.
- **Real-Time Collaboration**: Socket.IO v4 event broadcasting across organization, workspace, and project rooms (`/events` namespace).
- **Multi-View Project Canvas**: Kanban boards with LexoRank drag-and-drop, interactive list views, sprint planning, burndown charts, Gantt timelines, and calendar views.
- **Project Email Inbox**: Encrypted IMAP/SMTP credentials, rule-based routing, 5-minute polling sync, and outbound comment-to-email replies.
- **Public Sharing & Rate Limiting**: Unauthenticated read-only views for shared tasks, public projects, calendars, and sprints with per-IP rate limits.
- **Hardened Security**: AES-256-GCM cookie/field encryption, JWT access/refresh rotation, OIDC SSO, and multi-tenant RBAC.
- **Background Queues & Cron**: `asynq` Redis worker runtime (with in-memory fallback) and `robfig/cron/v3` scheduled jobs.

---

## Turborepo Monorepo Architecture

```text
focus-flow-task-manager/
├── apps/                          # Deployable applications (@orbito/*)
│   ├── api-go/                    # Go API server & orbitoctl CLI (@orbito/api-go - Port 3000)
│   │   ├── cmd/api/               # HTTP + Socket.IO server entrypoint & route mounts
│   │   ├── cmd/orbitoctl/         # Admin/healthcheck CLI
│   │   ├── db/                    # sqlc config & typed SQL queries
│   │   ├── deploy/                # Multi-stage distroless Dockerfile
│   │   ├── internal/modules/      # 36 modular domain packages
│   │   ├── internal/platform/     # database, crypto, events, queue, safehttp, storage
│   │   └── test/parity/           # Automated parity test harness
│   └── frontend/                  # Next.js 16 App Router app (@orbito/frontend - Port 3001)
│       └── src/
│           ├── app/               # App Router pages & layouts
│           ├── components/        # Obsidian UI & feature components
│           └── lib/               # RTK Query slices, hooks & Socket.IO client
├── packages/                      # Shared monorepo libraries
│   ├── types/                     # Shared TypeScript contracts (@orbito/types)
│   ├── ui/                        # Shared UI tokens & primitives (@orbito/ui)
│   ├── tsconfig/                  # Shared TS configs (@orbito/tsconfig)
│   └── eslint-config/             # Shared ESLint rules (@orbito/eslint-config)
├── prisma/                        # PostgreSQL 16 schema & migrations (single DB authority)
├── docker/                        # Frontend Dockerfile & reverse-proxy config
├── docs/                          # Architecture & Go migration documentation
├── scripts/                       # Production readiness & verification scripts
├── turbo.json                     # Turborepo pipeline configuration
├── docker-compose.dev.yml         # Development stack (PostgreSQL 16, Redis 7, App)
├── docker-compose.prod.yml        # Production stack (Postgres, Redis, Migration, Go API, Next.js)
└── package.json                   # Root Turborepo workspace coordinator (@orbito/platform)
```

---

## Quick Start

### 1. Prerequisites
- **Node.js** 20+ (22 recommended) & **npm** 10+
- **Go** 1.23+ & `golangci-lint` (for `@orbito/api-go`)
- **PostgreSQL 16+** & **Redis 7+** (or Docker)

### 2. Environment Configuration
```bash
cp .env.example .env
```

### 3. Local Development (Turborepo)
```bash
# Install JS/TS workspace dependencies
npm install

# Run database migrations
npm run db:migrate

# Start all apps in dev mode via Turborepo
npm run dev

# Or run individual workspaces
npm run dev:api-go
npm run dev:frontend
```

### 4. Verification & Production Build
```bash
# Lint, typecheck, and run tests across workspaces
npm run lint
npm run typecheck
npm run test
npm run test:parity

# Build production artifacts
npm run build:types
npm run build:api-go
npm run build:frontend

# Boot production stack with Docker Compose
docker compose -f docker-compose.prod.yml up -d --build
```

---

## License

Private & Proprietary — Orbito Platform.
