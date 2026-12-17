//go:build integration

package database_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database/dbtest"
)

func migration(up, down string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("-- +goose Up\n" + up + "\n-- +goose Down\n" + down + "\n")}
}

// Each module is migrated in its own schema, with its own version table, so
// modules version their schema independently.
func TestMigratorRunsEachSetInItsSchema(t *testing.T) {
	db := dbtest.New(t) // TestMain migrates nothing: the database is empty
	ctx := context.Background()
	m, err := database.NewMigrator(db,
		database.MigrationSet{Schema: "alpha", FS: fstest.MapFS{
			"00001_a.sql": migration("CREATE TABLE alpha.a (id int);", "DROP TABLE alpha.a;"),
			"00002_b.sql": migration("CREATE TABLE alpha.b (id int);", "DROP TABLE alpha.b;"),
		}},
		database.MigrationSet{Schema: "beta", FS: fstest.MapFS{
			"00001_c.sql": migration("CREATE TABLE beta.c (id int);", "DROP TABLE beta.c;"),
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()

	if n, err := m.Up(ctx); err != nil || n != 3 {
		t.Fatalf("up: n=%d err=%v", n, err)
	}
	if n, err := m.Up(ctx); err != nil || n != 0 {
		t.Fatalf("second up: n=%d err=%v", n, err)
	}
	exists := func(rel string) bool {
		var ok bool
		if err := db.Q(ctx).QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, rel).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, rel := range []string{"alpha.a", "alpha.b", "beta.c", "alpha.goose_db_version", "beta.goose_db_version"} {
		if !exists(rel) {
			t.Errorf("%s missing after up", rel)
		}
	}
	if exists("public.goose_db_version") {
		t.Error("no version table may live in the public schema")
	}

	// Down only touches the named module.
	if err := m.Down(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	if exists("alpha.b") || !exists("alpha.a") || !exists("beta.c") {
		t.Fatal("down must roll back only the latest migration of alpha")
	}
	if v, err := m.Version(ctx, "alpha"); err != nil || v != 1 {
		t.Fatalf("alpha version: %d %v", v, err)
	}
	if v, err := m.Version(ctx, "beta"); err != nil || v != 1 {
		t.Fatalf("beta version: %d %v", v, err)
	}
	st, err := m.Status(ctx)
	if err != nil || len(st) != 2 || st[0].Schema != "alpha" || len(st[0].Migrations) != 2 || len(st[1].Migrations) != 1 {
		t.Fatalf("status: %+v %v", st, err)
	}
	if err := m.Down(ctx, "gamma"); !errors.Is(err, database.ErrUnknownSchema) {
		t.Fatalf("unknown schema: %v", err)
	}
}

func TestMigratorRejectsInvalidSets(t *testing.T) {
	db := dbtest.New(t)
	for name, sets := range map[string][]database.MigrationSet{
		"invalid name": {{Schema: "Bad-Name", FS: fstest.MapFS{}}},
		"public":       {{Schema: "public", FS: fstest.MapFS{}}},
		"duplicate":    {{Schema: "alpha", FS: fstest.MapFS{}}, {Schema: "alpha", FS: fstest.MapFS{}}},
	} {
		if m, err := database.NewMigrator(db, sets...); err == nil {
			_ = m.Close()
			t.Errorf("%s: want an error", name)
		}
	}
}
