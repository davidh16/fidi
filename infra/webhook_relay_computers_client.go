package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	webhookRelayComputersPath      = "/relay/computers"
	webhookRelayComputerLabelsPath = "/relay/computer-labels"
)

const webhookRelayComputersRequestTimeout = 15 * time.Second

// ErrRelayComputerNotFound is the answer of the relay when no computer has the ID.
var ErrRelayComputerNotFound = errors.New("no computer in the webhook relay has this ID")

// RelayComputer is one computer in the registry of the relay.
type RelayComputer struct {
	Id       string            `json:"id"`
	Name     string            `json:"name"`
	Projects []ComputerProject `json:"projects"`
	// Connected is true while the bridge of the computer has a connection to the relay.
	Connected    bool  `json:"connected"`
	LastSeenAtMs int64 `json:"lastSeenAtMs"`
}

type relayComputerList struct {
	Computers []RelayComputer `json:"computers"`
}

type WebhookRelayComputersClientInterface interface {
	ListRelayComputers(ctx context.Context, relayURL string, relaySecret string) ([]RelayComputer, error)
	// RemoveRelayComputer returns ErrRelayComputerNotFound when no computer has relayComputerId.
	RemoveRelayComputer(ctx context.Context, relayURL string, relaySecret string, relayComputerId string) error
	// DeleteRelayComputerLabels deletes the label group "Computer" from Linear. The relay refuses while it has a computer.
	DeleteRelayComputerLabels(ctx context.Context, relayURL string, relaySecret string) error
}

// WebhookRelayComputersClient reads and changes the registry of the computers in the relay.
type WebhookRelayComputersClient struct {
	httpClient *http.Client
}

func NewWebhookRelayComputersClient() *WebhookRelayComputersClient {
	return &WebhookRelayComputersClient{
		httpClient: &http.Client{Timeout: webhookRelayComputersRequestTimeout},
	}
}

func (computersClient *WebhookRelayComputersClient) ListRelayComputers(ctx context.Context, relayURL string, relaySecret string) ([]RelayComputer, error) {
	listRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(relayURL, "/")+webhookRelayComputersPath, nil)
	if err != nil {
		return nil, err
	}

	listRequest.Header.Set("Authorization", "Bearer "+relaySecret)

	listResponse, err := computersClient.httpClient.Do(listRequest)
	if err != nil {
		return nil, fmt.Errorf("list the computers of the webhook relay: %w", err)
	}
	defer listResponse.Body.Close()

	if listResponse.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the webhook relay refused the computer list (status %d)", listResponse.StatusCode)
	}

	var computerList relayComputerList
	if err := json.NewDecoder(listResponse.Body).Decode(&computerList); err != nil {
		return nil, fmt.Errorf("read the computer list of the webhook relay: %w", err)
	}

	return computerList.Computers, nil
}

func (computersClient *WebhookRelayComputersClient) RemoveRelayComputer(ctx context.Context, relayURL string, relaySecret string, relayComputerId string) error {
	removeRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		strings.TrimSuffix(relayURL, "/")+webhookRelayComputersPath+"/"+relayComputerId,
		nil,
	)
	if err != nil {
		return err
	}

	removeRequest.Header.Set("Authorization", "Bearer "+relaySecret)

	removeResponse, err := computersClient.httpClient.Do(removeRequest)
	if err != nil {
		return fmt.Errorf("remove the computer from the webhook relay: %w", err)
	}
	defer removeResponse.Body.Close()

	_, _ = io.Copy(io.Discard, removeResponse.Body)

	switch removeResponse.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return ErrRelayComputerNotFound
	default:
		return fmt.Errorf("the webhook relay refused to remove the computer (status %d)", removeResponse.StatusCode)
	}
}

func (computersClient *WebhookRelayComputersClient) DeleteRelayComputerLabels(ctx context.Context, relayURL string, relaySecret string) error {
	deleteLabelsRequest, err := http.NewRequestWithContext(ctx, http.MethodDelete, strings.TrimSuffix(relayURL, "/")+webhookRelayComputerLabelsPath, nil)
	if err != nil {
		return err
	}

	deleteLabelsRequest.Header.Set("Authorization", "Bearer "+relaySecret)

	deleteLabelsResponse, err := computersClient.httpClient.Do(deleteLabelsRequest)
	if err != nil {
		return fmt.Errorf("delete the computer labels through the webhook relay: %w", err)
	}
	defer deleteLabelsResponse.Body.Close()

	refusalReason, _ := io.ReadAll(io.LimitReader(deleteLabelsResponse.Body, maxWebhookRelayRefusalBytes))

	if deleteLabelsResponse.StatusCode != http.StatusNoContent {
		return fmt.Errorf(
			"the webhook relay did not delete the computer labels (status %d): %s",
			deleteLabelsResponse.StatusCode,
			strings.TrimSpace(string(refusalReason)),
		)
	}

	return nil
}
