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
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

const (
	computerUuidSettingName = "FIDI_COMPUTER_ID"
	computerNameSettingName = "FIDI_COMPUTER_NAME"
)

// GithubWebhookSecretSettingName is the setting of the secret that signs the GitHub webhooks.
const GithubWebhookSecretSettingName = "GITHUB_WEBHOOK_SECRET"

type BridgeSettingsClientInterface interface {
	// ReadSetting returns the value that the running bridge has for settingName, or "" for an unset setting.
	ReadSetting(settingName string) string
	// SetProcessSetting gives settingName the value settingValue in the running bridge, and does not change the settings file.
	SetProcessSetting(settingName string, settingValue string) error
	// PathSetting returns the setting pathSettingName, or defaultPathInDataFolder inside the data folder when the setting is empty.
	PathSetting(pathSettingName string, defaultPathInDataFolder string) (string, error)
	// LocalServerBaseUrl returns the address of the server for a browser on this computer.
	LocalServerBaseUrl() string
	// GithubAppAgentKinds returns the agents that can have a GitHub App, in a fixed order.
	GithubAppAgentKinds() []agentSessionModel.AgentKindEnum
	GithubAppIdSettingName(agentKind agentSessionModel.AgentKindEnum) string
	// SaveBridgeSettings adds settingValuesByName to the settings file for the next start of the bridge, and keeps the other settings.
	SaveBridgeSettings(settingValuesByName map[string]string) error
	// RemoveSettingsFromDataFolderEnvFile deletes the lines of settingNames from the .env file in the data folder, and a missing file is no error.
	RemoveSettingsFromDataFolderEnvFile(settingNames []string) error
	// LoadComputerIdentity returns the ID and the name of this computer, and makes and saves them at the first start.
	LoadComputerIdentity() (*bridge_data.ComputerIdentity, error)
	// ForgetComputerUuid removes the ID of this computer, so that LoadComputerIdentity makes a new ID with the same name.
	ForgetComputerUuid() error
	// ReadGithubAppPrivateKey returns the key file of the GitHub App of agentKind, with keyFileExists false for a missing file.
	ReadGithubAppPrivateKey(agentKind agentSessionModel.AgentKindEnum) (privateKeyText string, keyFileExists bool, err error)
	// SaveGithubAppPrivateKey writes privateKeyText into the key file of the GitHub App of agentKind, readable only by the person.
	SaveGithubAppPrivateKey(agentKind agentSessionModel.AgentKindEnum, privateKeyText string) error
	// WriteSettingsTransferFile writes sealedSettings into the file at settingsFilePath with mode 600, also when the file exists.
	WriteSettingsTransferFile(settingsFilePath string, sealedSettings []byte) error
	ReadSettingsTransferFile(settingsFilePath string) ([]byte, error)
	// InstalledFidiPaths returns the existing files and folders of Fidi, but no path that a setting moves out of the data folder.
	InstalledFidiPaths() ([]string, error)
	HomeFolderPath() (string, error)
	// DeleteFidiPath deletes the file or the folder at fidiPath with all its content, and a missing path is no error.
	DeleteFidiPath(fidiPath string) error
}

// BridgeSettingsClient reads and writes the settings files of the bridge, the settings transfer files and the files of Fidi in the data folder.
type BridgeSettingsClient struct{}

func NewBridgeSettingsClient() *BridgeSettingsClient {
	return &BridgeSettingsClient{}
}

func (bridgeSettingsClient *BridgeSettingsClient) ReadSetting(settingName string) string {
	return os.Getenv(settingName)
}

func (bridgeSettingsClient *BridgeSettingsClient) SetProcessSetting(settingName string, settingValue string) error {
	return os.Setenv(settingName, settingValue)
}

func (bridgeSettingsClient *BridgeSettingsClient) PathSetting(pathSettingName string, defaultPathInDataFolder string) (string, error) {
	return bridge_data.PathSetting(pathSettingName, defaultPathInDataFolder)
}

func (bridgeSettingsClient *BridgeSettingsClient) LocalServerBaseUrl() string {
	return bridge_data.LocalServerBaseUrl()
}

func (bridgeSettingsClient *BridgeSettingsClient) GithubAppAgentKinds() []agentSessionModel.AgentKindEnum {
	return slices.Sorted(maps.Keys(bridge_data.GithubAppSettingsByAgentKind))
}

func (bridgeSettingsClient *BridgeSettingsClient) GithubAppIdSettingName(agentKind agentSessionModel.AgentKindEnum) string {
	return bridge_data.GithubAppSettingsByAgentKind[agentKind].AppIdSettingName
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
		ComputerUuid: os.Getenv(computerUuidSettingName),
		ComputerName: os.Getenv(computerNameSettingName),
	}

	if computerIdentity.ComputerUuid != "" && computerIdentity.ComputerName != "" {
		return computerIdentity, nil
	}

	if computerIdentity.ComputerUuid == "" {
		computerIdentity.ComputerUuid = uuid.NewString()
	}

	if computerIdentity.ComputerName == "" {
		// A hostname that cannot be read gives the fallback name.
		hostname, _ := os.Hostname()
		computerIdentity.ComputerName = bridge_data.ComputerNameFromHostname(hostname)
	}

	if err := bridgeSettingsClient.SaveBridgeSettings(map[string]string{
		computerUuidSettingName: computerIdentity.ComputerUuid,
		computerNameSettingName: computerIdentity.ComputerName,
	}); err != nil {
		return nil, fmt.Errorf("save the identity of this computer: %w", err)
	}

	if err := os.Setenv(computerUuidSettingName, computerIdentity.ComputerUuid); err != nil {
		return nil, fmt.Errorf("set the ID of this computer: %w", err)
	}

	if err := os.Setenv(computerNameSettingName, computerIdentity.ComputerName); err != nil {
		return nil, fmt.Errorf("set the name of this computer: %w", err)
	}

	return computerIdentity, nil
}

func (bridgeSettingsClient *BridgeSettingsClient) ForgetComputerUuid() error {
	if err := bridgeSettingsClient.SaveBridgeSettings(map[string]string{computerUuidSettingName: ""}); err != nil {
		return fmt.Errorf("remove the ID of this computer: %w", err)
	}

	if err := os.Setenv(computerUuidSettingName, ""); err != nil {
		return fmt.Errorf("clear the ID of this computer: %w", err)
	}

	return nil
}

func (bridgeSettingsClient *BridgeSettingsClient) ReadGithubAppPrivateKey(agentKind agentSessionModel.AgentKindEnum) (privateKeyText string, keyFileExists bool, err error) {
	githubAppSettings := bridge_data.GithubAppSettingsByAgentKind[agentKind]

	privateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
	if err != nil {
		return "", false, err
	}

	privateKeyBytes, err := os.ReadFile(privateKeyPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	return string(privateKeyBytes), true, nil
}

func (bridgeSettingsClient *BridgeSettingsClient) SaveGithubAppPrivateKey(agentKind agentSessionModel.AgentKindEnum, privateKeyText string) error {
	githubAppSettings := bridge_data.GithubAppSettingsByAgentKind[agentKind]

	privateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(privateKeyPath), 0o700); err != nil {
		return err
	}

	return os.WriteFile(privateKeyPath, []byte(privateKeyText), 0o600)
}

func (bridgeSettingsClient *BridgeSettingsClient) WriteSettingsTransferFile(settingsFilePath string, sealedSettings []byte) error {
	if err := os.WriteFile(settingsFilePath, sealedSettings, 0o600); err != nil {
		return err
	}

	return os.Chmod(settingsFilePath, 0o600)
}

func (bridgeSettingsClient *BridgeSettingsClient) ReadSettingsTransferFile(settingsFilePath string) ([]byte, error) {
	return os.ReadFile(settingsFilePath)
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

func (bridgeSettingsClient *BridgeSettingsClient) HomeFolderPath() (string, error) {
	return os.UserHomeDir()
}

func (bridgeSettingsClient *BridgeSettingsClient) DeleteFidiPath(fidiPath string) error {
	return os.RemoveAll(fidiPath)
}
