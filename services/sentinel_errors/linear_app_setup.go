package sentinel_errors

const (
	InvalidLinearAppSetupInputErrCategory = "INVALID_LINEAR_APP_SETUP_INPUT"
	InvalidLinearAppSetupInputErrMessage  = "The Linear app setup needs the agent, the client ID, the client secret and the webhook signing secret."

	LinearAppAlreadySetUpErrCategory = "LINEAR_APP_ALREADY_SET_UP"
	LinearAppAlreadySetUpErrMessage  = "This agent has a Linear app already. Remove its client ID from the settings to set up a new app."

	LinearAppCredentialsRefusedErrCategory = "LINEAR_APP_CREDENTIALS_REFUSED"
	LinearAppCredentialsRefusedErrMessage  = "Linear refused the client ID and secret. Check them, and check that client credentials are turned on in the app."

	LinearAppSettingsStorageFailedErrCategory = "LINEAR_APP_SETTINGS_STORAGE_FAILED"
)
