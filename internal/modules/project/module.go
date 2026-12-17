// Package project is the entry point of the project module: it wires the
// module's layers (repository → service → controller) from the dependencies
// internal/app gives it, and exposes what the rest of the application may
// use: the HTTP routes, the public read port (contract.Projects) and the
// migrations.
//
// Only internal/app and cmd/* import this package. Other modules see the
// project module only through its contract package.
package project

import (
	"github.com/go-chi/chi/v5"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
	"github.com/JustinSornay/go_skeleton/internal/kernel"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/contract"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/controller"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/migrations"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/repository"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/service"
)

// Schema is the PostgreSQL schema the module owns.
const Schema = "project"

// Deps are what the module needs from the rest of the application.
type Deps struct {
	DB     *database.DB
	Audit  kernel.AuditRecorder // the audit module's recorder
	Events kernel.Publisher     // the application's event bus
}

// Module is the wired project module.
type Module struct {
	svc *service.ProjectService
}

// New wires the module.
func New(d Deps) *Module {
	repo := repository.NewProjectRepository(d.DB)
	return &Module{svc: service.NewProjectService(repo, d.DB, d.Audit, d.Events)}
}

// Routes returns the module's HTTP routes; internal/app mounts them under
// /v1/projects and declares their access policy.
func (m *Module) Routes() chi.Router {
	return controller.NewProjectController(m.svc).Routes()
}

// API returns the read port other modules may depend on. internal/app passes
// it to the modules that need it.
func (m *Module) API() contract.Projects { return service.NewProjectAPI(m.svc) }

// Migrations returns the module's migrations, run in its own schema.
func Migrations() database.MigrationSet {
	return database.MigrationSet{Schema: Schema, FS: migrations.FS}
}
