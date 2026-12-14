package infra

import (
	"fmt"
	"maps"
	"os"

	"github.com/davidh16/fidi/bridge_data"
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

// NewGithubAppClientRegistryFromSettings reads the app ID and the private key path of each agent.
func NewGithubAppClientRegistryFromSettings() (*GithubAppClientRegistry, error) {
	githubAppClientsByAgentKind := map[agentSessionModel.AgentKindEnum]GithubAppClientInterface{}

	for agentKind, githubAppSettings := range bridge_data.GithubAppSettingsByAgentKind {
		githubAppId := os.Getenv(githubAppSettings.AppIdSettingName)
		githubAppPrivateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
		if err != nil {
			return nil, err
		}

		if githubAppId == "" {
			continue
		}

		githubAppClient, err := NewGithubAppClient(GithubApiBaseUrl, githubAppId, githubAppPrivateKeyPath)
		if err != nil {
			return nil, err
		}

		githubAppClientsByAgentKind[agentKind] = githubAppClient
	}

	return NewGithubAppClientRegistry(githubAppClientsByAgentKind), nil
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
