package menubar

import (
	"context"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	projectServicePackage "github.com/davidh16/fidi/services/project"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

const bridgeMenuRefreshInterval = 5 * time.Second

// The menu shows at most this many runs. The menu of macOS does not scroll well.
const maxShownAgentRuns = 10

// The menu gives the database this long to read the issues of the runs.
const bridgeMenuReadTimeout = 2 * time.Second

// BridgeMenu shows the state of the bridge in the macOS menu bar, or in the tray of a Linux desktop.
type BridgeMenu struct {
	agentRunService         agentRunServicePackage.AgentRunServiceInterface
	projectService          projectServicePackage.ProjectServiceInterface
	webhookRelayService     webhookRelayServicePackage.WebhookRelayServiceInterface
	githubAppSetupService   githubAppSetupServicePackage.GithubAppSetupServiceInterface
	linearAppSetupService   linearAppSetupServicePackage.LinearAppSetupServiceInterface
	githubWebhookService    githubWebhookServicePackage.GithubWebhookServiceInterface
	uninstallService        uninstallServicePackage.UninstallServiceInterface
	settingsTransferService settingsTransferServicePackage.SettingsTransferServiceInterface
	webhookRelayClient      *infra.WebhookRelayClient
	dialogClient            infra.DialogClientInterface
	loginItemClient         infra.LoginItemClientInterface
	appLogger               *logger.Logger
	quitBridge              func()
	restartBridge           func()
	uninstallBridge         func()
	projectMenu             *projectMenu
	// setupDialogMutex is held while the dialogs of a setup are open. A click while it is held does nothing.
	setupDialogMutex sync.Mutex
}

// NewBridgeMenu takes a nil webhookRelayClient when no relay is set up.
// quitBridge starts the shutdown of the bridge, and restartBridge starts it again after the shutdown.
// uninstallBridge starts the shutdown, and deletes the files of Fidi after it.
func NewBridgeMenu(
	agentRunService agentRunServicePackage.AgentRunServiceInterface,
	projectService projectServicePackage.ProjectServiceInterface,
	webhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface,
	githubAppSetupService githubAppSetupServicePackage.GithubAppSetupServiceInterface,
	linearAppSetupService linearAppSetupServicePackage.LinearAppSetupServiceInterface,
	githubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface,
	webhookRelayClient *infra.WebhookRelayClient,
	uninstallService uninstallServicePackage.UninstallServiceInterface,
	settingsTransferService settingsTransferServicePackage.SettingsTransferServiceInterface,
	dialogClient infra.DialogClientInterface,
	loginItemClient infra.LoginItemClientInterface,
	appLogger *logger.Logger,
	quitBridge func(),
	restartBridge func(),
	uninstallBridge func(),
) *BridgeMenu {
	return &BridgeMenu{
		agentRunService:         agentRunService,
		projectService:          projectService,
		webhookRelayService:     webhookRelayService,
		githubAppSetupService:   githubAppSetupService,
		linearAppSetupService:   linearAppSetupService,
		githubWebhookService:    githubWebhookService,
		uninstallService:        uninstallService,
		settingsTransferService: settingsTransferService,
		webhookRelayClient:      webhookRelayClient,
		dialogClient:            dialogClient,
		loginItemClient:         loginItemClient,
		appLogger:               appLogger,
		quitBridge:              quitBridge,
		restartBridge:           restartBridge,
		uninstallBridge:         uninstallBridge,
	}
}

// ShowBridgeMenu builds the menu, and updates it until menuCtx ends. Call it from the onReady function of systray.Run.
func (bridgeMenu *BridgeMenu) ShowBridgeMenu(menuCtx context.Context) {
	setMenuBarIcon()
	systray.SetTooltip("Fidi")

	bridgeStatusItem := systray.AddMenuItem("Fidi: running", "")
	bridgeStatusItem.Disable()

	webhookRelayItem := systray.AddMenuItem("", "")
	webhookRelayItem.Disable()

	systray.AddSeparator()

	noAgentRunItem := systray.AddMenuItem("No agent runs", "")
	noAgentRunItem.Disable()

	agentRunItems := make([]*systray.MenuItem, 0, maxShownAgentRuns)
	for range maxShownAgentRuns {
		agentRunItem := systray.AddMenuItem("", "")
		agentRunItem.Disable()
		agentRunItem.Hide()
		agentRunItems = append(agentRunItems, agentRunItem)
	}

	systray.AddSeparator()

	agentUsageItems := make([]*systray.MenuItem, 0, len(usageAgentKinds))
	for range usageAgentKinds {
		agentUsageItem := systray.AddMenuItem("", "")
		agentUsageItem.Disable()
		agentUsageItems = append(agentUsageItems, agentUsageItem)
	}

	systray.AddSeparator()

	bridgeMenu.projectMenu = addProjectMenu()
	bridgeMenu.listenToProjectMenu(menuCtx)
	bridgeMenu.addSetupMenu(menuCtx)

	systray.AddSeparator()

	showOpenAtLoginState := bridgeMenu.addOpenAtLoginItem(menuCtx)
	quitItem := systray.AddMenuItem("Quit Fidi", "Stop Fidi. Unfinished runs continue at the next start.")

	go func() {
		refreshTicker := time.NewTicker(bridgeMenuRefreshInterval)
		defer refreshTicker.Stop()

		for {
			bridgeMenuTitles := BuildBridgeMenuTitles(bridgeMenu.readBridgeMenuState(menuCtx))

			systray.SetTitle(bridgeMenuTitles.MenuBarTitle)
			webhookRelayItem.SetTitle(bridgeMenuTitles.WebhookRelayTitle)

			if len(bridgeMenuTitles.AgentRunTitles) == 0 {
				noAgentRunItem.Show()
			} else {
				noAgentRunItem.Hide()
			}

			for agentRunItemIndex, agentRunItem := range agentRunItems {
				if agentRunItemIndex >= len(bridgeMenuTitles.AgentRunTitles) {
					agentRunItem.Hide()
					continue
				}

				agentRunItem.SetTitle(bridgeMenuTitles.AgentRunTitles[agentRunItemIndex])
				agentRunItem.Show()
			}

			for agentUsageItemIndex, agentUsageItem := range agentUsageItems {
				agentUsageItem.SetTitle(bridgeMenuTitles.AgentUsageTitles[agentUsageItemIndex])
			}

			bridgeMenu.refreshProjectMenu(menuCtx)
			showOpenAtLoginState()

			select {
			case <-menuCtx.Done():
				bridgeStatusItem.SetTitle("Fidi: stopping…")
				return
			case <-quitItem.ClickedCh:
				bridgeStatusItem.SetTitle("Fidi: stopping…")
				quitItem.Disable()
				bridgeMenu.quitBridge()
				return
			case <-refreshTicker.C:
			}
		}
	}()
}

func (bridgeMenu *BridgeMenu) readBridgeMenuState(menuCtx context.Context) *BridgeMenuState {
	bridgeMenuState := &BridgeMenuState{
		LatestAgentUsagesByAgentKind: bridgeMenu.agentRunService.GetLatestAgentUsages(),
		WebhookRelayState:            NotSetUpWebhookRelayStateEnum,
		ReadAt:                       time.Now(),
	}

	if bridgeMenu.webhookRelayClient != nil {
		bridgeMenuState.WebhookRelayState = ConnectingWebhookRelayStateEnum

		if bridgeMenu.webhookRelayClient.IsConnected() {
			bridgeMenuState.WebhookRelayState = ConnectedWebhookRelayStateEnum
		}

		relayRefusal := bridgeMenu.webhookRelayClient.RelayRefusal()
		if relayRefusal != nil {
			bridgeMenuState.WebhookRelayState = RefusedWebhookRelayStateEnum
			bridgeMenuState.WebhookRelayRefusalReason = relayRefusal.RefusalReason
		}
	}

	readCtx, cancelRead := context.WithTimeout(menuCtx, bridgeMenuReadTimeout)
	defer cancelRead()

	agentRunStatuses, err := bridgeMenu.agentRunService.ListAgentRunStatuses(readCtx)
	if err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to read the agent runs for the menu")
	}

	if len(agentRunStatuses) > maxShownAgentRuns {
		agentRunStatuses = agentRunStatuses[:maxShownAgentRuns]
	}

	bridgeMenuState.AgentRunStatuses = agentRunStatuses

	return bridgeMenuState
}
