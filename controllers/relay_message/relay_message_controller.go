package relay_message

import (
	"net/http"

	"github.com/davidh16/fidi/controllers/controller_errors"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
)

type RelayMessageController struct {
	inputValidator   *validator.Validator
	IssueMoveService issueMoveServicePackage.IssueMoveServiceInterface
}

func NewRelayMessageController(
	inputValidator *validator.Validator,
	issueMoveService issueMoveServicePackage.IssueMoveServiceInterface,
) *RelayMessageController {
	return &RelayMessageController{
		inputValidator:   inputValidator,
		IssueMoveService: issueMoveService,
	}
}

// ReceiveIssueHandoverRequest starts the hand-over of the issue, and answers before the hand-over ends.
func (relayMessageController *RelayMessageController) ReceiveIssueHandoverRequest(echoContext echo.Context) error {
	startIssueHandoverRequest := new(StartIssueHandoverRequest)
	if err := echoContext.Bind(startIssueHandoverRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := relayMessageController.inputValidator.ValidateRequest(startIssueHandoverRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	startIssueHandoverInput := &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: startIssueHandoverRequest.LinearIssueUuid,
	}

	err := relayMessageController.IssueMoveService.StartIssueHandover(echoContext.Request().Context(), startIssueHandoverInput)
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

	receiveIssueHandoverInput := &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: handoverRequest.LinearIssueUuid,
		HandoffDocument: handoverRequest.HandoffDocument,
	}

	err := relayMessageController.IssueMoveService.ReceiveIssueHandover(echoContext.Request().Context(), receiveIssueHandoverInput)
	if err != nil {
		return err
	}

	return echoContext.NoContent(http.StatusOK)
}
