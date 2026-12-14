package infra

import "github.com/davidh16/fidi/logger"

type CentralInfra struct {
	LinearReadClient            LinearClientInterface
	LinearClientRegistry        LinearClientRegistryInterface
	GithubAppClientRegistry     GithubAppClientRegistryInterface
	GithubAppManifestClient     GithubAppManifestClientInterface
	LinearAppCredentialsChecker LinearAppCredentialsCheckerInterface
	GitClient                   GitClientInterface
	AgentCliClient              AgentCliClientInterface
	CloudflareClient            CloudflareClientInterface
	WebhookRelayOutbox          WebhookRelayOutboxInterface
	WebhookRelayClient          WebhookRelayClientInterface
	WebhookRelayComputersClient WebhookRelayComputersClientInterface
	DialogClient                DialogClientInterface
	LoginItemClient             LoginItemClientInterface
	AgentGithubLoginClient      AgentGithubLoginClientInterface
	BridgeSettingsClient        BridgeSettingsClientInterface
	PasswordSealClient          PasswordSealClientInterface
}

func NewCentralInfra(appLogger *logger.Logger) (*CentralInfra, error) {
	linearClientRegistry := NewLinearClientRegistryFromSettings()

	githubAppClientRegistry, err := NewGithubAppClientRegistryFromSettings()
	if err != nil {
		return nil, err
	}

	webhookRelayOutbox := NewWebhookRelayOutbox()

	return &CentralInfra{
		LinearReadClient:            linearClientRegistry.LinearReadClient(),
		LinearClientRegistry:        linearClientRegistry,
		GithubAppClientRegistry:     githubAppClientRegistry,
		GithubAppManifestClient:     NewGithubAppManifestClient(GithubApiBaseUrl),
		LinearAppCredentialsChecker: NewLinearAppCredentialsChecker(LinearApiBaseUrl),
		GitClient:                   NewGitClient(),
		AgentCliClient:              NewAgentCliClient("claude", "codex"),
		CloudflareClient:            NewCloudflareClient(CloudflareApiBaseUrl),
		WebhookRelayOutbox:          webhookRelayOutbox,
		WebhookRelayClient:          NewWebhookRelayClient(webhookRelayOutbox, appLogger),
		WebhookRelayComputersClient: NewWebhookRelayComputersClient(),
		DialogClient:                NewDialogClient(),
		LoginItemClient:             NewLoginItemClient(),
		AgentGithubLoginClient:      NewAgentGithubLoginClient(),
		BridgeSettingsClient:        NewBridgeSettingsClient(),
		PasswordSealClient:          NewPasswordSealClient(),
	}, nil
}
