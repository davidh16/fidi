package menubar

import (
	_ "embed"

	"fyne.io/systray"
)

// The tray shows the app icon in color, because a Linux panel can be light or dark and has no template images.
//
//go:embed icons/fidi_app_icon.png
var fidiAppIcon []byte

func setMenuBarIcon() {
	systray.SetIcon(fidiAppIcon)
}
