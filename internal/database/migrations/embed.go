// Package migrations holds MILE's schema migrations, embedded in the binary.
//
// Only the up files are embedded. The down files exist for development and for
// the tests, which read them from this folder; a release never runs them.
// db/SCHEMA.md describes the schema these files build.
package migrations

import "embed"

// FS holds the files NNNN_name.up.sql, which package database applies in
// version order.
//
//go:embed *.up.sql
var FS embed.FS
