// Package migrations embeds the SQL migrations (goose format) of the project
// module. They run in the module's own PostgreSQL schema, "project", with their
// own version table (project.goose_db_version): each module versions its schema
// independently.
//
// Rules:
//   - a migration only touches the "project" schema, and names its tables with it;
//   - never edit a migration that has been applied anywhere: add a new one;
//   - every file has a working "-- +goose Down" section;
//   - create files with `make migration module=project name=<snake_case_name>`.
package migrations

import "embed"

// FS contains every *.sql migration file of the module.
//
//go:embed *.sql
var FS embed.FS
