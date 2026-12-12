package menubar

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"fyne.io/systray"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	githubAppSetupServicePackage "github.com/davidh16/coding-agent-bridge/services/github_app_setup"
	webhookRelayServicePackage "github.com/davidh16/coding-agent-bridge/services/webhook_relay"
)

// addSetupMenu adds the Setup submenu at the current end of the menu, and answers its clicks until menuCtx ends.
// The submenu shows the setup state of the start. A finished setup stops the bridge for a restart.
func (bridgeMenu *BridgeMenu) addSetupMenu(menuCtx context.Context) {
	setupItem := systray.AddMenuItem("Setup", "")

	setupDetailsItem := setupItem.AddSubMenuItem("Show setup details…", "Show the relay addresses and the apps that are set up.")

	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-setupDetailsItem.ClickedCh:
			}

			go bridgeMenu.showSetupDetails(menuCtx)
		}
	}()

	setupItem.AddSeparator()

	webhookRelaySetupTitle := "Set up webhook relay…"
	if bridgeMenu.webhookRelayClient != nil {
		webhookRelaySetupTitle = "Set up webhook relay again…"
	}

	webhookRelaySetupItem := setupItem.AddSubMenuItem(
		webhookRelaySetupTitle,
		"Create the Cloudflare Worker that passes the Linear and GitHub webhooks to this Mac.",
	)

	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-webhookRelaySetupItem.ClickedCh:
			}

			// The dialogs run in their own goroutine, so the click channel stays read.
			go bridgeMenu.setUpWebhookRelay(menuCtx)
		}
	}()

	for _, agentKind := range usageAgentKinds {
		if bridgeMenu.githubAppSetupService.IsGithubAppSetUp(agentKind) {
			githubAppSetUpItem := setupItem.AddSubMenuItem(fmt.Sprintf("GitHub app for %s: set up", agentKind), "")
			githubAppSetUpItem.Disable()

			continue
		}

		githubAppSetupItem := setupItem.AddSubMenuItem(
			fmt.Sprintf("Set up GitHub app for %s…", agentKind),
			"Create the GitHub App that pushes and opens pull requests for this agent.",
		)

		go func() {
			for {
				select {
				case <-menuCtx.Done():
					return
				case <-githubAppSetupItem.ClickedCh:
				}

				// The setup waits for the browser in its own goroutine, so a second click can start it again.
				go bridgeMenu.setUpGithubApp(menuCtx, agentKind)
			}
		}()
	}
}

// setUpGithubApp opens the setup page in the browser, waits for the result, and restarts the bridge after a success.
func (bridgeMenu *BridgeMenu) setUpGithubApp(menuCtx context.Context, agentKind agentSessionModel.AgentKindEnum) {
	startSetupOutput, err := bridgeMenu.githubAppSetupService.StartGithubAppSetup(menuCtx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentKind,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The GitHub app setup did not start.", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, startSetupOutput.SetupPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The GitHub app setup did not start.", err)
		return
	}

	var githubAppSetupResult githubAppSetupServicePackage.GithubAppSetupResult

	select {
	case <-menuCtx.Done():
		return
	case githubAppSetupResult = <-startSetupOutput.GithubAppSetupResult:
	}

	// A newer setup replaced this one, and that setup reports its own result.
	if errors.Is(githubAppSetupResult.Err, context.Canceled) {
		return
	}

	if githubAppSetupResult.Err != nil {
		bridgeMenu.showDialogError(menuCtx, "The GitHub app was not set up.", githubAppSetupResult.Err)
		return
	}

	setupDoneMessage := fmt.Sprintf(
		"Created the GitHub app %s for %s.\n\nIn the browser, choose the repositories of the app.\n\n%s",
		githubAppSetupResult.AppSlug,
		agentKind,
		bridgeRestartMessage(),
	)

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDoneMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}

	bridgeMenu.restartBridge()
}

// setUpWebhookRelay asks for a Cloudflare API token, deploys the relay with it, and restarts the bridge after a success.
func (bridgeMenu *BridgeMenu) setUpWebhookRelay(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	tokenPagePrompt := "The webhook relay runs in your Cloudflare account, on the free plan.\n\n" +
		"Cloudflare opens now, with the permissions of the relay filled in. Click \"Continue to summary\", then \"Create Token\", and copy the token."
	if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, tokenPagePrompt, "Open Cloudflare"); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up.", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, webhookRelayServicePackage.CloudflareAPITokenPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up.", err)
		return
	}

	cloudflareAPIToken, err := bridgeMenu.macDialogClient.AskForSecretText(menuCtx, "Paste the Cloudflare API token:")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up.", err)
		return
	}

	setUpResult, err := bridgeMenu.webhookRelayService.SetUpWebhookRelay(menuCtx, &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareAPIToken: strings.TrimSpace(cloudflareAPIToken),
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up.", err)
		return
	}

	var setupDoneMessage strings.Builder

	fmt.Fprintf(&setupDoneMessage, "The webhook relay runs at %s\n\n", setUpResult.WorkerURL)
	setupDoneMessage.WriteString("The webhook URL of each Linear agent app:\n")

	for _, linearAgentKind := range slices.Sorted(maps.Keys(setUpResult.LinearWebhookURLsByAgentKind)) {
		fmt.Fprintf(&setupDoneMessage, "%s: %s\n", linearAgentKind, setUpResult.LinearWebhookURLsByAgentKind[linearAgentKind])
	}

	for _, githubRepository := range slices.Sorted(maps.Keys(setUpResult.GithubWebhookErrorsByRepository)) {
		fmt.Fprintf(&setupDoneMessage, "\n%s: the GitHub webhook was not set. Cause: %v\n", githubRepository, setUpResult.GithubWebhookErrorsByRepository[githubRepository])
	}

	fmt.Fprintf(&setupDoneMessage, "\n%s", bridgeRestartMessage())

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDoneMessage.String()); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}

	bridgeMenu.restartBridge()
}

// bridgeRestartMessage tells the user what happens after a setup, which depends on how the bridge was started.
func bridgeRestartMessage() string {
	if _, runsFromAppBundle := bridge_data.AppBundlePath(); runsFromAppBundle {
		return "The bridge restarts now to use the new settings."
	}

	return "The bridge stops now. Start it again to use the new settings."
}

// showSetupDetails shows the stored relay addresses and the state of each app, so the person can enter them again without a new setup.
func (bridgeMenu *BridgeMenu) showSetupDetails(menuCtx context.Context) {
	webhookRelayAddresses, err := bridgeMenu.webhookRelayService.GetWebhookRelayAddresses(menuCtx)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The setup details were not read.", err)
		return
	}

	var setupDetailsMessage strings.Builder

	if webhookRelayAddresses == nil {
		setupDetailsMessage.WriteString("Webhook relay: not set up. Use \"Set up webhook relay…\".\n")
	} else {
		fmt.Fprintf(&setupDetailsMessage, "Webhook relay: %s\n\n", webhookRelayAddresses.WorkerURL)
		setupDetailsMessage.WriteString("The webhook URL of each Linear agent app:\n")

		for _, linearAgentKind := range slices.Sorted(maps.Keys(webhookRelayAddresses.LinearWebhookURLsByAgentKind)) {
			fmt.Fprintf(&setupDetailsMessage, "%s: %s\n", linearAgentKind, webhookRelayAddresses.LinearWebhookURLsByAgentKind[linearAgentKind])
		}
	}

	setupDetailsMessage.WriteString("\n")

	for _, agentKind := range usageAgentKinds {
		githubAppState := "not set up"
		if bridgeMenu.githubAppSetupService.IsGithubAppSetUp(agentKind) {
			githubAppState = "set up"
		}

		linearAppState := "not set up"
		if isLinearAppSetUp(agentKind) {
			linearAppState = "set up"
		}

		fmt.Fprintf(&setupDetailsMessage, "%s: GitHub app %s, Linear app %s\n", agentKind, githubAppState, linearAppState)
	}

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDetailsMessage.String()); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// isLinearAppSetUp is true when the bridge has the client ID, the client secret and the webhook secret of the Linear app of agentKind.
func isLinearAppSetUp(agentKind agentSessionModel.AgentKindEnum) bool {
	linearSettingPrefix := "LINEAR_" + strings.ToUpper(string(agentKind)) + "_"

	return os.Getenv(linearSettingPrefix+"CLIENT_ID") != "" &&
		os.Getenv(linearSettingPrefix+"CLIENT_SECRET") != "" &&
		os.Getenv(linearSettingPrefix+"WEBHOOK_SECRET") != ""
}
