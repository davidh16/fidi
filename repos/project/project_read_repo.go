package project

import (
	"context"

	projectModel "github.com/davidh16/coding-agent-bridge/models/project"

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
	var projects []projectModel.Project

	err := projectReadRepo.database.WithContext(ctx).
		Where("linear_project_uuid = ?", linearProjectUuid).
		Limit(1).
		Find(&projects).Error
	if err != nil || len(projects) == 0 {
		return nil, err
	}

	return &projects[0], nil
}

// GetProjectByGithubRepository returns nil and no error when no project matches. The match ignores case.
func (projectReadRepo *ProjectReadRepo) GetProjectByGithubRepository(ctx context.Context, githubRepository string) (*projectModel.Project, error) {
	var projects []projectModel.Project

	err := projectReadRepo.database.WithContext(ctx).
		Where("github_repository = ?", githubRepository).
		Limit(1).
		Find(&projects).Error
	if err != nil || len(projects) == 0 {
		return nil, err
	}

	return &projects[0], nil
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
