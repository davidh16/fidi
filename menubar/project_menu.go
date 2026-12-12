package menubar

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"fyne.io/systray"

	"github.com/davidh16/coding-agent-bridge/infra"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	"github.com/davidh16/coding-agent-bridge/services"
	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
)

// The Projects submenu shows at most this many projects.
const maxShownProjects = 20

// projectMenu is the Projects submenu. Its items show the projects of shownProjects, in the same order.
type projectMenu struct {
	projectsItem       *systray.MenuItem
	addProjectItem     *systray.MenuItem
	noProjectItem      *systray.MenuItem
	projectItems       []*systray.MenuItem
	removeProjectItems []*systray.MenuItem
	shownProjectsMutex sync.Mutex
	shownProjects      []projectModel.Project
	// openDialogMutex is held while a dialog of the submenu is open. A click while it is held does nothing.
	openDialogMutex sync.Mutex
}

// addProjectMenu adds the Projects submenu at the current end of the menu.
func addProjectMenu() *projectMenu {
	projectsItem := systray.AddMenuItem("Projects", "")
	addProjectItem := projectsItem.AddSubMenuItem("Add project…", "Link a Linear project to a repository clone on this Mac.")
	projectsItem.AddSeparator()

	noProjectItem := projectsItem.AddSubMenuItem("No projects", "")
	noProjectItem.Disable()

	newProjectMenu := &projectMenu{
		projectsItem:       projectsItem,
		addProjectItem:     addProjectItem,
		noProjectItem:      noProjectItem,
		projectItems:       make([]*systray.MenuItem, 0, maxShownProjects),
		removeProjectItems: make([]*systray.MenuItem, 0, maxShownProjects),
	}

	for range maxShownProjects {
		projectItem := projectsItem.AddSubMenuItem("", "")
		projectItem.Hide()

		removeProjectItem := projectItem.AddSubMenuItem("Remove…", "Stop taking the issues of this project. The repository clone stays.")

		newProjectMenu.projectItems = append(newProjectMenu.projectItems, projectItem)
		newProjectMenu.removeProjectItems = append(newProjectMenu.removeProjectItems, removeProjectItem)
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

	for removeProjectItemIndex, removeProjectItem := range bridgeMenu.projectMenu.removeProjectItems {
		go func() {
			for {
				select {
				case <-menuCtx.Done():
					return
				case <-removeProjectItem.ClickedCh:
				}

				bridgeMenu.projectMenu.shownProjectsMutex.Lock()
				shownProjectCount := len(bridgeMenu.projectMenu.shownProjects)

				var clickedProject projectModel.Project
				if removeProjectItemIndex < shownProjectCount {
					clickedProject = bridgeMenu.projectMenu.shownProjects[removeProjectItemIndex]
				}

				bridgeMenu.projectMenu.shownProjectsMutex.Unlock()

				if removeProjectItemIndex >= shownProjectCount || !bridgeMenu.projectMenu.openDialogMutex.TryLock() {
					continue
				}

				bridgeMenu.removeProjectAfterConfirmation(menuCtx, &clickedProject)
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

		projectItem.SetTitle(fmt.Sprintf("%s · %s", projects[projectItemIndex].Name, projects[projectItemIndex].GithubRepository))
		projectItem.SetTooltip(projects[projectItemIndex].LocalRepositoryPath)
		projectItem.Show()
	}
}

// addProjectFromDialogs asks for the repository folder and the Linear project, and adds the project like "project add".
func (bridgeMenu *BridgeMenu) addProjectFromDialogs(menuCtx context.Context) {
	localRepositoryPath, err := bridgeMenu.macDialogClient.ChooseFolder(menuCtx, "Choose the folder of the repository clone. The bridge reads the GitHub repository from its origin remote.")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added.", err)
		return
	}

	linearProjectReference, err := bridgeMenu.macDialogClient.AskForText(menuCtx, "Paste the URL of the Linear project.")
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added.", err)
		return
	}

	createdProject, err := bridgeMenu.projectService.CreateProject(menuCtx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: linearProjectReference,
		LocalRepositoryPath:    localRepositoryPath,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added.", err)
		return
	}

	bridgeMenu.refreshProjectMenu(menuCtx)

	addedProjectMessage := fmt.Sprintf("Added the project %q for %s.", createdProject.Name, createdProject.GithubRepository)

	// The project stays when the webhook fails. "relay setup" connects every project again.
	connectedToRelay, err := bridgeMenu.webhookRelayService.ConnectGithubRepositoryToRelay(menuCtx, createdProject.GithubRepository)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, addedProjectMessage+"\n\nThe GitHub webhook was not set. Run \"coding-agent-bridge relay setup\" after you fix it.", err)
		return
	}

	if connectedToRelay {
		addedProjectMessage += "\n\nThe GitHub webhook of the repository sends to the relay."
	}

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, addedProjectMessage); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// removeProjectAfterConfirmation removes the project like "project remove", when the user confirms.
func (bridgeMenu *BridgeMenu) removeProjectAfterConfirmation(menuCtx context.Context, project *projectModel.Project) {
	err := bridgeMenu.macDialogClient.AskForConfirmation(
		menuCtx,
		fmt.Sprintf("Remove the project %q for %s?\n\nThe bridge stops taking its issues and forgets their sessions. The repository clone stays.", project.Name, project.GithubRepository),
		"Remove",
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not removed.", err)
		return
	}

	err = bridgeMenu.projectService.DeleteProject(menuCtx, &projectServicePackage.DeleteProjectInput{
		GithubRepository: project.GithubRepository,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not removed.", err)
		return
	}

	bridgeMenu.refreshProjectMenu(menuCtx)
}

// showDialogError shows failureMessage and the error in a dialog. A canceled dialog shows nothing.
func (bridgeMenu *BridgeMenu) showDialogError(menuCtx context.Context, failureMessage string, err error) {
	if errors.Is(err, infra.ErrMacDialogCanceled) {
		return
	}

	bridgeMenu.appLogger.Warn().Err(err).Msg(failureMessage)

	errorText := err.Error()

	var businessError *services.BusinessError
	if errors.As(err, &businessError) && businessError.OriginalError != nil {
		errorText += "\n\nCause: " + businessError.OriginalError.Error()
	}

	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, failureMessage+"\n\n"+errorText); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}
