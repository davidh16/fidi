package infra

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

type CentralInfra struct {
	// LinearReadClient is one of the agent clients. Reads do not depend on the agent.
	LinearReadClient        LinearClientInterface
	LinearClientRegistry    *LinearClientRegistry
	GithubAppClientRegistry *GithubAppClientRegistry
	GitClient               GitClientInterface
	AgentCLIClient          AgentCLIClientInterface
	CloudflareClient        CloudflareClientInterface
	WranglerClient          WranglerClientInterface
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
		return nil, errors.New("set the client ID and secret of the Claude or Codex Linear app")
	}

	githubAppClientsByAgentKind := map[agentSessionModel.AgentKindEnum]GithubAppClientInterface{}

	claudeGithubAppId := os.Getenv("GITHUB_CLAUDE_APP_ID")
	claudeGithubAppPrivateKeyPath := os.Getenv("GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH")

	if claudeGithubAppId != "" && claudeGithubAppPrivateKeyPath != "" {
		claudeGithubAppClient, err := NewGithubAppClient(GithubAPIBaseURL, claudeGithubAppId, claudeGithubAppPrivateKeyPath)
		if err != nil {
			return nil, err
		}

		githubAppClientsByAgentKind[agentSessionModel.ClaudeAgentKindEnum] = claudeGithubAppClient
	}

	codexGithubAppId := os.Getenv("GITHUB_CODEX_APP_ID")
	codexGithubAppPrivateKeyPath := os.Getenv("GITHUB_CODEX_APP_PRIVATE_KEY_PATH")

	if codexGithubAppId != "" && codexGithubAppPrivateKeyPath != "" {
		codexGithubAppClient, err := NewGithubAppClient(GithubAPIBaseURL, codexGithubAppId, codexGithubAppPrivateKeyPath)
		if err != nil {
			return nil, err
		}

		githubAppClientsByAgentKind[agentSessionModel.CodexAgentKindEnum] = codexGithubAppClient
	}

	// Without Node.js, npx is missing, and only the Cloudflare setup fails.
	npxPath, _ := exec.LookPath("npx")

	return &CentralInfra{
		LinearReadClient:        linearReadClient,
		LinearClientRegistry:    NewLinearClientRegistry(linearClientsByAgentKind),
		GithubAppClientRegistry: NewGithubAppClientRegistry(githubAppClientsByAgentKind),
		GitClient:               NewGitClient(),
		AgentCLIClient:          NewAgentCLIClient("claude", "codex"),
		CloudflareClient:        NewCloudflareClient(CloudflareAPIBaseURL),
		WranglerClient:          NewWranglerClient(npxPath, filepath.Dir(os.Getenv("DATABASE_PATH"))),
	}, nil
}
