package router

import (
	"github.com/davidh16/coding-agent-bridge/controllers/central_controller"
	"github.com/davidh16/coding-agent-bridge/controllers/controller_errors"
	"github.com/davidh16/coding-agent-bridge/middlewares"

	"github.com/labstack/echo/v4"
)

func NewRouter(
	centralController *central_controller.CentralController,
	centralMiddleware *middlewares.CentralMiddleware,
) *echo.Echo {
	echoRouter := echo.New()
	echoRouter.HideBanner = true
	echoRouter.HidePort = true
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse

	echoRouter.Use(centralMiddleware.RequestLogging)
	echoRouter.Use(centralMiddleware.Recover)

	v1 := echoRouter.Group("/api/v1")

	webhookRoutes := v1.Group("/webhooks", centralMiddleware.WebhookBodyLimit)
	webhookRoutes.POST(
		"/linear/:agent_kind",
		centralController.LinearWebhookController.ReceiveLinearWebhook,
		centralMiddleware.LinearWebhookSignature,
	)
	webhookRoutes.POST(
		"/github",
		centralController.GithubWebhookController.ReceiveGithubWebhook,
		centralMiddleware.GithubWebhookSignature,
	)

	// The setup pages open in the browser of the person on this Mac. The unguessable setup state protects them.
	setupRoutes := echoRouter.Group("/setup")
	setupRoutes.GET("/github-app/callback", centralController.GithubAppSetupController.FinishGithubAppSetup)
	setupRoutes.GET("/github-app/:setup_state", centralController.GithubAppSetupController.ShowGithubAppSetupPage)

	return echoRouter
}
