package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/davidh16/fidi/controllers/controller_errors"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/middlewares"
	"github.com/davidh16/fidi/services/sentinel_errors"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
)

func TestCheckRelayMessageOrigin_Success_WhenMessageCameThroughRelay(t *testing.T) {
	relayMessageRequest := httptest.NewRequest(http.MethodPost, "/relay/issue-handover", strings.NewReader(`{"issue_uuid":"linear-issue-1"}`))
	relayMessageRequest = relayMessageRequest.WithContext(infra.ContextWithWebhookRelayReceivedAt(relayMessageRequest.Context(), time.Now()))

	response := httptest.NewRecorder()
	newRelayMessageTestRouter().ServeHTTP(response, relayMessageRequest)

	assert.Equal(t, http.StatusOK, response.Code)
}

func TestCheckRelayMessageOrigin_NotFound_WhenMessageCameFromInternet(t *testing.T) {
	relayMessageRequest := httptest.NewRequest(http.MethodPost, "/relay/issue-handover", strings.NewReader(`{"issue_uuid":"linear-issue-1"}`))

	response := httptest.NewRecorder()
	newRelayMessageTestRouter().ServeHTTP(response, relayMessageRequest)

	assertErrorResponse(t, response, http.StatusNotFound, sentinel_errors.NotRelayedMessageErrCategory)
}

func newRelayMessageTestRouter() *echo.Echo {
	echoRouter := echo.New()
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse
	echoRouter.POST("/relay/issue-handover", echoRequestBody, middlewares.NewRelayMessageOriginMiddleware())

	return echoRouter
}
