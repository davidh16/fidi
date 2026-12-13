package middlewares

import (
	"github.com/davidh16/fidi/logger"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// GitHub sends webhook payloads of at most 25 MB.
const maxWebhookBodySize = "25M"

type CentralMiddleware struct {
	RequestLogging         echo.MiddlewareFunc
	Recover                echo.MiddlewareFunc
	WebhookBodyLimit       echo.MiddlewareFunc
	LinearWebhookSignature echo.MiddlewareFunc
	GithubWebhookSignature echo.MiddlewareFunc
	RelayMessageOrigin     echo.MiddlewareFunc
}

func NewCentralMiddleware(appLogger *logger.Logger) (*CentralMiddleware, error) {
	linearWebhookSignature, err := NewLinearWebhookSignatureMiddleware()
	if err != nil {
		return nil, err
	}

	githubWebhookSignature, err := NewGithubWebhookSignatureMiddleware()
	if err != nil {
		return nil, err
	}

	return &CentralMiddleware{
		RequestLogging:         NewRequestLoggingMiddleware(appLogger),
		Recover:                middleware.Recover(),
		WebhookBodyLimit:       middleware.BodyLimit(maxWebhookBodySize),
		LinearWebhookSignature: linearWebhookSignature,
		GithubWebhookSignature: githubWebhookSignature,
		RelayMessageOrigin:     NewRelayMessageOriginMiddleware(),
	}, nil
}
