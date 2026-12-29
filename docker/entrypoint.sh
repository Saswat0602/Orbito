#!/bin/sh
set -e

echo "Starting Orbito Production Backend (Go)..."

# Optional wait when DB is started alongside the container.
if [ -n "${DATABASE_URL:-}" ] && command -v nc >/dev/null 2>&1; then
  DB_HOST=$(echo "$DATABASE_URL" | sed -n 's/.*@\([^:/?]*\).*/\1/p')
  DB_PORT=$(echo "$DATABASE_URL" | sed -n 's/.*:\([0-9][0-9]*\)\/.*/\1/p')
  if [ -n "$DB_HOST" ]; then
    echo "Waiting for PostgreSQL at ${DB_HOST}:${DB_PORT:-5432}..."
    attempt=0
    until nc -z "$DB_HOST" "${DB_PORT:-5432}" 2>/dev/null; do
      attempt=$((attempt + 1))
      if [ "$attempt" -ge 30 ]; then
        echo "PostgreSQL did not become ready in time"
        exit 1
      fi
      sleep 2
    done
  fi
fi

# Run embedded goose migrations before starting the API server unless disabled.
if [ "${SKIP_MIGRATIONS:-false}" != "true" ]; then
  echo "Applying goose database migrations..."
  /app/bin/orbitoctl db migrate up
fi

echo "Starting Go API server..."
exec /app/bin/api
