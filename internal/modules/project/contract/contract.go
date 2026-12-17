// Package contract is the public API of the project module: the only package
// of the module that other modules may import (internal/archtest enforces
// it). It holds what other modules may rely on: a read port, its errors and
// the events the module publishes. Everything else in the module is private
// and may change freely.
//
// Keep it stable and small, and free of HTTP and SQL: it may import only the
// shared kernel and utils/apperr.
package contract

import (
	"context"
	"uuid"

	"github.com/JustinSornay/go_skeleton/internal/utils/apperr"
)

// ErrProjectNotFound is returned when the project does not exist for this
// owner. The module's own model reports the same sentinel.
var ErrProjectNotFound = apperr.NotFound("project.not_found", "project not found")

// Project is what other modules may know about a project.
type Project struct {
	ID      uuid.UUID
	OwnerID string
	Name    string
}

// Projects is the read port other modules use, e.g. to check that a project
// they attach data to exists and belongs to the caller. internal/app passes
// the project module's implementation to the modules that need it.
type Projects interface {
	// Get returns ErrProjectNotFound if the project does not exist for this
	// owner.
	Get(ctx context.Context, ownerID string, id uuid.UUID) (Project, error)
}

// ProjectDeleted is published inside the transaction that deletes the
// project: a subscriber that fails rolls the deletion back.
type ProjectDeleted struct {
	ID      uuid.UUID
	OwnerID string
}

// EventName implements kernel.Event.
func (ProjectDeleted) EventName() string { return "project.deleted" }
