package sentinel_errors

const (
	InvalidGithubAppSetupInputErrCategory = "INVALID_GITHUB_APP_SETUP_INPUT"
	InvalidGithubAppSetupInputErrMessage  = "The GitHub App setup input does not meet the service contract."

	GithubAppAlreadySetUpErrCategory = "GITHUB_APP_ALREADY_SET_UP"
	GithubAppAlreadySetUpErrMessage  = "This agent has a GitHub App already. Remove its app ID from the settings to create a new app."

	GithubAppSetupNotFoundErrCategory = "GITHUB_APP_SETUP_NOT_FOUND"
	GithubAppSetupNotFoundErrMessage  = "No GitHub App setup waits for this answer. Start the setup again from the menu."

	GithubAppCreationFailedErrCategory = "GITHUB_APP_CREATION_FAILED"

	GithubAppSettingsStorageFailedErrCategory = "GITHUB_APP_SETTINGS_STORAGE_FAILED"
)
