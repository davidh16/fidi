package webhook_relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

const webhookRelayCommandUsage = `usage:
  CLOUDFLARE_API_TOKEN=<token> fidi relay setup`

type WebhookRelayCommand struct {
	WebhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface
}

func NewWebhookRelayCommand(webhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface) *WebhookRelayCommand {
	return &WebhookRelayCommand{
		WebhookRelayService: webhookRelayService,
	}
}

// RunWebhookRelayCommand runs one relay subcommand. webhookRelayArgs starts with the subcommand name.
func (webhookRelayCommand *WebhookRelayCommand) RunWebhookRelayCommand(ctx context.Context, webhookRelayArgs []string, output io.Writer) error {
	if len(webhookRelayArgs) != 1 || webhookRelayArgs[0] != "setup" {
		return errors.New(webhookRelayCommandUsage)
	}

	cloudflareApiToken := os.Getenv("CLOUDFLARE_API_TOKEN")
	if cloudflareApiToken == "" {
		return fmt.Errorf("set CLOUDFLARE_API_TOKEN to a Cloudflare API token. Create one at:\n%s", webhookRelayServicePackage.CloudflareApiTokenPageUrl)
	}

	setUpOutput, err := webhookRelayCommand.WebhookRelayService.SetUpWebhookRelay(ctx, &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareApiToken: cloudflareApiToken,
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(output, "The webhook relay runs at %s\n\n", setUpOutput.WorkerUrl)

	for _, githubRepository := range setUpOutput.ConnectedGithubRepositories {
		fmt.Fprintf(
			output,
			"%s: its webhook sends to %s now.\n",
			githubRepository,
			setUpOutput.GithubWebhookUrl,
		)
	}

	for _, githubRepository := range slices.Sorted(maps.Keys(setUpOutput.GithubWebhookErrorsByRepository)) {
		fmt.Fprintf(
			output,
			"%s: the webhook update failed. Give a GitHub App the permission \"Webhooks: Read and write\", and run this command again. Cause: %v\n",
			githubRepository,
			setUpOutput.GithubWebhookErrorsByRepository[githubRepository],
		)
	}

	fmt.Fprintln(output, "\nIn Linear, set the webhook URL of each agent app to its address once:")

	for _, linearAgentKind := range slices.Sorted(maps.Keys(setUpOutput.LinearWebhookUrlsByAgentKind)) {
		fmt.Fprintf(
			output,
			"  %s: %s\n",
			linearAgentKind,
			setUpOutput.LinearWebhookUrlsByAgentKind[linearAgentKind],
		)
	}

	fmt.Fprintln(output, "\nStart Fidi again, so it connects to the relay.")

	return nil
}
