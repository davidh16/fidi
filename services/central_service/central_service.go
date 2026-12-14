package central_service

import (
	"context"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	"os"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/repos"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	projectServicePackage "github.com/davidh16/fidi/services/project"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/validator"
)

// The bridge waits this long after the last comment on a pull request, so all comments of a review reach the agent together.
const pullRequestCommentCollectionWait = 10 * time.Second

type CentralService struct {
	AgentRunService         agentRunServicePackage.AgentRunServiceInterface
	LinearWebhookService    linearWebhookServicePackage.LinearWebhookServiceInterface
	GithubWebhookService    githubWebhookServicePackage.GithubWebhookServiceInterface
	ProjectService          projectServicePackage.ProjectServiceInterface
	WebhookRelayService     webhookRelayServicePackage.WebhookRelayServiceInterface
	GithubAppSetupService   githubAppSetupServicePackage.GithubAppSetupServiceInterface
	LinearAppSetupService   linearAppSetupServicePackage.LinearAppSetupServiceInterface
	IssueMoveService        issueMoveServicePackage.IssueMoveServiceInterface
	UninstallService        uninstallServicePackage.UninstallServiceInterface
	SettingsTransferService settingsTransferServicePackage.SettingsTransferServiceInterface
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
		centralRepo.ReceivedIssueHandoffReadRepo,
		centralRepo.ReceivedIssueHandoffWriteRepo,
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
		centralInfra.WebhookRelayComputersClient,
		centralInfra.GithubAppClientRegistry,
		centralRepo.ProjectReadRepo,
		centralRepo.ProjectWriteRepo,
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

	issueMoveService := issueMoveServicePackage.NewIssueMoveService(
		inputValidator,
		appLogger,
		centralRepo.ProjectReadRepo,
		centralRepo.IssueReadRepo,
		centralRepo.ReceivedIssueHandoffWriteRepo,
		centralInfra.GitClient,
		centralInfra.WebhookRelayOutbox,
		agentRunService,
	)

	uninstallService := uninstallServicePackage.NewUninstallService(
		inputValidator,
		appLogger,
		webhookRelayService,
		centralInfra.LoginItemClient,
	)

	settingsTransferService := settingsTransferServicePackage.NewSettingsTransferService(
		inputValidator,
		appLogger,
		centralRepo.WebhookRelayReadRepo,
		centralRepo.WebhookRelayWriteRepo,
	)

	return &CentralService{
		GithubAppSetupService:   githubAppSetupService,
		LinearAppSetupService:   linearAppSetupService,
		AgentRunService:         agentRunService,
		LinearWebhookService:    linearWebhookService,
		GithubWebhookService:    githubWebhookService,
		ProjectService:          projectService,
		WebhookRelayService:     webhookRelayService,
		IssueMoveService:        issueMoveService,
		UninstallService:        uninstallService,
		SettingsTransferService: settingsTransferService,
	}, nil
}
