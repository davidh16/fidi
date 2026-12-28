package tests

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	linearWebhookControllerPackage "github.com/davidh16/fidi/controllers/linear_webhook"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	"github.com/davidh16/fidi/services/linear_webhook/linear_webhooktest"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiveLinearWebhook_Success_WhenIssueMovesToCompletedState(t *testing.T) {
	fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

	response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
		"type": "Issue",
		"action": "update",
		"data": {"id": "linear-issue-12", "identifier": "PER-12", "state": {"id": "state-done", "type": "completed"}},
		"updatedFrom": {"stateId": "state-started"}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, []linearWebhookServicePackage.StartUnblockedAgentRunsInput{
		{
			DeliveryUuid:            "delivery-1",
			FinishedLinearIssueUuid: "linear-issue-12",
			FinishedIssueIdentifier: "PER-12",
		},
	}, fakeLinearWebhookService.FinishedIssues)
	assert.Empty(t, fakeLinearWebhookService.RegisteredAgentSessions)
	assert.Empty(t, fakeLinearWebhookService.RoutedPrompts)
}

func TestReceiveLinearWebhook_Success_WhenIssueMovesToCanceledState(t *testing.T) {
	fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

	response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
		"type": "Issue",
		"action": "update",
		"data": {"id": "linear-issue-12", "identifier": "PER-12", "state": {"id": "state-canceled", "type": "canceled"}},
		"updatedFrom": {"stateId": "state-started"}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Len(t, fakeLinearWebhookService.FinishedIssues, 1)
}

func TestReceiveLinearWebhook_Success_WhenIssueMovesToStartedState(t *testing.T) {
	fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

	response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
		"type": "Issue",
		"action": "update",
		"data": {"id": "linear-issue-12", "identifier": "PER-12", "state": {"id": "state-started", "type": "started"}},
		"updatedFrom": {"stateId": "state-todo"}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Empty(t, fakeLinearWebhookService.FinishedIssues)
}

func TestReceiveLinearWebhook_Success_WhenCompletedIssueChangesWithoutStateChange(t *testing.T) {
	fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

	response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
		"type": "Issue",
		"action": "update",
		"data": {"id": "linear-issue-12", "identifier": "PER-12", "state": {"id": "state-done", "type": "completed"}},
		"updatedFrom": {"title": "Old title"}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Empty(t, fakeLinearWebhookService.FinishedIssues)
}

func TestReceiveLinearWebhook_Success_WhenCompletedIssueIsCreated(t *testing.T) {
	fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

	response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
		"type": "Issue",
		"action": "create",
		"data": {"id": "linear-issue-12", "identifier": "PER-12", "state": {"id": "state-done", "type": "completed"}}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Empty(t, fakeLinearWebhookService.FinishedIssues)
}

func TestReceiveLinearWebhook_Success_WhenAgentSessionIsCreated(t *testing.T) {
	testCases := map[string]struct {
		commentFields       string
		startedByAssignment bool
	}{
		"assignment without a comment": {
			commentFields:       ``,
			startedByAssignment: true,
		},
		"assignment with null comment fields": {
			commentFields:       `, "comment": null, "commentId": null, "sourceCommentId": null`,
			startedByAssignment: true,
		},
		"mention with a comment": {
			commentFields:       `, "comment": {"id": "comment-1", "body": "@claude fix this"}`,
			startedByAssignment: false,
		},
		"mention with a comment ID": {
			commentFields:       `, "commentId": "comment-1"`,
			startedByAssignment: false,
		},
		"mention in another thread": {
			commentFields:       `, "sourceCommentId": "comment-1"`,
			startedByAssignment: false,
		},
	}

	for testCaseName, testCase := range testCases {
		t.Run(testCaseName, func(t *testing.T) {
			fakeLinearWebhookService := &linear_webhooktest.FakeLinearWebhookService{}

			response := sendLinearWebhook(t, fakeLinearWebhookService, "delivery-1", `{
				"type": "AgentSessionEvent",
				"action": "created",
				"promptContext": "Work on PER-12",
				"agentSession": {
					"id": "linear-session-1",
					"issue": {"id": "linear-issue-12", "identifier": "PER-12", "title": "Add the bridge"}`+testCase.commentFields+`
				}
			}`)

			assert.Equal(t, http.StatusOK, response.Code)
			assert.Equal(t, []linearWebhookServicePackage.RegisterAgentSessionInput{
				{
					AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
					DeliveryUuid:           "delivery-1",
					LinearAgentSessionUuid: "linear-session-1",
					LinearIssueUuid:        "linear-issue-12",
					IssueIdentifier:        "PER-12",
					IssueTitle:             "Add the bridge",
					PromptContext:          "Work on PER-12",
					StartedByAssignment:    testCase.startedByAssignment,
				},
			}, fakeLinearWebhookService.RegisteredAgentSessions)
		})
	}
}

// sendLinearWebhook sends an event of the claude app with requestBody straight to the controller, without the signature middleware.
func sendLinearWebhook(t *testing.T, linearWebhookService linearWebhookServicePackage.LinearWebhookServiceInterface, deliveryUuid string, requestBody string) *httptest.ResponseRecorder {
	t.Helper()

	inputValidator, err := validator.NewValidator()
	require.NoError(t, err)

	linearWebhookController := linearWebhookControllerPackage.NewLinearWebhookController(
		inputValidator,
		&logger.Logger{
			Logger: zerolog.New(io.Discard),
		},
		linearWebhookService,
	)

	webhookRequest := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/linear/claude", strings.NewReader(requestBody))
	webhookRequest.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	webhookRequest.Header.Set("Linear-Delivery", deliveryUuid)

	response := httptest.NewRecorder()
	echoContext := echo.New().NewContext(webhookRequest, response)
	echoContext.SetParamNames("agent_kind")
	echoContext.SetParamValues("claude")

	require.NoError(t, linearWebhookController.ReceiveLinearWebhook(echoContext))

	return response
}
