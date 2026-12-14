package infratest

import (
	"context"

	"github.com/davidh16/fidi/infra"
)

// FakeWebhookRelayComputersClient keeps the computers of the relay, and records the relay URL and secret of each request.
type FakeWebhookRelayComputersClient struct {
	RelayComputers   []infra.RelayComputer
	RequestRelayUrls []string
	RequestSecrets   []string
	LabelsDeleteErr  error
	LabelsDeleted    bool
}

func (fakeComputersClient *FakeWebhookRelayComputersClient) DeleteRelayComputerLabels(ctx context.Context, relayUrl string, relaySecret string) error {
	if fakeComputersClient.LabelsDeleteErr != nil {
		return fakeComputersClient.LabelsDeleteErr
	}

	fakeComputersClient.LabelsDeleted = true

	return nil
}

func (fakeComputersClient *FakeWebhookRelayComputersClient) ListRelayComputers(ctx context.Context, relayUrl string, relaySecret string) ([]infra.RelayComputer, error) {
	fakeComputersClient.RequestRelayUrls = append(fakeComputersClient.RequestRelayUrls, relayUrl)
	fakeComputersClient.RequestSecrets = append(fakeComputersClient.RequestSecrets, relaySecret)

	return fakeComputersClient.RelayComputers, nil
}

func (fakeComputersClient *FakeWebhookRelayComputersClient) RemoveRelayComputer(ctx context.Context, relayUrl string, relaySecret string, relayComputerUuid string) error {
	fakeComputersClient.RequestRelayUrls = append(fakeComputersClient.RequestRelayUrls, relayUrl)
	fakeComputersClient.RequestSecrets = append(fakeComputersClient.RequestSecrets, relaySecret)

	for relayComputerIndex, relayComputer := range fakeComputersClient.RelayComputers {
		if relayComputer.Uuid == relayComputerUuid {
			fakeComputersClient.RelayComputers = append(fakeComputersClient.RelayComputers[:relayComputerIndex], fakeComputersClient.RelayComputers[relayComputerIndex+1:]...)
			return nil
		}
	}

	return infra.ErrRelayComputerNotFound
}
