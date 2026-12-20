package linear_webhooktest

import (
	"context"

	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
)

// FakeLinearWebhookService records each routed webhook and does no work.
type FakeLinearWebhookService struct {
	RegisteredAgentSessions []linearWebhookServicePackage.RegisterAgentSessionInput
	RoutedPrompts           []linearWebhookServicePackage.RouteAgentSessionPromptInput
	FinishedIssues          []linearWebhookServicePackage.StartUnblockedAgentRunsInput
}

func (fakeLinearWebhookService *FakeLinearWebhookService) RegisterAgentSession(ctx context.Context, input *linearWebhookServicePackage.RegisterAgentSessionInput) error {
	fakeLinearWebhookService.RegisteredAgentSessions = append(fakeLinearWebhookService.RegisteredAgentSessions, *input)

	return nil
}

func (fakeLinearWebhookService *FakeLinearWebhookService) RouteAgentSessionPrompt(ctx context.Context, input *linearWebhookServicePackage.RouteAgentSessionPromptInput) error {
	fakeLinearWebhookService.RoutedPrompts = append(fakeLinearWebhookService.RoutedPrompts, *input)

	return nil
}

func (fakeLinearWebhookService *FakeLinearWebhookService) StartUnblockedAgentRuns(ctx context.Context, input *linearWebhookServicePackage.StartUnblockedAgentRunsInput) error {
	fakeLinearWebhookService.FinishedIssues = append(fakeLinearWebhookService.FinishedIssues, *input)

	return nil
}
