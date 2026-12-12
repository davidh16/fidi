package project

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"text/tabwriter"

	projectServicePackage "github.com/davidh16/coding-agent-bridge/services/project"
	webhookRelayServicePackage "github.com/davidh16/coding-agent-bridge/services/webhook_relay"
)

const projectCommandUsage = `usage:
  coding-agent-bridge project add --linear-project <url, slug or UUID> --github-repository <owner/name> --local-path <folder>
  coding-agent-bridge project list
  coding-agent-bridge project remove --github-repository <owner/name>`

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
		addFlags := flag.NewFlagSet("project add", flag.ContinueOnError)
		addFlags.SetOutput(output)

		linearProject := addFlags.String("linear-project", "", "the URL, slug or UUID of the Linear project")
		githubRepository := addFlags.String("github-repository", "", "the GitHub repository as owner/name")
		localRepositoryPath := addFlags.String("local-path", "", "the folder of the repository clone on this computer")

		if err := addFlags.Parse(projectArgs[1:]); err != nil {
			return err
		}

		// A Linear project URL looks like https://linear.app/<team>/project/<name>-<slugId>/overview.
		linearProjectReference := *linearProject

		linearProjectURL, err := url.Parse(linearProjectReference)
		if err == nil && linearProjectURL.Host != "" {
			_, projectPathPart, found := strings.Cut(linearProjectURL.Path, "/project/")
			if !found {
				return fmt.Errorf("the Linear URL %q is not a project URL", linearProjectReference)
			}

			projectSlug, _, _ := strings.Cut(projectPathPart, "/")
			linearProjectReference = projectSlug[strings.LastIndex(projectSlug, "-")+1:]
		}

		createdProject, err := projectCommand.ProjectService.CreateProject(ctx, &projectServicePackage.CreateProjectInput{
			LinearProjectReference: linearProjectReference,
			GithubRepository:       *githubRepository,
			LocalRepositoryPath:    *localRepositoryPath,
		})
		if err != nil {
			return err
		}

		fmt.Fprintf(output, "added project %q: %s -> %s\n", createdProject.Name, createdProject.GithubRepository, createdProject.LocalRepositoryPath)

		// The project stays when the webhook fails. "relay setup" connects every project again.
		connectedToRelay, err := projectCommand.WebhookRelayService.ConnectGithubRepositoryToRelay(ctx, createdProject.GithubRepository)
		if err != nil {
			fmt.Fprintf(output, "the GitHub webhook of %s was not set: %v\nrun \"coding-agent-bridge relay setup\" after you fix it\n", createdProject.GithubRepository, errors.Unwrap(err))
			return nil
		}

		if connectedToRelay {
			fmt.Fprintf(output, "the GitHub webhook of %s sends to the relay\n", createdProject.GithubRepository)
		}

		return nil
	case "list":
		projects, err := projectCommand.ProjectService.ListProjects(ctx)
		if err != nil {
			return err
		}

		projectTable := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
		fmt.Fprintln(projectTable, "NAME\tGITHUB REPOSITORY\tLOCAL PATH\tLINEAR PROJECT UUID")

		for _, project := range projects {
			fmt.Fprintf(projectTable, "%s\t%s\t%s\t%s\n", project.Name, project.GithubRepository, project.LocalRepositoryPath, project.LinearProjectUuid)
		}

		return projectTable.Flush()
	case "remove":
		removeFlags := flag.NewFlagSet("project remove", flag.ContinueOnError)
		removeFlags.SetOutput(output)

		githubRepository := removeFlags.String("github-repository", "", "the GitHub repository as owner/name")

		if err := removeFlags.Parse(projectArgs[1:]); err != nil {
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
	default:
		return errors.New(projectCommandUsage)
	}
}
