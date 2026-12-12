// Package bridge_data finds the data folder of the bridge and the default paths inside it.
package bridge_data

import (
	"fmt"
	"os"
	"path/filepath"
)

// The folder in ~/Library/Application Support that holds the data and the settings of the bridge.
const bridgeDataFolderName = "coding-agent-bridge"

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
