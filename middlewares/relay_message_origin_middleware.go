package middlewares

import (
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"

	"github.com/labstack/echo/v4"
)

// NewRelayMessageOriginMiddleware lets through only the requests that the relay client hands to the router, and answers "not found" to the others.
func NewRelayMessageOriginMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(echoContext echo.Context) error {
			_, cameThroughRelay := infra.WebhookRelayReceivedAt(echoContext.Request().Context())
			if !cameThroughRelay {
				return services.NotFound(
					sentinel_errors.NotRelayedMessageErrCategory,
					sentinel_errors.NotRelayedMessageErrMessage,
					nil,
				)
			}

			return next(echoContext)
		}
	}
}
