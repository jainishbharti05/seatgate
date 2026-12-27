// Package db holds the SQL that ships inside the binary.
package db

import "embed"

// Migrations is compiled into the binary by the go:embed line, so a container
// needs only the executable and never a separate folder of SQL files.
//
//go:embed migrations/*.sql
var Migrations embed.FS
