package webhook_relay

import (
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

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
