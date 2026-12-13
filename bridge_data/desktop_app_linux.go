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
