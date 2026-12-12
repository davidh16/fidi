// Package bridge_data finds the data folder of the bridge and the default paths inside it.
package bridge_data

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// The folder in ~/Library/Application Support that holds the data and the settings of the bridge.
const bridgeDataFolderName = "coding-agent-bridge"

const bridgeSettingsFileName = "settings.env"

// The program of an app is in <name>.app/Contents/MacOS/.
const appBundleExecutableFolder = ".app/Contents/MacOS/"

// The login shell gets this long to print its PATH.
const loginShellTimeout = 10 * time.Second

// The text around the PATH in the output of the login shell.
const loginShellPathMarker = "<<coding-agent-bridge-path>>"

const (
	defaultServerBindAddress = "127.0.0.1"
	defaultServerBindPort    = "8080"
)

// BridgeDataFolderPath returns ~/Library/Application Support/coding-agent-bridge. It does not create the folder.
func BridgeDataFolderPath() (string, error) {
	userConfigPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the Application Support folder: %w", err)
	}

	return filepath.Join(userConfigPath, bridgeDataFolderName), nil
}

// PathSetting returns the value of the setting pathSettingName.
// An empty setting gives defaultPathInDataFolder inside the data folder of the bridge.
func PathSetting(pathSettingName string, defaultPathInDataFolder string) (string, error) {
	settingPath := os.Getenv(pathSettingName)
	if settingPath != "" {
		return settingPath, nil
	}

	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(bridgeDataFolderPath, defaultPathInDataFolder), nil
}

// BridgeSettingsFilePath returns the settings file that only the bridge writes. It is loaded after .env.
func BridgeSettingsFilePath() (string, error) {
	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(bridgeDataFolderPath, bridgeSettingsFileName), nil
}

// SaveBridgeSettings adds settingValuesByName to the settings file, and keeps its other settings.
// The settings take effect at the next start of the bridge.
func SaveBridgeSettings(settingValuesByName map[string]string) error {
	bridgeSettingsFilePath, err := BridgeSettingsFilePath()
	if err != nil {
		return err
	}

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	if errors.Is(err, os.ErrNotExist) {
		savedSettingValuesByName = map[string]string{}
	} else if err != nil {
		return fmt.Errorf("read the settings file: %w", err)
	}

	maps.Copy(savedSettingValuesByName, settingValuesByName)

	if err := os.MkdirAll(filepath.Dir(bridgeSettingsFilePath), 0o700); err != nil {
		return fmt.Errorf("create the data folder: %w", err)
	}

	settingsFileText, err := godotenv.Marshal(savedSettingValuesByName)
	if err != nil {
		return fmt.Errorf("write the settings: %w", err)
	}

	// The new file replaces the old one in one step, so a crash cannot leave half a file.
	temporarySettingsFilePath := bridgeSettingsFilePath + ".new"
	if err := os.WriteFile(temporarySettingsFilePath, []byte(settingsFileText+"\n"), 0o600); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}

	if err := os.Rename(temporarySettingsFilePath, bridgeSettingsFilePath); err != nil {
		return fmt.Errorf("replace the settings file: %w", err)
	}

	return nil
}

// BridgeLogFilePath returns ~/Library/Logs/coding-agent-bridge.log, where the app writes its logs.
func BridgeLogFilePath() (string, error) {
	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(homeFolderPath, "Library", "Logs", bridgeDataFolderName+".log"), nil
}

// AppBundlePath returns the path of the .app folder that holds the running program.
// It returns false when the bridge does not run from an app, as with "go run".
func AppBundlePath() (string, bool) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", false
	}

	appBundlePath, _, found := strings.Cut(executablePath, appBundleExecutableFolder)
	if !found {
		return "", false
	}

	return appBundlePath + ".app", true
}

// LoadLoginShellPath sets PATH to the PATH of the login shell of the person.
// macOS starts an app with a short PATH, which does not hold claude, codex, git and gh.
func LoadLoginShellPath(ctx context.Context) error {
	loginShellPath := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	shellCtx, cancelShell := context.WithTimeout(ctx, loginShellTimeout)
	defer cancelShell()

	// The interactive shell also reads .zshrc, where tools such as nvm add to PATH. The markers keep out the text that the shell files print.
	shellCommand := exec.CommandContext(shellCtx, loginShellPath, "-ilc", `printf '`+loginShellPathMarker+`%s`+loginShellPathMarker+`' "$PATH"`)

	shellOutput, err := shellCommand.Output()
	if err != nil {
		return fmt.Errorf("read the PATH of %s: %w", loginShellPath, err)
	}

	_, pathAndRest, found := strings.Cut(string(shellOutput), loginShellPathMarker)
	if !found {
		return fmt.Errorf("%s printed no PATH", loginShellPath)
	}

	shellPathValue, _, found := strings.Cut(pathAndRest, loginShellPathMarker)
	if !found || shellPathValue == "" {
		return fmt.Errorf("%s printed no PATH", loginShellPath)
	}

	return os.Setenv("PATH", shellPathValue)
}

// LocalServerAddress returns the host and port that the server listens on.
func LocalServerAddress() string {
	return net.JoinHostPort(
		cmp.Or(os.Getenv("SERVER_BIND_ADDRESS"), defaultServerBindAddress),
		LocalServerPort(),
	)
}

func LocalServerPort() string {
	return cmp.Or(os.Getenv("SERVER_BIND_PORT"), defaultServerBindPort)
}
