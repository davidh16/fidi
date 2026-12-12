package central_controller

import (
	githubAppSetupControllerPackage "github.com/davidh16/coding-agent-bridge/controllers/github_app_setup"
	githubWebhookControllerPackage "github.com/davidh16/coding-agent-bridge/controllers/github_webhook"
	linearWebhookControllerPackage "github.com/davidh16/coding-agent-bridge/controllers/linear_webhook"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/services/central_service"
	"github.com/davidh16/coding-agent-bridge/validator"
)

type CentralController struct {
	LinearWebhookController  *linearWebhookControllerPackage.LinearWebhookController
	GithubWebhookController  *githubWebhookControllerPackage.GithubWebhookController
	GithubAppSetupController *githubAppSetupControllerPackage.GithubAppSetupController
}

func NewCentralController(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	centralService *central_service.CentralService,
) *CentralController {
	linearWebhookController := linearWebhookControllerPackage.NewLinearWebhookController(
		inputValidator,
		appLogger,
		centralService.LinearWebhookService,
	)

	githubWebhookController := githubWebhookControllerPackage.NewGithubWebhookController(
		inputValidator,
		appLogger,
		centralService.GithubWebhookService,
	)

	githubAppSetupController := githubAppSetupControllerPackage.NewGithubAppSetupController(
		inputValidator,
		appLogger,
		centralService.GithubAppSetupService,
	)

	return &CentralController{
		LinearWebhookController:  linearWebhookController,
		GithubWebhookController:  githubWebhookController,
		GithubAppSetupController: githubAppSetupController,
	}
}
