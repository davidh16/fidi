package central_command

import (
	"context"
	"errors"
	"io"

	projectCommandPackage "github.com/davidh16/fidi/commands/project"
	uninstallCommandPackage "github.com/davidh16/fidi/commands/uninstall"
	webhookRelayCommandPackage "github.com/davidh16/fidi/commands/webhook_relay"
	"github.com/davidh16/fidi/services/central_service"
)

const centralCommandUsage = `usage:
  fidi                  start the server
  fidi project <...>    add, list or remove projects
  fidi relay setup      put the webhook relay on Cloudflare
  fidi uninstall        delete Fidi and its data from this computer`

type CentralCommand struct {
	ProjectCommand      *projectCommandPackage.ProjectCommand
	WebhookRelayCommand *webhookRelayCommandPackage.WebhookRelayCommand
	UninstallCommand    *uninstallCommandPackage.UninstallCommand
}

// NewCentralCommand takes the terminal input for the questions of a command.
func NewCentralCommand(centralService *central_service.CentralService, stopRunningBridge uninstallCommandPackage.StopRunningBridge, commandInput io.Reader) *CentralCommand {
	return &CentralCommand{
		ProjectCommand:      projectCommandPackage.NewProjectCommand(centralService.ProjectService, centralService.WebhookRelayService),
		WebhookRelayCommand: webhookRelayCommandPackage.NewWebhookRelayCommand(centralService.WebhookRelayService),
		UninstallCommand:    uninstallCommandPackage.NewUninstallCommand(centralService.UninstallService, stopRunningBridge, commandInput),
	}
}

// RunCommand runs the command that commandArgs names. commandArgs does not hold the program name.
func (centralCommand *CentralCommand) RunCommand(ctx context.Context, commandArgs []string, output io.Writer) error {
	switch commandArgs[0] {
	case "project":
		return centralCommand.ProjectCommand.RunProjectCommand(ctx, commandArgs[1:], output)
	case "relay":
		return centralCommand.WebhookRelayCommand.RunWebhookRelayCommand(ctx, commandArgs[1:], output)
	case "uninstall":
		return centralCommand.UninstallCommand.RunUninstallCommand(ctx, commandArgs[1:], output)
	default:
		return errors.New(centralCommandUsage)
	}
}
