package menubar

import (
	"context"

	"fyne.io/systray"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
)

// addOpenAtLoginItem adds the "Open at Login" item at the current end of the menu, and answers its clicks until menuCtx ends.
// It returns a function that shows the current login item state, because the person can change it in System Settings too.
func (bridgeMenu *BridgeMenu) addOpenAtLoginItem(menuCtx context.Context) func() {
	openAtLoginItem := systray.AddMenuItemCheckbox("Open at Login", "Open Fidi when you log in to this computer.", false)

	if !bridge_data.RunsAsDesktopApp() {
		openAtLoginItem.SetTooltip("Only the installed app can open at login.")
		openAtLoginItem.Disable()

		return func() {}
	}

	showOpenAtLoginState := func() {
		if bridgeMenu.loginItemClient.GetLoginItemStatus() == infra.EnabledLoginItemStatusEnum {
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
	loginItemStatus := bridgeMenu.loginItemClient.GetLoginItemStatus()

	// macOS asks the person to allow the item in System Settings first.
	if loginItemStatus == infra.RequiresApprovalLoginItemStatusEnum {
		bridgeMenu.loginItemClient.OpenLoginItemSettings()
		return
	}

	openAtLogin := loginItemStatus != infra.EnabledLoginItemStatusEnum

	if err := bridgeMenu.loginItemClient.SetOpenAtLogin(openAtLogin); err != nil {
		go bridgeMenu.showDialogError(menuCtx, "Open at Login was not changed", err)
		return
	}

	if bridgeMenu.loginItemClient.GetLoginItemStatus() == infra.RequiresApprovalLoginItemStatusEnum {
		bridgeMenu.loginItemClient.OpenLoginItemSettings()
	}
}
