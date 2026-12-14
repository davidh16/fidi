package infra

import (
	"os"

	"github.com/davidh16/fidi/bridge_data"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type CentralInfra struct {
	// LinearReadClient is one of the agent clients. Reads do not depend on the agent.
	LinearReadClient        LinearClientInterface
	LinearClientRegistry    *LinearClientRegistry
	GithubAppClientRegistry *GithubAppClientRegistry
	GithubAppManifestClient GithubAppManifestClientInterface
	// LinearAppCredentialsChecker checks a new Linear app before the bridge saves it.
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

	claudeClientID := os.Getenv("LINEAR_CLAUDE_CLIENT_ID")
	claudeClientSecret := os.Getenv("LINEAR_CLAUDE_CLIENT_SECRET")

	if claudeClientID != "" && claudeClientSecret != "" {
		linearClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum] = NewLinearClient(LinearAPIBaseURL, claudeClientID, claudeClientSecret)
	}

	codexClientID := os.Getenv("LINEAR_CODEX_CLIENT_ID")
	codexClientSecret := os.Getenv("LINEAR_CODEX_CLIENT_SECRET")

	if codexClientID != "" && codexClientSecret != "" {
		linearClientsByAgentKind[agentSessionModel.CodexAgentKindEnum] = NewLinearClient(LinearAPIBaseURL, codexClientID, codexClientSecret)
	}

	linearReadClient, found := linearClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum]
	if !found {
		linearReadClient, found = linearClientsByAgentKind[agentSessionModel.CodexAgentKindEnum]
	}

	if !found {
		linearReadClient = missingLinearClient{}
	}

	githubAppClientsByAgentKind := map[agentSessionModel.AgentKindEnum]GithubAppClientInterface{}

	claudeGithubAppId := os.Getenv("GITHUB_CLAUDE_APP_ID")
	claudeGithubAppPrivateKeyPath, err := bridge_data.PathSetting("GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH", "github-apps/claude.pem")
	if err != nil {
		return nil, err
	}

	if claudeGithubAppId != "" {
		claudeGithubAppClient, err := NewGithubAppClient(GithubAPIBaseURL, claudeGithubAppId, claudeGithubAppPrivateKeyPath)
		if err != nil {
			return nil, err
		}

		githubAppClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum] = claudeGithubAppClient
	}

	codexGithubAppId := os.Getenv("GITHUB_CODEX_APP_ID")
	codexGithubAppPrivateKeyPath, err := bridge_data.PathSetting("GITHUB_CODEX_APP_PRIVATE_KEY_PATH", "github-apps/codex.pem")
	if err != nil {
		return nil, err
	}

	if codexGithubAppId != "" {
		codexGithubAppClient, err := NewGithubAppClient(GithubAPIBaseURL, codexGithubAppId, codexGithubAppPrivateKeyPath)
		if err != nil {
			return nil, err
		}

		githubAppClientsByAgentKind[agentSessionModel.CodexAgentKindEnum] = codexGithubAppClient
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
