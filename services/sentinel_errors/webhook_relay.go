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

	WebhookRelayNotSetUpErrCategory = "WEBHOOK_RELAY_NOT_SET_UP"
	WebhookRelayNotSetUpErrMessage  = "No webhook relay is set up. Set it up first."

	RelayComputerNotFoundErrCategory = "RELAY_COMPUTER_NOT_FOUND"
	RelayComputerNotFoundErrMessage  = "The relay has no computer with this ID. Another computer may have removed it."

	RelayComputersRequestFailedErrCategory = "RELAY_COMPUTERS_REQUEST_FAILED"

	WebhookRelayHasComputersErrCategory = "WEBHOOK_RELAY_HAS_COMPUTERS"
	WebhookRelayHasComputersErrMessage  = "Computers still use the relay. Remove them first."

	InvalidWebhookRelayDeleteInputErrCategory = "INVALID_WEBHOOK_RELAY_DELETE_INPUT"
	InvalidWebhookRelayDeleteInputErrMessage  = "The webhook relay delete input does not meet the service contract."

	WebhookRelayDeleteFailedErrCategory = "WEBHOOK_RELAY_DELETE_FAILED"
)
