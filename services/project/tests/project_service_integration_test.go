//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/services"
	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
	"github.com/davidh16/coding-agent-bridge/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newProjectTestService(t *testing.T) (*projectServicePackage.ProjectService, string) {
	t.Helper()

	testDependencies := infrastructure.NewTestDependencies(t)

	localRepositoryPath := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(localRepositoryPath, ".git"), 0o700))

	fakeLinearClient := &infrastructure.FakeLinearClient{
		ProjectsByReference: map[string]*infra.LinearProject{
			"8a6b3c2d1e0f": {
				Uuid: "linear-project-1",
				Name: "Bridge",
			},
		},
		LinearProjectErr: errors.New("Entity not found"),
	}

	projectService := projectServicePackage.NewProjectService(
		testDependencies.InputValidator,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.ProjectWriteRepo,
		fakeLinearClient,
	)

	return projectService, localRepositoryPath
}

func requireBusinessStatus(t *testing.T, err error, expectedStatus int) {
	t.Helper()

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, expectedStatus, businessError.Status)
}

func TestCreateProject_Success_WhenInputIsValid(t *testing.T) {
	projectService, localRepositoryPath := newProjectTestService(t)
	ctx := context.Background()

	createdProject, err := projectService.CreateProject(ctx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: "8a6b3c2d1e0f",
		GithubRepository:       "davidh16/coding-agent-bridge",
		LocalRepositoryPath:    localRepositoryPath,
	})
	require.NoError(t, err)

	projects, err := projectService.ListProjects(ctx)
	require.NoError(t, err)

	assert.Equal(t, "linear-project-1", createdProject.LinearProjectUuid)
	assert.Equal(t, "Bridge", createdProject.Name)
	require.Len(t, projects, 1)
	assert.Equal(t, createdProject.Uuid, projects[0].Uuid)
}

func TestCreateProject_Failure_WhenRepositoryIsAddedTwiceInOtherCase(t *testing.T) {
	projectService, localRepositoryPath := newProjectTestService(t)
	ctx := context.Background()

	_, err := projectService.CreateProject(ctx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: "8a6b3c2d1e0f",
		GithubRepository:       "davidh16/coding-agent-bridge",
		LocalRepositoryPath:    localRepositoryPath,
	})
	require.NoError(t, err)

	_, err = projectService.CreateProject(ctx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: "8a6b3c2d1e0f",
		GithubRepository:       "DavidH16/Coding-Agent-Bridge",
		LocalRepositoryPath:    localRepositoryPath,
	})

	requireBusinessStatus(t, err, http.StatusConflict)
}

func TestCreateProject_Failure_WhenInputIsInvalid(t *testing.T) {
	projectService, localRepositoryPath := newProjectTestService(t)

	testCases := []struct {
		name        string
		createInput *projectServicePackage.CreateProjectInput
	}{
		{
			name: "repository without owner",
			createInput: &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "8a6b3c2d1e0f",
				GithubRepository:       "coding-agent-bridge",
				LocalRepositoryPath:    localRepositoryPath,
			},
		},
		{
			name: "folder without git",
			createInput: &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "8a6b3c2d1e0f",
				GithubRepository:       "davidh16/coding-agent-bridge",
				LocalRepositoryPath:    t.TempDir(),
			},
		},
		{
			name: "unknown Linear project",
			createInput: &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "missing",
				GithubRepository:       "davidh16/coding-agent-bridge",
				LocalRepositoryPath:    localRepositoryPath,
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := projectService.CreateProject(context.Background(), testCase.createInput)

			requireBusinessStatus(t, err, http.StatusBadRequest)
		})
	}
}

func TestDeleteProject_Failure_WhenRepositoryIsUnknown(t *testing.T) {
	projectService, _ := newProjectTestService(t)

	err := projectService.DeleteProject(context.Background(), &projectServicePackage.DeleteProjectInput{
		GithubRepository: "davidh16/unknown",
	})

	requireBusinessStatus(t, err, http.StatusNotFound)
}
