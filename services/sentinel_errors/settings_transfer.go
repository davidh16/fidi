package sentinel_errors

const (
	InvalidSettingsExportInputErrCategory = "INVALID_SETTINGS_EXPORT_INPUT"
	InvalidSettingsExportInputErrMessage  = "The export needs a file."

	InvalidSettingsImportInputErrCategory = "INVALID_SETTINGS_IMPORT_INPUT"
	InvalidSettingsImportInputErrMessage  = "The import needs a file and its password."

	SettingsFileUnreadableErrCategory = "SETTINGS_FILE_UNREADABLE"
	SettingsFileUnreadableErrMessage  = "Fidi cannot read this settings file. Check the password, and use a file that Fidi exported."

	SettingsTransferFailedErrCategory = "SETTINGS_TRANSFER_FAILED"
)
