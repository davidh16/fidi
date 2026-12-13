package sentinel_errors

const (
	InvalidIssueMoveInputErrCategory = "INVALID_ISSUE_MOVE_INPUT"
	InvalidIssueMoveInputErrMessage  = "The issue move input does not meet the service contract."

	IssueMoveStorageFailedErrCategory = "ISSUE_MOVE_STORAGE_FAILED"

	NotRelayedMessageErrCategory = "NOT_RELAYED_MESSAGE"
	NotRelayedMessageErrMessage  = "This path takes only messages of the webhook relay."
)
