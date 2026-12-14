package infra

import (
	"encoding/json"
	"errors"
)

// The outbox keeps at most this many messages while the bridge has no connection to the relay.
const maxWebhookRelayOutboxMessages = 64

type WebhookRelayOutboxInterface interface {
	// SendIssueHandover tells the relay that this computer stopped the work on the issue, and gives the handoff for the new computer.
	SendIssueHandover(linearIssueUuid string, handoffDocument string) error
}

// WebhookRelayOutbox keeps the messages for the relay until the relay client sends them.
type WebhookRelayOutbox struct {
	waitingMessages chan []byte
}

func NewWebhookRelayOutbox() *WebhookRelayOutbox {
	return &WebhookRelayOutbox{
		waitingMessages: make(chan []byte, maxWebhookRelayOutboxMessages),
	}
}

func (webhookRelayOutbox *WebhookRelayOutbox) SendIssueHandover(linearIssueUuid string, handoffDocument string) error {
	handoverMessage, err := json.Marshal(issueHandoverMessage{
		Type:            "handover",
		IssueUuid:       linearIssueUuid,
		HandoffDocument: handoffDocument,
	})
	if err != nil {
		return err
	}

	if !webhookRelayOutbox.addWaitingMessage(handoverMessage) {
		return errors.New("the outbox of the webhook relay is full")
	}

	return nil
}

// addWaitingMessage returns false when the outbox is full.
func (webhookRelayOutbox *WebhookRelayOutbox) addWaitingMessage(relayMessage []byte) bool {
	select {
	case webhookRelayOutbox.waitingMessages <- relayMessage:
		return true
	default:
		return false
	}
}

type issueHandoverMessage struct {
	Type            string `json:"type"`
	IssueUuid       string `json:"issueUuid"`
	HandoffDocument string `json:"handoffDocument"`
}
