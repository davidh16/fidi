package webhook_relay

import (
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type RemoveRelayComputerInput struct {
	RelayComputerId string `validate:"required"`
}

type DeleteWebhookRelayInput struct {
	// DeletesGithubWebhooksAndLinearLabels also deletes the relay webhooks of the projects of this computer, and the Computer labels in Linear.
	DeletesGithubWebhooksAndLinearLabels bool
}

// DeleteWebhookRelayResult lists what Fidi did not delete. The person deletes these by hand.
type DeleteWebhookRelayResult struct {
	LeftOverItems []LeftOverRelayItem
}

type LeftOverRelayItem struct {
	ItemDescription string
	DeleteErr       error
}

type SetUpWebhookRelayInput struct {
	// CloudflareAPIToken is a Cloudflare API token that may edit Workers. CloudflareAPITokenPageURL creates one.
	CloudflareAPIToken string `validate:"required"`
}

// WebhookRelayAddresses are the addresses of the relay that the person enters in Linear and GitHub.
type WebhookRelayAddresses struct {
	WorkerURL                    string
	LinearWebhookURLsByAgentKind map[agentSessionModel.AgentKindEnum]string
	GithubWebhookURL             string
}

type SetUpWebhookRelayResult struct {
	WebhookRelayAddresses
	ConnectedGithubRepositories     []string
	GithubWebhookErrorsByRepository map[string]error
}

// GithubAppInstallState says whether the GitHub App of one agent is installed on a repository, and where to install it.
type GithubAppInstallState struct {
	Installed      bool
	InstallPageURL string
}
