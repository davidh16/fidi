package bridge_data

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The program of an app is in <name>.app/Contents/MacOS/.
const appBundleExecutableFolder = ".app/Contents/MacOS/"

// BridgeLogFilePath returns ~/Library/Logs/fidi.log, where the app writes its logs.
func BridgeLogFilePath() (string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(homeFolderPath, "Library", "Logs", bridgeDataFolderName+".log"), nil
}

// The install script puts the app here.
const installedAppBundleRelativePath = "Applications/Fidi.app"

// systemFidiPaths returns the app and the log file. The app is the running app, or the installed app when the bridge does not run from an app.
func systemFidiPaths() ([]string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find the home folder: %w", err)
	}

	bridgeLogFilePath, err := BridgeLogFilePath()
	if err != nil {
		return nil, err
	}

	runningAppBundlePath, runsFromAppBundle := appBundlePath()
	if !runsFromAppBundle {
		runningAppBundlePath = filepath.Join(homeFolderPath, installedAppBundleRelativePath)
	}

	return []string{runningAppBundlePath, bridgeLogFilePath}, nil
}

// RunsAsDesktopApp returns true when the bridge runs from the installed Fidi.app, and false with "go run".
func RunsAsDesktopApp() bool {
	_, runsFromAppBundle := appBundlePath()

	return runsFromAppBundle
}

// StartDesktopAppAgain opens a new copy of the app, with restartSettingName set to "true".
func StartDesktopAppAgain(restartSettingName string) error {
	runningAppBundlePath, runsFromAppBundle := appBundlePath()
	if !runsFromAppBundle {
		return fmt.Errorf("the bridge does not run from an app")
	}

	// -n opens a new copy, because the old copy runs until this process ends.
	openOutput, err := exec.Command("open", "-n", "--env", restartSettingName+"=true", runningAppBundlePath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open the app again: %w: %s", err, strings.TrimSpace(string(openOutput)))
	}

	return nil
}

// appBundlePath returns the path of the .app folder that holds the running program.
func appBundlePath() (string, bool) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", false
	}

	appBundleFolderPath, _, found := strings.Cut(executablePath, appBundleExecutableFolder)
	if !found {
		return "", false
	}

	return appBundleFolderPath + ".app", true
}
