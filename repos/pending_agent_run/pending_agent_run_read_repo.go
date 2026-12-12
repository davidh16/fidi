package pending_agent_run

import (
	"context"

	pendingAgentRunModel "github.com/davidh16/coding-agent-bridge/models/pending_agent_run"

	"gorm.io/gorm"
)

type PendingAgentRunReadRepoInterface interface {
	ListPendingAgentRuns(ctx context.Context) ([]pendingAgentRunModel.PendingAgentRun, error)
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
	var pendingAgentRuns []pendingAgentRunModel.PendingAgentRun

	err := pendingAgentRunReadRepo.database.WithContext(ctx).
		Order("created_at ASC").
		Find(&pendingAgentRuns).Error

	return pendingAgentRuns, err
}
