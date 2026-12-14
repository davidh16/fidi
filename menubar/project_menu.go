package menubar

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"fyne.io/systray"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	projectModel "github.com/davidh16/fidi/models/project"
	"github.com/davidh16/fidi/services"
	projectServicePackage "github.com/davidh16/fidi/services/project"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

// The Projects submenu shows at most this many projects.
const maxShownProjects = 20

// The action IDs of the project dialog. An install action ID is the prefix and the agent kind.
const (
	removeProjectActionID          = "remove-project"
	installGithubAppActionIDPrefix = "install-github-app:"
)

// projectMenu is the Projects submenu. Its items show the projects of shownProjects, in the same order.
type projectMenu struct {
	projectsItem       *systray.MenuItem
	addProjectItem     *systray.MenuItem
	noProjectItem      *systray.MenuItem
	projectItems       []*systray.MenuItem
	shownProjectsMutex sync.Mutex
	shownProjects      []projectModel.Project
	// openDialogMutex is held while a dialog of the submenu is open. A click while it is held does nothing.
	openDialogMutex sync.Mutex
}

// addProjectMenu adds the Projects submenu at the current end of the menu.
func addProjectMenu() *projectMenu {
	projectsItem := systray.AddMenuItem("Projects", "")
	addProjectItem := projectsItem.AddSubMenuItem("Add project…", "Link a Linear project to a repository clone on this computer.")
	projectsItem.AddSeparator()

	noProjectItem := projectsItem.AddSubMenuItem("No projects", "")
	noProjectItem.Disable()

	newProjectMenu := &projectMenu{
		projectsItem:   projectsItem,
		addProjectItem: addProjectItem,
		noProjectItem:  noProjectItem,
		projectItems:   make([]*systray.MenuItem, 0, maxShownProjects),
	}

	for range maxShownProjects {
		projectItem := projectsItem.AddSubMenuItem("", "")
		projectItem.Hide()

		newProjectMenu.projectItems = append(newProjectMenu.projectItems, projectItem)
	}

	return newProjectMenu
}

// listenToProjectMenu answers the clicks in the Projects submenu until menuCtx ends.
func (bridgeMenu *BridgeMenu) listenToProjectMenu(menuCtx context.Context) {
	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-bridgeMenu.projectMenu.addProjectItem.ClickedCh:
			}

			if !bridgeMenu.projectMenu.openDialogMutex.TryLock() {
				continue
			}

			bridgeMenu.addProjectFromDialogs(menuCtx)
			bridgeMenu.projectMenu.openDialogMutex.Unlock()
		}
	}()

	for projectItemIndex, projectItem := range bridgeMenu.projectMenu.projectItems {
		go func() {
			for {
				select {
				case <-menuCtx.Done():
					return
				case <-projectItem.ClickedCh:
				}

				bridgeMenu.projectMenu.shownProjectsMutex.Lock()
				shownProjectCount := len(bridgeMenu.projectMenu.shownProjects)

				var clickedProject projectModel.Project
				if projectItemIndex < shownProjectCount {
					clickedProject = bridgeMenu.projectMenu.shownProjects[projectItemIndex]
				}

				bridgeMenu.projectMenu.shownProjectsMutex.Unlock()

				if projectItemIndex >= shownProjectCount || !bridgeMenu.projectMenu.openDialogMutex.TryLock() {
					continue
				}

				bridgeMenu.showProjectDialog(menuCtx, clickedProject, false)
				bridgeMenu.projectMenu.openDialogMutex.Unlock()
			}
		}()
	}
}

// refreshProjectMenu reads the projects and shows them. It keeps the shown projects when the read fails.
func (bridgeMenu *BridgeMenu) refreshProjectMenu(menuCtx context.Context) {
	readCtx, cancelRead := context.WithTimeout(menuCtx, bridgeMenuReadTimeout)
	defer cancelRead()

	projects, err := bridgeMenu.projectService.ListProjects(readCtx)
	if err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to read the projects for the menu")
		return
	}

	if len(projects) > maxShownProjects {
		projects = projects[:maxShownProjects]
	}

	webhookRelayAddresses, err := bridgeMenu.webhookRelayService.GetWebhookRelayAddresses(readCtx)
	if err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to read the webhook relay for the menu")
	}

	bridgeMenu.projectMenu.shownProjectsMutex.Lock()
	defer bridgeMenu.projectMenu.shownProjectsMutex.Unlock()

	bridgeMenu.projectMenu.shownProjects = projects

	if len(projects) == 0 {
		bridgeMenu.projectMenu.noProjectItem.Show()
	} else {
		bridgeMenu.projectMenu.noProjectItem.Hide()
	}

	for projectItemIndex, projectItem := range bridgeMenu.projectMenu.projectItems {
		if projectItemIndex >= len(projects) {
			projectItem.Hide()
			continue
		}

		projectItemTitle := fmt.Sprintf("%s · %s", projects[projectItemIndex].Name, projects[projectItemIndex].GithubRepository)
		if webhookRelayAddresses != nil && !projects[projectItemIndex].GithubWebhookSet {
			projectItemTitle = "⚠ " + projectItemTitle
		}

		projectItem.SetTitle(projectItemTitle)
		projectItem.SetTooltip(projects[projectItemIndex].LocalRepositoryPath)
		projectItem.Show()
	}
}

// addProjectFromDialogs asks for the repository folder and the Linear project, and adds the project like "project add".
func (bridgeMenu *BridgeMenu) addProjectFromDialogs(menuCtx context.Context) {
	localRepositoryPath, err := bridgeMenu.dialogClient.ChooseFolder(menuCtx, infra.Dialog{
		Title:              "Choose the repository clone",
		Blocks:             []infra.DialogBlock{infra.DialogText("Fidi reads the GitHub repository from its origin remote.")},
		ConfirmButtonTitle: "Choose",
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added", err)
		return
	}

	linearProjectReference, err := bridgeMenu.dialogClient.AskForText(
		menuCtx,
		infra.Dialog{
			Title: "Add a project",
			Blocks: []infra.DialogBlock{
				infra.DialogItemRow(infra.FolderDialogSymbolEnum, "Repository", localRepositoryPath),
				infra.DialogText("Paste the URL of the Linear project. The agents work on its issues in this repository."),
			},
			ConfirmButtonTitle: "Add Project",
		},
		infra.DialogTextField{Placeholder: "https://linear.app/your-team/project/…"},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added", err)
		return
	}

	createdProject, err := bridgeMenu.projectService.CreateProject(menuCtx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: linearProjectReference,
		LocalRepositoryPath:    localRepositoryPath,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added", err)
		return
	}

	connectedToRelay, err := bridgeMenu.webhookRelayService.ConnectGithubRepositoryToRelay(menuCtx, createdProject.GithubRepository)
	bridgeMenu.refreshProjectMenu(menuCtx)

	// The project stays when the webhook fails. The project dialog then offers the install pages and Finish Setup.
	if err == nil || errors.Is(err, infra.ErrGithubAppNotInstalled) {
		createdProject.GithubWebhookSet = connectedToRelay
		bridgeMenu.showProjectDialog(menuCtx, *createdProject, true)

		return
	}

	bridgeMenu.appLogger.Warn().Err(err).Msg("failed to set the GitHub webhook of the added project")

	addedProjectBlocks := []infra.DialogBlock{
		infra.DialogSection(
			"",
			infra.DialogItemRow(infra.ProjectDialogSymbolEnum, "Linear project", createdProject.Name),
			infra.DialogItemRow(infra.CodeDialogSymbolEnum, "GitHub repository", createdProject.GithubRepository),
		),
		infra.DialogText("Pull request comments do not reach the agents yet. To try again, click the project in the Projects menu."),
	}

	bridgeMenu.showMessage(menuCtx, infra.Dialog{
		Title:  "Project added, but the GitHub webhook was not set",
		Tone:   infra.WarningDialogToneEnum,
		Blocks: append(addedProjectBlocks, errorDialogBlocks(err)...),
	})
}

// showProjectDialog shows the project until the person closes the dialog. The dialog shows whether the GitHub app of each agent
// is installed on the repository, and opens the install page of a missing app. When the webhook of the project is not set,
// Finish Setup sets it again. The dialog also removes the project.
func (bridgeMenu *BridgeMenu) showProjectDialog(menuCtx context.Context, project projectModel.Project, projectJustAdded bool) {
	githubAppInstallPageOpened := false

	for {
		webhookRelayAddresses, err := bridgeMenu.webhookRelayService.GetWebhookRelayAddresses(menuCtx)
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "The project was not shown", err)
			return
		}

		githubAppInstallStatesByAgentKind, err := bridgeMenu.webhookRelayService.GetGithubAppInstallStates(menuCtx, project.GithubRepository)
		if err != nil {
			bridgeMenu.appLogger.Warn().Err(err).Msg("failed to read the install states of the GitHub apps")
		}

		currentProjectDialogState := projectDialogState{
			webhookRelaySetUp:                 webhookRelayAddresses != nil,
			githubAppInstallStatesByAgentKind: githubAppInstallStatesByAgentKind,
			githubAppInstallStatesRead:        err == nil,
			githubAppInstallPageOpened:        githubAppInstallPageOpened,
			projectJustAdded:                  projectJustAdded,
		}
		setupUnfinished := currentProjectDialogState.webhookRelaySetUp && !project.GithubWebhookSet

		chosenActionID, err := bridgeMenu.dialogClient.ChooseAction(
			menuCtx,
			projectDialog(&project, &currentProjectDialogState),
			setupUnfinished || githubAppInstallPageOpened,
		)
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "The project was not shown", err)
			return
		}

		if chosenActionID == removeProjectActionID {
			bridgeMenu.removeProjectAfterConfirmation(menuCtx, &project)
			return
		}

		if chosenAgentKind, isInstallAction := strings.CutPrefix(chosenActionID, installGithubAppActionIDPrefix); isInstallAction {
			githubAppInstallState := githubAppInstallStatesByAgentKind[agentSessionModel.AgentKindEnum(chosenAgentKind)]
			if githubAppInstallState == nil {
				continue
			}

			if err := bridgeMenu.dialogClient.OpenURL(menuCtx, githubAppInstallState.InstallPageURL); err != nil {
				bridgeMenu.showDialogError(menuCtx, "The GitHub page was not opened", err)
				return
			}

			githubAppInstallPageOpened = true

			continue
		}

		if !setupUnfinished && !githubAppInstallPageOpened {
			return
		}

		// "Check Again" only reads the install states again, at the start of the next loop.
		githubAppInstallPageOpened = false

		if !setupUnfinished {
			continue
		}

		_, err = bridgeMenu.webhookRelayService.ConnectGithubRepositoryToRelay(menuCtx, project.GithubRepository)
		bridgeMenu.refreshProjectMenu(menuCtx)

		if errors.Is(err, infra.ErrGithubAppNotInstalled) {
			continue
		}

		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "The setup of the project was not finished", err)
			return
		}

		project.GithubWebhookSet = true
	}
}

// projectDialogState is what the project dialog shows besides the project itself.
type projectDialogState struct {
	webhookRelaySetUp                 bool
	githubAppInstallStatesByAgentKind map[agentSessionModel.AgentKindEnum]*webhookRelayServicePackage.GithubAppInstallState
	// githubAppInstallStatesRead is false when GitHub did not answer. The dialog then shows no app rows.
	githubAppInstallStatesRead bool
	githubAppInstallPageOpened bool
	projectJustAdded           bool
}

// projectDialog shows the repository, the clone and the webhook state of the project, the install state of each GitHub app,
// and the Remove button.
func projectDialog(project *projectModel.Project, dialogState *projectDialogState) infra.Dialog {
	setupUnfinished := dialogState.webhookRelaySetUp && !project.GithubWebhookSet

	projectRows := []infra.DialogBlock{}
	if dialogState.projectJustAdded {
		projectRows = append(projectRows, infra.DialogItemRow(infra.ProjectDialogSymbolEnum, "Linear project", project.Name))
	}

	projectRows = append(
		projectRows,
		infra.DialogItemRow(infra.CodeDialogSymbolEnum, "GitHub repository", project.GithubRepository),
		infra.DialogItemRow(infra.FolderDialogSymbolEnum, "Clone", project.LocalRepositoryPath),
	)

	if dialogState.webhookRelaySetUp && project.GithubWebhookSet {
		projectRows = append(projectRows, infra.DialogStatusRow("GitHub webhook", true, "Sends to the relay"))
	}

	if setupUnfinished {
		projectRows = append(projectRows, infra.DialogStatusRow("GitHub webhook", false, "Not set"))
	}

	projectBlocks := []infra.DialogBlock{infra.DialogSection("", projectRows...)}

	if setupUnfinished {
		projectBlocks = append(projectBlocks, infra.DialogText("Pull request comments do not reach the agents yet. Install the GitHub apps on this repository, then click Finish Setup."))
	} else if dialogState.projectJustAdded {
		projectBlocks = append(projectBlocks, infra.DialogText("The agents now work on the issues of this project."))
	}

	githubAppRows := []infra.DialogBlock{}
	githubAppMissing := false

	for _, agentKind := range slices.Sorted(maps.Keys(dialogState.githubAppInstallStatesByAgentKind)) {
		githubAppLabel := agentDisplayName(agentKind) + " GitHub app"

		if dialogState.githubAppInstallStatesByAgentKind[agentKind].Installed {
			githubAppRows = append(githubAppRows, infra.DialogStatusRow(githubAppLabel, true, "Installed"))
			continue
		}

		githubAppMissing = true
		githubAppRows = append(githubAppRows, infra.DialogActionRow(githubAppLabel, false, "Install…", installGithubAppActionIDPrefix+string(agentKind)))
	}

	if len(githubAppRows) > 0 {
		projectBlocks = append(projectBlocks, infra.DialogSection("GitHub apps", githubAppRows...))
	}

	if !dialogState.githubAppInstallStatesRead {
		projectBlocks = append(projectBlocks, infra.DialogNote("GitHub did not tell which apps are installed on this repository."))
	}

	if githubAppMissing && !dialogState.githubAppInstallPageOpened {
		projectBlocks = append(projectBlocks, infra.DialogNote("An agent pushes code and answers on pull requests only when its app is installed on the repository."))
	}

	if dialogState.githubAppInstallPageOpened && setupUnfinished {
		projectBlocks = append(projectBlocks, infra.DialogNote("On GitHub, add the repository to the app. Then click Finish Setup."))
	}

	if dialogState.githubAppInstallPageOpened && !setupUnfinished {
		projectBlocks = append(projectBlocks, infra.DialogNote("On GitHub, add the repository to the app. Then click Check Again."))
	}

	removeProjectRow := infra.DialogItemActionRow(infra.NoDialogSymbolEnum, "Remove this project", "Remove…", removeProjectActionID)
	removeProjectRow.ActionIsDestructive = true
	projectBlocks = append(projectBlocks, infra.DialogSection("", removeProjectRow))

	projectDialog := infra.Dialog{
		Title:              project.Name,
		Blocks:             projectBlocks,
		ConfirmButtonTitle: "Done",
	}

	if dialogState.projectJustAdded {
		projectDialog.Title = "Project added"
		projectDialog.Tone = infra.SuccessDialogToneEnum
	}

	if dialogState.githubAppInstallPageOpened {
		projectDialog.ConfirmButtonTitle = "Check Again"
	}

	if setupUnfinished {
		projectDialog.Tone = infra.WarningDialogToneEnum
		projectDialog.ConfirmButtonTitle = "Finish Setup"
	}

	return projectDialog
}

// removeProjectAfterConfirmation removes the project like "project remove", when the user confirms.
func (bridgeMenu *BridgeMenu) removeProjectAfterConfirmation(menuCtx context.Context, project *projectModel.Project) {
	if err := bridgeMenu.dialogClient.AskForConfirmation(menuCtx, infra.Dialog{
		Title: fmt.Sprintf("Remove “%s”?", project.Name),
		Tone:  infra.WarningDialogToneEnum,
		Blocks: []infra.DialogBlock{
			infra.DialogSection(
				"",
				infra.DialogItemRow(infra.CodeDialogSymbolEnum, "GitHub repository", project.GithubRepository),
				infra.DialogItemRow(infra.FolderDialogSymbolEnum, "Clone", project.LocalRepositoryPath),
			),
			infra.DialogText("Fidi stops taking the issues of this project, and forgets their agent sessions."),
			infra.DialogNote("The repository clone stays on this computer."),
		},
		ConfirmButtonTitle:   "Remove",
		ConfirmIsDestructive: true,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not removed", err)
		return
	}

	if err := bridgeMenu.projectService.DeleteProject(menuCtx, &projectServicePackage.DeleteProjectInput{
		GithubRepository: project.GithubRepository,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not removed", err)
		return
	}

	bridgeMenu.refreshProjectMenu(menuCtx)
}

// showDialogError shows failureTitle and the error in a dialog. A canceled dialog shows nothing.
func (bridgeMenu *BridgeMenu) showDialogError(menuCtx context.Context, failureTitle string, err error) {
	if errors.Is(err, infra.ErrDialogCanceled) {
		return
	}

	bridgeMenu.appLogger.Warn().Err(err).Msg(failureTitle)

	bridgeMenu.showMessage(menuCtx, infra.Dialog{
		Title:  failureTitle,
		Tone:   infra.ErrorDialogToneEnum,
		Blocks: errorDialogBlocks(err),
	})
}

// showMessage shows dialog with only its confirm button, and logs a dialog that fails.
func (bridgeMenu *BridgeMenu) showMessage(menuCtx context.Context, dialog infra.Dialog) {
	if err := bridgeMenu.dialogClient.ShowMessage(menuCtx, dialog); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// errorDialogBlocks shows the message of the error and its cause. It leaves out the general message of an internal error.
func errorDialogBlocks(err error) []infra.DialogBlock {
	var businessError *services.BusinessError
	if !errors.As(err, &businessError) || businessError.OriginalError == nil {
		return []infra.DialogBlock{infra.DialogText(sentenceCase(err.Error()))}
	}

	if businessError.Message == services.InternalErrMessage {
		return []infra.DialogBlock{infra.DialogNote("Cause: " + businessError.OriginalError.Error())}
	}

	return []infra.DialogBlock{
		infra.DialogText(sentenceCase(err.Error())),
		infra.DialogNote("Cause: " + businessError.OriginalError.Error()),
	}
}

// sentenceCase starts the text with a capital letter. Go error texts start in lowercase, and a dialog shows them as sentences.
func sentenceCase(sentenceText string) string {
	if sentenceText == "" {
		return sentenceText
	}

	return strings.ToUpper(sentenceText[:1]) + sentenceText[1:]
}
