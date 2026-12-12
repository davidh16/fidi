package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	"github.com/davidh16/coding-agent-bridge/commands/central_command"
	"github.com/davidh16/coding-agent-bridge/controllers/central_controller"
	"github.com/davidh16/coding-agent-bridge/databases"
	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/menubar"
	"github.com/davidh16/coding-agent-bridge/middlewares"
	"github.com/davidh16/coding-agent-bridge/repos"
	"github.com/davidh16/coding-agent-bridge/router"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/central_service"
	"github.com/davidh16/coding-agent-bridge/validator"

	"fyne.io/systray"
	"github.com/joho/godotenv"
)

const serverShutdownTimeout = 10 * time.Second

// The LaunchAgent starts the bridge again after an exit code other than 0. 75 means "try again" (EX_TEMPFAIL).
const restartExitCode = 75

// The CLI gets 10 seconds to stop, and then Linear gets 10 seconds for the last reply of each run.
const agentRunsStopTimeout = 30 * time.Second

func main() {
	signalCtx, stopSignalNotification := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignalNotification()

	// quitBridge starts the same shutdown as a signal. The menu bar uses it.
	appCtx, quitBridge := context.WithCancel(signalCtx)
	defer quitBridge()

	var restartRequested atomic.Bool

	// restartBridge stops the bridge like quitBridge. The LaunchAgent then starts it again.
	restartBridge := func() {
		restartRequested.Store(true)
		quitBridge()
	}

	var serverWaitGroup sync.WaitGroup
	serverErrors := make(chan error, 1)

	// The first .env that exists is loaded, then the settings file of the bridge.
	// A value that the shell sets wins over .env, and .env wins over the settings file.
	envFilePaths := []string{".env"}

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	if err == nil {
		envFilePaths = append(envFilePaths, filepath.Join(bridgeDataFolderPath, ".env"))
	}

	for _, envFilePath := range envFilePaths {
		err := godotenv.Load(envFilePath)
		if err == nil {
			break
		}

		if !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(os.Stderr, "failed to load .env:", err)
			os.Exit(1)
		}
	}

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	if err == nil {
		err = godotenv.Load(bridgeSettingsFilePath)
	}

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "failed to load the settings file:", err)
		os.Exit(1)
	}

	appLogger := logger.NewLogger()

	inputValidator, err := validator.NewValidator()
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to create the validator")
	}

	database, err := databases.NewSQLiteDatabase()
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to open the database")
	}

	sqlDatabase, err := database.DB()
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to get the database connection pool")
	}
	defer sqlDatabase.Close()

	centralInfra, err := infra.NewCentralInfra()
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to create the infra clients")
	}

	centralRepo := repos.NewCentralRepo(database)

	centralService, err := central_service.NewCentralService(appCtx, inputValidator, appLogger, centralRepo, centralInfra)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to create the services")
	}

	if len(os.Args) > 1 {
		centralCommand := central_command.NewCentralCommand(centralService)

		if err := centralCommand.RunCommand(appCtx, os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)

			var commandBusinessError *services.BusinessError
			if errors.As(err, &commandBusinessError) && commandBusinessError.OriginalError != nil {
				fmt.Fprintln(os.Stderr, "cause:", commandBusinessError.OriginalError)
			}

			sqlDatabase.Close()
			os.Exit(1)
		}

		return
	}

	databasePath, err := databases.SQLiteDatabasePath()
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to find the database")
	}

	// The lock is released when the process ends, also after a crash.
	bridgeLockFile, err := os.OpenFile(databasePath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to open the bridge lock file")
	}
	defer bridgeLockFile.Close()

	if err := syscall.Flock(int(bridgeLockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		appLogger.Fatal().Err(err).Msg("another bridge runs already")
	}

	serverAddress := bridge_data.LocalServerAddress()

	centralController := central_controller.NewCentralController(inputValidator, appLogger, centralService)

	centralMiddleware, err := middlewares.NewCentralMiddleware(appLogger)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to create the middleware")
	}

	echoRouter := router.NewRouter(centralController, centralMiddleware)

	webhookRelay, err := centralService.WebhookRelayService.PrepareWebhookRelay(appCtx)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("failed to read the webhook relay")
	}

	var webhookRelayClient *infra.WebhookRelayClient
	if webhookRelay != nil {
		webhookRelayClient = infra.NewWebhookRelayClient(webhookRelay.WorkerURL, webhookRelay.RelaySecret, appLogger)
	}

	if err := centralService.AgentRunService.ContinuePendingAgentRuns(appCtx); err != nil {
		appLogger.Fatal().Err(err).Msg("failed to continue the stored agent runs")
	}

	// serveBridge runs the server and the relay until the shutdown, and returns true when the shutdown failed.
	serveBridge := func() bool {

		serverWaitGroup.Add(1)
		go func() {
			defer serverWaitGroup.Done()

			serverErrors <- echoRouter.Start(serverAddress)
		}()

		relayCtx, stopWebhookRelay := context.WithCancel(appCtx)
		defer stopWebhookRelay()

		if webhookRelayClient != nil {
			serverWaitGroup.Add(1)
			go func() {
				defer serverWaitGroup.Done()

				webhookRelayClient.RunWebhookRelay(relayCtx, echoRouter)
			}()
		}

		appLogger.Info().Str("address", serverAddress).Bool("webhook_relay", webhookRelayClient != nil).Msg("bridge started")

		serverFailed := false

		select {
		case <-appCtx.Done():
			appLogger.Info().Msg("shutdown signal received")
		case serverErr := <-serverErrors:
			if !errors.Is(serverErr, http.ErrServerClosed) {
				appLogger.Error().Err(serverErr).Msg("server stopped")
				serverFailed = true
			}
		}

		stopWebhookRelay()

		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), serverShutdownTimeout)
		defer cancelShutdown()

		if err := echoRouter.Shutdown(shutdownCtx); err != nil {
			appLogger.Error().Err(err).Msg("server shutdown failed")
			serverFailed = true
		}

		serverWaitGroup.Wait()

		// The server and the relay take no new webhooks now, so no new comment can arrive after the hand-over.
		centralService.GithubWebhookService.HandOverCollectedPullRequestComments()

		agentRunsStopCtx, cancelAgentRunsStop := context.WithTimeout(context.Background(), agentRunsStopTimeout)
		defer cancelAgentRunsStop()

		if err := centralService.AgentRunService.WaitForAgentRuns(agentRunsStopCtx); err != nil {
			appLogger.Error().Err(err).Msg("agent runs did not stop")
			serverFailed = true
		}

		return serverFailed
	}

	serverFailed := false

	if os.Getenv("MENU_BAR") == "true" {
		bridgeMenu := menubar.NewBridgeMenu(
			centralService.AgentRunService,
			centralService.ProjectService,
			centralService.WebhookRelayService,
			centralService.GithubAppSetupService,
			webhookRelayClient,
			infra.NewMacDialogClient(),
			appLogger,
			quitBridge,
			restartBridge,
		)
		serverFailedResult := make(chan bool, 1)

		// macOS runs the menu bar only on the main thread, so systray.Run takes it, and the bridge runs beside it.
		systray.Run(func() {
			bridgeMenu.ShowBridgeMenu(appCtx)

			go func() {
				serverFailedResult <- serveBridge()
				systray.Quit()
			}()
		}, nil)

		serverFailed = <-serverFailedResult
	} else {
		serverFailed = serveBridge()
	}

	appLogger.Info().Msg("bridge stopped")

	if restartRequested.Load() && !serverFailed {
		sqlDatabase.Close()

		if bridge_data.IsStartedByLaunchAgent() {
			appLogger.Info().Msg("bridge stops for a restart by the LaunchAgent")
			os.Exit(restartExitCode)
		}

		appLogger.Info().Msg("start the bridge again to use the new settings")
	}

	if serverFailed {
		sqlDatabase.Close()
		os.Exit(1)
	}
}
