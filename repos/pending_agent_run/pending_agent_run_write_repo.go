package pending_agent_run

import (
	"context"
	"time"

	pendingAgentRunModel "github.com/davidh16/fidi/models/pending_agent_run"

	"gorm.io/gorm"
)

type PendingAgentRunWriteRepoInterface interface {
	CreatePendingAgentRun(ctx context.Context, pendingAgentRun *pendingAgentRunModel.PendingAgentRun) error
	SetPendingAgentRunStarted(ctx context.Context, pendingAgentRunUuid string, startedAt time.Time) error
	SetPendingAgentRunNotBefore(ctx context.Context, pendingAgentRunUuid string, notBefore time.Time) error
	SetPendingAgentRunPrompt(ctx context.Context, pendingAgentRunUuid string, prompt string) error
	DeletePendingAgentRun(ctx context.Context, pendingAgentRunUuid string) error
	SetPendingAgentRunUnblocked(ctx context.Context, pendingAgentRunUuid string) (bool, error)
	DeleteBlockedPendingAgentRunsByAgentSessionUuid(ctx context.Context, agentSessionUuid string) (int64, error)
	DeleteBlockedPendingAgentRunsByIssueUuid(ctx context.Context, issueUuid string) (int64, error)
}

type PendingAgentRunWriteRepo struct {
	database *gorm.DB
}

func NewPendingAgentRunWriteRepo(database *gorm.DB) *PendingAgentRunWriteRepo {
	return &PendingAgentRunWriteRepo{
		database: database,
	}
}

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) CreatePendingAgentRun(ctx context.Context, pendingAgentRun *pendingAgentRunModel.PendingAgentRun) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).Create(pendingAgentRun).Error
}

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) SetPendingAgentRunStarted(ctx context.Context, pendingAgentRunUuid string, startedAt time.Time) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).
		Model(&pendingAgentRunModel.PendingAgentRun{}).
		Where("uuid = ?", pendingAgentRunUuid).
		Update("started_at", startedAt).Error
}

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) SetPendingAgentRunNotBefore(ctx context.Context, pendingAgentRunUuid string, notBefore time.Time) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).
		Model(&pendingAgentRunModel.PendingAgentRun{}).
		Where("uuid = ?", pendingAgentRunUuid).
		Update("not_before", notBefore).Error
}

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) SetPendingAgentRunPrompt(ctx context.Context, pendingAgentRunUuid string, prompt string) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).
		Model(&pendingAgentRunModel.PendingAgentRun{}).
		Where("uuid = ?", pendingAgentRunUuid).
		Update("prompt", prompt).Error
}

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) DeletePendingAgentRun(ctx context.Context, pendingAgentRunUuid string) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).
		Where("uuid = ?", pendingAgentRunUuid).
		Delete(&pendingAgentRunModel.PendingAgentRun{}).Error
}

// SetPendingAgentRunUnblocked clears blocked_by_issues, and returns false when the run is not stored or not blocked.
func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) SetPendingAgentRunUnblocked(ctx context.Context, pendingAgentRunUuid string) (bool, error) {
	unblockResult := pendingAgentRunWriteRepo.database.WithContext(ctx).
		Model(&pendingAgentRunModel.PendingAgentRun{}).
		Where("uuid = ? AND blocked_by_issues = ?", pendingAgentRunUuid, true).
		Update("blocked_by_issues", false)
	if unblockResult.Error != nil {
		return false, unblockResult.Error
	}

	return unblockResult.RowsAffected == 1, nil
}

// DeleteBlockedPendingAgentRunsByAgentSessionUuid returns the number of deleted runs.
func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) DeleteBlockedPendingAgentRunsByAgentSessionUuid(ctx context.Context, agentSessionUuid string) (int64, error) {
	deleteResult := pendingAgentRunWriteRepo.database.WithContext(ctx).
		Where("agent_session_uuid = ? AND blocked_by_issues = ?", agentSessionUuid, true).
		Delete(&pendingAgentRunModel.PendingAgentRun{})

	return deleteResult.RowsAffected, deleteResult.Error
}

// DeleteBlockedPendingAgentRunsByIssueUuid returns the number of deleted runs.
func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) DeleteBlockedPendingAgentRunsByIssueUuid(ctx context.Context, issueUuid string) (int64, error) {
	deleteResult := pendingAgentRunWriteRepo.database.WithContext(ctx).
		Where("issue_uuid = ? AND blocked_by_issues = ?", issueUuid, true).
		Delete(&pendingAgentRunModel.PendingAgentRun{})

	return deleteResult.RowsAffected, deleteResult.Error
}
