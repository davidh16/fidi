package tests

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidh16/coding-agent-bridge/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFakeNpx writes a script that records its arguments and environment, prints npxOutput, and exits with npxExitCode.
func writeFakeNpx(t *testing.T, npxOutput string, npxExitCode int) (string, string) {
	t.Helper()

	fakeNpxFolder := t.TempDir()
	recordPath := filepath.Join(fakeNpxFolder, "record.txt")
	outputPath := filepath.Join(fakeNpxFolder, "output.txt")
	require.NoError(t, os.WriteFile(outputPath, []byte(npxOutput), 0o600))

	fakeNpxScript := "#!/bin/sh\n" +
		"echo \"args: $*\" > '" + recordPath + "'\n" +
		"env >> '" + recordPath + "'\n" +
		"cat '" + outputPath + "'\n" +
		"exit " + string(rune('0'+npxExitCode)) + "\n"

	fakeNpxPath := filepath.Join(fakeNpxFolder, "npx")
	require.NoError(t, os.WriteFile(fakeNpxPath, []byte(fakeNpxScript), 0o700))

	return fakeNpxPath, recordPath
}

func readFakeNpxRecord(t *testing.T, recordPath string) (string, []string) {
	t.Helper()

	recordContent, err := os.ReadFile(recordPath)
	require.NoError(t, err)

	recordLines := strings.Split(string(recordContent), "\n")

	return strings.TrimPrefix(recordLines[0], "args: "), recordLines[1:]
}

func TestWranglerClient_Success_WhenAuthTokenIsRead(t *testing.T) {
	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "linear-secret")
	fakeNpxPath, recordPath := writeFakeNpx(t, `{"type":"oauth","token":"cloudflare-token"}`, 0)
	bridgeDataPath := t.TempDir()

	authToken, err := infra.NewWranglerClient(fakeNpxPath, bridgeDataPath).GetAuthToken(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "cloudflare-token", authToken)

	npxArgs, npxEnvironment := readFakeNpxRecord(t, recordPath)
	assert.Equal(t, "--yes wrangler@4 auth token --json", npxArgs)
	assert.Contains(t, npxEnvironment, "XDG_CONFIG_HOME="+filepath.Join(bridgeDataPath, "wrangler"))
	assert.Contains(t, npxEnvironment, "npm_config_cache="+filepath.Join(bridgeDataPath, "npm-cache"))
	assert.NotContains(t, npxEnvironment, "LINEAR_CLAUDE_CLIENT_SECRET=linear-secret")
}

func TestWranglerClient_Failure_WhenBridgeHasNoLogin(t *testing.T) {
	fakeNpxPath, _ := writeFakeNpx(t, "Not logged in.", 1)

	_, err := infra.NewWranglerClient(fakeNpxPath, t.TempDir()).GetAuthToken(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no Cloudflare login")
}

func TestWranglerClient_Success_WhenLoginAsksForWorkerScopes(t *testing.T) {
	fakeNpxPath, recordPath := writeFakeNpx(t, "Successfully logged in.", 0)
	var loginOutput bytes.Buffer

	err := infra.NewWranglerClient(fakeNpxPath, t.TempDir()).LogIn(context.Background(), &loginOutput)

	require.NoError(t, err)
	assert.Equal(t, "Successfully logged in.", loginOutput.String())

	npxArgs, _ := readFakeNpxRecord(t, recordPath)
	assert.Equal(t, "--yes wrangler@4 login --device --scopes account:read user:read workers:write workers_scripts:write", npxArgs)
}

func TestWranglerClient_Failure_WhenNpxIsMissing(t *testing.T) {
	_, err := infra.NewWranglerClient("", t.TempDir()).GetAuthToken(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "install Node.js")
}
