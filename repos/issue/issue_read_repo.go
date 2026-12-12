package issue

import (
	"context"

	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"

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
	var issues []issueModel.Issue

	err := issueReadRepo.database.WithContext(ctx).
		Where("linear_issue_uuid = ?", linearIssueUuid).
		Limit(1).
		Find(&issues).Error
	if err != nil || len(issues) == 0 {
		return nil, err
	}

	return &issues[0], nil
}

// GetIssueByProjectAndIdentifier returns nil and no error when no issue matches. The identifier match ignores case.
func (issueReadRepo *IssueReadRepo) GetIssueByProjectAndIdentifier(ctx context.Context, projectUuid string, issueIdentifier string) (*issueModel.Issue, error) {
	var issues []issueModel.Issue

	err := issueReadRepo.database.WithContext(ctx).
		Where("project_uuid = ? AND identifier = ?", projectUuid, issueIdentifier).
		Limit(1).
		Find(&issues).Error
	if err != nil || len(issues) == 0 {
		return nil, err
	}

	return &issues[0], nil
}
