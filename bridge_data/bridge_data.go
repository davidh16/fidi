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
	"slices"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// The folder in ~/Library/Application Support on macOS, or in ~/.config on Linux, that holds the data and the settings of the bridge.
const bridgeDataFolderName = "fidi"

const bridgeSettingsFileName = "settings.env"

// EnvFileName is the name of the optional .env file in the working folder and in the data folder.
const EnvFileName = ".env"

// The login shell gets this long to print its PATH.
const loginShellTimeout = 10 * time.Second

// The text around the PATH in the output of the login shell.
const loginShellPathMarker = "<<fidi-path>>"

const (
	defaultServerBindAddress = "127.0.0.1"
	defaultServerBindPort    = "8080"
)

// BridgeDataFolderPath returns ~/Library/Application Support/fidi on macOS, or ~/.config/fidi on Linux. It does not create the folder.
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

// InstalledFidiPaths returns the files and folders of Fidi on this computer that exist: the app, its menu entries, its logs and the data folder.
// A path that a setting moves out of the data folder is not in the list.
func InstalledFidiPaths() ([]string, error) {
	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return nil, err
	}

	systemFidiPaths, err := systemFidiPaths()
	if err != nil {
		return nil, err
	}

	installedFidiPaths := []string{}

	for _, fidiPath := range append(systemFidiPaths, bridgeDataFolderPath) {
		if _, err := os.Lstat(fidiPath); err == nil {
			installedFidiPaths = append(installedFidiPaths, fidiPath)
		}
	}

	return installedFidiPaths, nil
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

	// The new file replaces the old one in one step.
	temporarySettingsFilePath := bridgeSettingsFilePath + ".new"
	if err := os.WriteFile(temporarySettingsFilePath, []byte(settingsFileText+"\n"), 0o600); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}

	if err := os.Rename(temporarySettingsFilePath, bridgeSettingsFilePath); err != nil {
		return fmt.Errorf("replace the settings file: %w", err)
	}

	return nil
}

// RemoveSettingsFromDataFolderEnvFile deletes the lines of settingNames from the .env file in the data folder. It keeps the other lines and the comments.
// A missing file is no error.
func RemoveSettingsFromDataFolderEnvFile(settingNames []string) error {
	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return err
	}

	envFilePath := filepath.Join(bridgeDataFolderPath, EnvFileName)

	envFileText, err := os.ReadFile(envFilePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("read the .env file: %w", err)
	}

	keptEnvLines := []string{}

	for _, envLine := range strings.Split(string(envFileText), "\n") {
		envLineSettingName, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(envLine), "export "), "=")

		if !slices.Contains(settingNames, strings.TrimSpace(envLineSettingName)) {
			keptEnvLines = append(keptEnvLines, envLine)
		}
	}

	return os.WriteFile(envFilePath, []byte(strings.Join(keptEnvLines, "\n")), 0o600)
}

// LoadLoginShellPath sets PATH to the PATH of the login shell of the person.
func LoadLoginShellPath(ctx context.Context) error {
	loginShellProgramPath := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	shellCtx, cancelShell := context.WithTimeout(ctx, loginShellTimeout)
	defer cancelShell()

	// The markers keep out the text that the shell files print.
	shellCommand := exec.CommandContext(shellCtx, loginShellProgramPath, "-ilc", `printf '`+loginShellPathMarker+`%s`+loginShellPathMarker+`' "$PATH"`)

	shellOutput, err := shellCommand.Output()
	if err != nil {
		return fmt.Errorf("read the PATH of %s: %w", loginShellProgramPath, err)
	}

	_, pathAndRest, startMarkerFound := strings.Cut(string(shellOutput), loginShellPathMarker)
	if !startMarkerFound {
		return fmt.Errorf("%s printed no PATH", loginShellProgramPath)
	}

	shellPathValue, _, endMarkerFound := strings.Cut(pathAndRest, loginShellPathMarker)
	if !endMarkerFound || shellPathValue == "" {
		return fmt.Errorf("%s printed no PATH", loginShellProgramPath)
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

// LocalServerBaseURL returns the address of the server for a browser on this computer.
func LocalServerBaseURL() string {
	return "http://" + defaultServerBindAddress + ":" + LocalServerPort()
}

func LocalServerPort() string {
	return cmp.Or(os.Getenv("SERVER_BIND_PORT"), defaultServerBindPort)
}
