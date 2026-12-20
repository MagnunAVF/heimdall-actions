// Package migrations holds the goose SQL migrations for the PostgreSQL schema, embedded so the
// binaries carry them. Files are numbered sequentially (NNNNN_<slug>.sql); never edit one that
// has been applied, add a new file instead. Apply them with store.Migrate.
package migrations

import "embed"

// FS contains every migration file.
//
//go:embed *.sql
var FS embed.FS
