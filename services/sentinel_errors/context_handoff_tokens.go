package sentinel_errors

const (
	InvalidContextHandoffTokensErrCategory = "INVALID_CONTEXT_HANDOFF_TOKENS"
	InvalidContextHandoffTokensErrMessage  = "The context handoff limit is a number of tokens from 50000 to 1000000."

	ContextHandoffTokensStorageFailedErrCategory = "CONTEXT_HANDOFF_TOKENS_STORAGE_FAILED"
)
