package sentinel_errors

const (
	InvalidWebhookSignatureErrCategory = "INVALID_WEBHOOK_SIGNATURE"
	InvalidWebhookSignatureErrMessage  = "The webhook signature is missing or does not match the request body."

	ExpiredWebhookErrCategory = "EXPIRED_WEBHOOK"
	ExpiredWebhookErrMessage  = "The webhook timestamp is outside the accepted time window."

	UnknownLinearAgentErrCategory = "UNKNOWN_LINEAR_AGENT"
	UnknownLinearAgentErrMessage  = "No Linear agent app is configured for this path."

	InvalidWebhookInputErrCategory = "INVALID_WEBHOOK_INPUT"
	InvalidWebhookInputErrMessage  = "The webhook input does not meet the service contract."

	DuplicateWebhookRecordErrCategory = "DUPLICATE_WEBHOOK_RECORD"
	DuplicateWebhookRecordErrMessage  = "The webhook describes a record that the bridge already stored."

	LinearIssueLookupFailedErrCategory = "LINEAR_ISSUE_LOOKUP_FAILED"

	WebhookStorageFailedErrCategory = "WEBHOOK_STORAGE_FAILED"

	MergedPullRequestFinishFailedErrCategory = "MERGED_PULL_REQUEST_FINISH_FAILED"
)
