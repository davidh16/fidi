package pull_request

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	pullRequestModel "github.com/davidh16/fidi/models/pull_request"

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
	return optional_row.FindOptionalRow[pullRequestModel.PullRequest](
		pullRequestReadRepo.database.WithContext(ctx).
			Where("project_uuid = ? AND number = ?", projectUuid, pullRequestNumber),
	)
}
