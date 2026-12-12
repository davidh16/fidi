package middlewares

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"

	"github.com/labstack/echo/v4"
)

const maxLinearWebhookAge = time.Minute

const githubSignaturePrefix = "sha256="

type linearWebhookTimestamp struct {
	WebhookTimestampMS int64 `json:"webhookTimestamp"`
}

// NewLinearWebhookSignatureMiddleware checks a Linear agent app webhook with the secret of that agent app.
// An agent with no secret has no Linear app yet, so its webhooks get "not found".
func NewLinearWebhookSignatureMiddleware() (echo.MiddlewareFunc, error) {
	webhookSecretsByAgentKind := map[agentSessionModel.AgentKindEnum]string{}

	claudeWebhookSecret := os.Getenv("LINEAR_CLAUDE_WEBHOOK_SECRET")
	if claudeWebhookSecret != "" {
		webhookSecretsByAgentKind[agentSessionModel.ClaudeAgentKindEnum] = claudeWebhookSecret
	}

	codexWebhookSecret := os.Getenv("LINEAR_CODEX_WEBHOOK_SECRET")
	if codexWebhookSecret != "" {
		webhookSecretsByAgentKind[agentSessionModel.CodexAgentKindEnum] = codexWebhookSecret
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(echoContext echo.Context) error {
			var agentKind agentSessionModel.AgentKindEnum
			if err := agentKind.UnmarshalParam(echoContext.Param("agent_kind")); err != nil {
				return services.NotFound(
					sentinel_errors.UnknownLinearAgentErrCategory,
					sentinel_errors.UnknownLinearAgentErrMessage,
					err,
				)
			}

			webhookSecret, configured := webhookSecretsByAgentKind[agentKind]
			if !configured {
				return services.NotFound(
					sentinel_errors.UnknownLinearAgentErrCategory,
					sentinel_errors.UnknownLinearAgentErrMessage,
					nil,
				)
			}

			requestBody, err := readAndRestoreBody(echoContext)
			if err != nil {
				return err
			}

			if !signatureMatches(webhookSecret, requestBody, echoContext.Request().Header.Get("Linear-Signature")) {
				return services.Unauthorized(
					sentinel_errors.InvalidWebhookSignatureErrCategory,
					sentinel_errors.InvalidWebhookSignatureErrMessage,
					nil,
				)
			}

			var webhookTimestamp linearWebhookTimestamp
			if err := json.Unmarshal(requestBody, &webhookTimestamp); err != nil {
				return services.Unauthorized(
					sentinel_errors.ExpiredWebhookErrCategory,
					sentinel_errors.ExpiredWebhookErrMessage,
					err,
				)
			}

			// A relayed webhook can wait in the relay while the Mac sleeps, so its age counts until it reached the relay.
			webhookReceivedAt, cameThroughRelay := infra.WebhookRelayReceivedAt(echoContext.Request().Context())
			if !cameThroughRelay {
				webhookReceivedAt = time.Now()
			}

			webhookAge := webhookReceivedAt.Sub(time.UnixMilli(webhookTimestamp.WebhookTimestampMS)).Abs()
			if webhookAge > maxLinearWebhookAge {
				return services.Unauthorized(
					sentinel_errors.ExpiredWebhookErrCategory,
					sentinel_errors.ExpiredWebhookErrMessage,
					nil,
				)
			}

			return next(echoContext)
		}
	}, nil
}

// NewGithubWebhookSignatureMiddleware checks the X-Hub-Signature-256 header of a GitHub App webhook.
// With no secret, no GitHub App is set up yet, so every webhook is refused.
func NewGithubWebhookSignatureMiddleware() (echo.MiddlewareFunc, error) {
	webhookSecret := os.Getenv("GITHUB_WEBHOOK_SECRET")

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(echoContext echo.Context) error {
			if webhookSecret == "" {
				return services.Unauthorized(
					sentinel_errors.InvalidWebhookSignatureErrCategory,
					sentinel_errors.InvalidWebhookSignatureErrMessage,
					nil,
				)
			}

			requestBody, err := readAndRestoreBody(echoContext)
			if err != nil {
				return err
			}

			signatureHeader := echoContext.Request().Header.Get("X-Hub-Signature-256")
			hexSignature, hasPrefix := strings.CutPrefix(signatureHeader, githubSignaturePrefix)
			if !hasPrefix || !signatureMatches(webhookSecret, requestBody, hexSignature) {
				return services.Unauthorized(
					sentinel_errors.InvalidWebhookSignatureErrCategory,
					sentinel_errors.InvalidWebhookSignatureErrMessage,
					nil,
				)
			}

			return next(echoContext)
		}
	}, nil
}

// readAndRestoreBody returns the raw request body and puts it back, so that binding can read it again.
func readAndRestoreBody(echoContext echo.Context) ([]byte, error) {
	requestBody, err := io.ReadAll(echoContext.Request().Body)
	if err != nil {
		return nil, err
	}

	echoContext.Request().Body = io.NopCloser(bytes.NewReader(requestBody))

	return requestBody, nil
}

// signatureMatches compares a hex HMAC-SHA256 signature of the body in constant time.
func signatureMatches(webhookSecret string, requestBody []byte, hexSignature string) bool {
	receivedSignature, err := hex.DecodeString(hexSignature)
	if err != nil {
		return false
	}

	signatureHash := hmac.New(sha256.New, []byte(webhookSecret))
	signatureHash.Write(requestBody)

	return hmac.Equal(signatureHash.Sum(nil), receivedSignature)
}
