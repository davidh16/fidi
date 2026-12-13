package menubar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"fyne.io/systray"

	"github.com/davidh16/fidi/infra"
	projectModel "github.com/davidh16/fidi/models/project"
	"github.com/davidh16/fidi/services"
	projectServicePackage "github.com/davidh16/fidi/services/project"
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
	localRepositoryPath, err := bridgeMenu.macDialogClient.ChooseFolder(menuCtx, infra.MacDialog{
		Title:              "Choose the repository clone",
		Blocks:             []infra.MacDialogBlock{infra.MacDialogText("Fidi reads the GitHub repository from its origin remote.")},
		ConfirmButtonTitle: "Choose",
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The project was not added", err)
		return
	}

	linearProjectReference, err := bridgeMenu.macDialogClient.AskForText(
		menuCtx,
		infra.MacDialog{
			Title: "Add a project",
			Blocks: []infra.MacDialogBlock{
				infra.MacDialogItemRow("folder.fill", "Repository", localRepositoryPath),
				infra.MacDialogText("Paste the URL of the Linear project. The agents work on its issues in this repository."),
			},
			ConfirmButtonTitle: "Add Project",
		},
		infra.MacDialogTextField{Placeholder: "https://linear.app/your-team/project/…"},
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

	bridgeMenu.refreshProjectMenu(menuCtx)

	addedProjectRows := []infra.MacDialogBlock{
		infra.MacDialogItemRow("list.bullet.rectangle", "Linear project", createdProject.Name),
		infra.MacDialogItemRow("chevron.left.forwardslash.chevron.right", "GitHub repository", createdProject.GithubRepository),
	}

	// The project stays when the webhook fails. "relay setup" connects every project again.
	connectedToRelay, err := bridgeMenu.webhookRelayService.ConnectGithubRepositoryToRelay(menuCtx, createdProject.GithubRepository)
	if err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to set the GitHub webhook of the added project")

		addedProjectBlocks := []infra.MacDialogBlock{
			infra.MacDialogSection("", addedProjectRows...),
			infra.MacDialogText("Pull request comments do not reach the agents yet. Fix the cause, then run “fidi relay setup”."),
		}

		bridgeMenu.showMessage(menuCtx, infra.MacDialog{
			Title:  "Project added, but the GitHub webhook was not set",
			Tone:   infra.WarningMacDialogToneEnum,
			Blocks: append(addedProjectBlocks, errorDialogBlocks(err)...),
		})

		return
	}

	if connectedToRelay {
		addedProjectRows = append(addedProjectRows, infra.MacDialogStatusRow("GitHub webhook", true, "Sends to the relay"))
	}

	bridgeMenu.showMessage(menuCtx, infra.MacDialog{
		Title: "Project added",
		Tone:  infra.SuccessMacDialogToneEnum,
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogSection("", addedProjectRows...),
			infra.MacDialogText("The agents now work on the issues of this project."),
		},
	})
}

// removeProjectAfterConfirmation removes the project like "project remove", when the user confirms.
func (bridgeMenu *BridgeMenu) removeProjectAfterConfirmation(menuCtx context.Context, project *projectModel.Project) {
	if err := bridgeMenu.macDialogClient.AskForConfirmation(menuCtx, infra.MacDialog{
		Title: fmt.Sprintf("Remove “%s”?", project.Name),
		Tone:  infra.WarningMacDialogToneEnum,
		Blocks: []infra.MacDialogBlock{
			infra.MacDialogSection(
				"",
				infra.MacDialogItemRow("chevron.left.forwardslash.chevron.right", "GitHub repository", project.GithubRepository),
				infra.MacDialogItemRow("folder.fill", "Clone", project.LocalRepositoryPath),
			),
			infra.MacDialogText("Fidi stops taking the issues of this project, and forgets their agent sessions."),
			infra.MacDialogNote("The repository clone stays on this Mac."),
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
	if errors.Is(err, infra.ErrMacDialogCanceled) {
		return
	}

	bridgeMenu.appLogger.Warn().Err(err).Msg(failureTitle)

	bridgeMenu.showMessage(menuCtx, infra.MacDialog{
		Title:  failureTitle,
		Tone:   infra.ErrorMacDialogToneEnum,
		Blocks: errorDialogBlocks(err),
	})
}

// showMessage shows dialog with only its confirm button, and logs a dialog that fails.
func (bridgeMenu *BridgeMenu) showMessage(menuCtx context.Context, dialog infra.MacDialog) {
	if err := bridgeMenu.macDialogClient.ShowMessage(menuCtx, dialog); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// errorDialogBlocks shows the text of err as a sentence, and the original error of a business error under it in small text.
func errorDialogBlocks(err error) []infra.MacDialogBlock {
	errorBlocks := []infra.MacDialogBlock{infra.MacDialogText(sentenceCase(err.Error()))}

	var businessError *services.BusinessError
	if errors.As(err, &businessError) && businessError.OriginalError != nil {
		errorBlocks = append(errorBlocks, infra.MacDialogNote("Cause: "+businessError.OriginalError.Error()))
	}

	return errorBlocks
}

// sentenceCase starts the text with a capital letter. Go error texts start in lowercase, and a dialog shows them as sentences.
func sentenceCase(sentenceText string) string {
	if sentenceText == "" {
		return sentenceText
	}

	return strings.ToUpper(sentenceText[:1]) + sentenceText[1:]
}
