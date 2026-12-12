package tests

import (
	"path/filepath"
	"testing"

	"github.com/davidh16/coding-agent-bridge/bridge_data"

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
