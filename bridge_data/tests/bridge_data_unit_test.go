package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/bridge_data"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathSetting_Success_WhenSettingIsEmpty(t *testing.T) {
	t.Setenv("HOME", "/Users/tester")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("DATABASE_PATH", "")

	databasePath, err := bridge_data.PathSetting("DATABASE_PATH", "bridge.db")
	require.NoError(t, err)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(bridgeDataFolderPath, "bridge.db"), databasePath)
}

func TestPathSetting_Success_WhenSettingIsSet(t *testing.T) {
	t.Setenv("DATABASE_PATH", "/tmp/other.db")

	databasePath, err := bridge_data.PathSetting("DATABASE_PATH", "bridge.db")
	require.NoError(t, err)

	assert.Equal(t, "/tmp/other.db", databasePath)
}

func TestLoadLoginShellPath_Success_WhenShellFilesPrintText(t *testing.T) {
	fakeShellPath := filepath.Join(t.TempDir(), "fake-shell")
	fakeShellScript := "#!/bin/sh\necho 'welcome text from .zshrc'\nPATH=/opt/homebrew/bin:/usr/bin\nshift\neval \"$1\"\necho 'more text'\n"
	require.NoError(t, os.WriteFile(fakeShellPath, []byte(fakeShellScript), 0o700))

	t.Setenv("SHELL", fakeShellPath)
	t.Setenv("PATH", "/usr/bin:/bin")

	err := bridge_data.LoadLoginShellPath(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/opt/homebrew/bin:/usr/bin", os.Getenv("PATH"))
}

func TestLoadLoginShellPath_Error_WhenShellPrintsNoPath(t *testing.T) {
	fakeShellPath := filepath.Join(t.TempDir(), "fake-shell")
	require.NoError(t, os.WriteFile(fakeShellPath, []byte("#!/bin/sh\necho 'no path here'\n"), 0o700))

	t.Setenv("SHELL", fakeShellPath)
	t.Setenv("PATH", "/usr/bin:/bin")

	err := bridge_data.LoadLoginShellPath(context.Background())
	assert.Error(t, err)
	assert.Equal(t, "/usr/bin:/bin", os.Getenv("PATH"))
}
