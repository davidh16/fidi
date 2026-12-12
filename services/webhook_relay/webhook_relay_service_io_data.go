package webhook_relay

import (
	"io"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

type SetUpWebhookRelayInput struct {
	// LoginOutput shows the Cloudflare login, when the bridge has no login yet.
	LoginOutput io.Writer `validate:"required"`
}

type SetUpWebhookRelayResult struct {
	WorkerURL                       string
	LinearWebhookURLsByAgentKind    map[agentSessionModel.AgentKindEnum]string
	GithubWebhookURL                string
	ConnectedGithubRepositories     []string
	GithubWebhookErrorsByRepository map[string]error
}
