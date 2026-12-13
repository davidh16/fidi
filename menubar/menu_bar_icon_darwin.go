package menubar

import (
	_ "embed"

	"fyne.io/systray"
)

// The menu bar shows this helmet, and the number of active runs after it. It is a one-color template image.
//
//go:embed icons/menu_bar_helmet.png
var menuBarHelmetIcon []byte

// setMenuBarIcon shows the helmet as a template image, so macOS colors it to fit a light or dark menu bar.
func setMenuBarIcon() {
	systray.SetTemplateIcon(menuBarHelmetIcon, menuBarHelmetIcon)
}
