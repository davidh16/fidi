package uninstall

type RelayDeleteChoiceEnum string

// A choice other than KeepRelayDeleteChoiceEnum applies only when this computer is the last computer of the relay.
const (
	KeepRelayDeleteChoiceEnum                        RelayDeleteChoiceEnum = "keep"
	DeleteRelayOnlyDeleteChoiceEnum                  RelayDeleteChoiceEnum = "relay"
	DeleteRelayWithWebhooksAndLabelsDeleteChoiceEnum RelayDeleteChoiceEnum = "relay-webhooks-labels"
)

// GetUninstallStateOutput says what the uninstall of Fidi from this computer does.
type GetUninstallStateOutput struct {
	ComputerName string
	RelayIsSetUp bool
	// RelayDoesNotAnswer is true when the relay did not list its computers, and the uninstall then cannot remove this computer from the relay.
	RelayDoesNotAnswer bool
	// IsLastRelayComputer is true when no other computer uses the relay.
	IsLastRelayComputer bool
	// FidiPathsToDelete are the files and folders that DeleteFidiFiles deletes.
	FidiPathsToDelete []string
}

type LeaveWebhookRelayInput struct {
	RelayDeleteChoice RelayDeleteChoiceEnum `validate:"required,oneof=keep relay relay-webhooks-labels"`
}

// LeftOverFidiItem is an item that the uninstall did not delete, for the person to delete by hand.
type LeftOverFidiItem struct {
	ItemDescription string
	DeleteFailure   error
}
