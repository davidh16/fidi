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

// The action IDs of the dialogs that delete the relay.
const (
	deleteRelayActionID             = "delete-relay"
	deleteRelayWorkerOnlyActionID   = "delete-relay-worker-only"
	deleteRelayWithWebhooksActionID = "delete-relay-with-webhooks-and-labels"
)

// The computers dialog shows the time of the last connection in this layout.
const computerLastSeenLayout = "2 Jan 2006, 15:04"

// showRelayComputers shows each computer of the relay with its state and projects, and removes a computer after a confirmation.
// After a removal, it shows the list again. When no computer is left, it offers to delete the relay.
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

		if len(relayComputers) == 0 {
			deleteRelayRow := infra.DialogItemActionRow(infra.NoDialogSymbolEnum, "Delete the relay from Cloudflare", "Delete…", deleteRelayActionID)
			deleteRelayRow.ActionIsDestructive = true

			computerBlocks = append(computerBlocks, infra.DialogSection("No computer uses this relay", deleteRelayRow))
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

		if chosenActionID == deleteRelayActionID {
			bridgeMenu.deleteWebhookRelayAfterChoice(menuCtx)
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

// deleteWebhookRelayAfterChoice deletes the relay, and also the GitHub webhooks and the Linear labels when the person chooses it.
// After the delete, Fidi restarts without the relay.
func (bridgeMenu *BridgeMenu) deleteWebhookRelayAfterChoice(menuCtx context.Context) {
	deleteWorkerOnlyRow := infra.DialogItemActionRow(infra.NoDialogSymbolEnum, "Delete only the relay", "Delete relay", deleteRelayWorkerOnlyActionID)
	deleteWorkerOnlyRow.ActionIsDestructive = true

	deleteEverythingRow := infra.DialogItemActionRow(
		infra.NoDialogSymbolEnum,
		"Delete the relay, the GitHub webhooks and the Linear labels",
		"Delete all",
		deleteRelayWithWebhooksActionID,
	)
	deleteEverythingRow.ActionIsDestructive = true

	chosenActionID, err := bridgeMenu.dialogClient.ChooseAction(menuCtx, infra.Dialog{
		Title: "Delete the relay?",
		Tone:  infra.WarningDialogToneEnum,
		Blocks: []infra.DialogBlock{
			infra.DialogText("Fidi deletes the relay Worker from Cloudflare. Linear and GitHub then cannot send work to any computer."),
			infra.DialogText("You can also delete the relay webhooks of the projects on this computer, and the Computer labels in Linear."),
			infra.DialogNote("Fidi does not know the projects of computers that were removed earlier. Their GitHub webhooks stay."),
			deleteWorkerOnlyRow,
			deleteEverythingRow,
		},
		ConfirmButtonTitle: "Keep the relay",
	}, false)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The relay was not deleted", err)
		return
	}

	if chosenActionID != deleteRelayWorkerOnlyActionID && chosenActionID != deleteRelayWithWebhooksActionID {
		return
	}

	deleteResult, err := bridgeMenu.webhookRelayService.DeleteWebhookRelay(menuCtx, &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: chosenActionID == deleteRelayWithWebhooksActionID,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The relay was not deleted", err)
		return
	}

	resultDialog := infra.Dialog{
		Title:              "The relay is deleted",
		Tone:               infra.SuccessDialogToneEnum,
		Blocks:             []infra.DialogBlock{infra.DialogText("Fidi restarts without the relay.")},
		ConfirmButtonTitle: "Restart",
	}

	if len(deleteResult.LeftOverItems) > 0 {
		leftOverRows := []infra.DialogBlock{}
		for _, leftOverItem := range deleteResult.LeftOverItems {
			leftOverRows = append(leftOverRows, infra.DialogStatusRow(leftOverItem.ItemDescription, false, leftOverItem.DeleteErr.Error()))
		}

		resultDialog.Tone = infra.WarningDialogToneEnum
		resultDialog.Blocks = append(
			resultDialog.Blocks,
			infra.DialogText("Fidi did not delete these items. Delete them by hand."),
			infra.DialogSection("Not deleted", leftOverRows...),
		)
	}

	bridgeMenu.showMessage(menuCtx, resultDialog)

	bridgeMenu.restartBridge()
}
