package relay_message

import (
	"net/http"

	"github.com/davidh16/fidi/controllers/controller_errors"
	"github.com/davidh16/fidi/logger"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
)

type RelayMessageController struct {
	inputValidator   *validator.Validator
	appLogger        *logger.Logger
	IssueMoveService issueMoveServicePackage.IssueMoveServiceInterface
}

func NewRelayMessageController(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	issueMoveService issueMoveServicePackage.IssueMoveServiceInterface,
) *RelayMessageController {
	return &RelayMessageController{
		inputValidator:   inputValidator,
		appLogger:        appLogger,
		IssueMoveService: issueMoveService,
	}
}

// ReceiveIssueHandoverRequest starts the hand-over of the issue, and answers before the hand-over ends.
func (relayMessageController *RelayMessageController) ReceiveIssueHandoverRequest(echoContext echo.Context) error {
	handoverRequestRequest := new(IssueHandoverRequestRequest)
	if err := echoContext.Bind(handoverRequestRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := relayMessageController.inputValidator.ValidateRequest(handoverRequestRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	err := relayMessageController.IssueMoveService.StartIssueHandover(echoContext.Request().Context(), &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: handoverRequestRequest.LinearIssueUuid,
	})
	if err != nil {
		return err
	}

	return echoContext.NoContent(http.StatusOK)
}

func (relayMessageController *RelayMessageController) ReceiveIssueHandover(echoContext echo.Context) error {
	handoverRequest := new(IssueHandoverRequest)
	if err := echoContext.Bind(handoverRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := relayMessageController.inputValidator.ValidateRequest(handoverRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	err := relayMessageController.IssueMoveService.ReceiveIssueHandover(echoContext.Request().Context(), &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: handoverRequest.LinearIssueUuid,
		HandoffDocument: handoverRequest.HandoffDocument,
	})
	if err != nil {
		return err
	}

	return echoContext.NoContent(http.StatusOK)
}
