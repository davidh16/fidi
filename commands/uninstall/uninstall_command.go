package uninstall

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/davidh16/fidi/bridge_data"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
)

const uninstallCommandUsage = `usage:
  fidi uninstall`

// The answers to the relay question of the command, and the choice of each.
var relayDeleteChoicesByAnswer = map[string]uninstallServicePackage.RelayDeleteChoiceEnum{
	"k": uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	"r": uninstallServicePackage.DeleteRelayOnlyDeleteChoiceEnum,
	"a": uninstallServicePackage.DeleteRelayWithWebhooksAndLabelsChoiceEnum,
}

// StopRunningBridge stops the bridge that runs on this computer, and returns when it stopped.
type StopRunningBridge func(ctx context.Context) error

type UninstallCommand struct {
	UninstallService  uninstallServicePackage.UninstallServiceInterface
	StopRunningBridge StopRunningBridge
	CommandInput      io.Reader
}

func NewUninstallCommand(uninstallService uninstallServicePackage.UninstallServiceInterface, stopRunningBridge StopRunningBridge, commandInput io.Reader) *UninstallCommand {
	return &UninstallCommand{
		UninstallService:  uninstallService,
		StopRunningBridge: stopRunningBridge,
		CommandInput:      commandInput,
	}
}

// RunUninstallCommand asks for a confirmation, stops the running bridge, removes this computer from the relay, and deletes the files of Fidi.
func (uninstallCommand *UninstallCommand) RunUninstallCommand(ctx context.Context, uninstallArgs []string, output io.Writer) error {
	if len(uninstallArgs) != 0 {
		return errors.New(uninstallCommandUsage)
	}

	computerIdentity, err := bridge_data.LoadComputerIdentity()
	if err != nil {
		return err
	}

	uninstallState, err := uninstallCommand.UninstallService.GetUninstallState(ctx, computerIdentity.ComputerId)
	if err != nil {
		return err
	}

	answerReader := bufio.NewReader(uninstallCommand.CommandInput)

	fmt.Fprintln(output, "Fidi stops, and deletes these files and folders:")

	for _, deletedFidiPath := range uninstallState.DeletedFidiPaths {
		fmt.Fprintln(output, "  "+deletedFidiPath)
	}

	fmt.Fprintln(output, "The work that the agents did not push is lost.")

	if uninstallState.RelayIsSetUp && !uninstallState.RelayDoesNotAnswer {
		fmt.Fprintf(output, "Fidi also removes the computer %q from the relay.\n", computerIdentity.ComputerName)
	}

	if uninstallState.RelayDoesNotAnswer {
		fmt.Fprintln(output, "The relay does not answer, so this computer stays in it. Remove it later from Setup > Computers… on another computer.")
	}

	fmt.Fprint(output, "\nType yes to uninstall Fidi: ")

	confirmationAnswer, _ := answerReader.ReadString('\n')
	if strings.TrimSpace(confirmationAnswer) != "yes" {
		fmt.Fprintln(output, "Fidi was not uninstalled.")
		return nil
	}

	relayDeleteChoice := uninstallServicePackage.KeepRelayDeleteChoiceEnum

	if uninstallState.IsLastRelayComputer {
		fmt.Fprint(output, "\nNo other computer uses the relay. Keep it (k), delete it (r), or delete it with the GitHub webhooks and the Linear labels (a)? [k/r/a]: ")

		relayAnswer, _ := answerReader.ReadString('\n')

		chosenRelayDeleteChoice, answerIsKnown := relayDeleteChoicesByAnswer[strings.TrimSpace(relayAnswer)]
		if !answerIsKnown {
			fmt.Fprintln(output, "Fidi was not uninstalled.")
			return nil
		}

		relayDeleteChoice = chosenRelayDeleteChoice
	}

	if err := uninstallCommand.StopRunningBridge(ctx); err != nil {
		return err
	}

	leftOverFidiItems := []uninstallServicePackage.LeftOverFidiItem{}

	if uninstallState.RelayIsSetUp && !uninstallState.RelayDoesNotAnswer {
		relayLeftOverItems, err := uninstallCommand.UninstallService.LeaveWebhookRelay(ctx, &uninstallServicePackage.LeaveWebhookRelayInput{
			ComputerId:        computerIdentity.ComputerId,
			RelayDeleteChoice: relayDeleteChoice,
		})
		if err != nil {
			return fmt.Errorf("Fidi did not leave the relay, and was not uninstalled. Try again: %w", err)
		}

		leftOverFidiItems = append(leftOverFidiItems, relayLeftOverItems...)
	}

	leftOverFidiItems = append(leftOverFidiItems, uninstallCommand.UninstallService.DeleteFidiFiles()...)

	if len(leftOverFidiItems) > 0 {
		fmt.Fprintln(output, "\nFidi did not delete these items. Delete them by hand:")

		for _, leftOverFidiItem := range leftOverFidiItems {
			fmt.Fprintf(output, "  %s: %v\n", leftOverFidiItem.ItemDescription, leftOverFidiItem.DeleteErr)
		}
	}

	fmt.Fprintln(output, "\nFidi is uninstalled.")

	return nil
}
