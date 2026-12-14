package project

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	projectModel "github.com/davidh16/fidi/models/project"

	"gorm.io/gorm"
)

type ProjectReadRepoInterface interface {
	GetProjectByUuid(ctx context.Context, projectUuid string) (*projectModel.Project, error)
	GetProjectByLinearProjectUuid(ctx context.Context, linearProjectUuid string) (*projectModel.Project, error)
	GetProjectByGithubRepository(ctx context.Context, githubRepository string) (*projectModel.Project, error)
	ListProjects(ctx context.Context) ([]projectModel.Project, error)
}

type ProjectReadRepo struct {
	database *gorm.DB
}

func NewProjectReadRepo(database *gorm.DB) *ProjectReadRepo {
	return &ProjectReadRepo{
		database: database,
	}
}

// GetProjectByUuid returns gorm.ErrRecordNotFound when no project matches.
func (projectReadRepo *ProjectReadRepo) GetProjectByUuid(ctx context.Context, projectUuid string) (*projectModel.Project, error) {
	var project projectModel.Project

	err := projectReadRepo.database.WithContext(ctx).
		Where("uuid = ?", projectUuid).
		First(&project).Error
	if err != nil {
		return nil, err
	}

	return &project, nil
}

// GetProjectByLinearProjectUuid returns nil and no error when no project matches.
func (projectReadRepo *ProjectReadRepo) GetProjectByLinearProjectUuid(ctx context.Context, linearProjectUuid string) (*projectModel.Project, error) {
	return optional_row.FindOptionalRow[projectModel.Project](
		projectReadRepo.database.WithContext(ctx).
			Where("linear_project_uuid = ?", linearProjectUuid),
	)
}

// GetProjectByGithubRepository returns nil and no error when no project matches. The match ignores case.
func (projectReadRepo *ProjectReadRepo) GetProjectByGithubRepository(ctx context.Context, githubRepository string) (*projectModel.Project, error) {
	return optional_row.FindOptionalRow[projectModel.Project](
		projectReadRepo.database.WithContext(ctx).
			Where("github_repository = ?", githubRepository),
	)
}

func (projectReadRepo *ProjectReadRepo) ListProjects(ctx context.Context) ([]projectModel.Project, error) {
	projects := []projectModel.Project{}

	err := projectReadRepo.database.WithContext(ctx).
		Order("name").
		Find(&projects).Error
	if err != nil {
		return nil, err
	}

	return projects, nil
}
