package bridge_data

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The program of an app is in <name>.app/Contents/MacOS/.
const appBundleExecutableFolder = ".app/Contents/MacOS/"

// The install script puts the app here.
const installedAppBundleRelativePath = "Applications/Fidi.app"

// BridgeLogFilePath returns ~/Library/Logs/fidi.log, where the app writes its logs.
func BridgeLogFilePath() (string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(homeFolderPath, "Library", "Logs", bridgeDataFolderName+".log"), nil
}

// RunsAsDesktopApp returns true when the bridge runs from the installed Fidi.app, and false with "go run".
func RunsAsDesktopApp() bool {
	_, runsFromAppBundle := AppBundlePath()

	return runsFromAppBundle
}

// SystemFidiPaths returns the log file, and the running app or else the installed app.
func SystemFidiPaths() ([]string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find the home folder: %w", err)
	}

	bridgeLogFilePath, err := BridgeLogFilePath()
	if err != nil {
		return nil, err
	}

	runningAppBundlePath, runsFromAppBundle := AppBundlePath()
	if !runsFromAppBundle {
		runningAppBundlePath = filepath.Join(homeFolderPath, installedAppBundleRelativePath)
	}

	return []string{runningAppBundlePath, bridgeLogFilePath}, nil
}

// AppBundlePath returns the path of the .app folder that holds the running program.
func AppBundlePath() (string, bool) {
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
