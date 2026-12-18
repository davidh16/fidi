package central_service

import (
	"context"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/repos"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	projectServicePackage "github.com/davidh16/fidi/services/project"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/validator"
)

// The bridge waits this long after the last comment on a pull request.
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

// Agent runs stop when runContext ends.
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
		centralInfra.AgentCliClient,
		centralInfra.LinearClientRegistry,
		centralInfra.GithubAppClientRegistry,
		centralInfra.AgentGithubLoginClient,
		centralInfra.BridgeSettingsClient,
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
		centralRepo.IssueWriteRepo,
		centralRepo.PullRequestReadRepo,
		centralRepo.PullRequestWriteRepo,
		centralRepo.AgentSessionReadRepo,
		agentRunService,
		centralInfra.GitClient,
		centralInfra.LinearClientRegistry,
		centralInfra.BridgeSettingsClient,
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
		centralInfra.WebhookRelayClient,
		centralInfra.WebhookRelayComputersClient,
		centralInfra.GithubAppClientRegistry,
		centralRepo.ProjectReadRepo,
		centralRepo.ProjectWriteRepo,
		centralInfra.BridgeSettingsClient,
	)

	githubAppSetupService := githubAppSetupServicePackage.NewGithubAppSetupService(
		inputValidator,
		appLogger,
		centralInfra.GithubAppManifestClient,
		centralInfra.BridgeSettingsClient,
	)

	linearAppSetupService := linearAppSetupServicePackage.NewLinearAppSetupService(
		inputValidator,
		appLogger,
		centralInfra.LinearAppCredentialsChecker,
		centralInfra.BridgeSettingsClient,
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
		centralInfra.BridgeSettingsClient,
	)

	settingsTransferService := settingsTransferServicePackage.NewSettingsTransferService(
		inputValidator,
		appLogger,
		centralRepo.WebhookRelayReadRepo,
		centralRepo.WebhookRelayWriteRepo,
		centralInfra.BridgeSettingsClient,
		centralInfra.PasswordSealClient,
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
