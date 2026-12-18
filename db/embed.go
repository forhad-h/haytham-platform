// Package db embeds the SQL migrations so the orchestrator binary can apply them itself.
package db

import "embed"

// Migrations holds migrations/NNNN_name.sql, applied in lexical order.
//
//go:embed migrations/*.sql
var Migrations embed.FS
