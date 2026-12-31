// Package migrations embeds the SQL migrations so the server binary can apply
// them on a machine without Internet access.
package migrations

import "embed"

// FS holds every goose migration.
//
//go:embed *.sql
var FS embed.FS
