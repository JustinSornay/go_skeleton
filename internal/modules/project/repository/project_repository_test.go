//go:build integration

package repository_test

import (
	"os"
	"testing"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database/dbtest"
	"github.com/JustinSornay/go_skeleton/internal/modules/project"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/model"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/repository"
	"github.com/JustinSornay/go_skeleton/internal/modules/project/repository/repositorytest"
)

// TestMain serves every integration test of the package, on a database
// holding the project module's schema only.
func TestMain(m *testing.M) { os.Exit(dbtest.Main(m, project.Migrations())) }

func TestProjectRepositoryContract(t *testing.T) {
	repositorytest.ProjectRepositoryContract(t, func(t *testing.T) model.ProjectRepository {
		return repository.NewProjectRepository(dbtest.New(t))
	})
}
