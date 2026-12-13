package received_issue_handoff

import (
	"context"

	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"

	"gorm.io/gorm"
)

type ReceivedIssueHandoffReadRepoInterface interface {
	GetReceivedIssueHandoff(ctx context.Context, linearIssueUuid string) (*receivedIssueHandoffModel.ReceivedIssueHandoff, error)
}

type ReceivedIssueHandoffReadRepo struct {
	database *gorm.DB
}

func NewReceivedIssueHandoffReadRepo(database *gorm.DB) *ReceivedIssueHandoffReadRepo {
	return &ReceivedIssueHandoffReadRepo{
		database: database,
	}
}

// GetReceivedIssueHandoff returns nil and no error when the issue has no received handoff.
func (receivedIssueHandoffReadRepo *ReceivedIssueHandoffReadRepo) GetReceivedIssueHandoff(ctx context.Context, linearIssueUuid string) (*receivedIssueHandoffModel.ReceivedIssueHandoff, error) {
	var receivedIssueHandoffs []receivedIssueHandoffModel.ReceivedIssueHandoff

	err := receivedIssueHandoffReadRepo.database.WithContext(ctx).
		Where("linear_issue_uuid = ?", linearIssueUuid).
		Limit(1).
		Find(&receivedIssueHandoffs).Error
	if err != nil || len(receivedIssueHandoffs) == 0 {
		return nil, err
	}

	return &receivedIssueHandoffs[0], nil
}
