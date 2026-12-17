package app

import (
	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
	"github.com/JustinSornay/go_skeleton/internal/kernel"
	"github.com/JustinSornay/go_skeleton/internal/modules/audit"
	"github.com/JustinSornay/go_skeleton/internal/modules/project"
)

// Migrations lists the migrations of every module, in application order: a
// module comes after the modules its migrations rely on. cmd/migrate, the
// auto-migration and the integration tests of this package use it.
func Migrations() []database.MigrationSet {
	return []database.MigrationSet{
		audit.Migrations(),
		project.Migrations(),
	}
}

// modules are the wired modules of the application.
type modules struct {
	project *project.Module
}

// newModules wires every module, in dependency order. This is the only place
// where modules meet: a module receives the contract ports of the modules it
// depends on (e.g. projects.API()) and its event subscriptions are declared
// here, e.g.
//
//	kernel.Subscribe(bus, invoices.OnProjectDeleted)
func newModules(d Deps) modules {
	bus := kernel.NewBus()
	auditMod := audit.New(d.DB)
	projects := project.New(project.Deps{DB: d.DB, Audit: auditMod.Recorder(), Events: bus})
	return modules{project: projects}
}
