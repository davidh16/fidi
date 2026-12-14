package settings_transfer

type ExportSettingsInput struct {
	SettingsFilePath string `validate:"required"`
}

// ExportSettingsOutput holds the password that the import of the file needs, and that Fidi does not save.
type ExportSettingsOutput struct {
	Password string
}

type ImportSettingsInput struct {
	SettingsFilePath string `validate:"required"`
	Password         string `validate:"required"`
}

// ImportSettingsOutput says what the import brought to this computer.
type ImportSettingsOutput struct {
	ImportedSettingNames        []string
	ImportedGithubAppAgentKinds []string
	ImportedWebhookRelay        bool
}
