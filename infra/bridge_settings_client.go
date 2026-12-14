package infra

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/davidh16/fidi/bridge_data"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

const (
	computerIdSettingName   = "FIDI_COMPUTER_ID"
	computerNameSettingName = "FIDI_COMPUTER_NAME"
)

type BridgeSettingsClientInterface interface {
	// ReadSetting returns the value that the running bridge has for settingName. An unset setting gives "".
	ReadSetting(settingName string) string
	// SaveBridgeSettings adds settingValuesByName to the settings file, and keeps its other settings.
	// The settings take effect at the next start of the bridge.
	SaveBridgeSettings(settingValuesByName map[string]string) error
	// RemoveSettingsFromDataFolderEnvFile deletes the lines of settingNames from the .env file in the data folder. It keeps the other lines and the comments.
	// A missing file is no error.
	RemoveSettingsFromDataFolderEnvFile(settingNames []string) error
	// LoadComputerIdentity returns the ID and the name of this computer.
	// At the first start, it makes a random ID and a name from the hostname, and saves them in the settings file.
	LoadComputerIdentity() (*bridge_data.ComputerIdentity, error)
	// ForgetComputerId removes the ID of this computer. LoadComputerIdentity then makes a new ID. The name stays.
	ForgetComputerId() error
	// InstalledFidiPaths returns the files and folders of Fidi on this computer that exist: the app, its menu entries, its logs and the data folder.
	// A path that a setting moves out of the data folder is not in the list.
	InstalledFidiPaths() ([]string, error)
}

// BridgeSettingsClient reads and writes the settings files of the bridge and the files of Fidi in the data folder.
type BridgeSettingsClient struct{}

func NewBridgeSettingsClient() *BridgeSettingsClient {
	return &BridgeSettingsClient{}
}

func (bridgeSettingsClient *BridgeSettingsClient) ReadSetting(settingName string) string {
	return os.Getenv(settingName)
}

func (bridgeSettingsClient *BridgeSettingsClient) SaveBridgeSettings(settingValuesByName map[string]string) error {
	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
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

func (bridgeSettingsClient *BridgeSettingsClient) RemoveSettingsFromDataFolderEnvFile(settingNames []string) error {
	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	if err != nil {
		return err
	}

	envFilePath := filepath.Join(bridgeDataFolderPath, bridge_data.EnvFileName)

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

func (bridgeSettingsClient *BridgeSettingsClient) LoadComputerIdentity() (*bridge_data.ComputerIdentity, error) {
	computerIdentity := &bridge_data.ComputerIdentity{
		ComputerId:   os.Getenv(computerIdSettingName),
		ComputerName: os.Getenv(computerNameSettingName),
	}

	if computerIdentity.ComputerId != "" && computerIdentity.ComputerName != "" {
		return computerIdentity, nil
	}

	if computerIdentity.ComputerId == "" {
		computerIdentity.ComputerId = uuid.NewString()
	}

	if computerIdentity.ComputerName == "" {
		// A hostname that cannot be read gives the fallback name.
		hostname, _ := os.Hostname()
		computerIdentity.ComputerName = bridge_data.ComputerNameFromHostname(hostname)
	}

	if err := bridgeSettingsClient.SaveBridgeSettings(map[string]string{
		computerIdSettingName:   computerIdentity.ComputerId,
		computerNameSettingName: computerIdentity.ComputerName,
	}); err != nil {
		return nil, fmt.Errorf("save the identity of this computer: %w", err)
	}

	os.Setenv(computerIdSettingName, computerIdentity.ComputerId)
	os.Setenv(computerNameSettingName, computerIdentity.ComputerName)

	return computerIdentity, nil
}

func (bridgeSettingsClient *BridgeSettingsClient) ForgetComputerId() error {
	if err := bridgeSettingsClient.SaveBridgeSettings(map[string]string{computerIdSettingName: ""}); err != nil {
		return fmt.Errorf("remove the ID of this computer: %w", err)
	}

	os.Setenv(computerIdSettingName, "")

	return nil
}

func (bridgeSettingsClient *BridgeSettingsClient) InstalledFidiPaths() ([]string, error) {
	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	if err != nil {
		return nil, err
	}

	systemFidiPaths, err := bridge_data.SystemFidiPaths()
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
