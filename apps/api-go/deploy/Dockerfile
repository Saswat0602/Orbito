# syntax=docker/dockerfile:1

# Stage 1: Build static Go binaries
FROM golang:1.23-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /out/api ./cmd/api \
    && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /out/orbitoctl ./cmd/orbitoctl

# Stage 2: Minimal distroless runtime (<30MB)
FROM gcr.io/distroless/static-debian12:nonroot AS runner

WORKDIR /app

COPY --from=builder /out/api /app/bin/api
COPY --from=builder /out/orbitoctl /app/bin/orbitoctl

USER nonroot:nonroot

EXPOSE 3000

ENV PORT=3000 \
    APP_ENV=production \
    UPLOAD_DEST=/app/uploads

ENTRYPOINT ["/app/bin/api"]
