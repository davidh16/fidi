package infratest

// SentIssueHandover is one handover that FakeWebhookRelayOutbox received.
type SentIssueHandover struct {
	LinearIssueUuid string
	HandoffDocument string
}

// FakeWebhookRelayOutbox passes each handover to its channel.
type FakeWebhookRelayOutbox struct {
	SentIssueHandovers chan SentIssueHandover
}

func (fakeOutbox *FakeWebhookRelayOutbox) SendIssueHandover(linearIssueUuid string, handoffDocument string) error {
	fakeOutbox.SentIssueHandovers <- SentIssueHandover{
		LinearIssueUuid: linearIssueUuid,
		HandoffDocument: handoffDocument,
	}

	return nil
}
