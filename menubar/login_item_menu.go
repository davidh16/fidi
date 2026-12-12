package menubar

import (
	"context"

	"fyne.io/systray"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	"github.com/davidh16/coding-agent-bridge/infra"
)

// addOpenAtLoginItem adds the "Open at Login" item at the current end of the menu, and answers its clicks until menuCtx ends.
// It returns a function that shows the current login item state, because the person can change it in System Settings too.
func (bridgeMenu *BridgeMenu) addOpenAtLoginItem(menuCtx context.Context) func() {
	openAtLoginItem := systray.AddMenuItemCheckbox("Open at Login", "Open the bridge when you log in to this Mac.", false)

	if _, runsFromAppBundle := bridge_data.AppBundlePath(); !runsFromAppBundle {
		openAtLoginItem.SetTooltip("Only the installed app can open at login.")
		openAtLoginItem.Disable()

		return func() {}
	}

	showOpenAtLoginState := func() {
		if bridgeMenu.macLoginItemClient.GetLoginItemStatus() == infra.EnabledMacLoginItemStatusEnum {
			openAtLoginItem.Check()
		} else {
			openAtLoginItem.Uncheck()
		}
	}

	showOpenAtLoginState()

	go func() {
		for {
			select {
			case <-menuCtx.Done():
				return
			case <-openAtLoginItem.ClickedCh:
			}

			bridgeMenu.switchOpenAtLogin(menuCtx)
			showOpenAtLoginState()
		}
	}()

	return showOpenAtLoginState
}

// switchOpenAtLogin turns the login item off when it is on, and on when it is off.
func (bridgeMenu *BridgeMenu) switchOpenAtLogin(menuCtx context.Context) {
	loginItemStatus := bridgeMenu.macLoginItemClient.GetLoginItemStatus()

	// macOS asks the person to allow the item in System Settings first.
	if loginItemStatus == infra.RequiresApprovalMacLoginItemStatusEnum {
		bridgeMenu.macLoginItemClient.OpenLoginItemSettings()
		return
	}

	openAtLogin := loginItemStatus != infra.EnabledMacLoginItemStatusEnum

	if err := bridgeMenu.macLoginItemClient.SetOpenAtLogin(openAtLogin); err != nil {
		go bridgeMenu.showDialogError(menuCtx, "Open at Login was not changed.", err)
		return
	}

	if bridgeMenu.macLoginItemClient.GetLoginItemStatus() == infra.RequiresApprovalMacLoginItemStatusEnum {
		bridgeMenu.macLoginItemClient.OpenLoginItemSettings()
	}
}
