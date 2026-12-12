//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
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

	localRepositoryPath := newTestGitRepository(t, "git@github.com:davidh16/political-spotlight.git")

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
		infra.NewGitClient(),
	)

	return projectService, localRepositoryPath
}

// newTestGitRepository creates a git repository with the origin remote originRemoteURL. Empty adds no remote.
func newTestGitRepository(t *testing.T, originRemoteURL string) string {
	t.Helper()

	localRepositoryPath := t.TempDir()
	gitClient := infra.NewGitClient()

	_, err := gitClient.RunGitCommand(context.Background(), localRepositoryPath, "init", "--quiet")
	require.NoError(t, err)

	if originRemoteURL != "" {
		_, err = gitClient.RunGitCommand(context.Background(), localRepositoryPath, "remote", "add", "origin", originRemoteURL)
		require.NoError(t, err)
	}

	return localRepositoryPath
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

func TestCreateProject_Success_WhenRepositoryComesFromOriginRemote(t *testing.T) {
	projectService, _ := newProjectTestService(t)

	testCases := []struct {
		name            string
		originRemoteURL string
	}{
		{name: "SSH remote", originRemoteURL: "git@github.com:davidh16/political-spotlight.git"},
		{name: "SSH URL remote", originRemoteURL: "ssh://git@github.com/davidh16/political-spotlight.git"},
		{name: "HTTPS remote", originRemoteURL: "https://github.com/davidh16/political-spotlight"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			createdProject, err := projectService.CreateProject(context.Background(), &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "https://linear.app/team/project/bridge-8a6b3c2d1e0f/overview",
				LocalRepositoryPath:    newTestGitRepository(t, testCase.originRemoteURL),
			})
			require.NoError(t, err)

			assert.Equal(t, "davidh16/political-spotlight", createdProject.GithubRepository)
			assert.Equal(t, "linear-project-1", createdProject.LinearProjectUuid)

			require.NoError(t, projectService.DeleteProject(context.Background(), &projectServicePackage.DeleteProjectInput{
				GithubRepository: createdProject.GithubRepository,
			}))
		})
	}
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
			name: "folder without origin remote",
			createInput: &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "8a6b3c2d1e0f",
				LocalRepositoryPath:    newTestGitRepository(t, ""),
			},
		},
		{
			name: "origin remote outside GitHub",
			createInput: &projectServicePackage.CreateProjectInput{
				LinearProjectReference: "8a6b3c2d1e0f",
				LocalRepositoryPath:    newTestGitRepository(t, "git@gitlab.com:davidh16/political-spotlight.git"),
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
