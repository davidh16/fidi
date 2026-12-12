package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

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
}

func NewProjectService(
	inputValidator *validator.Validator,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	projectWriteRepo projectRepo.ProjectWriteRepoInterface,
	linearClient infra.LinearClientInterface,
) *ProjectService {
	return &ProjectService{
		inputValidator:   inputValidator,
		projectReadRepo:  projectReadRepo,
		projectWriteRepo: projectWriteRepo,
		linearClient:     linearClient,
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

	if !githubRepositoryPattern.MatchString(input.GithubRepository) {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubRepositoryErrCategory,
			sentinel_errors.InvalidGithubRepositoryErrMessage,
			fmt.Errorf("repository %q", input.GithubRepository),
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

	linearProject, err := projectService.linearClient.GetProject(ctx, input.LinearProjectReference)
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
		GithubRepository:    input.GithubRepository,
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
