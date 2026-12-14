package uninstall

type RelayDeleteChoiceEnum string

// A choice other than KeepRelayDeleteChoiceEnum applies only when this computer is the last computer of the relay.
const (
	KeepRelayDeleteChoiceEnum                  RelayDeleteChoiceEnum = "keep"
	DeleteRelayOnlyDeleteChoiceEnum            RelayDeleteChoiceEnum = "relay"
	DeleteRelayWithWebhooksAndLabelsChoiceEnum RelayDeleteChoiceEnum = "relay-webhooks-labels"
)

// UninstallState says what the uninstall of Fidi from this computer does.
type UninstallState struct {
	RelayIsSetUp bool
	// RelayDoesNotAnswer is true when the relay did not list its computers. The uninstall then cannot remove this computer from the relay.
	RelayDoesNotAnswer bool
	// IsLastRelayComputer is true when no other computer uses the relay.
	IsLastRelayComputer bool
	// DeletedFidiPaths are the files and folders that DeleteFidiFiles deletes.
	DeletedFidiPaths []string
}

type LeaveWebhookRelayInput struct {
	ComputerId        string                `validate:"required"`
	RelayDeleteChoice RelayDeleteChoiceEnum `validate:"required,oneof=keep relay relay-webhooks-labels"`
}

// LeftOverFidiItem is an item that the uninstall did not delete. The person deletes it by hand.
type LeftOverFidiItem struct {
	ItemDescription string
	DeleteErr       error
}
