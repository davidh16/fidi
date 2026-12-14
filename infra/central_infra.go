package infra

import (
	"os"

	"github.com/davidh16/fidi/bridge_data"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type CentralInfra struct {
	// LinearReadClient is one of the agent clients. Reads do not depend on the agent.
	LinearReadClient            LinearClientInterface
	LinearClientRegistry        *LinearClientRegistry
	GithubAppClientRegistry     *GithubAppClientRegistry
	GithubAppManifestClient     GithubAppManifestClientInterface
	LinearAppCredentialsChecker LinearAppCredentialsCheckerInterface
	GitClient                   GitClientInterface
	AgentCLIClient              AgentCLIClientInterface
	CloudflareClient            CloudflareClientInterface
	WebhookRelayOutbox          *WebhookRelayOutbox
	WebhookRelayComputersClient WebhookRelayComputersClientInterface
	LoginItemClient             LoginItemClientInterface
}

func NewCentralInfra() (*CentralInfra, error) {
	linearClientsByAgentKind := map[agentSessionModel.AgentKindEnum]LinearClientInterface{}

	claudeClientId := os.Getenv("LINEAR_CLAUDE_CLIENT_ID")
	claudeClientSecret := os.Getenv("LINEAR_CLAUDE_CLIENT_SECRET")

	if claudeClientId != "" && claudeClientSecret != "" {
		linearClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum] = NewLinearClient(LinearAPIBaseURL, claudeClientId, claudeClientSecret)
	}

	codexClientId := os.Getenv("LINEAR_CODEX_CLIENT_ID")
	codexClientSecret := os.Getenv("LINEAR_CODEX_CLIENT_SECRET")

	if codexClientId != "" && codexClientSecret != "" {
		linearClientsByAgentKind[agentSessionModel.CodexAgentKindEnum] = NewLinearClient(LinearAPIBaseURL, codexClientId, codexClientSecret)
	}

	linearReadClient, found := linearClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum]
	if !found {
		linearReadClient, found = linearClientsByAgentKind[agentSessionModel.CodexAgentKindEnum]
	}

	if !found {
		linearReadClient = missingLinearClient{}
	}

	githubAppClientsByAgentKind := map[agentSessionModel.AgentKindEnum]GithubAppClientInterface{}

	for agentKind, githubAppSettings := range bridge_data.GithubAppSettingsByAgentKind {
		githubAppId := os.Getenv(githubAppSettings.AppIdSettingName)
		githubAppPrivateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
		if err != nil {
			return nil, err
		}

		if githubAppId != "" {
			githubAppClient, err := NewGithubAppClient(GithubAPIBaseURL, githubAppId, githubAppPrivateKeyPath)
			if err != nil {
				return nil, err
			}

			githubAppClientsByAgentKind[agentKind] = githubAppClient
		}
	}

	return &CentralInfra{
		LinearReadClient:            linearReadClient,
		LinearClientRegistry:        NewLinearClientRegistry(linearClientsByAgentKind),
		GithubAppClientRegistry:     NewGithubAppClientRegistry(githubAppClientsByAgentKind),
		GithubAppManifestClient:     NewGithubAppManifestClient(GithubAPIBaseURL),
		LinearAppCredentialsChecker: NewLinearAppCredentialsChecker(LinearAPIBaseURL),
		GitClient:                   NewGitClient(),
		AgentCLIClient:              NewAgentCLIClient("claude", "codex"),
		CloudflareClient:            NewCloudflareClient(CloudflareAPIBaseURL),
		WebhookRelayOutbox:          NewWebhookRelayOutbox(),
		WebhookRelayComputersClient: NewWebhookRelayComputersClient(),
		LoginItemClient:             NewLoginItemClient(),
	}, nil
}
