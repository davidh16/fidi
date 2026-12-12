package pull_request

import (
	"context"

	pullRequestModel "github.com/davidh16/coding-agent-bridge/models/pull_request"

	"gorm.io/gorm"
)

type PullRequestWriteRepoInterface interface {
	WithTx(tx *gorm.DB) PullRequestWriteRepoInterface
	CreatePullRequest(ctx context.Context, pullRequest *pullRequestModel.PullRequest) error
}

type PullRequestWriteRepo struct {
	database *gorm.DB
}

func NewPullRequestWriteRepo(database *gorm.DB) *PullRequestWriteRepo {
	return &PullRequestWriteRepo{
		database: database,
	}
}

func (pullRequestWriteRepo *PullRequestWriteRepo) WithTx(tx *gorm.DB) PullRequestWriteRepoInterface {
	return &PullRequestWriteRepo{
		database: tx,
	}
}

func (pullRequestWriteRepo *PullRequestWriteRepo) CreatePullRequest(ctx context.Context, pullRequest *pullRequestModel.PullRequest) error {
	return pullRequestWriteRepo.database.WithContext(ctx).Create(pullRequest).Error
}
