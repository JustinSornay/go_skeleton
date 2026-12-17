// Command migrate manages the database schema with the migrations embedded
// in the binary, one set per module (internal/app.Migrations), each in its
// own PostgreSQL schema. Run it as a release step before starting a new API
// version.
//
//	migrate up                     apply all pending migrations, module by module
//	migrate down <module>          roll back the latest migration of a module
//	migrate status                 list every module's migrations and their state
//	migrate version                print the schema version of every module
//	migrate create <module> <name> add an empty SQL migration to the module
//
// Only DATABASE_URL is required (create needs no database).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/JustinSornay/go_skeleton/internal/app"
	"github.com/JustinSornay/go_skeleton/internal/config"
	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
)

const usage = "usage: migrate up | down <module> | status | version | create <module> <name>"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if args[0] == "create" {
		if len(args) != 3 {
			return errors.New("usage: migrate create <module> <snake_case_name>")
		}
		if !known(args[1]) {
			return fmt.Errorf("%w %q (see internal/app/modules.go)", database.ErrUnknownSchema, args[1])
		}
		goose.SetSequential(true)
		return goose.Create(nil, "internal/modules/"+args[1]+"/migrations", args[2], "sql")
	}
	if args[0] == "down" && len(args) != 2 {
		return errors.New("usage: migrate down <module>")
	}

	dbCfg, err := config.LoadDatabase()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	db, err := database.Open(ctx, database.Options{URL: dbCfg.URL, MaxConns: 2})
	if err != nil {
		return err
	}
	defer db.Close()
	m, err := database.NewMigrator(db, app.Migrations()...)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	switch args[0] {
	case "up":
		n, err := m.Up(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "applied %d migration(s)\n", n)
	case "down":
		return m.Down(ctx, args[1])
	case "version":
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MODULE\tVERSION")
		for _, schema := range m.Schemas() {
			v, err := m.Version(ctx, schema)
			if err != nil {
				return err
			}
			fmt.Fprintf(tw, "%s\t%d\n", schema, v)
		}
		return tw.Flush()
	case "status":
		st, err := m.Status(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MODULE\tVERSION\tSTATE\tAPPLIED AT\tFILE")
		for _, set := range st {
			for _, s := range set.Migrations {
				applied := "-"
				if !s.AppliedAt.IsZero() {
					applied = s.AppliedAt.UTC().Format(time.RFC3339)
				}
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", set.Schema, s.Source.Version, s.State, applied, s.Source.Path)
			}
		}
		return tw.Flush()
	default:
		return errors.New(usage)
	}
	return nil
}

// known reports whether module declares migrations.
func known(module string) bool {
	for _, s := range app.Migrations() {
		if s.Schema == module {
			return true
		}
	}
	return false
}
