package middlewares

import (
	"errors"

	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/services"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// NewRequestLoggingMiddleware logs every request once, with the error and its category when the request failed.
func NewRequestLoggingMiddleware(appLogger *logger.Logger) echo.MiddlewareFunc {
	return middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		HandleError: true,
		LogMethod:   true,
		LogURIPath:  true,
		LogStatus:   true,
		LogLatency:  true,
		LogRemoteIP: true,
		LogError:    true,
		LogValuesFunc: func(echoContext echo.Context, requestValues middleware.RequestLoggerValues) error {
			if requestValues.Error == nil {
				appLogger.Info().
					Str("method", requestValues.Method).
					Str("path", requestValues.URIPath).
					Int("status", requestValues.Status).
					Dur("latency", requestValues.Latency).
					Msg("request")

				return nil
			}

			requestLogEvent := appLogger.Warn()
			if requestValues.Status >= 500 {
				requestLogEvent = appLogger.Error()
			}

			var businessError *services.BusinessError
			if errors.As(requestValues.Error, &businessError) {
				requestLogEvent = requestLogEvent.
					Str("error_category", businessError.ErrorCategory).
					AnErr("original_error", businessError.OriginalError)
			}

			requestLogEvent.
				Str("method", requestValues.Method).
				Str("path", requestValues.URIPath).
				Int("status", requestValues.Status).
				Dur("latency", requestValues.Latency).
				Str("remote_ip", requestValues.RemoteIP).
				Err(requestValues.Error).
				Msg("request failed")

			return nil
		},
	})
}
