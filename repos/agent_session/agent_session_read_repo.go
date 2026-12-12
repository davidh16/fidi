package agent_session

import (
	"context"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

	"gorm.io/gorm"
)

type AgentSessionReadRepoInterface interface {
	GetAgentSessionByLinearAgentSessionUuid(ctx context.Context, linearAgentSessionUuid string) (*agentSessionModel.AgentSession, error)
}

type AgentSessionReadRepo struct {
	database *gorm.DB
}

func NewAgentSessionReadRepo(database *gorm.DB) *AgentSessionReadRepo {
	return &AgentSessionReadRepo{
		database: database,
	}
}

// GetAgentSessionByLinearAgentSessionUuid returns nil and no error when no session matches.
func (agentSessionReadRepo *AgentSessionReadRepo) GetAgentSessionByLinearAgentSessionUuid(ctx context.Context, linearAgentSessionUuid string) (*agentSessionModel.AgentSession, error) {
	var agentSessions []agentSessionModel.AgentSession

	err := agentSessionReadRepo.database.WithContext(ctx).
		Where("linear_agent_session_uuid = ?", linearAgentSessionUuid).
		Limit(1).
		Find(&agentSessions).Error
	if err != nil || len(agentSessions) == 0 {
		return nil, err
	}

	return &agentSessions[0], nil
}
