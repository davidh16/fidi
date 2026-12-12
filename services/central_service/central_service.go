package central_service

import (
	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/repos"
	githubWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/github_webhook"
	linearWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/linear_webhook"
	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
	"github.com/davidh16/coding-agent-bridge/validator"
)

type CentralService struct {
	LinearWebhookService linearWebhookServicePackage.LinearWebhookServiceInterface
	GithubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface
	ProjectService       projectServicePackage.ProjectServiceInterface
}

func NewCentralService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	centralRepo *repos.CentralRepo,
	centralInfra *infra.CentralInfra,
) *CentralService {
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
		centralInfra.LinearClient,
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
		centralInfra.LinearClient,
	)

	return &CentralService{
		LinearWebhookService: linearWebhookService,
		GithubWebhookService: githubWebhookService,
		ProjectService:       projectService,
	}
}
