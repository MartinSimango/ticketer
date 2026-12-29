// Package migrations embeds the goose migrations, so the daemon can bring its
// database up to date at startup.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
