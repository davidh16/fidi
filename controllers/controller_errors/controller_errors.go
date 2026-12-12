package controller_errors

import (
	"errors"
	"net/http"
	"strings"

	"github.com/davidh16/coding-agent-bridge/services"

	"github.com/labstack/echo/v4"
)

const (
	RequestBindingErrCategory = "REQUEST_BINDING_FAILED"
	RequestBindingErrMessage  = "The request could not be read into the webhook contract."

	RequestValidationErrCategory = "REQUEST_VALIDATION_FAILED"

	InternalErrCategory = "INTERNAL_ERROR"
	InternalErrMessage  = services.InternalErrMessage
)

type ErrorResponse struct {
	Error         string `json:"error"`
	ErrorCategory string `json:"error_category"`
}

func RequestBindingError(err error) *services.BusinessError {
	return services.BadRequest(RequestBindingErrCategory, RequestBindingErrMessage, err)
}

func RequestValidationError(err error) *services.BusinessError {
	return services.BadRequest(RequestValidationErrCategory, err.Error(), err)
}

// HandleErrorResponse is the Echo error handler: it writes every failed answer in one shape.
func HandleErrorResponse(err error, echoContext echo.Context) {
	if echoContext.Response().Committed {
		return
	}

	var businessError *services.BusinessError
	if errors.As(err, &businessError) {
		_ = echoContext.JSON(businessError.Status, ErrorResponse{
			Error:         businessError.Message,
			ErrorCategory: businessError.ErrorCategory,
		})

		return
	}

	var echoError *echo.HTTPError
	if errors.As(err, &echoError) {
		statusText := http.StatusText(echoError.Code)

		_ = echoContext.JSON(echoError.Code, ErrorResponse{
			Error:         statusText,
			ErrorCategory: strings.ToUpper(strings.ReplaceAll(statusText, " ", "_")),
		})

		return
	}

	_ = echoContext.JSON(http.StatusInternalServerError, ErrorResponse{
		Error:         InternalErrMessage,
		ErrorCategory: InternalErrCategory,
	})
}
