package agent_session

import (
	"context"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

	"gorm.io/gorm"
)

type AgentSessionWriteRepoInterface interface {
	WithTx(tx *gorm.DB) AgentSessionWriteRepoInterface
	CreateAgentSession(ctx context.Context, agentSession *agentSessionModel.AgentSession) error
	SetCliSessionId(ctx context.Context, agentSessionUuid string, cliSessionId string) error
	ReplaceCliSessionId(ctx context.Context, oldCliSessionId string, newCliSessionId string) error
}

type AgentSessionWriteRepo struct {
	database *gorm.DB
}

func NewAgentSessionWriteRepo(database *gorm.DB) *AgentSessionWriteRepo {
	return &AgentSessionWriteRepo{
		database: database,
	}
}

func (agentSessionWriteRepo *AgentSessionWriteRepo) WithTx(tx *gorm.DB) AgentSessionWriteRepoInterface {
	return &AgentSessionWriteRepo{
		database: tx,
	}
}

func (agentSessionWriteRepo *AgentSessionWriteRepo) CreateAgentSession(ctx context.Context, agentSession *agentSessionModel.AgentSession) error {
	return agentSessionWriteRepo.database.WithContext(ctx).Create(agentSession).Error
}

func (agentSessionWriteRepo *AgentSessionWriteRepo) SetCliSessionId(ctx context.Context, agentSessionUuid string, cliSessionId string) error {
	return agentSessionWriteRepo.database.WithContext(ctx).
		Model(&agentSessionModel.AgentSession{}).
		Where("uuid = ?", agentSessionUuid).
		Update("cli_session_id", cliSessionId).Error
}

// ReplaceCliSessionId moves every agent session that uses oldCliSessionId to newCliSessionId.
func (agentSessionWriteRepo *AgentSessionWriteRepo) ReplaceCliSessionId(ctx context.Context, oldCliSessionId string, newCliSessionId string) error {
	return agentSessionWriteRepo.database.WithContext(ctx).
		Model(&agentSessionModel.AgentSession{}).
		Where("cli_session_id = ?", oldCliSessionId).
		Update("cli_session_id", newCliSessionId).Error
}
