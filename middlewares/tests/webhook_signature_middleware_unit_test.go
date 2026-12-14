package tests

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	"github.com/stretchr/testify/require"
)

const (
	testClaudeWebhookSecret = "claude-test-secret"
	testGithubWebhookSecret = "github-test-secret"
)

func TestCheckLinearWebhookSignature_Success_WhenSignatureAndTimestampMatch(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	requestBody := linearTestBody(time.Now())

	response := sendWebhook(echoRouter, "/linear/claude", requestBody, map[string]string{
		"Linear-Signature": signBody(testClaudeWebhookSecret, requestBody),
	})

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, requestBody, response.Body.String())
}

func TestCheckLinearWebhookSignature_Unauthorized_WhenSignatureIsWrong(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	requestBody := linearTestBody(time.Now())

	response := sendWebhook(echoRouter, "/linear/claude", requestBody, map[string]string{
		"Linear-Signature": signBody("other-secret", requestBody),
	})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.InvalidWebhookSignatureErrCategory)
}

func TestCheckLinearWebhookSignature_Unauthorized_WhenSignatureIsMissing(t *testing.T) {
	echoRouter := newLinearTestRouter(t)

	response := sendWebhook(echoRouter, "/linear/claude", linearTestBody(time.Now()), map[string]string{})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.InvalidWebhookSignatureErrCategory)
}

func TestCheckLinearWebhookSignature_Unauthorized_WhenTimestampIsTooOld(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	requestBody := linearTestBody(time.Now().Add(-2 * time.Minute))

	response := sendWebhook(echoRouter, "/linear/claude", requestBody, map[string]string{
		"Linear-Signature": signBody(testClaudeWebhookSecret, requestBody),
	})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.ExpiredWebhookErrCategory)
}

func TestCheckLinearWebhookSignature_Success_WhenRelayKeptOldWebhook(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	webhookTime := time.Now().Add(-3 * time.Hour)
	requestBody := linearTestBody(webhookTime)

	response := sendRelayedWebhook(echoRouter, requestBody, webhookTime.Add(2*time.Second))

	assert.Equal(t, http.StatusOK, response.Code)
}

func TestCheckLinearWebhookSignature_Unauthorized_WhenRelayReceivedOldWebhook(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	webhookTime := time.Now().Add(-3 * time.Hour)
	requestBody := linearTestBody(webhookTime)

	response := sendRelayedWebhook(echoRouter, requestBody, webhookTime.Add(2*time.Minute))

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.ExpiredWebhookErrCategory)
}

func TestCheckLinearWebhookSignature_NotFound_WhenAgentKindIsUnknown(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	requestBody := linearTestBody(time.Now())

	response := sendWebhook(echoRouter, "/linear/gemini", requestBody, map[string]string{
		"Linear-Signature": signBody(testClaudeWebhookSecret, requestBody),
	})

	assertErrorResponse(t, response, http.StatusNotFound, sentinel_errors.UnknownLinearAgentErrCategory)
}

func TestCheckLinearWebhookSignature_NotFound_WhenAgentSecretIsNotSet(t *testing.T) {
	echoRouter := newLinearTestRouter(t)
	requestBody := linearTestBody(time.Now())

	response := sendWebhook(echoRouter, "/linear/codex", requestBody, map[string]string{
		"Linear-Signature": signBody(testClaudeWebhookSecret, requestBody),
	})

	assertErrorResponse(t, response, http.StatusNotFound, sentinel_errors.UnknownLinearAgentErrCategory)
}

func TestCheckLinearWebhookSignature_NotFound_WhenNoSecretIsSet(t *testing.T) {
	t.Setenv("LINEAR_CLAUDE_WEBHOOK_SECRET", "")
	t.Setenv("LINEAR_CODEX_WEBHOOK_SECRET", "")

	linearWebhookSignature, err := middlewares.NewLinearWebhookSignatureMiddleware()
	require.NoError(t, err)

	echoRouter := echo.New()
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse
	echoRouter.POST("/linear/:agent_kind", echoRequestBody, linearWebhookSignature)
	requestBody := linearTestBody(time.Now())

	response := sendWebhook(echoRouter, "/linear/claude", requestBody, map[string]string{
		"Linear-Signature": signBody("", requestBody),
	})

	assertErrorResponse(t, response, http.StatusNotFound, sentinel_errors.UnknownLinearAgentErrCategory)
}

func TestCheckGithubWebhookSignature_Success_WhenSignatureMatches(t *testing.T) {
	echoRouter := newGithubTestRouter(t)
	requestBody := `{"action":"opened"}`

	response := sendWebhook(echoRouter, "/github", requestBody, map[string]string{
		"X-Hub-Signature-256": "sha256=" + signBody(testGithubWebhookSecret, requestBody),
	})

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, requestBody, response.Body.String())
}

func TestCheckGithubWebhookSignature_Unauthorized_WhenSignatureIsWrong(t *testing.T) {
	echoRouter := newGithubTestRouter(t)
	requestBody := `{"action":"opened"}`

	response := sendWebhook(echoRouter, "/github", requestBody, map[string]string{
		"X-Hub-Signature-256": "sha256=" + signBody("other-secret", requestBody),
	})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.InvalidWebhookSignatureErrCategory)
}

func TestCheckGithubWebhookSignature_Unauthorized_WhenPrefixIsMissing(t *testing.T) {
	echoRouter := newGithubTestRouter(t)
	requestBody := `{"action":"opened"}`

	response := sendWebhook(echoRouter, "/github", requestBody, map[string]string{
		"X-Hub-Signature-256": signBody(testGithubWebhookSecret, requestBody),
	})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.InvalidWebhookSignatureErrCategory)
}

func TestCheckGithubWebhookSignature_Unauthorized_WhenSecretIsNotSet(t *testing.T) {
	t.Setenv("GITHUB_WEBHOOK_SECRET", "")

	githubWebhookSignature, err := middlewares.NewGithubWebhookSignatureMiddleware()
	require.NoError(t, err)

	echoRouter := echo.New()
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse
	echoRouter.POST("/github", echoRequestBody, githubWebhookSignature)
	requestBody := `{"action":"opened"}`

	response := sendWebhook(echoRouter, "/github", requestBody, map[string]string{
		"X-Hub-Signature-256": "sha256=" + signBody("", requestBody),
	})

	assertErrorResponse(t, response, http.StatusUnauthorized, sentinel_errors.InvalidWebhookSignatureErrCategory)
}

func newLinearTestRouter(t *testing.T) *echo.Echo {
	t.Setenv("LINEAR_CLAUDE_WEBHOOK_SECRET", testClaudeWebhookSecret)
	t.Setenv("LINEAR_CODEX_WEBHOOK_SECRET", "")

	linearWebhookSignature, err := middlewares.NewLinearWebhookSignatureMiddleware()
	require.NoError(t, err)

	echoRouter := echo.New()
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse
	echoRouter.POST("/linear/:agent_kind", echoRequestBody, linearWebhookSignature)

	return echoRouter
}

func newGithubTestRouter(t *testing.T) *echo.Echo {
	t.Setenv("GITHUB_WEBHOOK_SECRET", testGithubWebhookSecret)

	githubWebhookSignature, err := middlewares.NewGithubWebhookSignatureMiddleware()
	require.NoError(t, err)

	echoRouter := echo.New()
	echoRouter.HTTPErrorHandler = controller_errors.HandleErrorResponse
	echoRouter.POST("/github", echoRequestBody, githubWebhookSignature)

	return echoRouter
}

// echoRequestBody answers with the body it reads, to prove that the middleware put the body back.
func echoRequestBody(echoContext echo.Context) error {
	requestBody, err := io.ReadAll(echoContext.Request().Body)
	if err != nil {
		return err
	}

	return echoContext.String(http.StatusOK, string(requestBody))
}

func linearTestBody(webhookTime time.Time) string {
	return fmt.Sprintf(`{"type":"AgentSessionEvent","action":"created","webhookTimestamp":%d}`, webhookTime.UnixMilli())
}

func signBody(webhookSecret string, requestBody string) string {
	signatureHash := hmac.New(sha256.New, []byte(webhookSecret))
	signatureHash.Write([]byte(requestBody))

	return hex.EncodeToString(signatureHash.Sum(nil))
}

func sendWebhook(echoRouter *echo.Echo, requestPath string, requestBody string, requestHeaders map[string]string) *httptest.ResponseRecorder {
	webhookRequest := httptest.NewRequest(http.MethodPost, requestPath, strings.NewReader(requestBody))
	webhookRequest.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)

	for headerName, headerValue := range requestHeaders {
		webhookRequest.Header.Set(headerName, headerValue)
	}

	response := httptest.NewRecorder()
	echoRouter.ServeHTTP(response, webhookRequest)

	return response
}

func assertErrorResponse(t *testing.T, response *httptest.ResponseRecorder, expectedStatus int, expectedErrorCategory string) {
	var errorResponse controller_errors.ErrorResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &errorResponse))

	assert.Equal(t, expectedStatus, response.Code)
	assert.Equal(t, expectedErrorCategory, errorResponse.ErrorCategory)
}

func sendRelayedWebhook(echoRouter *echo.Echo, requestBody string, relayReceivedAt time.Time) *httptest.ResponseRecorder {
	webhookRequest := httptest.NewRequest(http.MethodPost, "/linear/claude", strings.NewReader(requestBody))
	webhookRequest = webhookRequest.WithContext(infra.ContextWithWebhookRelayReceivedAt(webhookRequest.Context(), relayReceivedAt))
	webhookRequest.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	webhookRequest.Header.Set("Linear-Signature", signBody(testClaudeWebhookSecret, requestBody))

	response := httptest.NewRecorder()
	echoRouter.ServeHTTP(response, webhookRequest)

	return response
}
