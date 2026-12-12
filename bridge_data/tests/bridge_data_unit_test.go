package tests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/coding-agent-bridge/bridge_data"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathSetting_Success_WhenSettingIsEmpty(t *testing.T) {
	t.Setenv("HOME", "/Users/tester")
	t.Setenv("DATABASE_PATH", "")

	databasePath, err := bridge_data.PathSetting("DATABASE_PATH", "bridge.db")
	require.NoError(t, err)

	assert.Equal(t, filepath.Join("/Users/tester/Library/Application Support/coding-agent-bridge", "bridge.db"), databasePath)
}

func TestPathSetting_Success_WhenSettingIsSet(t *testing.T) {
	t.Setenv("DATABASE_PATH", "/tmp/other.db")

	databasePath, err := bridge_data.PathSetting("DATABASE_PATH", "bridge.db")
	require.NoError(t, err)

	assert.Equal(t, "/tmp/other.db", databasePath)
}

func TestSaveBridgeSettings_Success_WhenSettingsAreAdded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	require.NoError(t, bridge_data.SaveBridgeSettings(map[string]string{"GITHUB_CLAUDE_APP_ID": "1", "GITHUB_WEBHOOK_SECRET": "secret"}))
	require.NoError(t, bridge_data.SaveBridgeSettings(map[string]string{"GITHUB_CODEX_APP_ID": "2", "GITHUB_CLAUDE_APP_ID": "3"}))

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
