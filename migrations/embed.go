// Package migrations embeds versioned SQL migration files into the factory binary.
package migrations

import "embed"

// FS holds all embedded *.sql migration scripts.
//
//go:embed *.sql
var FS embed.FS
