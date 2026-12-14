package webhook_relay

import (
	"time"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type ConnectGithubRepositoryToRelayInput struct {
	GithubRepository string `validate:"required"`
}

type GetGithubAppInstallStatesInput struct {
	GithubRepository string `validate:"required"`
}

type RemoveRelayComputerInput struct {
	RelayComputerUuid string `validate:"required"`
}

// RelayComputer is one computer in the registry of the relay.
type RelayComputer struct {
	Uuid               string
	Name               string
	GithubRepositories []string
	// Connected is true while the bridge of the computer has a connection to the relay.
	Connected  bool
	LastSeenAt time.Time
}

// GetWebhookRelayConnectionStateOutput is the connection of this computer to the relay.
type GetWebhookRelayConnectionStateOutput struct {
	// RelayIsSetUp is true when a relay was set up at the start of the bridge.
	RelayIsSetUp bool
	IsConnected  bool
	IsRefused    bool
	// RefusalReason is the text of the relay when it refused this computer.
	RefusalReason string
	// ComputerUuid is the ID with which this computer connects to the relay, and empty when RelayIsSetUp is false.
	ComputerUuid string
}

type DeleteWebhookRelayInput struct {
	// DeletesGithubWebhooksAndLinearLabels also deletes the relay webhooks of the projects of this computer, and the Computer labels in Linear.
	DeletesGithubWebhooksAndLinearLabels bool
}

// DeleteWebhookRelayOutput lists what Fidi did not delete, for the person to delete by hand.
type DeleteWebhookRelayOutput struct {
	LeftOverItems []LeftOverRelayItem
}

type LeftOverRelayItem struct {
	ItemDescription string
	DeleteFailure   error
}

type SetUpWebhookRelayInput struct {
	// CloudflareApiToken is a Cloudflare API token that may edit Workers, made on CloudflareApiTokenPageUrl.
	CloudflareApiToken string `validate:"required"`
}

// WebhookRelayAddresses are the addresses of the relay that the person enters in Linear and GitHub.
type WebhookRelayAddresses struct {
	WorkerUrl                    string
	LinearWebhookUrlsByAgentKind map[agentSessionModel.AgentKindEnum]string
	GithubWebhookUrl             string
}

type SetUpWebhookRelayOutput struct {
	WebhookRelayAddresses
	ConnectedGithubRepositories     []string
	GithubWebhookErrorsByRepository map[string]error
}

// GithubAppInstallState says whether the GitHub App of one agent is installed on a repository, and where to install it.
type GithubAppInstallState struct {
	Installed      bool
	InstallPageUrl string
}
