package router

import (
	"github.com/davidh16/fidi/controllers/central_controller"
	"github.com/davidh16/fidi/controllers/controller_errors"
	"github.com/davidh16/fidi/middlewares"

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

	apiV1Routes := echoRouter.Group("/api/v1")

	webhookRoutes := apiV1Routes.Group("/webhooks", centralMiddleware.WebhookBodyLimit)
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

	relayMessageRoutes := apiV1Routes.Group("/relay", centralMiddleware.WebhookBodyLimit, centralMiddleware.RelayMessageOrigin)
	relayMessageRoutes.POST("/issue-handover-request", centralController.RelayMessageController.ReceiveIssueHandoverRequest)
	relayMessageRoutes.POST("/issue-handover", centralController.RelayMessageController.ReceiveIssueHandover)

	// The setup pages open in the browser of the person on this computer.
	setupRoutes := echoRouter.Group("/setup")
	setupRoutes.GET("/github-app/callback", centralController.GithubAppSetupController.FinishGithubAppSetup)
	setupRoutes.GET("/github-app/:setup_state", centralController.GithubAppSetupController.ShowGithubAppSetupPage)

	return echoRouter
}
