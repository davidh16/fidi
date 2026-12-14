package infra

import (
	"fmt"
	"maps"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type GithubAppClientRegistryInterface interface {
	GetGithubAppClient(agentKind agentSessionModel.AgentKindEnum) (GithubAppClientInterface, error)
	GithubAppClientsByAgentKind() map[agentSessionModel.AgentKindEnum]GithubAppClientInterface
}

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

// GithubAppClientsByAgentKind returns the GitHub App client of each agent that has an app.
func (githubAppClientRegistry *GithubAppClientRegistry) GithubAppClientsByAgentKind() map[agentSessionModel.AgentKindEnum]GithubAppClientInterface {
	return maps.Clone(githubAppClientRegistry.githubAppClientsByAgentKind)
}
