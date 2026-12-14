package uninstall

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/davidh16/fidi/commands/bridge_process"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
)

const uninstallCommandUsage = `usage:
  fidi uninstall`

// The answers to the relay question of the command, and the choice of each.
var relayDeleteChoicesByAnswer = map[string]uninstallServicePackage.RelayDeleteChoiceEnum{
	"k": uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	"r": uninstallServicePackage.DeleteRelayOnlyDeleteChoiceEnum,
	"a": uninstallServicePackage.DeleteRelayWithWebhooksAndLabelsDeleteChoiceEnum,
}

type UninstallCommand struct {
	UninstallService  uninstallServicePackage.UninstallServiceInterface
	StopRunningBridge bridge_process.StopRunningBridge
	CommandInput      io.Reader
}

func NewUninstallCommand(uninstallService uninstallServicePackage.UninstallServiceInterface, stopRunningBridge bridge_process.StopRunningBridge, commandInput io.Reader) *UninstallCommand {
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

	uninstallState, err := uninstallCommand.UninstallService.GetUninstallState(ctx)
	if err != nil {
		return err
	}

	answerReader := bufio.NewReader(uninstallCommand.CommandInput)
	removesThisComputerFromRelay := uninstallState.RelayIsSetUp && !uninstallState.RelayDoesNotAnswer

	fmt.Fprintln(output, "Fidi stops, and deletes these files and folders:")

	for _, deletedFidiPath := range uninstallState.FidiPathsToDelete {
		fmt.Fprintln(output, "  "+deletedFidiPath)
	}

	fmt.Fprintln(output, "The work that the agents did not push is lost.")

	if removesThisComputerFromRelay {
		fmt.Fprintf(output, "Fidi also removes the computer %q from the relay.\n", uninstallState.ComputerName)
	}

	if uninstallState.RelayDoesNotAnswer {
		fmt.Fprintln(output, "The relay does not answer, so this computer stays in it. Remove it later from Setup > Computers… on another computer.")
	}

	fmt.Fprint(output, "\nType yes to uninstall Fidi: ")

	// An input that ends without a line break still gives its text, with io.EOF.
	confirmationAnswer, err := answerReader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read the confirmation: %w", err)
	}

	if strings.TrimSpace(confirmationAnswer) != "yes" {
		fmt.Fprintln(output, "Fidi was not uninstalled.")
		return nil
	}

	relayDeleteChoice := uninstallServicePackage.KeepRelayDeleteChoiceEnum

	if uninstallState.IsLastRelayComputer {
		fmt.Fprint(output, "\nNo other computer uses the relay. Keep it (k), delete it (r), or delete it with the GitHub webhooks and the Linear labels (a)? [k/r/a]: ")

		relayAnswer, err := answerReader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read the relay choice: %w", err)
		}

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

	if removesThisComputerFromRelay {
		relayLeftOverItems, err := uninstallCommand.UninstallService.LeaveWebhookRelay(ctx, &uninstallServicePackage.LeaveWebhookRelayInput{
			RelayDeleteChoice: relayDeleteChoice,
		})
		if err != nil {
			return fmt.Errorf("Fidi did not leave the relay, and was not uninstalled. Try again: %w", err)
		}

		leftOverFidiItems = append(leftOverFidiItems, relayLeftOverItems...)
	}

	leftOverFidiItems = append(leftOverFidiItems, uninstallCommand.UninstallService.DeleteFidiFiles(ctx)...)

	if len(leftOverFidiItems) > 0 {
		fmt.Fprintln(output, "\nFidi did not delete these items. Delete them by hand:")

		for _, leftOverFidiItem := range leftOverFidiItems {
			fmt.Fprintf(
				output,
				"  %s: %v\n",
				leftOverFidiItem.ItemDescription,
				leftOverFidiItem.DeleteFailure,
			)
		}
	}

	fmt.Fprintln(output, "\nFidi is uninstalled.")

	return nil
}
