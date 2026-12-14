package project

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"text/tabwriter"

	"github.com/davidh16/fidi/services"
	projectServicePackage "github.com/davidh16/fidi/services/project"
	"github.com/davidh16/fidi/services/sentinel_errors"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

const projectCommandUsage = `usage:
  fidi project add --linear-project <url, slug or UUID> --local-path <folder> [--github-repository <owner/name>]
  fidi project list
  fidi project connect --github-repository <owner/name>
  fidi project remove --github-repository <owner/name>`

var errGithubWebhookNotSet = errors.New("the GitHub webhook was not set")

type ProjectCommand struct {
	ProjectService      projectServicePackage.ProjectServiceInterface
	WebhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface
}

func NewProjectCommand(projectService projectServicePackage.ProjectServiceInterface, webhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface) *ProjectCommand {
	return &ProjectCommand{
		ProjectService:      projectService,
		WebhookRelayService: webhookRelayService,
	}
}

// RunProjectCommand runs one project subcommand. projectArgs starts with the subcommand name.
func (projectCommand *ProjectCommand) RunProjectCommand(ctx context.Context, projectArgs []string, output io.Writer) error {
	if len(projectArgs) == 0 {
		return errors.New(projectCommandUsage)
	}

	switch projectArgs[0] {
	case "add":
		return projectCommand.addProject(ctx, projectArgs[1:], output)
	case "connect":
		return projectCommand.connectProject(ctx, projectArgs[1:], output)
	case "list":
		return projectCommand.listProjects(ctx, output)
	case "remove":
		return projectCommand.removeProject(ctx, projectArgs[1:], output)
	default:
		return errors.New(projectCommandUsage)
	}
}

func (projectCommand *ProjectCommand) addProject(ctx context.Context, addArgs []string, output io.Writer) error {
	addFlags := flag.NewFlagSet("project add", flag.ContinueOnError)
	addFlags.SetOutput(output)

	linearProjectReference := addFlags.String("linear-project", "", "the URL, slug or UUID of the Linear project")
	githubRepository := addFlags.String("github-repository", "", "the GitHub repository as owner/name; empty reads the origin remote of --local-path")
	localRepositoryPath := addFlags.String("local-path", "", "the folder of the repository clone on this computer")

	if err := addFlags.Parse(addArgs); err != nil {
		return err
	}

	createdProject, err := projectCommand.ProjectService.CreateProject(ctx, &projectServicePackage.CreateProjectInput{
		LinearProjectReference: *linearProjectReference,
		GithubRepository:       *githubRepository,
		LocalRepositoryPath:    *localRepositoryPath,
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(
		output,
		"added project %q: %s -> %s\n",
		createdProject.Name,
		createdProject.GithubRepository,
		createdProject.LocalRepositoryPath,
	)

	// The project stays when the webhook fails, and "project connect" sets the webhook later.
	_ = projectCommand.connectGithubRepositoryToRelay(ctx, createdProject.GithubRepository, output)

	return nil
}

func (projectCommand *ProjectCommand) connectProject(ctx context.Context, connectArgs []string, output io.Writer) error {
	connectFlags := flag.NewFlagSet("project connect", flag.ContinueOnError)
	connectFlags.SetOutput(output)

	githubRepository := connectFlags.String("github-repository", "", "the GitHub repository of the project as owner/name")

	if err := connectFlags.Parse(connectArgs); err != nil {
		return err
	}

	var businessError *services.BusinessError

	err := projectCommand.connectGithubRepositoryToRelay(ctx, *githubRepository, output)
	if errors.As(err, &businessError) && businessError.ErrorCategory == sentinel_errors.ProjectNotFoundErrCategory {
		return err
	}

	// The output shows the cause, and the error only makes the command fail.
	if err != nil {
		return errGithubWebhookNotSet
	}

	return nil
}

func (projectCommand *ProjectCommand) listProjects(ctx context.Context, output io.Writer) error {
	projects, err := projectCommand.ProjectService.ListProjects(ctx)
	if err != nil {
		return err
	}

	projectTable := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	fmt.Fprintln(projectTable, "NAME\tGITHUB REPOSITORY\tGITHUB WEBHOOK\tLOCAL PATH\tLINEAR PROJECT UUID")

	for _, project := range projects {
		githubWebhookState := "not set"

		if project.GithubWebhookSet {
			githubWebhookState = "set"
		}

		fmt.Fprintf(
			projectTable,
			"%s\t%s\t%s\t%s\t%s\n",
			project.Name,
			project.GithubRepository,
			githubWebhookState,
			project.LocalRepositoryPath,
			project.LinearProjectUuid,
		)
	}

	return projectTable.Flush()
}

func (projectCommand *ProjectCommand) removeProject(ctx context.Context, removeArgs []string, output io.Writer) error {
	removeFlags := flag.NewFlagSet("project remove", flag.ContinueOnError)
	removeFlags.SetOutput(output)

	githubRepository := removeFlags.String("github-repository", "", "the GitHub repository as owner/name")

	if err := removeFlags.Parse(removeArgs); err != nil {
		return err
	}

	err := projectCommand.ProjectService.DeleteProject(ctx, &projectServicePackage.DeleteProjectInput{
		GithubRepository: *githubRepository,
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(output, "removed project of %s\n", *githubRepository)

	return nil
}

// connectGithubRepositoryToRelay sets the webhook of the project of githubRepository, prints the result, and returns the error.
func (projectCommand *ProjectCommand) connectGithubRepositoryToRelay(ctx context.Context, githubRepository string, output io.Writer) error {
	var businessError *services.BusinessError

	connectedToRelay, err := projectCommand.WebhookRelayService.ConnectGithubRepositoryToRelay(ctx, &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: githubRepository,
	})
	if errors.As(err, &businessError) && businessError.ErrorCategory == sentinel_errors.ProjectNotFoundErrCategory {
		return err
	}

	if errors.As(err, &businessError) && businessError.ErrorCategory == sentinel_errors.GithubAppNotInstalledErrCategory {
		fmt.Fprintf(output, "the GitHub webhook of %s was not set, because the GitHub apps of the agents are not installed on it\n", githubRepository)
		projectCommand.printGithubAppInstallStates(ctx, githubRepository, output)
		fmt.Fprintf(
			output,
			"add %s to the missing apps, then run \"fidi project connect --github-repository %s\"\n",
			githubRepository,
			githubRepository,
		)

		return err
	}

	if err != nil {
		fmt.Fprintf(
			output,
			"the GitHub webhook of %s was not set: %v\n",
			githubRepository,
			errors.Unwrap(err),
		)
		fmt.Fprintf(output, "after you fix it, run \"fidi project connect --github-repository %s\"\n", githubRepository)

		return err
	}

	if connectedToRelay {
		fmt.Fprintf(output, "the GitHub webhook of %s sends to the relay\n", githubRepository)
	}

	fmt.Fprintf(output, "the GitHub apps of the agents on %s:\n", githubRepository)
	projectCommand.printGithubAppInstallStates(ctx, githubRepository, output)

	return nil
}

// printGithubAppInstallStates prints for the GitHub App of each agent whether it is installed on githubRepository, or its install page.
func (projectCommand *ProjectCommand) printGithubAppInstallStates(ctx context.Context, githubRepository string, output io.Writer) {
	githubAppInstallStatesByAgentKind, err := projectCommand.WebhookRelayService.GetGithubAppInstallStates(ctx, &webhookRelayServicePackage.GetGithubAppInstallStatesInput{
		GithubRepository: githubRepository,
	})
	if err != nil {
		fmt.Fprintf(output, "the install states of the GitHub apps were not read: %v\n", errors.Unwrap(err))
		return
	}

	for _, agentKind := range slices.Sorted(maps.Keys(githubAppInstallStatesByAgentKind)) {
		githubAppInstallState := githubAppInstallStatesByAgentKind[agentKind]
		if githubAppInstallState.Installed {
			fmt.Fprintf(output, "  %s: installed\n", agentKind)
			continue
		}

		fmt.Fprintf(
			output,
			"  %s: not installed, install it at %s\n",
			agentKind,
			githubAppInstallState.InstallPageUrl,
		)
	}
}
