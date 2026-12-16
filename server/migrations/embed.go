// Package migrations embeds the SQL schema migrations so that the helium
// binary can apply them without any files on disk.
package migrations

import "embed"

// FS contains all *.sql migration files (golang-migrate naming scheme).
//
//go:embed *.sql
var FS embed.FS
