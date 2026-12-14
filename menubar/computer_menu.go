package menubar

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/davidh16/fidi/infra"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

// A remove action ID is the prefix and the ID of the computer.
const removeComputerActionIDPrefix = "remove-computer:"

// The computers dialog shows the time of the last connection in this layout.
const computerLastSeenLayout = "2 Jan 2006, 15:04"

// showRelayComputers shows each computer of the relay with its state and projects, and removes a computer after a confirmation.
// After a removal of another computer, it shows the list again.
func (bridgeMenu *BridgeMenu) showRelayComputers(menuCtx context.Context) {
	for {
		relayComputers, err := bridgeMenu.webhookRelayService.ListRelayComputers(menuCtx)
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "The computers were not read", err)
			return
		}

		thisComputerId := ""
		if bridgeMenu.webhookRelayClient != nil {
			thisComputerId = bridgeMenu.webhookRelayClient.ComputerId()
		}

		computerBlocks := []infra.DialogBlock{
			infra.DialogText("Each computer takes the issues whose Computer label in Linear has its name."),
		}

		for _, relayComputer := range relayComputers {
			computerBlocks = append(computerBlocks, relayComputerSection(relayComputer, relayComputer.Id == thisComputerId))
		}

		chosenActionID, err := bridgeMenu.dialogClient.ChooseAction(menuCtx, infra.Dialog{
			Title:              "Computers",
			Blocks:             computerBlocks,
			ConfirmButtonTitle: "Done",
		}, false)
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "The computers were not shown", err)
			return
		}

		removedComputerId, isRemoveAction := strings.CutPrefix(chosenActionID, removeComputerActionIDPrefix)
		if !isRemoveAction {
			return
		}

		for _, relayComputer := range relayComputers {
			if relayComputer.Id != removedComputerId {
				continue
			}

			if !bridgeMenu.removeRelayComputerAfterConfirmation(menuCtx, relayComputer, relayComputer.Id == thisComputerId) {
				return
			}
		}

		if removedComputerId == thisComputerId {
			return
		}
	}
}

// relayComputerSection shows the name, the connection and the projects of the computer, and its Remove button.
func relayComputerSection(relayComputer infra.RelayComputer, isThisComputer bool) infra.DialogBlock {
	sectionHeading := relayComputer.Name
	if isThisComputer {
		sectionHeading += " (this computer)"
	}

	connectionNote := "Last connected " + time.UnixMilli(relayComputer.LastSeenAtMs).Local().Format(computerLastSeenLayout)
	if relayComputer.Connected {
		connectionNote = "Connected"
	}

	projectRepositories := make([]string, 0, len(relayComputer.Projects))
	for _, computerProject := range relayComputer.Projects {
		projectRepositories = append(projectRepositories, computerProject.GithubRepository)
	}

	projectsText := strings.Join(projectRepositories, ", ")
	if len(projectRepositories) == 0 {
		projectsText = "None"
	}

	removeComputerRow := infra.DialogItemActionRow(infra.NoDialogSymbolEnum, "Remove this computer", "Remove…", removeComputerActionIDPrefix+relayComputer.Id)
	removeComputerRow.ActionIsDestructive = true

	return infra.DialogSection(
		sectionHeading,
		infra.DialogStatusRow("Relay", relayComputer.Connected, connectionNote),
		infra.DialogItemRow(infra.CodeDialogSymbolEnum, "Projects", projectsText),
		removeComputerRow,
	)
}

// removeRelayComputerAfterConfirmation removes the computer from the relay when the person confirms. It returns true after a removal.
func (bridgeMenu *BridgeMenu) removeRelayComputerAfterConfirmation(menuCtx context.Context, relayComputer infra.RelayComputer, isThisComputer bool) bool {
	removalBlocks := []infra.DialogBlock{
		infra.DialogText("The relay stops sending work to this computer, and refuses its connections from then on. Its label in Linear is deleted."),
		infra.DialogText("Its issues go to another computer at their next message. Work that it did not push stays on it."),
	}

	if isThisComputer {
		removalBlocks = []infra.DialogBlock{
			infra.DialogText("Fidi on this computer stops receiving work. Do this before you delete Fidi from this computer."),
			infra.DialogText("Its issues go to another computer at their next message. Work that it did not push stays on it."),
			infra.DialogNote("To join the relay again, this computer needs a new computer ID."),
		}
	}

	if err := bridgeMenu.dialogClient.AskForConfirmation(menuCtx, infra.Dialog{
		Title:                fmt.Sprintf("Remove “%s” from the relay?", relayComputer.Name),
		Tone:                 infra.WarningDialogToneEnum,
		Blocks:               removalBlocks,
		ConfirmButtonTitle:   "Remove",
		ConfirmIsDestructive: true,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The computer was not removed", err)
		return false
	}

	if err := bridgeMenu.webhookRelayService.RemoveRelayComputer(menuCtx, &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerId: relayComputer.Id,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "The computer was not removed", err)
		return false
	}

	return true
}
