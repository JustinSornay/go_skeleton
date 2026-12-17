// Package audit is the entry point of the audit module, which keeps the
// trail of sensitive actions (who did what, to what, when) in its own
// PostgreSQL schema. Other modules record into it through the
// kernel.AuditRecorder port that internal/app gives them; cmd/retention
// purges it.
//
// Only internal/app and cmd/* import this package. The module has no HTTP
// routes and no contract package: nothing else needs it.
package audit

import (
	"context"
	"time"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
	"github.com/JustinSornay/go_skeleton/internal/kernel"
	"github.com/JustinSornay/go_skeleton/internal/modules/audit/migrations"
	"github.com/JustinSornay/go_skeleton/internal/modules/audit/repository"
)

// Schema is the PostgreSQL schema the module owns.
const Schema = "audit"

// Module is the wired audit module.
type Module struct {
	repo *repository.AuditRepository
}

// New wires the module.
func New(db *database.DB) *Module {
	return &Module{repo: repository.NewAuditRepository(db)}
}

// Recorder returns the recorder the other modules write the audit trail
// with. It joins the caller's transaction.
func (m *Module) Recorder() kernel.AuditRecorder { return m.repo }

// CountOlderThan returns the number of entries recorded before cutoff.
func (m *Module) CountOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return m.repo.CountOlderThan(ctx, cutoff)
}

// DeleteOlderThan deletes at most limit entries recorded before cutoff, oldest
// first, and returns how many it deleted.
func (m *Module) DeleteOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	return m.repo.DeleteOlderThan(ctx, cutoff, limit)
}

// Migrations returns the module's migrations, run in its own schema.
func Migrations() database.MigrationSet {
	return database.MigrationSet{Schema: Schema, FS: migrations.FS}
}
