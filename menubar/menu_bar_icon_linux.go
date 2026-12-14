package menubar

import (
	_ "embed"

	"fyne.io/systray"
)

// The tray shows the helmet in white.
//
//go:embed icons/menu_bar_helmet_white.png
var menuBarWhiteHelmetIcon []byte

func setMenuBarIcon() {
	systray.SetIcon(menuBarWhiteHelmetIcon)
}
