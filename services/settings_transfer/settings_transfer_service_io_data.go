package settings_transfer

type ExportSettingsInput struct {
	SettingsFilePath string `validate:"required"`
}

// ExportSettingsResult holds the password that the import of the file needs. Fidi does not save it.
type ExportSettingsResult struct {
	Password string
}

type ImportSettingsInput struct {
	SettingsFilePath string `validate:"required"`
	Password         string `validate:"required"`
}

// ImportSettingsResult says what the import brought to this computer.
type ImportSettingsResult struct {
	ImportedSettingNames        []string
	ImportedGithubAppAgentKinds []string
	ImportedWebhookRelay        bool
}

// settingsTransferFile is the JSON inside a sealed settings file.
type settingsTransferFile struct {
	FormatVersion                   int                      `json:"formatVersion"`
	SettingValuesByName             map[string]string        `json:"settingValuesByName"`
	GithubAppPrivateKeysByAgentKind map[string]string        `json:"githubAppPrivateKeysByAgentKind"`
	WebhookRelay                    *transferredWebhookRelay `json:"webhookRelay,omitempty"`
}

type transferredWebhookRelay struct {
	Uuid                string `json:"uuid"`
	CloudflareAccountId string `json:"cloudflareAccountId"`
	WorkerURL           string `json:"workerUrl"`
	RelaySecret         string `json:"relaySecret"`
	WorkerDeployHash    string `json:"workerDeployHash"`
}
