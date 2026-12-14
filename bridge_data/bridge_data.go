// Package bridge_data finds the data folder of the bridge and the default paths inside it.
package bridge_data

import (
	"cmp"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// The folder in ~/Library/Application Support on macOS, or in ~/.config on Linux, that holds the data and the settings of the bridge.
const bridgeDataFolderName = "fidi"

const bridgeSettingsFileName = "settings.env"

// EnvFileName is the name of the optional .env file in the working folder and in the data folder.
const EnvFileName = ".env"

const (
	defaultServerBindAddress = "127.0.0.1"
	defaultServerBindPort    = "8080"
)

// BridgeDataFolderPath returns ~/Library/Application Support/fidi on macOS, or ~/.config/fidi on Linux, and does not create the folder.
func BridgeDataFolderPath() (string, error) {
	userConfigPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the Application Support folder: %w", err)
	}

	return filepath.Join(userConfigPath, bridgeDataFolderName), nil
}

// PathSetting returns the setting pathSettingName, or defaultPathInDataFolder inside the data folder when the setting is empty.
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

// BridgeSettingsFilePath returns the settings file that only the bridge writes, and that loads after .env.
func BridgeSettingsFilePath() (string, error) {
	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(bridgeDataFolderPath, bridgeSettingsFileName), nil
}

// LocalServerAddress returns the host and port that the server listens on.
func LocalServerAddress() string {
	return net.JoinHostPort(
		cmp.Or(os.Getenv("SERVER_BIND_ADDRESS"), defaultServerBindAddress),
		LocalServerPort(),
	)
}

// LocalServerBaseUrl returns the address of the server for a browser on this computer.
func LocalServerBaseUrl() string {
	return "http://" + defaultServerBindAddress + ":" + LocalServerPort()
}

func LocalServerPort() string {
	return cmp.Or(os.Getenv("SERVER_BIND_PORT"), defaultServerBindPort)
}
