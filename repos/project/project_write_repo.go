package project

import (
	"context"

	projectModel "github.com/davidh16/coding-agent-bridge/models/project"

	"gorm.io/gorm"
)

type ProjectWriteRepoInterface interface {
	CreateProject(ctx context.Context, project *projectModel.Project) error
	DeleteProjectByGithubRepository(ctx context.Context, githubRepository string) (int64, error)
}

type ProjectWriteRepo struct {
	database *gorm.DB
}

func NewProjectWriteRepo(database *gorm.DB) *ProjectWriteRepo {
	return &ProjectWriteRepo{
		database: database,
	}
}

func (projectWriteRepo *ProjectWriteRepo) CreateProject(ctx context.Context, project *projectModel.Project) error {
	return projectWriteRepo.database.WithContext(ctx).Create(project).Error
}

// DeleteProjectByGithubRepository returns the number of deleted projects. The database also deletes their issues.
func (projectWriteRepo *ProjectWriteRepo) DeleteProjectByGithubRepository(ctx context.Context, githubRepository string) (int64, error) {
	deleteResult := projectWriteRepo.database.WithContext(ctx).
		Where("github_repository = ?", githubRepository).
		Delete(&projectModel.Project{})

	return deleteResult.RowsAffected, deleteResult.Error
}
