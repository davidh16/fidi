package pending_agent_run

import (
	"context"
	"time"

	pendingAgentRunModel "github.com/davidh16/coding-agent-bridge/models/pending_agent_run"

	"gorm.io/gorm"
)

type PendingAgentRunWriteRepoInterface interface {
	CreatePendingAgentRun(ctx context.Context, pendingAgentRun *pendingAgentRunModel.PendingAgentRun) error
	SetPendingAgentRunStarted(ctx context.Context, pendingAgentRunUuid string, startedAt time.Time) error
	SetPendingAgentRunNotBefore(ctx context.Context, pendingAgentRunUuid string, notBefore time.Time) error
	DeletePendingAgentRun(ctx context.Context, pendingAgentRunUuid string) error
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

func (pendingAgentRunWriteRepo *PendingAgentRunWriteRepo) DeletePendingAgentRun(ctx context.Context, pendingAgentRunUuid string) error {
	return pendingAgentRunWriteRepo.database.WithContext(ctx).
		Where("uuid = ?", pendingAgentRunUuid).
		Delete(&pendingAgentRunModel.PendingAgentRun{}).Error
}
