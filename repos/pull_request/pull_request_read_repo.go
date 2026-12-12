package pull_request

import (
	"context"

	pullRequestModel "github.com/davidh16/coding-agent-bridge/models/pull_request"

	"gorm.io/gorm"
)

type PullRequestReadRepoInterface interface {
	GetPullRequestByProjectAndNumber(ctx context.Context, projectUuid string, pullRequestNumber int) (*pullRequestModel.PullRequest, error)
}

type PullRequestReadRepo struct {
	database *gorm.DB
}

func NewPullRequestReadRepo(database *gorm.DB) *PullRequestReadRepo {
	return &PullRequestReadRepo{
		database: database,
	}
}

// GetPullRequestByProjectAndNumber returns nil and no error when no pull request matches.
func (pullRequestReadRepo *PullRequestReadRepo) GetPullRequestByProjectAndNumber(ctx context.Context, projectUuid string, pullRequestNumber int) (*pullRequestModel.PullRequest, error) {
	var pullRequests []pullRequestModel.PullRequest

	err := pullRequestReadRepo.database.WithContext(ctx).
		Where("project_uuid = ? AND number = ?", projectUuid, pullRequestNumber).
		Limit(1).
		Find(&pullRequests).Error
	if err != nil || len(pullRequests) == 0 {
		return nil, err
	}

	return &pullRequests[0], nil
}
