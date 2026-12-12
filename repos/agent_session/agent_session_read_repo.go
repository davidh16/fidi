package agent_session

import (
	"context"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

	"gorm.io/gorm"
)

type AgentSessionReadRepoInterface interface {
	GetAgentSessionByLinearAgentSessionUuid(ctx context.Context, linearAgentSessionUuid string) (*agentSessionModel.AgentSession, error)
	GetAgentSessionByUuid(ctx context.Context, agentSessionUuid string) (*agentSessionModel.AgentSession, error)
	GetNewestAgentSessionWithCliSession(ctx context.Context, issueUuid string, agentKind agentSessionModel.AgentKindEnum) (*agentSessionModel.AgentSession, error)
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

// GetNewestAgentSessionWithCliSession returns nil and no error when no session of agentKind on the issue has a CLI session.
func (agentSessionReadRepo *AgentSessionReadRepo) GetNewestAgentSessionWithCliSession(ctx context.Context, issueUuid string, agentKind agentSessionModel.AgentKindEnum) (*agentSessionModel.AgentSession, error) {
	var agentSessions []agentSessionModel.AgentSession

	err := agentSessionReadRepo.database.WithContext(ctx).
		Where("issue_uuid = ? AND agent_kind = ? AND cli_session_id IS NOT NULL", issueUuid, agentKind).
		Order("created_at DESC").
		Limit(1).
		Find(&agentSessions).Error
	if err != nil || len(agentSessions) == 0 {
		return nil, err
	}

	return &agentSessions[0], nil
}

// GetAgentSessionByUuid returns nil and no error when no session matches.
func (agentSessionReadRepo *AgentSessionReadRepo) GetAgentSessionByUuid(ctx context.Context, agentSessionUuid string) (*agentSessionModel.AgentSession, error) {
	var agentSessions []agentSessionModel.AgentSession

	err := agentSessionReadRepo.database.WithContext(ctx).
		Where("uuid = ?", agentSessionUuid).
		Limit(1).
		Find(&agentSessions).Error
	if err != nil || len(agentSessions) == 0 {
		return nil, err
	}

	return &agentSessions[0], nil
}
