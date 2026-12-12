package central_service

import (
	"context"
	githubAppSetupServicePackage "github.com/davidh16/coding-agent-bridge/services/github_app_setup"
	linearAppSetupServicePackage "github.com/davidh16/coding-agent-bridge/services/linear_app_setup"
	"os"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/repos"
	agentRunServicePackage "github.com/davidh16/coding-agent-bridge/services/agent_run"
	githubWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/github_webhook"
	linearWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/linear_webhook"
	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
	webhookRelayServicePackage "github.com/davidh16/coding-agent-bridge/services/webhook_relay"
	"github.com/davidh16/coding-agent-bridge/validator"
)

// The bridge waits this long after the last comment on a pull request, so all comments of a review reach the agent together.
const pullRequestCommentCollectionWait = 10 * time.Second

type CentralService struct {
	AgentRunService       agentRunServicePackage.AgentRunServiceInterface
	LinearWebhookService  linearWebhookServicePackage.LinearWebhookServiceInterface
	GithubWebhookService  githubWebhookServicePackage.GithubWebhookServiceInterface
	ProjectService        projectServicePackage.ProjectServiceInterface
	WebhookRelayService   webhookRelayServicePackage.WebhookRelayServiceInterface
	GithubAppSetupService githubAppSetupServicePackage.GithubAppSetupServiceInterface
	LinearAppSetupService linearAppSetupServicePackage.LinearAppSetupServiceInterface
}

// NewCentralService builds all services. Agent runs stop when runContext ends.
func NewCentralService(
	runContext context.Context,
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	centralRepo *repos.CentralRepo,
	centralInfra *infra.CentralInfra,
) (*CentralService, error) {
	agentRunService, err := agentRunServicePackage.NewAgentRunService(
		runContext,
		inputValidator,
		appLogger,
		centralRepo.ProjectReadRepo,
		centralRepo.IssueReadRepo,
		centralRepo.IssueWriteRepo,
		centralRepo.AgentSessionReadRepo,
		centralRepo.AgentSessionWriteRepo,
		centralRepo.PendingAgentRunReadRepo,
		centralRepo.PendingAgentRunWriteRepo,
		centralInfra.GitClient,
		centralInfra.AgentCLIClient,
		centralInfra.LinearClientRegistry,
		centralInfra.GithubAppClientRegistry,
	)
	if err != nil {
		return nil, err
	}

	linearWebhookService := linearWebhookServicePackage.NewLinearWebhookService(
		inputValidator,
		appLogger,
		centralRepo.UnitOfWork,
		centralRepo.WebhookDeliveryReadRepo,
		centralRepo.WebhookDeliveryWriteRepo,
		centralRepo.ProjectReadRepo,
		centralRepo.IssueReadRepo,
		centralRepo.IssueWriteRepo,
		centralRepo.AgentSessionReadRepo,
		centralRepo.AgentSessionWriteRepo,
		centralInfra.LinearReadClient,
		centralInfra.LinearClientRegistry,
		agentRunService,
	)

	githubWebhookService := githubWebhookServicePackage.NewGithubWebhookService(
		inputValidator,
		appLogger,
		centralRepo.UnitOfWork,
		centralRepo.WebhookDeliveryReadRepo,
		centralRepo.WebhookDeliveryWriteRepo,
		centralRepo.ProjectReadRepo,
		centralRepo.IssueReadRepo,
		centralRepo.PullRequestReadRepo,
		centralRepo.PullRequestWriteRepo,
		centralRepo.AgentSessionReadRepo,
		agentRunService,
		pullRequestCommentCollectionWait,
	)

	projectService := projectServicePackage.NewProjectService(
		inputValidator,
		centralRepo.ProjectReadRepo,
		centralRepo.ProjectWriteRepo,
		centralInfra.LinearReadClient,
		centralInfra.GitClient,
	)

	webhookRelayService := webhookRelayServicePackage.NewWebhookRelayService(
		inputValidator,
		appLogger,
		centralRepo.WebhookRelayReadRepo,
		centralRepo.WebhookRelayWriteRepo,
		centralInfra.CloudflareClient,
		centralInfra.GithubAppClientRegistry,
		centralRepo.ProjectReadRepo,
		os.Getenv("GITHUB_WEBHOOK_SECRET"),
	)

	githubAppSetupService := githubAppSetupServicePackage.NewGithubAppSetupService(
		inputValidator,
		appLogger,
		centralInfra.GithubAppManifestClient,
	)

	linearAppSetupService := linearAppSetupServicePackage.NewLinearAppSetupService(
		inputValidator,
		appLogger,
		centralInfra.LinearAppCredentialsChecker,
	)

	return &CentralService{
		GithubAppSetupService: githubAppSetupService,
		LinearAppSetupService: linearAppSetupService,
		AgentRunService:       agentRunService,
		LinearWebhookService:  linearWebhookService,
		GithubWebhookService:  githubWebhookService,
		ProjectService:        projectService,
		WebhookRelayService:   webhookRelayService,
	}, nil
}
