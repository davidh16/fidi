package central_command

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/davidh16/fidi/commands/bridge_process"
	projectCommandPackage "github.com/davidh16/fidi/commands/project"
	settingsTransferCommandPackage "github.com/davidh16/fidi/commands/settings_transfer"
	uninstallCommandPackage "github.com/davidh16/fidi/commands/uninstall"
	webhookRelayCommandPackage "github.com/davidh16/fidi/commands/webhook_relay"
	"github.com/davidh16/fidi/services/central_service"
)

const centralCommandUsage = `usage:
  fidi                  start the server
  fidi project <...>    add, list or remove projects
  fidi relay setup      put the webhook relay on Cloudflare
  fidi settings <...>   export or import the shared settings
  fidi uninstall        delete Fidi and its data from this computer`

type CentralCommand struct {
	ProjectCommand          *projectCommandPackage.ProjectCommand
	WebhookRelayCommand     *webhookRelayCommandPackage.WebhookRelayCommand
	UninstallCommand        *uninstallCommandPackage.UninstallCommand
	SettingsTransferCommand *settingsTransferCommandPackage.SettingsTransferCommand
}

// NewCentralCommand takes the terminal input for the questions of a command.
func NewCentralCommand(centralService *central_service.CentralService, stopRunningBridge bridge_process.StopRunningBridge, commandInput *os.File) *CentralCommand {
	return &CentralCommand{
		ProjectCommand: projectCommandPackage.NewProjectCommand(
			centralService.ProjectService,
			centralService.WebhookRelayService,
		),
		WebhookRelayCommand: webhookRelayCommandPackage.NewWebhookRelayCommand(
			centralService.WebhookRelayService,
		),
		UninstallCommand: uninstallCommandPackage.NewUninstallCommand(
			centralService.UninstallService,
			stopRunningBridge,
			commandInput,
		),
		SettingsTransferCommand: settingsTransferCommandPackage.NewSettingsTransferCommand(
			centralService.SettingsTransferService,
			stopRunningBridge,
			commandInput,
		),
	}
}

// RunCommand runs the command that commandArgs names. commandArgs does not hold the program name.
func (centralCommand *CentralCommand) RunCommand(ctx context.Context, commandArgs []string, output io.Writer) error {
	switch commandArgs[0] {
	case "project":
		return centralCommand.ProjectCommand.RunProjectCommand(ctx, commandArgs[1:], output)
	case "relay":
		return centralCommand.WebhookRelayCommand.RunWebhookRelayCommand(ctx, commandArgs[1:], output)
	case "settings":
		return centralCommand.SettingsTransferCommand.RunSettingsTransferCommand(ctx, commandArgs[1:], output)
	case "uninstall":
		return centralCommand.UninstallCommand.RunUninstallCommand(ctx, commandArgs[1:], output)
	default:
		return errors.New(centralCommandUsage)
	}
}
