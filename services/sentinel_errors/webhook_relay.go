package sentinel_errors

const (
	InvalidWebhookRelayInputErrCategory = "INVALID_WEBHOOK_RELAY_INPUT"
	InvalidWebhookRelayInputErrMessage  = "The webhook relay setup needs a Cloudflare API token."

	WebhookRelayDeployFailedErrCategory = "WEBHOOK_RELAY_DEPLOY_FAILED"

	WebhookRelayStorageFailedErrCategory = "WEBHOOK_RELAY_STORAGE_FAILED"

	GithubRepositoryWebhookFailedErrCategory = "GITHUB_REPOSITORY_WEBHOOK_FAILED"

	GithubAppNotInstalledErrCategory      = "GITHUB_APP_NOT_INSTALLED"
	GithubAppNotInstalledErrMessageFormat = "The GitHub apps of the agents are not installed on %s."

	GithubAppInstallStateFailedErrCategory = "GITHUB_APP_INSTALL_STATE_FAILED"
)
