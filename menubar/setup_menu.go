package menubar

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"fyne.io/systray"

	"github.com/davidh16/fidi/bridge_data"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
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
		if bridgeMenu.linearAppSetupService.IsLinearAppSetUp(agentKind) {
			linearAppSetUpItem := setupItem.AddSubMenuItem(fmt.Sprintf("Linear app for %s: set up", agentKind), "")
			linearAppSetUpItem.Disable()
		} else {
			linearAppSetupItem := setupItem.AddSubMenuItem(
				fmt.Sprintf("Set up Linear app for %s…", agentKind),
				"Create the Linear app that people assign issues to and mention for this agent.",
			)

			go func() {
				for {
					select {
					case <-menuCtx.Done():
						return
					case <-linearAppSetupItem.ClickedCh:
					}

					go bridgeMenu.setUpLinearApp(menuCtx, agentKind)
				}
			}()
		}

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

	setupItem.AddSeparator()

	allowedGithubLoginsItem := setupItem.AddSubMenuItem(
		"Allowed GitHub logins…",
		"Choose the people whose pull request comments reach the agents.",
	)

	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-allowedGithubLoginsItem.ClickedCh:
			}

			go bridgeMenu.editAllowedGithubLogins(menuCtx)
		}
	}()

	for _, agentKind := range usageAgentKinds {
		contextHandoffTokensItem := setupItem.AddSubMenuItem(
			fmt.Sprintf("Context handoff limit for %s…", agentKind),
			"Choose the context size at which this agent continues in a fresh session.",
		)

		go func() {
			for {
				select {
				case <-menuCtx.Done():
					return
				case <-contextHandoffTokensItem.ClickedCh:
				}

				go bridgeMenu.editContextHandoffTokens(menuCtx, agentKind)
			}
		}()
	}
}

// editContextHandoffTokens shows the context handoff limit of the agent in a dialog, and saves the edited limit.
func (bridgeMenu *BridgeMenu) editContextHandoffTokens(menuCtx context.Context, agentKind agentSessionModel.AgentKindEnum) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	currentContextHandoffTokens := bridgeMenu.agentRunService.GetContextHandoffTokens()[agentKind]

	contextHandoffTokensText, err := bridgeMenu.macDialogClient.AskForText(
		menuCtx,
		fmt.Sprintf(
			"When the context of a %s session reaches this number of tokens, %s writes a handoff and continues in a fresh session. Enter a number from 50000 to 1000000.",
			agentKind,
			agentKind,
		),
		strconv.Itoa(currentContextHandoffTokens),
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The context handoff limit was not saved.", err)
		return
	}

	savedContextHandoffTokens, err := bridgeMenu.agentRunService.SaveContextHandoffTokens(&agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:                agentKind,
		ContextHandoffTokensText: contextHandoffTokensText,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The context handoff limit was not saved.", err)
		return
	}

	savedLimitMessage := fmt.Sprintf("Saved. From the next run on, %s continues in a fresh session at %d context tokens.", agentKind, savedContextHandoffTokens)

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, savedLimitMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// editAllowedGithubLogins shows the allowed GitHub logins in a dialog, and saves the edited list.
func (bridgeMenu *BridgeMenu) editAllowedGithubLogins(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	currentGithubLogins := bridgeMenu.githubWebhookService.GetAllowedGithubLogins()

	allowedGithubLoginsText, err := bridgeMenu.macDialogClient.AskForText(
		menuCtx,
		"Pull request comments of these GitHub logins reach the agents. Separate the logins with commas.",
		strings.Join(currentGithubLogins, ", "),
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved.", err)
		return
	}

	if strings.TrimSpace(allowedGithubLoginsText) == "" {
		if err := bridgeMenu.macDialogClient.AskForConfirmation(
			menuCtx,
			"With no logins, no pull request comment reaches an agent. Save an empty list?",
			"Save",
		); err != nil {
			bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved.", err)
			return
		}
	}

	savedGithubLogins, err := bridgeMenu.githubWebhookService.SaveAllowedGithubLogins(&githubWebhookServicePackage.SaveAllowedGithubLoginsInput{
		AllowedGithubLoginsText: allowedGithubLoginsText,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved.", err)
		return
	}

	savedLoginsMessage := "Saved. No pull request comment reaches an agent now."
	if len(savedGithubLogins) > 0 {
		savedLoginsMessage = "Saved. Pull request comments of these logins reach the agents now:\n\n" + strings.Join(savedGithubLogins, ", ")
	}

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, savedLoginsMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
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
		return "Fidi restarts now to use the new settings."
	}

	return "Fidi stops now. Start it again to use the new settings."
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
		if bridgeMenu.linearAppSetupService.IsLinearAppSetUp(agentKind) {
			linearAppState = "set up"
		}

		fmt.Fprintf(&setupDetailsMessage, "%s: GitHub app %s, Linear app %s\n", agentKind, githubAppState, linearAppState)
	}

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDetailsMessage.String()); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// setUpLinearApp guides the person through the Linear page that creates an app, saves the app, and restarts the bridge after a success.
// Linear has no API that creates an app, so the person creates it, and the dialogs ask for its values.
func (bridgeMenu *BridgeMenu) setUpLinearApp(menuCtx context.Context, agentKind agentSessionModel.AgentKindEnum) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	webhookRelayAddresses, err := bridgeMenu.webhookRelayService.GetWebhookRelayAddresses(menuCtx)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	// The Linear app needs its webhook URL when the person creates it.
	if webhookRelayAddresses == nil {
		if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, "Set up the webhook relay first. The Linear app needs its webhook URL."); err != nil {
			bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
		}

		return
	}

	linearWebhookURL := webhookRelayAddresses.LinearWebhookURLsByAgentKind[agentKind]

	if err := bridgeMenu.macDialogClient.CopyToClipboard(menuCtx, linearWebhookURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	linearAppInstructions := fmt.Sprintf(
		"Linear opens now. Create the app with these settings:\n\n"+
			"1. Name: %s. People assign and mention the agent with this name.\n"+
			"2. Callback URL, if Linear asks for one: http://localhost. Fidi does not use it.\n"+
			"3. Turn on client credentials.\n"+
			"4. Turn on webhooks, and paste the webhook URL. It is on the clipboard now:\n%s\n"+
			"5. Select \"Agent session events\".\n\n"+
			"Then create the app, and keep the page open. The next dialogs ask for the client ID, the client secret and the webhook signing secret.\n\n"+
			"Only a workspace admin can install the app.",
		agentKind,
		linearWebhookURL,
	)

	if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, linearAppInstructions, "Open Linear"); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, linearAppSetupServicePackage.LinearNewAppPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	linearClientID, err := bridgeMenu.macDialogClient.AskForText(menuCtx, fmt.Sprintf("Paste the client ID of the Linear app for %s:", agentKind), "")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	linearClientSecret, err := bridgeMenu.macDialogClient.AskForSecretText(menuCtx, "Paste the client secret:")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	linearWebhookSecret, err := bridgeMenu.macDialogClient.AskForSecretText(menuCtx, "Paste the webhook signing secret:")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	if err := bridgeMenu.linearAppSetupService.SaveLinearApp(menuCtx, &linearAppSetupServicePackage.SaveLinearAppInput{
		AgentKind:     agentKind,
		ClientID:      linearClientID,
		ClientSecret:  linearClientSecret,
		WebhookSecret: linearWebhookSecret,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up.", err)
		return
	}

	setupDoneMessage := fmt.Sprintf(
		"The Linear app for %s is set up. In Linear, you can now assign issues to it and mention it.\n\n%s",
		agentKind,
		bridgeRestartMessage(),
	)

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDoneMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}

	bridgeMenu.restartBridge()
}
