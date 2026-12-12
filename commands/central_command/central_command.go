package central_command

import (
	"context"
	"errors"
	"io"

	projectCommandPackage "github.com/davidh16/coding-agent-bridge/commands/project"
	"github.com/davidh16/coding-agent-bridge/services/central_service"
)

const centralCommandUsage = `usage:
  coding-agent-bridge                  start the server
  coding-agent-bridge project <...>    add, list or remove projects`

type CentralCommand struct {
	ProjectCommand *projectCommandPackage.ProjectCommand
}

func NewCentralCommand(centralService *central_service.CentralService) *CentralCommand {
	return &CentralCommand{
		ProjectCommand: projectCommandPackage.NewProjectCommand(centralService.ProjectService),
	}
}

// RunCommand runs the command that commandArgs names. commandArgs does not hold the program name.
func (centralCommand *CentralCommand) RunCommand(ctx context.Context, commandArgs []string, output io.Writer) error {
	switch commandArgs[0] {
	case "project":
		return centralCommand.ProjectCommand.RunProjectCommand(ctx, commandArgs[1:], output)
	default:
		return errors.New(centralCommandUsage)
	}
}
