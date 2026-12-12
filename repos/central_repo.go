package repos

import (
	agentSessionRepo "github.com/davidh16/coding-agent-bridge/repos/agent_session"
	issueRepo "github.com/davidh16/coding-agent-bridge/repos/issue"
	pendingAgentRunRepo "github.com/davidh16/coding-agent-bridge/repos/pending_agent_run"
	projectRepo "github.com/davidh16/coding-agent-bridge/repos/project"
	pullRequestRepo "github.com/davidh16/coding-agent-bridge/repos/pull_request"
	webhookDeliveryRepo "github.com/davidh16/coding-agent-bridge/repos/webhook_delivery"
	webhookRelayRepo "github.com/davidh16/coding-agent-bridge/repos/webhook_relay"

	"gorm.io/gorm"
)

type CentralRepo struct {
	UnitOfWork               UnitOfWorkInterface
	ProjectReadRepo          projectRepo.ProjectReadRepoInterface
	ProjectWriteRepo         projectRepo.ProjectWriteRepoInterface
	IssueReadRepo            issueRepo.IssueReadRepoInterface
	IssueWriteRepo           issueRepo.IssueWriteRepoInterface
	AgentSessionReadRepo     agentSessionRepo.AgentSessionReadRepoInterface
	AgentSessionWriteRepo    agentSessionRepo.AgentSessionWriteRepoInterface
	PullRequestReadRepo      pullRequestRepo.PullRequestReadRepoInterface
	PullRequestWriteRepo     pullRequestRepo.PullRequestWriteRepoInterface
	WebhookDeliveryReadRepo  webhookDeliveryRepo.WebhookDeliveryReadRepoInterface
	WebhookDeliveryWriteRepo webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface
	PendingAgentRunReadRepo  pendingAgentRunRepo.PendingAgentRunReadRepoInterface
	PendingAgentRunWriteRepo pendingAgentRunRepo.PendingAgentRunWriteRepoInterface
	WebhookRelayReadRepo     webhookRelayRepo.WebhookRelayReadRepoInterface
	WebhookRelayWriteRepo    webhookRelayRepo.WebhookRelayWriteRepoInterface
}

func NewCentralRepo(database *gorm.DB) *CentralRepo {
	return &CentralRepo{
		UnitOfWork:               NewUnitOfWork(database),
		ProjectReadRepo:          projectRepo.NewProjectReadRepo(database),
		ProjectWriteRepo:         projectRepo.NewProjectWriteRepo(database),
		IssueReadRepo:            issueRepo.NewIssueReadRepo(database),
		IssueWriteRepo:           issueRepo.NewIssueWriteRepo(database),
		AgentSessionReadRepo:     agentSessionRepo.NewAgentSessionReadRepo(database),
		AgentSessionWriteRepo:    agentSessionRepo.NewAgentSessionWriteRepo(database),
		PullRequestReadRepo:      pullRequestRepo.NewPullRequestReadRepo(database),
		PullRequestWriteRepo:     pullRequestRepo.NewPullRequestWriteRepo(database),
		WebhookDeliveryReadRepo:  webhookDeliveryRepo.NewWebhookDeliveryReadRepo(database),
		WebhookDeliveryWriteRepo: webhookDeliveryRepo.NewWebhookDeliveryWriteRepo(database),
		PendingAgentRunReadRepo:  pendingAgentRunRepo.NewPendingAgentRunReadRepo(database),
		PendingAgentRunWriteRepo: pendingAgentRunRepo.NewPendingAgentRunWriteRepo(database),
		WebhookRelayReadRepo:     webhookRelayRepo.NewWebhookRelayReadRepo(database),
		WebhookRelayWriteRepo:    webhookRelayRepo.NewWebhookRelayWriteRepo(database),
	}
}
