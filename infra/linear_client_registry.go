package infra

import (
	"context"
	"fmt"
	"os"
	"strings"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

// The agents whose Linear apps the registry reads from the settings, in the order that picks the read client.
var linearAppAgentKinds = []agentSessionModel.AgentKindEnum{
	agentSessionModel.ClaudeAgentKindEnum,
	agentSessionModel.CodexAgentKindEnum,
}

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

// NewLinearClientRegistryFromSettings reads LINEAR_<AGENT>_CLIENT_ID and LINEAR_<AGENT>_CLIENT_SECRET of each agent.
func NewLinearClientRegistryFromSettings() *LinearClientRegistry {
	linearClientsByAgentKind := map[agentSessionModel.AgentKindEnum]LinearClientInterface{}

	for _, agentKind := range linearAppAgentKinds {
		linearAppSettingPrefix := "LINEAR_" + strings.ToUpper(string(agentKind)) + "_"
		clientId := os.Getenv(linearAppSettingPrefix + "CLIENT_ID")
		clientSecret := os.Getenv(linearAppSettingPrefix + "CLIENT_SECRET")

		if clientId != "" && clientSecret != "" {
			linearClientsByAgentKind[agentKind] = NewLinearClient(LinearApiBaseUrl, clientId, clientSecret)
		}
	}

	return NewLinearClientRegistry(linearClientsByAgentKind)
}

// LinearReadClient returns the client of the first agent with a Linear app.
func (linearClientRegistry *LinearClientRegistry) LinearReadClient() LinearClientInterface {
	for _, agentKind := range linearAppAgentKinds {
		if agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]; found {
			return agentLinearClient
		}
	}

	return missingLinearClient{}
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
