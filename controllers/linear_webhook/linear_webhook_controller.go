package linear_webhook

import (
	"net/http"

	"github.com/davidh16/fidi/controllers/controller_errors"
	"github.com/davidh16/fidi/logger"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
)

const (
	linearAgentSessionEventType     = "AgentSessionEvent"
	linearAgentSessionCreatedAction = "created"
	linearAgentSessionPromptAction  = "prompted"
)

type LinearWebhookController struct {
	inputValidator       *validator.Validator
	appLogger            *logger.Logger
	LinearWebhookService linearWebhookServicePackage.LinearWebhookServiceInterface
}

func NewLinearWebhookController(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	linearWebhookService linearWebhookServicePackage.LinearWebhookServiceInterface,
) *LinearWebhookController {
	return &LinearWebhookController{
		inputValidator:       inputValidator,
		appLogger:            appLogger,
		LinearWebhookService: linearWebhookService,
	}
}

// ReceiveLinearWebhook answers 200 with no work for the events that the bridge does not use.
func (linearWebhookController *LinearWebhookController) ReceiveLinearWebhook(echoContext echo.Context) error {
	ctx := echoContext.Request().Context()

	linearRequest := new(LinearWebhookRequest)
	if err := echoContext.Bind(linearRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := (&echo.DefaultBinder{}).BindHeaders(echoContext, linearRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := linearWebhookController.inputValidator.ValidateRequest(linearRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	if linearRequest.Type != linearAgentSessionEventType {
		linearWebhookController.appLogger.Info().
			Str("type", linearRequest.Type).
			Str("action", linearRequest.Action).
			Msg("linear webhook ignored")

		return echoContext.NoContent(http.StatusOK)
	}

	switch linearRequest.Action {
	case linearAgentSessionCreatedAction:
		registerInput := &linearWebhookServicePackage.RegisterAgentSessionInput{
			AgentKind:              linearRequest.AgentKind,
			DeliveryUuid:           linearRequest.DeliveryUuid,
			LinearAgentSessionUuid: linearRequest.AgentSession.Uuid,
			PromptContext:          linearRequest.PromptContext,
		}

		if linearRequest.AgentSession.Issue != nil {
			registerInput.LinearIssueUuid = linearRequest.AgentSession.Issue.Uuid
			registerInput.IssueIdentifier = linearRequest.AgentSession.Issue.Identifier
			registerInput.IssueTitle = linearRequest.AgentSession.Issue.Title
		}

		if err := linearWebhookController.LinearWebhookService.RegisterAgentSession(ctx, registerInput); err != nil {
			return err
		}
	case linearAgentSessionPromptAction:
		routeInput := &linearWebhookServicePackage.RouteAgentSessionPromptInput{
			AgentKind:              linearRequest.AgentKind,
			DeliveryUuid:           linearRequest.DeliveryUuid,
			LinearAgentSessionUuid: linearRequest.AgentSession.Uuid,
		}

		if linearRequest.AgentActivity != nil {
			routeInput.PromptBody = linearRequest.AgentActivity.Content.Body

			if routeInput.PromptBody == "" {
				routeInput.PromptBody = linearRequest.AgentActivity.Body
			}

			routeInput.Signal = linearRequest.AgentActivity.Signal
		}

		if linearRequest.AgentSession.Issue != nil {
			routeInput.LinearIssueUuid = linearRequest.AgentSession.Issue.Uuid
			routeInput.IssueIdentifier = linearRequest.AgentSession.Issue.Identifier
			routeInput.IssueTitle = linearRequest.AgentSession.Issue.Title
		}

		if err := linearWebhookController.LinearWebhookService.RouteAgentSessionPrompt(ctx, routeInput); err != nil {
			return err
		}
	default:
		linearWebhookController.appLogger.Info().
			Str("type", linearRequest.Type).
			Str("action", linearRequest.Action).
			Msg("linear webhook ignored")
	}

	return echoContext.NoContent(http.StatusOK)
}
