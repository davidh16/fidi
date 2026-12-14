package menubar

import (
	_ "embed"

	"fyne.io/systray"
)

// The menu bar shows this helmet as a one-color template image, and the number of active runs after it.
//
//go:embed icons/menu_bar_helmet.png
var menuBarHelmetIcon []byte

// setMenuBarIcon shows the helmet as a template image.
func setMenuBarIcon() {
	systray.SetTemplateIcon(menuBarHelmetIcon, menuBarHelmetIcon)
}
