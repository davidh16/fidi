package infra

import (
	"fmt"
	"os"
	"path/filepath"
)

const autostartEntryFileName = "fidi.desktop"

// LoginItemClient makes the Linux desktop open the installed desktop app at login, through a desktop entry in ~/.config/autostart.
type LoginItemClient struct{}

func NewLoginItemClient() *LoginItemClient {
	return &LoginItemClient{}
}

func (loginItemClient *LoginItemClient) GetLoginItemStatus() LoginItemStatusEnum {
	entryPath, err := autostartEntryPath()
	if err != nil {
		return UnsupportedLoginItemStatusEnum
	}

	if _, err := os.Stat(entryPath); err != nil {
		return NotRegisteredLoginItemStatusEnum
	}

	return EnabledLoginItemStatusEnum
}

func (loginItemClient *LoginItemClient) SetOpenAtLogin(openAtLogin bool) error {
	entryPath, err := autostartEntryPath()
	if err != nil {
		return err
	}

	if !openAtLogin {
		if err := os.Remove(entryPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove the autostart entry: %w", err)
		}

		return nil
	}

	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the running program: %w", err)
	}

	appIconPath, err := installedAppIconPath()
	if err != nil {
		return err
	}

	// FIDI_DESKTOP_APP makes the started program run as the desktop app, as the menu entry does.
	autostartEntryText := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Fidi
Comment=Runs coding agents on Linear issues
Exec=env FIDI_DESKTOP_APP=true %q
Icon=%s
StartupWMClass=fidi
Terminal=false
X-GNOME-Autostart-enabled=true
`, executablePath, appIconPath)

	if err := os.MkdirAll(filepath.Dir(entryPath), 0o700); err != nil {
		return fmt.Errorf("create the autostart folder: %w", err)
	}

	if err := os.WriteFile(entryPath, []byte(autostartEntryText), 0o600); err != nil {
		return fmt.Errorf("write the autostart entry: %w", err)
	}

	return nil
}

// OpenLoginItemSettings does nothing on Linux.
func (loginItemClient *LoginItemClient) OpenLoginItemSettings() {}

func autostartEntryPath() (string, error) {
	userConfigPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}

	return filepath.Join(userConfigPath, "autostart", autostartEntryFileName), nil
}

// installedAppIconPath returns the icon that scripts/install_linux_app.sh installs.
func installedAppIconPath() (string, error) {
	dataHomePath := os.Getenv("XDG_DATA_HOME")
	if dataHomePath == "" {
		userHomePath, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the home folder: %w", err)
		}

		dataHomePath = filepath.Join(userHomePath, ".local", "share")
	}

	return filepath.Join(dataHomePath, "icons", "hicolor", "256x256", "apps", "fidi.png"), nil
}
