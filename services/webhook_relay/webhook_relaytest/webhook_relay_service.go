package webhook_relaytest

import (
	"context"

	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
)

// FakeWebhookRelayService has a relay when RelayIsSetUp is true, and records the removes and the deletes.
type FakeWebhookRelayService struct {
	webhookRelayServicePackage.WebhookRelayServiceInterface
	RelayIsSetUp         bool
	RelayComputers       []webhookRelayServicePackage.RelayComputer
	ListComputersErr     error
	RemoveComputerErr    error
	RemovedComputerUuids []string
	WebhookRelayDeletes  []*webhookRelayServicePackage.DeleteWebhookRelayInput
}

func (fakeRelayService *FakeWebhookRelayService) GetWebhookRelayAddresses(ctx context.Context) (*webhookRelayServicePackage.WebhookRelayAddresses, error) {
	if !fakeRelayService.RelayIsSetUp {
		return nil, nil
	}

	return &webhookRelayServicePackage.WebhookRelayAddresses{
		WorkerUrl: "https://relay.example.workers.dev",
	}, nil
}

func (fakeRelayService *FakeWebhookRelayService) ListRelayComputers(ctx context.Context) ([]webhookRelayServicePackage.RelayComputer, error) {
	return fakeRelayService.RelayComputers, fakeRelayService.ListComputersErr
}

func (fakeRelayService *FakeWebhookRelayService) RemoveRelayComputer(ctx context.Context, input *webhookRelayServicePackage.RemoveRelayComputerInput) error {
	fakeRelayService.RemovedComputerUuids = append(fakeRelayService.RemovedComputerUuids, input.RelayComputerUuid)

	return fakeRelayService.RemoveComputerErr
}

func (fakeRelayService *FakeWebhookRelayService) DeleteWebhookRelay(
	ctx context.Context,
	input *webhookRelayServicePackage.DeleteWebhookRelayInput,
) (*webhookRelayServicePackage.DeleteWebhookRelayOutput, error) {
	fakeRelayService.WebhookRelayDeletes = append(fakeRelayService.WebhookRelayDeletes, input)

	return &webhookRelayServicePackage.DeleteWebhookRelayOutput{}, nil
}
