package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/davidh16/fidi/infra"
	projectModel "github.com/davidh16/fidi/models/project"
	projectRepo "github.com/davidh16/fidi/repos/project"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"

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

	gitFolderPath := filepath.Join(localRepositoryPath, ".git")
	if !projectService.gitClient.PathExists(gitFolderPath) {
		return nil, services.BadRequest(
			sentinel_errors.InvalidLocalRepositoryPathErrCategory,
			sentinel_errors.InvalidLocalRepositoryPathErrMessage,
			fmt.Errorf("%s does not exist", gitFolderPath),
		)
	}

	githubRepository := input.GithubRepository

	if githubRepository == "" {
		originRemoteUrl, err := projectService.gitClient.RunGitCommand(
			ctx,
			localRepositoryPath,
			"remote",
			"get-url",
			"origin",
		)
		if err != nil {
			return nil, services.BadRequest(
				sentinel_errors.GithubRemoteNotFoundErrCategory,
				sentinel_errors.GithubRemoteNotFoundErrMessage,
				err,
			)
		}

		githubRepository = githubRepositoryFromRemoteUrl(originRemoteUrl)
	}

	if !githubRepositoryPattern.MatchString(githubRepository) {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubRepositoryErrCategory,
			sentinel_errors.InvalidGithubRepositoryErrMessage,
			fmt.Errorf("repository %q", githubRepository),
		)
	}

	linearProject, err := projectService.linearClient.GetProject(ctx, linearProjectReferenceFromUrl(input.LinearProjectReference))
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

// linearProjectReferenceFromUrl returns the slug ID of a Linear project URL such as https://linear.app/<team>/project/<name>-<slugId>/overview, and any other reference unchanged.
func linearProjectReferenceFromUrl(linearProjectReference string) string {
	linearProjectUrl, err := url.Parse(linearProjectReference)
	if err != nil || linearProjectUrl.Host == "" {
		return linearProjectReference
	}

	_, projectPathPart, found := strings.Cut(linearProjectUrl.Path, "/project/")
	if !found {
		return linearProjectReference
	}

	projectSlug, _, _ := strings.Cut(projectPathPart, "/")

	return projectSlug[strings.LastIndex(projectSlug, "-")+1:]
}

// githubRepositoryFromRemoteUrl returns "owner/name" from a git@, ssh:// or https:// remote URL of GitHub, and "" for another host.
func githubRepositoryFromRemoteUrl(remoteUrl string) string {
	repositoryPath, found := strings.CutPrefix(remoteUrl, "git@github.com:")

	if !found {
		parsedRemoteUrl, err := url.Parse(remoteUrl)
		if err != nil || parsedRemoteUrl.Hostname() != "github.com" {
			return ""
		}

		repositoryPath = strings.TrimPrefix(parsedRemoteUrl.Path, "/")
	}

	return strings.TrimSuffix(strings.TrimSuffix(repositoryPath, "/"), ".git")
}
