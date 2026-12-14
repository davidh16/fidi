package menubar

import (
	"context"

	"github.com/davidh16/fidi/infra"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
)

// The action IDs of the relay choice of the uninstall. The confirm button gives the empty action ID, and keeps the relay.
var uninstallRelayDeleteChoicesByActionId = map[string]uninstallServicePackage.RelayDeleteChoiceEnum{
	"":                              uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	deleteRelayWorkerOnlyActionId:   uninstallServicePackage.DeleteRelayOnlyDeleteChoiceEnum,
	deleteRelayWithWebhooksActionId: uninstallServicePackage.DeleteRelayWithWebhooksAndLabelsDeleteChoiceEnum,
}

// ShowUninstallDialog asks for a confirmation, removes this computer from the relay, and then stops the bridge, which deletes the files of Fidi.
// When this computer is the last computer of the relay, it asks what happens to the relay.
func (bridgeMenu *BridgeMenu) ShowUninstallDialog(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}

	defer bridgeMenu.setupDialogMutex.Unlock()

	uninstallState, err := bridgeMenu.uninstallService.GetUninstallState(menuCtx)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "Fidi was not uninstalled", err)
		return
	}

	removesThisComputerFromRelay := uninstallState.RelayIsSetUp && !uninstallState.RelayDoesNotAnswer

	deletedPathRows := []infra.DialogBlock{}

	for _, deletedFidiPath := range uninstallState.FidiPathsToDelete {
		deletedPathRows = append(deletedPathRows, infra.DialogItemRow(infra.FolderDialogSymbolEnum, deletedFidiPath, ""))
	}

	confirmationBlocks := []infra.DialogBlock{
		infra.DialogText("Fidi stops its agent runs, and deletes its app, its settings, its secrets and its data from this computer."),
		infra.DialogText("The work that the agents did not push is lost."),
	}

	if removesThisComputerFromRelay {
		confirmationBlocks = append(confirmationBlocks, infra.DialogText("Fidi also removes this computer from the relay. Its issues go to another computer at their next message."))
	}

	if uninstallState.RelayDoesNotAnswer {
		confirmationBlocks = append(
			confirmationBlocks,
			infra.DialogNote("The relay does not answer, so this computer stays in it. Remove it later from Setup > Computers… on another computer."),
		)
	}

	confirmationBlocks = append(
		confirmationBlocks,
		infra.DialogNote("Your project repositories, the Claude and Codex logins, and the GitHub and Linear apps stay."),
		infra.DialogSection("Deleted from this computer", deletedPathRows...),
	)

	if err := bridgeMenu.dialogClient.AskForConfirmation(menuCtx, infra.Dialog{
		Title:                "Uninstall Fidi?",
		Tone:                 infra.WarningDialogToneEnum,
		Blocks:               confirmationBlocks,
		ConfirmButtonTitle:   "Uninstall",
		ConfirmIsDestructive: true,
	}); err != nil {
		bridgeMenu.showDialogError(menuCtx, "Fidi was not uninstalled", err)
		return
	}

	relayDeleteChoice := uninstallServicePackage.KeepRelayDeleteChoiceEnum

	if uninstallState.IsLastRelayComputer {
		deleteChoiceBlocks := []infra.DialogBlock{
			infra.DialogText("No other computer uses the relay. Keep it if you install Fidi again on a computer."),
		}

		chosenActionId, err := bridgeMenu.dialogClient.ChooseAction(
			menuCtx,
			infra.Dialog{
				Title:              "Delete the relay too?",
				Tone:               infra.WarningDialogToneEnum,
				Blocks:             append(deleteChoiceBlocks, relayDeleteChoiceBlocks()...),
				ConfirmButtonTitle: "Keep the relay",
			},
			true,
		)
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "Fidi was not uninstalled", err)
			return
		}

		chosenRelayDeleteChoice, actionIsRelayChoice := uninstallRelayDeleteChoicesByActionId[chosenActionId]
		if !actionIsRelayChoice {
			return
		}

		relayDeleteChoice = chosenRelayDeleteChoice
	}

	if removesThisComputerFromRelay {
		leftOverFidiItems, err := bridgeMenu.uninstallService.LeaveWebhookRelay(menuCtx, &uninstallServicePackage.LeaveWebhookRelayInput{
			RelayDeleteChoice: relayDeleteChoice,
		})
		if err != nil {
			bridgeMenu.showDialogError(menuCtx, "Fidi did not leave the relay, and was not uninstalled", err)
			return
		}

		if len(leftOverFidiItems) > 0 {
			leftOverRows := []infra.DialogBlock{}

			for _, leftOverFidiItem := range leftOverFidiItems {
				leftOverRows = append(leftOverRows, infra.DialogStatusRow(leftOverFidiItem.ItemDescription, false, leftOverFidiItem.DeleteFailure.Error()))
			}

			bridgeMenu.showMessage(menuCtx, infra.Dialog{
				Title: "Some items were not deleted",
				Tone:  infra.WarningDialogToneEnum,
				Blocks: []infra.DialogBlock{
					infra.DialogText("Delete these items by hand. Fidi now deletes itself from this computer."),
					infra.DialogSection("Not deleted", leftOverRows...),
				},
				ConfirmButtonTitle: "Continue",
			})
		}
	}

	bridgeMenu.appLogger.Info().Str("relay_delete_choice", string(relayDeleteChoice)).Msg("Fidi uninstalls itself")
	bridgeMenu.uninstallBridge()
}
