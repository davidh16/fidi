package infra

import (
	"fmt"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

// GithubAppClientRegistry holds the GitHub App client of each agent.
type GithubAppClientRegistry struct {
	githubAppClientsByAgentKind map[agentSessionModel.AgentKindEnum]GithubAppClientInterface
}

func NewGithubAppClientRegistry(githubAppClientsByAgentKind map[agentSessionModel.AgentKindEnum]GithubAppClientInterface) *GithubAppClientRegistry {
	return &GithubAppClientRegistry{
		githubAppClientsByAgentKind: githubAppClientsByAgentKind,
	}
}

func (githubAppClientRegistry *GithubAppClientRegistry) GetGithubAppClient(agentKind agentSessionModel.AgentKindEnum) (GithubAppClientInterface, error) {
	agentGithubAppClient, found := githubAppClientRegistry.githubAppClientsByAgentKind[agentKind]
	if !found {
		return nil, fmt.Errorf("the GitHub App of agent %q has no app ID and private key path", agentKind)
	}

	return agentGithubAppClient, nil
}
