package project

import (
	"context"

	projectModel "github.com/davidh16/fidi/models/project"

	"gorm.io/gorm"
)

type ProjectWriteRepoInterface interface {
	CreateProject(ctx context.Context, project *projectModel.Project) error
	DeleteProjectByGithubRepository(ctx context.Context, githubRepository string) (int64, error)
	UpdateProjectGithubWebhookSet(ctx context.Context, githubRepository string, githubWebhookSet bool) error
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

// DeleteProjectByGithubRepository returns the number of deleted projects, and the database also deletes their issues.
func (projectWriteRepo *ProjectWriteRepo) DeleteProjectByGithubRepository(ctx context.Context, githubRepository string) (int64, error) {
	deleteResult := projectWriteRepo.database.WithContext(ctx).
		Where("github_repository = ?", githubRepository).
		Delete(&projectModel.Project{})

	return deleteResult.RowsAffected, deleteResult.Error
}

func (projectWriteRepo *ProjectWriteRepo) UpdateProjectGithubWebhookSet(ctx context.Context, githubRepository string, githubWebhookSet bool) error {
	return projectWriteRepo.database.WithContext(ctx).
		Model(&projectModel.Project{}).
		Where("github_repository = ?", githubRepository).
		Update("github_webhook_set", githubWebhookSet).Error
}
