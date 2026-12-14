package bridge_data

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// The desktop entry of the installed app sets this setting to "true".
const desktopAppSettingName = "FIDI_DESKTOP_APP"

// BridgeLogFilePath returns $XDG_STATE_HOME/fidi/fidi.log, or ~/.local/state/fidi/fidi.log, where the app writes its logs.
func BridgeLogFilePath() (string, error) {
	stateFolderPath := os.Getenv("XDG_STATE_HOME")

	if stateFolderPath == "" {
		homeFolderPath, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the home folder: %w", err)
		}

		stateFolderPath = filepath.Join(homeFolderPath, ".local", "state")
	}

	return filepath.Join(stateFolderPath, bridgeDataFolderName, bridgeDataFolderName+".log"), nil
}

// systemFidiPaths returns the files that scripts/install_linux_files.sh installs, the autostart entry, and the log folder.
func systemFidiPaths() ([]string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find the home folder: %w", err)
	}

	userConfigPath, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find the config folder: %w", err)
	}

	dataHomePath := os.Getenv("XDG_DATA_HOME")
	if dataHomePath == "" {
		dataHomePath = filepath.Join(homeFolderPath, ".local", "share")
	}

	bridgeLogFilePath, err := BridgeLogFilePath()
	if err != nil {
		return nil, err
	}

	return []string{
		filepath.Join(homeFolderPath, ".local", "bin", bridgeDataFolderName),
		filepath.Join(dataHomePath, "applications", bridgeDataFolderName+".desktop"),
		filepath.Join(userConfigPath, "autostart", bridgeDataFolderName+".desktop"),
		filepath.Join(dataHomePath, "icons", "hicolor", "256x256", "apps", bridgeDataFolderName+".png"),
		filepath.Join(dataHomePath, "icons", "hicolor", "scalable", "apps", bridgeDataFolderName+".svg"),
		filepath.Dir(bridgeLogFilePath),
	}, nil
}

// RunsAsDesktopApp returns true when the desktop entry of the installed app started the bridge.
func RunsAsDesktopApp() bool {
	return os.Getenv(desktopAppSettingName) == "true"
}

// StartDesktopAppAgain starts a new copy of the running program, with restartSettingName set to "true".
// The new copy runs in its own session, so it keeps running when this process ends.
func StartDesktopAppAgain(restartSettingName string) error {
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the running program: %w", err)
	}

	restartCommand := exec.Command(executablePath)
	restartCommand.Env = append(os.Environ(), restartSettingName+"=true")
	restartCommand.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := restartCommand.Start(); err != nil {
		return fmt.Errorf("start %s again: %w", executablePath, err)
	}

	return restartCommand.Process.Release()
}
