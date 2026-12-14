package menubar

import (
	"context"
	"fmt"

	"github.com/davidh16/fidi/infra"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"
)

const suggestedSettingsFileName = "fidi-settings.fidi"

// exportSettings asks for a file and a password, and saves the shared settings in that file.
func (bridgeMenu *BridgeMenu) exportSettings(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}

	defer bridgeMenu.setupDialogMutex.Unlock()

	settingsFilePath, err := bridgeMenu.dialogClient.ChooseFileToSave(
		menuCtx,
		infra.Dialog{
			Title:              "Export settings",
			Blocks:             []infra.DialogBlock{infra.DialogText("Choose where Fidi saves the settings file.")},
			ConfirmButtonTitle: "Export",
		},
		suggestedSettingsFileName,
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The settings were not exported", err)
		return
	}

	exportOutput, err := bridgeMenu.settingsTransferService.ExportSettings(menuCtx, &settingsTransferServicePackage.ExportSettingsInput{
		SettingsFilePath: settingsFilePath,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The settings were not exported", err)
		return
	}

	bridgeMenu.showMessage(menuCtx, infra.Dialog{
		Title: "Settings exported",
		Tone:  infra.SuccessDialogToneEnum,
		Blocks: []infra.DialogBlock{
			infra.DialogItemRow(infra.FolderDialogSymbolEnum, "File", settingsFilePath),
			infra.DialogText("The import asks for this password. Fidi does not save it, so copy it now."),
			infra.DialogCopyRow(exportOutput.Password, exportOutput.Password),
			infra.DialogText("On another computer, choose Setup > Import settings…, then the file, and paste the password."),
			infra.DialogNote("The file holds all the secrets of Fidi. Copy it only to your own computers, and send the password by another way."),
		},
	})
}

// importSettings asks for a settings file and its password, imports the settings, and restarts the bridge after a success.
func (bridgeMenu *BridgeMenu) importSettings(menuCtx context.Context) {
	if !bridgeMenu.setupDialogMutex.TryLock() {
		return
	}

	defer bridgeMenu.setupDialogMutex.Unlock()

	settingsFilePath, err := bridgeMenu.dialogClient.ChooseFileToOpen(menuCtx, infra.Dialog{
		Title:              "Import settings",
		Blocks:             []infra.DialogBlock{infra.DialogText("Choose a settings file that Fidi exported.")},
		ConfirmButtonTitle: "Choose",
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The settings were not imported", err)
		return
	}

	settingsFilePassword, err := bridgeMenu.dialogClient.AskForSecretText(
		menuCtx,
		infra.Dialog{
			Title: "Type the password of the file",
			Blocks: []infra.DialogBlock{
				infra.DialogText("The import replaces the Linear apps, the GitHub apps and the relay of this computer."),
				infra.DialogNote("This computer joins the relay with a new computer ID. Your projects stay."),
			},
			ConfirmButtonTitle: "Import",
		},
		infra.DialogTextField{
			Placeholder: "Password",
		},
	)
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The settings were not imported", err)
		return
	}

	importOutput, err := bridgeMenu.settingsTransferService.ImportSettings(menuCtx, &settingsTransferServicePackage.ImportSettingsInput{
		SettingsFilePath: settingsFilePath,
		Password:         settingsFilePassword,
	})
	if err != nil {
		bridgeMenu.showDialogError(menuCtx, "The settings were not imported", err)
		return
	}

	importedItemRows := []infra.DialogBlock{
		infra.DialogItemRow(infra.AppDialogSymbolEnum, "Settings", fmt.Sprint(len(importOutput.ImportedSettingNames))),
		infra.DialogItemRow(infra.AppDialogSymbolEnum, "GitHub app keys", fmt.Sprint(len(importOutput.ImportedGithubAppAgentKinds))),
	}

	if importOutput.ImportedWebhookRelay {
		importedItemRows = append(importedItemRows, infra.DialogItemRow(infra.AppDialogSymbolEnum, "Webhook relay", "yes"))
	}

	bridgeMenu.showMessage(menuCtx, infra.Dialog{
		Title: "Settings imported",
		Tone:  infra.SuccessDialogToneEnum,
		Blocks: []infra.DialogBlock{
			infra.DialogSection("", importedItemRows...),
			infra.DialogNote(bridgeMenu.bridgeRestartMessage()),
		},
	})

	bridgeMenu.restartBridge()
}
