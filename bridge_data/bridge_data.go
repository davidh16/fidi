// Package bridge_data finds the data folder of the bridge and the default paths inside it.
package bridge_data

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

// The folder in ~/Library/Application Support that holds the data and the settings of the bridge.
const bridgeDataFolderName = "coding-agent-bridge"

const bridgeSettingsFileName = "settings.env"

// The LaunchAgent of the app sets this setting to "true".
const launchAgentSettingName = "BRIDGE_LAUNCH_AGENT"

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

// IsStartedByLaunchAgent is true when the LaunchAgent of the app started the bridge.
// The LaunchAgent starts the bridge again when it stops with an exit code other than 0.
func IsStartedByLaunchAgent() bool {
	return os.Getenv(launchAgentSettingName) == "true"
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
