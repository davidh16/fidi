package central_service

import (
	"context"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/repos"
	agentRunServicePackage "github.com/davidh16/coding-agent-bridge/services/agent_run"
	githubWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/github_webhook"
	linearWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/linear_webhook"
	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
	"github.com/davidh16/coding-agent-bridge/validator"
)

type CentralService struct {
	AgentRunService      agentRunServicePackage.AgentRunServiceInterface
	LinearWebhookService linearWebhookServicePackage.LinearWebhookServiceInterface
	GithubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface
	ProjectService       projectServicePackage.ProjectServiceInterface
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
	)

	projectService := projectServicePackage.NewProjectService(
		inputValidator,
		centralRepo.ProjectReadRepo,
		centralRepo.ProjectWriteRepo,
		centralInfra.LinearReadClient,
	)

	return &CentralService{
		AgentRunService:      agentRunService,
		LinearWebhookService: linearWebhookService,
		GithubWebhookService: githubWebhookService,
		ProjectService:       projectService,
	}, nil
}
