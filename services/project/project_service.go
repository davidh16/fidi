package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/davidh16/coding-agent-bridge/infra"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	projectRepo "github.com/davidh16/coding-agent-bridge/repos/project"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"
	"github.com/davidh16/coding-agent-bridge/validator"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Matches "owner/name", the full name that GitHub sends in its webhooks.
var githubRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

type ProjectServiceInterface interface {
	CreateProject(ctx context.Context, input *CreateProjectInput) (*projectModel.Project, error)
	ListProjects(ctx context.Context) ([]projectModel.Project, error)
	DeleteProject(ctx context.Context, input *DeleteProjectInput) error
}

type ProjectService struct {
	inputValidator   *validator.Validator
	projectReadRepo  projectRepo.ProjectReadRepoInterface
	projectWriteRepo projectRepo.ProjectWriteRepoInterface
	linearClient     infra.LinearClientInterface
	gitClient        infra.GitClientInterface
}

func NewProjectService(
	inputValidator *validator.Validator,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	projectWriteRepo projectRepo.ProjectWriteRepoInterface,
	linearClient infra.LinearClientInterface,
	gitClient infra.GitClientInterface,
) *ProjectService {
	return &ProjectService{
		inputValidator:   inputValidator,
		projectReadRepo:  projectReadRepo,
		projectWriteRepo: projectWriteRepo,
		linearClient:     linearClient,
		gitClient:        gitClient,
	}
}

// CreateProject links a Linear project to a GitHub repository and to its clone on this computer.
func (projectService *ProjectService) CreateProject(ctx context.Context, input *CreateProjectInput) (*projectModel.Project, error) {
	if err := projectService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidProjectInputErrCategory,
			sentinel_errors.InvalidProjectInputErrMessage,
			err,
		)
	}

	localRepositoryPath, err := filepath.Abs(input.LocalRepositoryPath)
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidLocalRepositoryPathErrCategory,
			sentinel_errors.InvalidLocalRepositoryPathErrMessage,
			err,
		)
	}

	if _, err := os.Stat(filepath.Join(localRepositoryPath, ".git")); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidLocalRepositoryPathErrCategory,
			sentinel_errors.InvalidLocalRepositoryPathErrMessage,
			err,
		)
	}

	githubRepository := input.GithubRepository

	if githubRepository == "" {
		originRemoteURL, err := projectService.gitClient.RunGitCommand(ctx, localRepositoryPath, "remote", "get-url", "origin")
		if err != nil {
			return nil, services.BadRequest(
				sentinel_errors.GithubRemoteNotFoundErrCategory,
				sentinel_errors.GithubRemoteNotFoundErrMessage,
				err,
			)
		}

		githubRepository = githubRepositoryFromRemoteURL(originRemoteURL)
	}

	if !githubRepositoryPattern.MatchString(githubRepository) {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubRepositoryErrCategory,
			sentinel_errors.InvalidGithubRepositoryErrMessage,
			fmt.Errorf("repository %q", githubRepository),
		)
	}

	linearProject, err := projectService.linearClient.GetProject(ctx, linearProjectReferenceFromURL(input.LinearProjectReference))
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.LinearProjectLookupFailedErrCategory,
			sentinel_errors.LinearProjectLookupFailedErrMessage,
			err,
		)
	}

	newProject := &projectModel.Project{
		Uuid:                uuid.NewString(),
		LinearProjectUuid:   linearProject.Uuid,
		Name:                linearProject.Name,
		GithubRepository:    githubRepository,
		LocalRepositoryPath: localRepositoryPath,
	}

	err = projectService.projectWriteRepo.CreateProject(ctx, newProject)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil, services.Conflict(
			sentinel_errors.DuplicateProjectErrCategory,
			sentinel_errors.DuplicateProjectErrMessage,
			err,
		)
	}

	if err != nil {
		return nil, services.Internal(sentinel_errors.ProjectStorageFailedErrCategory, err)
	}

	return newProject, nil
}

func (projectService *ProjectService) ListProjects(ctx context.Context) ([]projectModel.Project, error) {
	projects, err := projectService.projectReadRepo.ListProjects(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.ProjectStorageFailedErrCategory, err)
	}

	return projects, nil
}

// DeleteProject also deletes the issues, sessions and pull requests of the project.
func (projectService *ProjectService) DeleteProject(ctx context.Context, input *DeleteProjectInput) error {
	if err := projectService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidProjectInputErrCategory,
			sentinel_errors.InvalidProjectInputErrMessage,
			err,
		)
	}

	deletedProjectCount, err := projectService.projectWriteRepo.DeleteProjectByGithubRepository(ctx, input.GithubRepository)
	if err != nil {
		return services.Internal(sentinel_errors.ProjectStorageFailedErrCategory, err)
	}

	if deletedProjectCount == 0 {
		return services.NotFound(
			sentinel_errors.ProjectNotFoundErrCategory,
			sentinel_errors.ProjectNotFoundErrMessage,
			fmt.Errorf("repository %q", input.GithubRepository),
		)
	}

	return nil
}

// linearProjectReferenceFromURL returns the slug ID of a Linear project URL, and any other reference unchanged.
// A Linear project URL looks like https://linear.app/<team>/project/<name>-<slugId>/overview.
func linearProjectReferenceFromURL(linearProjectReference string) string {
	linearProjectURL, err := url.Parse(linearProjectReference)
	if err != nil || linearProjectURL.Host == "" {
		return linearProjectReference
	}

	_, projectPathPart, found := strings.Cut(linearProjectURL.Path, "/project/")
	if !found {
		return linearProjectReference
	}

	projectSlug, _, _ := strings.Cut(projectPathPart, "/")

	return projectSlug[strings.LastIndex(projectSlug, "-")+1:]
}

// githubRepositoryFromRemoteURL returns "owner/name" from a GitHub remote URL, and "" for a remote of another host.
// It reads git@github.com:owner/name.git, ssh://git@github.com/owner/name.git and https://github.com/owner/name.git.
func githubRepositoryFromRemoteURL(remoteURL string) string {
	repositoryPath, found := strings.CutPrefix(remoteURL, "git@github.com:")

	if !found {
		parsedRemoteURL, err := url.Parse(remoteURL)
		if err != nil || parsedRemoteURL.Hostname() != "github.com" {
			return ""
		}

		repositoryPath = strings.TrimPrefix(parsedRemoteURL.Path, "/")
	}

	return strings.TrimSuffix(strings.TrimSuffix(repositoryPath, "/"), ".git")
}
