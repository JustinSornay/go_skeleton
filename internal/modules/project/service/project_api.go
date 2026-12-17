package service

import (
	"context"
	"uuid"

	"github.com/JustinSornay/go_skeleton/internal/modules/project/contract"
)

// ProjectAPI implements contract.Projects, the read port other modules use,
// on top of the project service. It translates model types into contract
// types, so the model can change without breaking other modules.
type ProjectAPI struct {
	svc *ProjectService
}

var _ contract.Projects = ProjectAPI{}

// NewProjectAPI returns the module's public read port.
func NewProjectAPI(svc *ProjectService) ProjectAPI { return ProjectAPI{svc: svc} }

// Get implements contract.Projects.
func (a ProjectAPI) Get(ctx context.Context, ownerID string, id uuid.UUID) (contract.Project, error) {
	p, err := a.svc.Get(ctx, ownerID, id)
	if err != nil {
		return contract.Project{}, err
	}
	return contract.Project{ID: p.ID, OwnerID: p.OwnerID, Name: p.Name}, nil
}
