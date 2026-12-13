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
	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

// The action IDs of the setup buttons in the setup details. An app action is its prefix and the agent kind.
const (
	webhookRelaySetupActionID  = "webhook-relay"
	linearAppSetupActionPrefix = "linear-app:"
	githubAppSetupActionPrefix = "github-app:"
)

// The slider of the context handoff limit moves in steps of 10k, and marks 200k and 500k between its ends.
const (
	contextHandoffTokensStep    = 10000
	contextHandoffTokensFor200k = 200000
	contextHandoffTokensMiddle  = 500000
)

// addSetupMenu adds the Setup submenu at the current end of the menu, and answers its clicks until menuCtx ends.
// The submenu shows the setup state of the start. A finished setup stops the bridge for a restart.
func (bridgeMenu *BridgeMenu) addSetupMenu(menuCtx context.Context) {
	setupItem := systray.AddMenuItem("Setup", "")

	setupDetailsItem := setupItem.AddSubMenuItem("Setup details…", "Show what is set up, with the addresses to copy.")
	bridgeMenu.answerMenuClicks(menuCtx, setupDetailsItem, bridgeMenu.showSetupDetails)

	setupItem.AddSeparator()

	webhookRelaySetupTitle := "Set up webhook relay…"
	if bridgeMenu.webhookRelayClient != nil {
		webhookRelaySetupTitle = "Set up webhook relay again…"
	}

	webhookRelaySetupItem := setupItem.AddSubMenuItem(
		webhookRelaySetupTitle,
		"Create the Cloudflare Worker that passes the Linear and GitHub webhooks to this Mac.",
	)
	bridgeMenu.answerMenuClicks(menuCtx, webhookRelaySetupItem, bridgeMenu.setUpWebhookRelay)

	allowedGithubLoginsItem := setupItem.AddSubMenuItem(
		"Allowed GitHub logins…",
		"Choose the people whose pull request comments reach the agents.",
	)
	bridgeMenu.answerMenuClicks(menuCtx, allowedGithubLoginsItem, bridgeMenu.editAllowedGithubLogins)

	setupItem.AddSeparator()

	contextHandoffTokensByAgentKind := bridgeMenu.agentRunService.GetContextHandoffTokens()

	for _, agentKind := range usageAgentKinds {
		agentSetupItem := setupItem.AddSubMenuItem(agentDisplayName(agentKind), "")

		if bridgeMenu.linearAppSetupService.IsLinearAppSetUp(agentKind) {
			linearAppSetUpItem := agentSetupItem.AddSubMenuItem("Linear app", "The Linear app of this agent is set up.")
			linearAppSetUpItem.Check()
			linearAppSetUpItem.Disable()
		} else {
			linearAppSetupItem := agentSetupItem.AddSubMenuItem(
				"Set up Linear app…",
				"Create the Linear app that people assign issues to and mention for this agent.",
			)
			bridgeMenu.answerMenuClicks(menuCtx, linearAppSetupItem, func(menuCtx context.Context) {
				bridgeMenu.setUpLinearApp(menuCtx, agentKind)
			})
		}

		if bridgeMenu.githubAppSetupService.IsGithubAppSetUp(agentKind) {
			githubAppSetUpItem := agentSetupItem.AddSubMenuItem("GitHub app", "The GitHub app of this agent is set up.")
			githubAppSetUpItem.Check()
			githubAppSetUpItem.Disable()
		} else {
			githubAppSetupItem := agentSetupItem.AddSubMenuItem(
				"Set up GitHub app…",
				"Create the GitHub App that pushes and opens pull requests for this agent.",
			)
			bridgeMenu.answerMenuClicks(menuCtx, githubAppSetupItem, func(menuCtx context.Context) {
				bridgeMenu.setUpGithubApp(menuCtx, agentKind)
			})
		}

		agentSetupItem.AddSeparator()

		contextHandoffTokensItem := agentSetupItem.AddSubMenuItem(
			contextHandoffTokensMenuTitle(contextHandoffTokensByAgentKind[agentKind]),
			"Choose the context size at which this agent continues in a fresh session.",
		)
		bridgeMenu.answerMenuClicks(menuCtx, contextHandoffTokensItem, func(menuCtx context.Context) {
			bridgeMenu.editContextHandoffTokens(menuCtx, agentKind, contextHandoffTokensItem)
		})
	}
}

// answerMenuClicks runs answerClick in its own goroutine for each click on menuItem, until menuCtx ends.
// The answer runs in its own goroutine, so the click channel stays read while a dialog is open.
func (bridgeMenu *BridgeMenu) answerMenuClicks(menuCtx context.Context, menuItem *systray.MenuItem, answerClick func(menuCtx context.Context)) {
	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-menuItem.ClickedCh:
			}

			go answerClick(menuCtx)
		}
	}()
}

// editContextHandoffTokens shows the context handoff limit of the agent on a slider, and saves the chosen limit.
func (bridgeMenu *BridgeMenu) editContextHandoffTokens(menuCtx context.Context, agentKind agentSessionModel.AgentKindEnum, contextHandoffTokensItem *systray.MenuItem) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	currentContextHandoffTokens := bridgeMenu.agentRunService.GetContextHandoffTokens()[agentKind]

	chosenContextHandoffTokens, err := bridgeMenu.macDialogClient.AskForNumber(
		menuCtx,
		infra.MacDialog{
			Title: fmt.Sprintf("%s context handoff limit", agentDisplayName(agentKind)),
			Blocks: []infra.MacDialogBlock{
				infra.MacDialogText(fmt.Sprintf(
					"When a session reaches this many context tokens, %s writes a handoff and continues in a fresh session.",
					agentDisplayName(agentKind),
				)),
				infra.MacDialogNote("For a model with a context window of 200k tokens, use about 150k."),
			},
			ConfirmButtonTitle: "Save",
		},
		infra.MacDialogNumberRange{
			Minimum: agentRunServicePackage.MinContextHandoffTokens,
			Maximum: agentRunServicePackage.MaxContextHandoffTokens,
			Step:    contextHandoffTokensStep,
			Initial: currentContextHandoffTokens,
			MarkedNumbers: []int{
				agentRunServicePackage.MinContextHandoffTokens,
				contextHandoffTokensFor200k,
				contextHandoffTokensMiddle,
				agentRunServicePackage.MaxContextHandoffTokens,
			},
		},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The context handoff limit was not saved", err)
		return
	}

	savedContextHandoffTokens, err := bridgeMenu.agentRunService.SaveContextHandoffTokens(&agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:                agentKind,
		ContextHandoffTokensText: strconv.Itoa(chosenContextHandoffTokens),
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The context handoff limit was not saved", err)
		return
	}

	contextHandoffTokensItem.SetTitle(contextHandoffTokensMenuTitle(savedContextHandoffTokens))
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
		infra.MacDialog{
			Title: "Allowed GitHub logins",
			Blocks: []infra.MacDialogBlock{
				infra.MacDialogText("Pull request comments from these people reach the agents. Fidi ignores the comments of everyone else."),
				infra.MacDialogNote("Separate the logins with commas."),
			},
			ConfirmButtonTitle: "Save",
		},
		infra.MacDialogTextField{
			InitialText: strings.Join(currentGithubLogins, ", "),
			Placeholder: "your-login, teammate",
		},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved", err)
		return
	}

	if strings.TrimSpace(allowedGithubLoginsText) == "" {
		if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, infra.MacDialog{
			Title:              "Save an empty list?",
			Tone:               infra.WarningMacDialogToneEnum,
			Blocks:             []infra.MacDialogBlock{infra.MacDialogText("With no logins, no pull request comment reaches an agent.")},
			ConfirmButtonTitle: "Save Empty List",
		}); err != nil {
			bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved", err)
			return
		}
	}

	savedGithubLogins, err := bridgeMenu.githubWebhookService.SaveAllowedGithubLogins(&githubWebhookServicePackage.SaveAllowedGithubLoginsInput{
		AllowedGithubLoginsText: allowedGithubLoginsText,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The allowed GitHub logins were not saved", err)
		return
	}

	savedLoginsDialog := infra.MacDialog{
		Title:  "Allowed GitHub logins saved",
		Tone:   infra.SuccessMacDialogToneEnum,
		Blocks: []infra.MacDialogBlock{infra.MacDialogText("No pull request comment reaches an agent now.")},
	}

	if len(savedGithubLogins) > 0 {
		var loginRows []infra.MacDialogBlock

		for _, savedGithubLogin := range savedGithubLogins {
			loginRows = append(loginRows, infra.MacDialogItemRow("person.fill", savedGithubLogin, ""))
		}

		savedLoginsDialog.Blocks = []infra.MacDialogBlock{
			infra.MacDialogText("Pull request comments from these people reach the agents now."),
			infra.MacDialogSection("", loginRows...),
		}
	}

	bridgeMenu.showMessage(menuCtx, savedLoginsDialog)
}

// setUpGithubApp opens the setup page in the browser, waits for the result, and restarts the bridge after a success.
func (bridgeMenu *BridgeMenu) setUpGithubApp(menuCtx context.Context, agentKind agentSessionModel.AgentKindEnum) {
	startSetupOutput, err := bridgeMenu.githubAppSetupService.StartGithubAppSetup(menuCtx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentKind,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The GitHub app setup did not start", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, startSetupOutput.SetupPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The GitHub app setup did not start", err)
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
		bridgeMenu.showDialogError(menuCtx, "The GitHub app was not set up", githubAppSetupResult.Err)
		return
	}

	bridgeMenu.showMessage(menuCtx, infra.MacDialog{
		Title: fmt.Sprintf("GitHub app for %s created", agentDisplayName(agentKind)),
		Tone:  infra.SuccessMacDialogToneEnum,
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogItemRow("app.badge", "GitHub app", githubAppSetupResult.AppSlug),
			infra.MacDialogText(fmt.Sprintf("In the browser, choose the repositories that %s can work on.", agentDisplayName(agentKind))),
			infra.MacDialogNote(bridgeRestartMessage()),
		},
	})

	bridgeMenu.restartBridge()
}

// setUpWebhookRelay asks for a Cloudflare API token, deploys the relay with it, and restarts the bridge after a success.
func (bridgeMenu *BridgeMenu) setUpWebhookRelay(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}
	defer bridgeMenu.setupDialogMutex.Unlock()

	if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, infra.MacDialog{
		Title: "Set up the webhook relay",
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogText("The relay is a small Cloudflare Worker in your own account, on the free plan. It keeps the Linear and GitHub webhooks until Fidi collects them."),
			infra.MacDialogSteps(
				"Click Open Cloudflare. The token page opens with the permissions of the relay filled in.",
				"Click “Continue to summary”, then “Create Token”.",
				"Copy the token, and paste it in the next dialog.",
			),
		},
		ConfirmButtonTitle: "Open Cloudflare",
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, webhookRelayServicePackage.CloudflareAPITokenPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up", err)
		return
	}

	cloudflareAPIToken, err := bridgeMenu.macDialogClient.AskForSecretText(
		menuCtx,
		infra.MacDialog{
			Title:              "Paste the Cloudflare API token",
			Blocks:             []infra.MacDialogBlock{infra.MacDialogText("Fidi deploys the relay Worker with this token.")},
			ConfirmButtonTitle: "Set Up Relay",
		},
		infra.MacDialogTextField{Placeholder: "Cloudflare API token"},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up", err)
		return
	}

	setUpResult, err := bridgeMenu.webhookRelayService.SetUpWebhookRelay(menuCtx, &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareAPIToken: strings.TrimSpace(cloudflareAPIToken),
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The webhook relay was not set up", err)
		return
	}

	setupDoneBlocks := []infra.MacDialogBlock{
		infra.MacDialogText("Use the Linear webhook URLs when you set up the Linear apps."),
		infra.MacDialogSection("Webhook relay", infra.MacDialogCopyRow("Relay", setUpResult.WorkerURL)),
		infra.MacDialogSection("Linear webhook URLs", linearWebhookCopyRows(setUpResult.LinearWebhookURLsByAgentKind)...),
	}

	if len(setUpResult.GithubWebhookErrorsByRepository) > 0 {
		var githubWebhookRows []infra.MacDialogBlock

		for _, githubRepository := range slices.Sorted(maps.Keys(setUpResult.GithubWebhookErrorsByRepository)) {
			githubWebhookRows = append(githubWebhookRows, infra.MacDialogStatusRow(
				githubRepository,
				false,
				setUpResult.GithubWebhookErrorsByRepository[githubRepository].Error(),
			))
		}

		setupDoneBlocks = append(setupDoneBlocks, infra.MacDialogSection("GitHub webhooks not set", githubWebhookRows...))
	}

	setupDoneBlocks = append(setupDoneBlocks, infra.MacDialogNote(bridgeRestartMessage()))

	bridgeMenu.showMessage(menuCtx, infra.MacDialog{
		Title:  "The webhook relay runs",
		Tone:   infra.SuccessMacDialogToneEnum,
		Blocks: setupDoneBlocks,
	})

	bridgeMenu.restartBridge()
}

// linearWebhookCopyRows makes a copy row for the Linear webhook URL of each agent, in the order of the agent kinds.
func linearWebhookCopyRows(linearWebhookURLsByAgentKind map[agentSessionModel.AgentKindEnum]string) []infra.MacDialogBlock {
	var linearWebhookRows []infra.MacDialogBlock

	for _, linearAgentKind := range slices.Sorted(maps.Keys(linearWebhookURLsByAgentKind)) {
		linearWebhookRows = append(linearWebhookRows, infra.MacDialogCopyRow(
			agentDisplayName(linearAgentKind),
			linearWebhookURLsByAgentKind[linearAgentKind],
		))
	}

	return linearWebhookRows
}

// bridgeRestartMessage tells the user what happens after a setup, which depends on how the bridge was started.
func bridgeRestartMessage() string {
	if _, runsFromAppBundle := bridge_data.AppBundlePath(); runsFromAppBundle {
		return "Fidi restarts now to use the new settings."
	}

	return "Fidi stops now. Start it again to use the new settings."
}

// showSetupDetails shows what is set up, with the addresses to copy and a button for each missing part.
// A click on such a button closes the details and starts that setup.
func (bridgeMenu *BridgeMenu) showSetupDetails(menuCtx context.Context) {
	webhookRelayAddresses, err := bridgeMenu.webhookRelayService.GetWebhookRelayAddresses(menuCtx)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The setup details were not read", err)
		return
	}

	var setupDetailsBlocks []infra.MacDialogBlock

	if webhookRelayAddresses == nil {
		setupDetailsBlocks = append(setupDetailsBlocks, infra.MacDialogSection(
			"Webhook relay",
			infra.MacDialogActionRow("Relay", false, "Set Up…", webhookRelaySetupActionID),
		))
	} else {
		setupDetailsBlocks = append(setupDetailsBlocks, infra.MacDialogSection(
			"Webhook relay",
			infra.MacDialogStatusRow("Relay", true, ""),
			infra.MacDialogCopyRow("Address", webhookRelayAddresses.WorkerURL),
		))
	}

	contextHandoffTokensByAgentKind := bridgeMenu.agentRunService.GetContextHandoffTokens()

	for _, agentKind := range usageAgentKinds {
		agentRows := []infra.MacDialogBlock{
			appSetupRow("Linear app", bridgeMenu.linearAppSetupService.IsLinearAppSetUp(agentKind), linearAppSetupActionPrefix+string(agentKind)),
			appSetupRow("GitHub app", bridgeMenu.githubAppSetupService.IsGithubAppSetUp(agentKind), githubAppSetupActionPrefix+string(agentKind)),
		}

		if webhookRelayAddresses != nil {
			agentRows = append(agentRows, infra.MacDialogCopyRow("Linear webhook", webhookRelayAddresses.LinearWebhookURLsByAgentKind[agentKind]))
		}

		agentRows = append(agentRows, infra.MacDialogItemRow(
			"",
			"Context handoff limit",
			formatTokenCount(contextHandoffTokensByAgentKind[agentKind])+" tokens",
		))

		setupDetailsBlocks = append(setupDetailsBlocks, infra.MacDialogSection(agentDisplayName(agentKind), agentRows...))
	}

	allowedGithubLogins := bridgeMenu.githubWebhookService.GetAllowedGithubLogins()

	allowedGithubLoginsText := strings.Join(allowedGithubLogins, ", ")
	if len(allowedGithubLogins) == 0 {
		allowedGithubLoginsText = "None"
	}

	setupDetailsBlocks = append(setupDetailsBlocks, infra.MacDialogSection(
		"Pull request comments",
		infra.MacDialogItemRow("person.2.fill", "Allowed logins", allowedGithubLoginsText),
	))

	chosenActionID, err := bridgeMenu.macDialogClient.ChooseAction(menuCtx, infra.MacDialog{
		Title:              "Setup details",
		Blocks:             setupDetailsBlocks,
		ConfirmButtonTitle: "Done",
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The setup details were not shown", err)
		return
	}

	switch {
	case chosenActionID == webhookRelaySetupActionID:
		bridgeMenu.setUpWebhookRelay(menuCtx)
	case strings.HasPrefix(chosenActionID, linearAppSetupActionPrefix):
		bridgeMenu.setUpLinearApp(menuCtx, agentSessionModel.AgentKindEnum(strings.TrimPrefix(chosenActionID, linearAppSetupActionPrefix)))
	case strings.HasPrefix(chosenActionID, githubAppSetupActionPrefix):
		bridgeMenu.setUpGithubApp(menuCtx, agentSessionModel.AgentKindEnum(strings.TrimPrefix(chosenActionID, githubAppSetupActionPrefix)))
	}
}

// appSetupRow is a checked row for an app that is set up, or a row with a "Set Up…" button that returns setupActionID.
func appSetupRow(appLabel string, appIsSetUp bool, setupActionID string) infra.MacDialogBlock {
	if appIsSetUp {
		return infra.MacDialogStatusRow(appLabel, true, "")
	}

	return infra.MacDialogActionRow(appLabel, false, "Set Up…", setupActionID)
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
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	// The Linear app needs its webhook URL when the person creates it.
	if webhookRelayAddresses == nil {
		bridgeMenu.showMessage(menuCtx, infra.MacDialog{
			Title: "Set up the webhook relay first",
			Tone:  infra.WarningMacDialogToneEnum,
			Blocks: []infra.MacDialogBlock{
				infra.MacDialogText("The Linear app needs the webhook URL of the relay. Choose Setup > Set up webhook relay… first."),
			},
		})

		return
	}

	linearWebhookURL := webhookRelayAddresses.LinearWebhookURLsByAgentKind[agentKind]

	if err := bridgeMenu.macDialogClient.CopyToClipboard(menuCtx, linearWebhookURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, infra.MacDialog{
		Title: fmt.Sprintf("Create the Linear app for %s", agentDisplayName(agentKind)),
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogText("Linear opens in your browser. Create the app with these settings:"),
			infra.MacDialogSteps(
				fmt.Sprintf("Name: %s. People assign and mention the agent with this name.", agentKind),
				"Callback URL, if Linear asks for one: http://localhost",
				"Turn on client credentials.",
				"Turn on webhooks, and paste the webhook URL. It is on the clipboard.",
				"Select “Agent session events”, then create the app.",
			),
			infra.MacDialogCopyRow("Webhook URL", linearWebhookURL),
			infra.MacDialogNote("Keep the page of the app open. Only a workspace admin can install the app."),
		},
		ConfirmButtonTitle: "Open Linear",
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	if err := bridgeMenu.macDialogClient.OpenURL(menuCtx, linearAppSetupServicePackage.LinearNewAppPageURL); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	linearClientID, err := bridgeMenu.macDialogClient.AskForText(
		menuCtx,
		linearAppValueDialog(agentKind, "client ID", 1, "Next"),
		infra.MacDialogTextField{Placeholder: "Client ID"},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	linearClientSecret, err := bridgeMenu.macDialogClient.AskForSecretText(
		menuCtx,
		linearAppValueDialog(agentKind, "client secret", 2, "Next"),
		infra.MacDialogTextField{Placeholder: "Client secret"},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	linearWebhookSecret, err := bridgeMenu.macDialogClient.AskForSecretText(
		menuCtx,
		linearAppValueDialog(agentKind, "webhook signing secret", 3, "Save App"),
		infra.MacDialogTextField{Placeholder: "Webhook signing secret"},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	if err := bridgeMenu.linearAppSetupService.SaveLinearApp(menuCtx, &linearAppSetupServicePackage.SaveLinearAppInput{
		AgentKind:     agentKind,
		ClientID:      linearClientID,
		ClientSecret:  linearClientSecret,
		WebhookSecret: linearWebhookSecret,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The Linear app was not set up", err)
		return
	}

	bridgeMenu.showMessage(menuCtx, infra.MacDialog{
		Title: fmt.Sprintf("The Linear app for %s is ready", agentDisplayName(agentKind)),
		Tone:  infra.SuccessMacDialogToneEnum,
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogText(fmt.Sprintf("In Linear, assign issues to %s, or mention it in a comment.", agentKind)),
			infra.MacDialogNote(bridgeRestartMessage()),
		},
	})

	bridgeMenu.restartBridge()
}

// linearAppValueDialog asks for one value from the page of the Linear app. stepNumber counts from 1 to 3.
func linearAppValueDialog(agentKind agentSessionModel.AgentKindEnum, valueName string, stepNumber int, confirmButtonTitle string) infra.MacDialog {
	return infra.MacDialog{
		Title: "Paste the " + valueName,
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogNote(fmt.Sprintf("Step %d of 3", stepNumber)),
			infra.MacDialogText(fmt.Sprintf("Copy the %s from the page of the Linear app for %s.", valueName, agentDisplayName(agentKind))),
		},
		ConfirmButtonTitle: confirmButtonTitle,
	}
}

// agentDisplayName is the name of the agent in titles: "Claude" for claude.
func agentDisplayName(agentKind agentSessionModel.AgentKindEnum) string {
	agentKindText := string(agentKind)
	if agentKindText == "" {
		return agentKindText
	}

	return strings.ToUpper(agentKindText[:1]) + agentKindText[1:]
}

func contextHandoffTokensMenuTitle(contextHandoffTokens int) string {
	return fmt.Sprintf("Context handoff limit: %s…", formatTokenCount(contextHandoffTokens))
}

// formatTokenCount writes a token count short: "250k" for 250000, "1M" for 1000000.
func formatTokenCount(tokenCount int) string {
	switch {
	case tokenCount >= 1000000 && tokenCount%1000000 == 0:
		return strconv.Itoa(tokenCount/1000000) + "M"
	case tokenCount >= 1000 && tokenCount%1000 == 0:
		return strconv.Itoa(tokenCount/1000) + "k"
	case tokenCount >= 1000:
		return strconv.FormatFloat(float64(tokenCount)/1000, 'f', 1, 64) + "k"
	default:
		return strconv.Itoa(tokenCount)
	}
}
