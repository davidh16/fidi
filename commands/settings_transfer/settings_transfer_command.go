package settings_transfer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	uninstallCommandPackage "github.com/davidh16/fidi/commands/uninstall"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"

	"golang.org/x/term"
)

const settingsTransferCommandUsage = `usage:
  fidi settings export <file>   save the shared settings in a file that a password protects
  fidi settings import <file>   use the settings of an exported file on this computer`

type SettingsTransferCommand struct {
	SettingsTransferService settingsTransferServicePackage.SettingsTransferServiceInterface
	StopRunningBridge       uninstallCommandPackage.StopRunningBridge
	CommandInput            *os.File
}

// NewSettingsTransferCommand reads the password from commandInput. A terminal does not show it.
func NewSettingsTransferCommand(
	settingsTransferService settingsTransferServicePackage.SettingsTransferServiceInterface,
	stopRunningBridge uninstallCommandPackage.StopRunningBridge,
	commandInput *os.File,
) *SettingsTransferCommand {
	return &SettingsTransferCommand{
		SettingsTransferService: settingsTransferService,
		StopRunningBridge:       stopRunningBridge,
		CommandInput:            commandInput,
	}
}

// RunSettingsTransferCommand runs one settings subcommand. settingsArgs starts with the subcommand name.
func (settingsTransferCommand *SettingsTransferCommand) RunSettingsTransferCommand(ctx context.Context, settingsArgs []string, output io.Writer) error {
	if len(settingsArgs) != 2 {
		return errors.New(settingsTransferCommandUsage)
	}

	settingsFilePath := settingsArgs[1]

	switch settingsArgs[0] {
	case "export":
		exportResult, err := settingsTransferCommand.SettingsTransferService.ExportSettings(ctx, &settingsTransferServicePackage.ExportSettingsInput{
			SettingsFilePath: settingsFilePath,
		})
		if err != nil {
			return err
		}

		fmt.Fprintf(output, "The settings are in %s. The file holds all the secrets of Fidi. Copy it only to your own computers.\n", settingsFilePath)
		fmt.Fprintf(output, "The import asks for this password. Fidi does not save it:\n\n  %s\n\n", exportResult.Password)

		return nil
	case "import":
		password, err := settingsTransferCommand.readPassword(bufio.NewReader(settingsTransferCommand.CommandInput), output, "Password of the file: ")
		if err != nil {
			return err
		}

		if err := settingsTransferCommand.StopRunningBridge(ctx); err != nil {
			return err
		}

		importResult, err := settingsTransferCommand.SettingsTransferService.ImportSettings(ctx, &settingsTransferServicePackage.ImportSettingsInput{
			SettingsFilePath: settingsFilePath,
			Password:         password,
		})
		if err != nil {
			return err
		}

		fmt.Fprintf(output, "Imported settings: %s\n", strings.Join(importResult.ImportedSettingNames, ", "))

		if len(importResult.ImportedGithubAppAgentKinds) > 0 {
			fmt.Fprintf(output, "Imported GitHub app keys: %s\n", strings.Join(importResult.ImportedGithubAppAgentKinds, ", "))
		}

		if importResult.ImportedWebhookRelay {
			fmt.Fprintln(output, "Imported the webhook relay. This computer joins it with a new computer ID.")
		}

		fmt.Fprintln(output, "Start Fidi again, so it uses the settings.")

		return nil
	default:
		return errors.New(settingsTransferCommandUsage)
	}
}

// readPassword reads one line. From a terminal, it does not show the typed text.
func (settingsTransferCommand *SettingsTransferCommand) readPassword(passwordReader *bufio.Reader, output io.Writer, passwordPrompt string) (string, error) {
	fmt.Fprint(output, passwordPrompt)

	commandInputFd := int(settingsTransferCommand.CommandInput.Fd())

	if term.IsTerminal(commandInputFd) {
		passwordBytes, err := term.ReadPassword(commandInputFd)
		fmt.Fprintln(output)

		return string(passwordBytes), err
	}

	passwordLine, err := passwordReader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	return strings.TrimRight(passwordLine, "\r\n"), nil
}
