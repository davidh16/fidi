package tests

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	githubWebhookControllerPackage "github.com/davidh16/fidi/controllers/github_webhook"
	"github.com/davidh16/fidi/logger"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	"github.com/davidh16/fidi/services/github_webhook/github_webhooktest"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiveGithubWebhook_Success_WhenMergedPullRequestIsFinished(t *testing.T) {
	fakeGithubWebhookService := &github_webhooktest.FakeGithubWebhookService{}

	response := sendGithubWebhook(t, fakeGithubWebhookService, "delivery-1", `{
		"action": "closed",
		"repository": {"full_name": "davidh16/coding-agent-bridge"},
		"pull_request": {"number": 7, "merged": true, "head": {"ref": "eng-12"}}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, []githubWebhookServicePackage.FinishMergedPullRequestInput{
		{
			DeliveryUuid:       "delivery-1",
			RepositoryFullName: "davidh16/coding-agent-bridge",
			PullRequestNumber:  7,
		},
	}, fakeGithubWebhookService.FinishedMergedPullRequests)
	assert.Empty(t, fakeGithubWebhookService.RegisteredPullRequests)
	assert.Empty(t, fakeGithubWebhookService.RoutedComments)
}

func TestReceiveGithubWebhook_Success_WhenClosedPullRequestIsNotMerged(t *testing.T) {
	fakeGithubWebhookService := &github_webhooktest.FakeGithubWebhookService{}

	response := sendGithubWebhook(t, fakeGithubWebhookService, "delivery-1", `{
		"action": "closed",
		"repository": {"full_name": "davidh16/coding-agent-bridge"},
		"pull_request": {"number": 7, "merged": false, "head": {"ref": "eng-12"}}
	}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Empty(t, fakeGithubWebhookService.FinishedMergedPullRequests)
	assert.Empty(t, fakeGithubWebhookService.RegisteredPullRequests)
	assert.Empty(t, fakeGithubWebhookService.RoutedComments)
}

// sendGithubWebhook sends a pull_request event with requestBody straight to the controller, without the signature middleware.
func sendGithubWebhook(t *testing.T, githubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface, deliveryUuid string, requestBody string) *httptest.ResponseRecorder {
	t.Helper()

	inputValidator, err := validator.NewValidator()
	require.NoError(t, err)

	githubWebhookController := githubWebhookControllerPackage.NewGithubWebhookController(
		inputValidator,
		&logger.Logger{
			Logger: zerolog.New(io.Discard),
		},
		githubWebhookService,
	)

	webhookRequest := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", strings.NewReader(requestBody))
	webhookRequest.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	webhookRequest.Header.Set("X-GitHub-Event", "pull_request")
	webhookRequest.Header.Set("X-GitHub-Delivery", deliveryUuid)

	response := httptest.NewRecorder()
	echoContext := echo.New().NewContext(webhookRequest, response)

	require.NoError(t, githubWebhookController.ReceiveGithubWebhook(echoContext))

	return response
}
