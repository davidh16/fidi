package received_issue_handoff

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"

	"gorm.io/gorm"
)

type ReceivedIssueHandoffReadRepoInterface interface {
	GetReceivedIssueHandoffByLinearIssueUuid(ctx context.Context, linearIssueUuid string) (*receivedIssueHandoffModel.ReceivedIssueHandoff, error)
}

type ReceivedIssueHandoffReadRepo struct {
	database *gorm.DB
}

func NewReceivedIssueHandoffReadRepo(database *gorm.DB) *ReceivedIssueHandoffReadRepo {
	return &ReceivedIssueHandoffReadRepo{
		database: database,
	}
}

// GetReceivedIssueHandoffByLinearIssueUuid returns nil and no error when the issue has no received handoff.
func (receivedIssueHandoffReadRepo *ReceivedIssueHandoffReadRepo) GetReceivedIssueHandoffByLinearIssueUuid(
	ctx context.Context,
	linearIssueUuid string,
) (*receivedIssueHandoffModel.ReceivedIssueHandoff, error) {
	return optional_row.FindOptionalRow[receivedIssueHandoffModel.ReceivedIssueHandoff](
		receivedIssueHandoffReadRepo.database.WithContext(ctx).
			Where("linear_issue_uuid = ?", linearIssueUuid),
	)
}
