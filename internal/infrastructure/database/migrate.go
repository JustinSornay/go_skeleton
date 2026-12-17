package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
)

// MigrationSet is the SQL migrations (goose format) of one module. They run in
// the module's own PostgreSQL schema, with their own version table
// (<schema>.goose_db_version), so each module versions its schema
// independently of the others.
type MigrationSet struct {
	// Schema is the module's schema, also its name in the migrate command.
	// It is created before the module's first migration runs.
	Schema string
	// FS holds the *.sql files at its root (an embed.FS).
	FS fs.FS
}

// MigrationStatus is the state of one module's migrations.
type MigrationStatus struct {
	Schema     string
	Migrations []*goose.MigrationStatus
}

// ErrUnknownSchema is returned for a schema no migration set declares.
var ErrUnknownSchema = errors.New("database: unknown migration schema")

var schemaName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Migrator applies the SQL migrations embedded in the binary (one set per
// module) with goose. Shipping migrations inside the binary guarantees code
// and schema versions travel together.
type Migrator struct {
	sqlDB *sql.DB
	sets  []migrationSet
}

type migrationSet struct {
	schema   string
	provider *goose.Provider
}

// NewMigrator builds a migrator on top of the pool. Sets are applied in the
// given order: list a module after the modules its migrations rely on.
func NewMigrator(db *DB, sets ...MigrationSet) (*Migrator, error) {
	sqlDB := stdlib.OpenDBFromPool(db.pool)
	m := &Migrator{sqlDB: sqlDB}
	seen := map[string]bool{}
	for _, s := range sets {
		if !schemaName.MatchString(s.Schema) || s.Schema == "public" {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("database: migrations: invalid schema name %q", s.Schema)
		}
		if seen[s.Schema] {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("database: migrations: schema %q declared twice", s.Schema)
		}
		seen[s.Schema] = true
		store, err := goosedb.NewStore(goosedb.DialectPostgres, s.Schema+".goose_db_version")
		if err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("database: migrations %s: %w", s.Schema, err)
		}
		p, err := goose.NewProvider("", sqlDB, s.FS, goose.WithStore(store))
		if err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("database: migrations %s: %w", s.Schema, err)
		}
		m.sets = append(m.sets, migrationSet{schema: s.Schema, provider: p})
	}
	return m, nil
}

// Up applies all pending migrations, module by module, and returns how many
// ran.
func (m *Migrator) Up(ctx context.Context) (int, error) {
	n := 0
	for _, s := range m.sets {
		if err := m.ensureSchema(ctx, s.schema); err != nil {
			return n, err
		}
		res, err := s.provider.Up(ctx)
		n += len(res)
		if err != nil {
			return n, fmt.Errorf("migrations %s: %w", s.schema, err)
		}
	}
	return n, nil
}

// Down rolls back the latest migration of the module owning schema.
func (m *Migrator) Down(ctx context.Context, schema string) error {
	s, err := m.set(schema)
	if err != nil {
		return err
	}
	if err := m.ensureSchema(ctx, s.schema); err != nil {
		return err
	}
	_, err = s.provider.Down(ctx)
	return err
}

// Status lists every module's migrations and whether they are applied.
func (m *Migrator) Status(ctx context.Context) ([]MigrationStatus, error) {
	out := make([]MigrationStatus, 0, len(m.sets))
	for _, s := range m.sets {
		if err := m.ensureSchema(ctx, s.schema); err != nil {
			return nil, err
		}
		st, err := s.provider.Status(ctx)
		if err != nil {
			return nil, fmt.Errorf("migrations %s: %w", s.schema, err)
		}
		out = append(out, MigrationStatus{Schema: s.schema, Migrations: st})
	}
	return out, nil
}

// Version returns the current schema version of the module owning schema.
func (m *Migrator) Version(ctx context.Context, schema string) (int64, error) {
	s, err := m.set(schema)
	if err != nil {
		return 0, err
	}
	if err := m.ensureSchema(ctx, s.schema); err != nil {
		return 0, err
	}
	return s.provider.GetDBVersion(ctx)
}

// Schemas returns the schemas of the migration sets, in application order.
func (m *Migrator) Schemas() []string {
	out := make([]string, len(m.sets))
	for i, s := range m.sets {
		out[i] = s.schema
	}
	return out
}

// Close releases the database/sql adapter (the pool stays open).
func (m *Migrator) Close() error { return m.sqlDB.Close() }

func (m *Migrator) set(schema string) (migrationSet, error) {
	for _, s := range m.sets {
		if s.schema == schema {
			return s, nil
		}
	}
	return migrationSet{}, fmt.Errorf("%w %q", ErrUnknownSchema, schema)
}

// ensureSchema creates the module's schema, which must exist before goose
// creates its version table in it.
func (m *Migrator) ensureSchema(ctx context.Context, schema string) error {
	if _, err := m.sqlDB.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize()); err != nil {
		return fmt.Errorf("database: creating schema %s: %w", schema, err)
	}
	return nil
}
