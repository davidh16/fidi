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
