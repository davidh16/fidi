package received_issue_handoff

import (
	"context"

	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ReceivedIssueHandoffWriteRepoInterface interface {
	// SaveReceivedIssueHandoff replaces an earlier received handoff of the same issue.
	SaveReceivedIssueHandoff(ctx context.Context, receivedIssueHandoff *receivedIssueHandoffModel.ReceivedIssueHandoff) error
	DeleteReceivedIssueHandoff(ctx context.Context, linearIssueUuid string) error
}

type ReceivedIssueHandoffWriteRepo struct {
	database *gorm.DB
}

func NewReceivedIssueHandoffWriteRepo(database *gorm.DB) *ReceivedIssueHandoffWriteRepo {
	return &ReceivedIssueHandoffWriteRepo{
		database: database,
	}
}

func (receivedIssueHandoffWriteRepo *ReceivedIssueHandoffWriteRepo) SaveReceivedIssueHandoff(ctx context.Context, receivedIssueHandoff *receivedIssueHandoffModel.ReceivedIssueHandoff) error {
	return receivedIssueHandoffWriteRepo.database.WithContext(ctx).
		Clauses(clause.OnConflict{
			UpdateAll: true,
		}).
		Create(receivedIssueHandoff).Error
}

func (receivedIssueHandoffWriteRepo *ReceivedIssueHandoffWriteRepo) DeleteReceivedIssueHandoff(ctx context.Context, linearIssueUuid string) error {
	return receivedIssueHandoffWriteRepo.database.WithContext(ctx).
		Where("linear_issue_uuid = ?", linearIssueUuid).
		Delete(&receivedIssueHandoffModel.ReceivedIssueHandoff{}).Error
}
