package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/commands/central_command"
	"github.com/davidh16/fidi/controllers/central_controller"
	"github.com/davidh16/fidi/databases"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/menubar"
	"github.com/davidh16/fidi/middlewares"
	"github.com/davidh16/fidi/repos"
	"github.com/davidh16/fidi/router"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/central_service"
	"github.com/davidh16/fidi/validator"

	"fyne.io/systray"
	"github.com/joho/godotenv"
	"golang.org/x/sys/unix"
)

const serverShutdownTimeout = 10 * time.Second

// A restarted bridge sets this setting, and waits until the old bridge releases the lock.
const restartedBridgeSettingName = "BRIDGE_RESTARTED"

// The desktop entry action "Uninstall Fidi" sets this setting. The bridge then stops the running bridge, and opens the uninstall dialog.
const uninstallAtStartSettingName = "FIDI_UNINSTALL"

// The old bridge stops its runs first, so the new bridge waits up to this long for the lock.
const restartLockWaitTimeout = 2 * time.Minute

const restartLockRetryInterval = 500 * time.Millisecond

// The CLI gets 10 seconds to stop, and then Linear gets 10 seconds for the last reply of each run.
const agentRunsStopTimeout = 30 * time.Second

func main() {
	signalCtx, stopSignalNotification := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignalNotification()

	// quitBridge starts the same shutdown as a signal. The menu bar uses it.
	appCtx, quitBridge := context.WithCancel(signalCtx)
	defer quitBridge()

	var restartRequested atomic.Bool
	var uninstallRequested atomic.Bool

	// restartBridge stops the bridge like quitBridge. The app then opens a new copy of itself.
	restartBridge := func() {
		restartRequested.Store(true)
		quitBridge()
	}

	// uninstallBridge stops the bridge like quitBridge. The bridge then deletes its files.
	uninstallBridge := func() {
		uninstallRequested.Store(true)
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

	runsAsDesktopApp := bridge_data.RunsAsDesktopApp()

	// A desktop app has no terminal, so the app writes its logs to a file, and always shows the menu.
	if runsAsDesktopApp {
		if err := redirectOutputToLogFile(); err != nil {
			fmt.Fprintln(os.Stderr, "failed to open the log file:", err)
			os.Exit(1)
		}

		os.Setenv("MENU_BAR", "true")
	}

	appLogger := logger.NewLogger()

	if runsAsDesktopApp {
		if err := bridge_data.LoadLoginShellPath(appCtx); err != nil {
			appLogger.Warn().Err(err).Msg("the agents may not find their programs")
		}
	}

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

	if len(os.Args) > 1 {
		centralCommand := central_command.NewCentralCommand(
			centralService,
			func(ctx context.Context) error {
				return stopRunningBridge(ctx, bridgeLockFile)
			},
			os.Stdin,
		)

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

	opensUninstallAtStart := os.Getenv(uninstallAtStartSettingName) == "true"
	os.Unsetenv(uninstallAtStartSettingName)

	if opensUninstallAtStart {
		if err := stopRunningBridge(appCtx, bridgeLockFile); err != nil {
			appLogger.Fatal().Err(err).Msg("failed to stop the running bridge for the uninstall")
		}
	}

	if err := lockBridge(appCtx, bridgeLockFile, os.Getenv(restartedBridgeSettingName) == "true"); err != nil {
		// A second open of the app only finds the bridge that runs already.
		if runsAsDesktopApp {
			appLogger.Info().Err(err).Msg("another bridge runs already")
			sqlDatabase.Close()
			return
		}

		appLogger.Fatal().Err(err).Msg("another bridge runs already")
	}

	if err := writeBridgeProcessId(bridgeLockFile); err != nil {
		appLogger.Warn().Err(err).Msg("failed to write the process ID into the bridge lock file")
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
		computerIdentity, err := bridge_data.LoadComputerIdentity()
		if err != nil {
			appLogger.Fatal().Err(err).Msg("failed to read the identity of this computer")
		}

		listComputerProjects := func(ctx context.Context) ([]infra.ComputerProject, error) {
			projects, err := centralService.ProjectService.ListProjects(ctx)
			if err != nil {
				return nil, err
			}

			computerProjects := make([]infra.ComputerProject, 0, len(projects))

			for _, project := range projects {
				computerProjects = append(computerProjects, infra.ComputerProject{
					LinearProjectUuid: project.LinearProjectUuid,
					GithubRepository:  project.GithubRepository,
				})
			}

			return computerProjects, nil
		}

		webhookRelayClient = infra.NewWebhookRelayClient(
			webhookRelay.WorkerURL,
			webhookRelay.RelaySecret,
			computerIdentity.ComputerId,
			computerIdentity.ComputerName,
			listComputerProjects,
			centralInfra.WebhookRelayOutbox,
			appLogger,
		)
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
			centralService.LinearAppSetupService,
			centralService.GithubWebhookService,
			webhookRelayClient,
			centralService.UninstallService,
			centralService.SettingsTransferService,
			infra.NewDialogClient(),
			centralInfra.LoginItemClient,
			appLogger,
			quitBridge,
			restartBridge,
			uninstallBridge,
		)
		serverFailedResult := make(chan bool, 1)

		// macOS runs the menu bar only on the main thread, so systray.Run takes it, and the bridge runs beside it.
		systray.Run(func() {
			bridgeMenu.ShowBridgeMenu(appCtx)

			if opensUninstallAtStart {
				go bridgeMenu.ShowUninstallDialog(appCtx)
			}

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

	if uninstallRequested.Load() {
		sqlDatabase.Close()

		for _, leftOverFidiItem := range centralService.UninstallService.DeleteFidiFiles() {
			appLogger.Error().Err(leftOverFidiItem.DeleteErr).Str("item", leftOverFidiItem.ItemDescription).Msg("the uninstall did not delete this item")
		}

		return
	}

	if restartRequested.Load() && !serverFailed {
		sqlDatabase.Close()

		if !runsAsDesktopApp {
			appLogger.Info().Msg("start the bridge again to use the new settings")
			return
		}

		if err := bridge_data.StartDesktopAppAgain(restartedBridgeSettingName); err != nil {
			appLogger.Error().Err(err).Msg("failed to open the app again")
			os.Exit(1)
		}

		appLogger.Info().Msg("bridge stopped for a restart")
	}

	if serverFailed {
		sqlDatabase.Close()
		os.Exit(1)
	}
}

// lockBridge takes the bridge lock. A restarted bridge waits for the lock, because the old bridge still stops.
func lockBridge(ctx context.Context, bridgeLockFile *os.File, waitForOldBridge bool) error {
	lockWaitDeadline := time.Now().Add(restartLockWaitTimeout)

	for {
		err := syscall.Flock(int(bridgeLockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil || !waitForOldBridge || time.Now().After(lockWaitDeadline) {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(restartLockRetryInterval):
		}
	}
}

// writeBridgeProcessId writes the process ID of this bridge into the lock file, so stopRunningBridge can find it.
func writeBridgeProcessId(bridgeLockFile *os.File) error {
	if err := bridgeLockFile.Truncate(0); err != nil {
		return err
	}

	_, err := bridgeLockFile.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)

	return err
}

// stopRunningBridge stops the bridge that holds the lock, and takes the lock. It does nothing when no bridge runs.
func stopRunningBridge(ctx context.Context, bridgeLockFile *os.File) error {
	if err := lockBridge(ctx, bridgeLockFile, false); err == nil {
		return nil
	}

	runningBridgeProcessIdText, err := io.ReadAll(io.NewSectionReader(bridgeLockFile, 0, 32))
	if err != nil {
		return fmt.Errorf("read the process ID of the running bridge: %w", err)
	}

	runningBridgeProcessId, err := strconv.Atoi(strings.TrimSpace(string(runningBridgeProcessIdText)))
	if err != nil {
		return fmt.Errorf("the bridge lock file holds no process ID. Quit Fidi from its menu, and try again")
	}

	if err := syscall.Kill(runningBridgeProcessId, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop the running bridge: %w", err)
	}

	return lockBridge(ctx, bridgeLockFile, true)
}

// redirectOutputToLogFile sends the standard output and the standard error to the log file of the bridge.
func redirectOutputToLogFile() error {
	bridgeLogFilePath, err := bridge_data.BridgeLogFilePath()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(bridgeLogFilePath), 0o700); err != nil {
		return err
	}

	bridgeLogFile, err := os.OpenFile(bridgeLogFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}

	// The descriptors 1 and 2 then point to the file, also for the output of the menu library.
	if err := unix.Dup2(int(bridgeLogFile.Fd()), int(os.Stdout.Fd())); err != nil {
		return err
	}

	return unix.Dup2(int(bridgeLogFile.Fd()), int(os.Stderr.Fd()))
}
