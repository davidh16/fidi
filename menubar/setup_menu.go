package menubar

import (
	"context"
	"errors"
	"fmt"

	"fyne.io/systray"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	githubAppSetupServicePackage "github.com/davidh16/coding-agent-bridge/services/github_app_setup"
)

// addSetupMenu adds the Setup submenu at the current end of the menu, and answers its clicks until menuCtx ends.
// The submenu shows the setup state of the start. A finished setup stops the bridge for a restart.
func (bridgeMenu *BridgeMenu) addSetupMenu(menuCtx context.Context) {
	setupItem := systray.AddMenuItem("Setup", "")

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

	restartMessage := "The bridge stops now. Start it again to use the app."
	if bridge_data.IsStartedByLaunchAgent() {
		restartMessage = "The bridge restarts now to use the app."
	}

	setupDoneMessage := fmt.Sprintf(
		"Created the GitHub app %s for %s.\n\nIn the browser, choose the repositories of the app.\n\n%s",
		githubAppSetupResult.AppSlug,
		agentKind,
		restartMessage,
	)

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, setupDoneMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}

	bridgeMenu.restartBridge()
}
