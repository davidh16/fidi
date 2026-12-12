package logger

import (
	"os"
	"time"

	"github.com/rs/zerolog"
)

type Logger struct {
	zerolog.Logger
}

func NewLogger() *Logger {
	logLevel, err := zerolog.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil || logLevel == zerolog.NoLevel {
		logLevel = zerolog.InfoLevel
	}

	if os.Getenv("ENVIRONMENT") == "local" {
		consoleWriter := zerolog.ConsoleWriter{
			Out:        os.Stdout,
			TimeFormat: time.TimeOnly,
		}

		return &Logger{
			Logger: zerolog.New(consoleWriter).Level(logLevel).With().Timestamp().Caller().Logger(),
		}
	}

	return &Logger{
		Logger: zerolog.New(os.Stdout).Level(logLevel).With().Timestamp().Caller().Logger(),
	}
}
