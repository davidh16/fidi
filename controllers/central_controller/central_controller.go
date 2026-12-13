package central_controller

import (
	githubAppSetupControllerPackage "github.com/davidh16/fidi/controllers/github_app_setup"
	githubWebhookControllerPackage "github.com/davidh16/fidi/controllers/github_webhook"
	linearWebhookControllerPackage "github.com/davidh16/fidi/controllers/linear_webhook"
	relayMessageControllerPackage "github.com/davidh16/fidi/controllers/relay_message"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/services/central_service"
	"github.com/davidh16/fidi/validator"
)

type CentralController struct {
	LinearWebhookController  *linearWebhookControllerPackage.LinearWebhookController
	GithubWebhookController  *githubWebhookControllerPackage.GithubWebhookController
	GithubAppSetupController *githubAppSetupControllerPackage.GithubAppSetupController
	RelayMessageController   *relayMessageControllerPackage.RelayMessageController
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

	relayMessageController := relayMessageControllerPackage.NewRelayMessageController(
		inputValidator,
		appLogger,
		centralService.IssueMoveService,
	)

	return &CentralController{
		LinearWebhookController:  linearWebhookController,
		GithubWebhookController:  githubWebhookController,
		GithubAppSetupController: githubAppSetupController,
		RelayMessageController:   relayMessageController,
	}
}
