// Package migrations embeds the canonical PostgreSQL schema migrations.
package migrations

import "embed"

// FS embeds all versioned goose SQL migrations in this directory.
//
//go:embed *.sql
var FS embed.FS

