// Package migrations holds the SQL files of the schema and the demo data. They are a part
// of the binary, so the server finds them no matter which directory it is started from.
package migrations

import "embed"

// Files holds the up and down files of every migration.
//
//go:embed *.sql
var Files embed.FS
