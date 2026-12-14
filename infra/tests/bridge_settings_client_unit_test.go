package tests

import (
	"os"
	"testing"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveBridgeSettings_Success_WhenSettingsAreAdded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	bridgeSettingsClient := infra.NewBridgeSettingsClient()

	require.NoError(t, bridgeSettingsClient.SaveBridgeSettings(map[string]string{"GITHUB_CLAUDE_APP_ID": "1", "GITHUB_WEBHOOK_SECRET": "secret"}))
	require.NoError(t, bridgeSettingsClient.SaveBridgeSettings(map[string]string{"GITHUB_CODEX_APP_ID": "2", "GITHUB_CLAUDE_APP_ID": "3"}))

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"GITHUB_CLAUDE_APP_ID":  "3",
		"GITHUB_CODEX_APP_ID":   "2",
		"GITHUB_WEBHOOK_SECRET": "secret",
	}, savedSettingValuesByName)

	bridgeSettingsFileInfo, err := os.Stat(bridgeSettingsFilePath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), bridgeSettingsFileInfo.Mode().Perm())
}

func TestLoadComputerIdentity_Success_WhenFirstStartSavesIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("FIDI_COMPUTER_ID", "")
	t.Setenv("FIDI_COMPUTER_NAME", "")

	bridgeSettingsClient := infra.NewBridgeSettingsClient()

	firstComputerIdentity, err := bridgeSettingsClient.LoadComputerIdentity()
	require.NoError(t, err)

	secondComputerIdentity, err := bridgeSettingsClient.LoadComputerIdentity()
	require.NoError(t, err)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Len(t, firstComputerIdentity.ComputerUuid, 36)
	assert.NotEmpty(t, firstComputerIdentity.ComputerName)
	assert.Equal(t, firstComputerIdentity, secondComputerIdentity)
	assert.Equal(t, firstComputerIdentity.ComputerUuid, savedSettingValuesByName["FIDI_COMPUTER_ID"])
	assert.Equal(t, firstComputerIdentity.ComputerName, savedSettingValuesByName["FIDI_COMPUTER_NAME"])
}

func TestLoadComputerIdentity_Success_WhenIdentityIsSet(t *testing.T) {
	t.Setenv("FIDI_COMPUTER_ID", "computer-mac")
	t.Setenv("FIDI_COMPUTER_NAME", "mac")

	bridgeSettingsClient := infra.NewBridgeSettingsClient()

	computerIdentity, err := bridgeSettingsClient.LoadComputerIdentity()
	require.NoError(t, err)

	expectedComputerIdentity := &bridge_data.ComputerIdentity{
		ComputerUuid: "computer-mac",
		ComputerName: "mac",
	}

	assert.Equal(t, expectedComputerIdentity, computerIdentity)
}
