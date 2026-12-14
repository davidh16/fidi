package infra

import (
	"context"
	"fmt"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type LinearClientRegistryInterface interface {
	CreateAgentActivity(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error
}

type LinearClientRegistry struct {
	linearClientsByAgentKind map[agentSessionModel.AgentKindEnum]LinearClientInterface
}

func NewLinearClientRegistry(linearClientsByAgentKind map[agentSessionModel.AgentKindEnum]LinearClientInterface) *LinearClientRegistry {
	return &LinearClientRegistry{
		linearClientsByAgentKind: linearClientsByAgentKind,
	}
}

// CreateAgentActivity posts one message into a Linear agent session, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) CreateAgentActivity(
	ctx context.Context,
	agentKind agentSessionModel.AgentKindEnum,
	linearAgentSessionUuid string,
	activityContent *LinearAgentActivityContent,
) error {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.CreateAgentActivity(ctx, linearAgentSessionUuid, activityContent)
}
