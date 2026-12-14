package issue

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	issueModel "github.com/davidh16/fidi/models/issue"

	"gorm.io/gorm"
)

type IssueReadRepoInterface interface {
	GetIssueByUuid(ctx context.Context, issueUuid string) (*issueModel.Issue, error)
	GetIssueByLinearIssueUuid(ctx context.Context, linearIssueUuid string) (*issueModel.Issue, error)
	GetIssueByProjectAndIdentifier(ctx context.Context, projectUuid string, issueIdentifier string) (*issueModel.Issue, error)
}

type IssueReadRepo struct {
	database *gorm.DB
}

func NewIssueReadRepo(database *gorm.DB) *IssueReadRepo {
	return &IssueReadRepo{
		database: database,
	}
}

// GetIssueByUuid returns gorm.ErrRecordNotFound when no issue matches.
func (issueReadRepo *IssueReadRepo) GetIssueByUuid(ctx context.Context, issueUuid string) (*issueModel.Issue, error) {
	var issue issueModel.Issue

	err := issueReadRepo.database.WithContext(ctx).
		Where("uuid = ?", issueUuid).
		First(&issue).Error
	if err != nil {
		return nil, err
	}

	return &issue, nil
}

// GetIssueByLinearIssueUuid returns nil and no error when no issue matches.
func (issueReadRepo *IssueReadRepo) GetIssueByLinearIssueUuid(ctx context.Context, linearIssueUuid string) (*issueModel.Issue, error) {
	return optional_row.FindOptionalRow[issueModel.Issue](
		issueReadRepo.database.WithContext(ctx).
			Where("linear_issue_uuid = ?", linearIssueUuid),
	)
}

// GetIssueByProjectAndIdentifier ignores the case of the identifier, and returns nil and no error when no issue matches.
func (issueReadRepo *IssueReadRepo) GetIssueByProjectAndIdentifier(ctx context.Context, projectUuid string, issueIdentifier string) (*issueModel.Issue, error) {
	return optional_row.FindOptionalRow[issueModel.Issue](
		issueReadRepo.database.WithContext(ctx).
			Where("project_uuid = ? AND identifier = ?", projectUuid, issueIdentifier),
	)
}
