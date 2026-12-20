package pending_agent_run

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	pendingAgentRunModel "github.com/davidh16/fidi/models/pending_agent_run"

	"gorm.io/gorm"
)

type PendingAgentRunReadRepoInterface interface {
	ListPendingAgentRuns(ctx context.Context) ([]pendingAgentRunModel.PendingAgentRun, error)
	ListBlockedPendingAgentRuns(ctx context.Context) ([]pendingAgentRunModel.PendingAgentRun, error)
	GetPendingAgentRunByUuid(ctx context.Context, pendingAgentRunUuid string) (*pendingAgentRunModel.PendingAgentRun, error)
}

type PendingAgentRunReadRepo struct {
	database *gorm.DB
}

func NewPendingAgentRunReadRepo(database *gorm.DB) *PendingAgentRunReadRepo {
	return &PendingAgentRunReadRepo{
		database: database,
	}
}

// ListPendingAgentRuns returns the runs from the oldest to the newest.
func (pendingAgentRunReadRepo *PendingAgentRunReadRepo) ListPendingAgentRuns(ctx context.Context) ([]pendingAgentRunModel.PendingAgentRun, error) {
	pendingAgentRuns := []pendingAgentRunModel.PendingAgentRun{}

	err := pendingAgentRunReadRepo.database.WithContext(ctx).
		Order("created_at ASC").
		Find(&pendingAgentRuns).Error
	if err != nil {
		return nil, err
	}

	return pendingAgentRuns, nil
}

// ListBlockedPendingAgentRuns returns the runs that are blocked by issues, from the oldest to the newest.
func (pendingAgentRunReadRepo *PendingAgentRunReadRepo) ListBlockedPendingAgentRuns(ctx context.Context) ([]pendingAgentRunModel.PendingAgentRun, error) {
	blockedPendingAgentRuns := []pendingAgentRunModel.PendingAgentRun{}

	err := pendingAgentRunReadRepo.database.WithContext(ctx).
		Where("blocked_by_issues = ?", true).
		Order("created_at ASC").
		Find(&blockedPendingAgentRuns).Error
	if err != nil {
		return nil, err
	}

	return blockedPendingAgentRuns, nil
}

// GetPendingAgentRunByUuid returns nil and no error when no run matches.
func (pendingAgentRunReadRepo *PendingAgentRunReadRepo) GetPendingAgentRunByUuid(ctx context.Context, pendingAgentRunUuid string) (*pendingAgentRunModel.PendingAgentRun, error) {
	return optional_row.FindOptionalRow[pendingAgentRunModel.PendingAgentRun](
		pendingAgentRunReadRepo.database.WithContext(ctx).
			Where("uuid = ?", pendingAgentRunUuid),
	)
}
