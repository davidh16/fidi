//go:build integration

package tests

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"
	"github.com/davidh16/fidi/services/sentinel_errors"
	settingsTransferServicePackage "github.com/davidh16/fidi/services/settings_transfer"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The settings of the computer that exports, which each test clears before the import.
var exportedTestSettingValuesByName = map[string]string{
	"LINEAR_CLAUDE_CLIENT_ID":     "linear-claude-client",
	"LINEAR_CLAUDE_CLIENT_SECRET": "linear-claude-secret",
	"GITHUB_WEBHOOK_SECRET":       "github-webhook-secret",
	"GITHUB_CLAUDE_APP_ID":        "42",
	"CLOUDFLARE_API_TOKEN":        "cloudflare-token",
}

type settingsTransferTestComputer struct {
	testDependencies        *infrastructure.TestDependencies
	settingsTransferService *settingsTransferServicePackage.SettingsTransferService
}

// newSettingsTransferTestComputer gives the test a new home folder and database, as on a second computer.
func newSettingsTransferTestComputer(t *testing.T) *settingsTransferTestComputer {
	t.Helper()

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	for _, settingName := range []string{
		"LINEAR_CLAUDE_WEBHOOK_SECRET", "LINEAR_CLAUDE_CLIENT_ID", "LINEAR_CLAUDE_CLIENT_SECRET",
		"LINEAR_CODEX_WEBHOOK_SECRET", "LINEAR_CODEX_CLIENT_ID", "LINEAR_CODEX_CLIENT_SECRET",
		"GITHUB_WEBHOOK_SECRET", "GITHUB_CLAUDE_APP_ID", "GITHUB_CODEX_APP_ID", "GITHUB_ALLOWED_LOGINS",
		"CLOUDFLARE_API_TOKEN", "CONTEXT_HANDOFF_CLAUDE_TOKENS", "CONTEXT_HANDOFF_CODEX_TOKENS",
		"GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH", "GITHUB_CODEX_APP_PRIVATE_KEY_PATH",
		"FIDI_COMPUTER_ID", "FIDI_COMPUTER_NAME", "DATABASE_PATH",
	} {
		t.Setenv(settingName, "")
	}

	testDependencies := infrastructure.NewTestDependencies(t)

	return &settingsTransferTestComputer{
		testDependencies: testDependencies,
		settingsTransferService: settingsTransferServicePackage.NewSettingsTransferService(
			testDependencies.InputValidator,
			testDependencies.AppLogger,
			testDependencies.CentralRepo.WebhookRelayReadRepo,
			testDependencies.CentralRepo.WebhookRelayWriteRepo,
			infra.NewBridgeSettingsClient(),
			infra.NewPasswordSealClient(),
		),
	}
}

func TestExportAndImportSettings_Success_WhenSecondComputerImports(t *testing.T) {
	settingsFilePath, settingsFilePassword := exportTestSettings(t)

	settingsFileInfo, err := os.Stat(settingsFilePath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), settingsFileInfo.Mode().Perm())

	importingComputer := newSettingsTransferTestComputer(t)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(bridgeDataFolderPath, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bridgeDataFolderPath, ".env"), []byte("# old app\nGITHUB_CLAUDE_APP_ID=7\nLOG_LEVEL=debug\n"), 0o600))
	require.NoError(t, infra.NewBridgeSettingsClient().SaveBridgeSettings(map[string]string{"FIDI_COMPUTER_ID": "old-removed-id", "FIDI_COMPUTER_NAME": "linux"}))

	importOutput, err := importingComputer.settingsTransferService.ImportSettings(context.Background(), &settingsTransferServicePackage.ImportSettingsInput{
		SettingsFilePath: settingsFilePath,
		Password:         settingsFilePassword,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"CLOUDFLARE_API_TOKEN", "GITHUB_CLAUDE_APP_ID", "GITHUB_WEBHOOK_SECRET", "LINEAR_CLAUDE_CLIENT_ID", "LINEAR_CLAUDE_CLIENT_SECRET"}, importOutput.ImportedSettingNames)
	assert.Equal(t, []string{"claude"}, importOutput.ImportedGithubAppAgentKinds)
	assert.True(t, importOutput.ImportedWebhookRelay)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	for settingName, settingValue := range exportedTestSettingValuesByName {
		assert.Equal(t, settingValue, savedSettingValuesByName[settingName], settingName)
		assert.Equal(t, settingValue, os.Getenv(settingName), settingName)
	}

	assert.Empty(t, savedSettingValuesByName["FIDI_COMPUTER_ID"])
	assert.Equal(t, "linux", savedSettingValuesByName["FIDI_COMPUTER_NAME"])
	assert.NotContains(t, savedSettingValuesByName, "DATABASE_PATH")

	envFileText, err := os.ReadFile(filepath.Join(bridgeDataFolderPath, ".env"))
	require.NoError(t, err)
	assert.Equal(t, "# old app\nLOG_LEVEL=debug\n", string(envFileText))

	claudeKey, err := os.ReadFile(filepath.Join(bridgeDataFolderPath, "github-apps", "claude.pem"))
	require.NoError(t, err)
	assert.Equal(t, "claude key", string(claudeKey))
	assert.NoFileExists(t, filepath.Join(bridgeDataFolderPath, "github-apps", "codex.pem"))

	importedWebhookRelay, err := importingComputer.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	require.NotNil(t, importedWebhookRelay)
	assert.Equal(t, "relay-uuid", importedWebhookRelay.Uuid)
	assert.Equal(t, "relay-secret", importedWebhookRelay.RelaySecret)
	assert.Equal(t, "deploy-hash", importedWebhookRelay.WorkerDeployHash)
}

func TestImportSettings_Success_WhenComputerHasAnotherRelay(t *testing.T) {
	settingsFilePath, settingsFilePassword := exportTestSettings(t)
	importingComputer := newSettingsTransferTestComputer(t)

	require.NoError(t, importingComputer.testDependencies.CentralRepo.WebhookRelayWriteRepo.SaveWebhookRelay(context.Background(), &webhookRelayModel.WebhookRelay{
		Uuid:                "old-relay-uuid",
		CloudflareAccountId: "account-2",
		WorkerUrl:           "https://old-relay.example.workers.dev",
		RelaySecret:         "old-secret",
		WorkerDeployHash:    "old-hash",
		CreatedAt:           time.Now(),
		UpdatedAt:           time.Now(),
	}))

	_, err := importingComputer.settingsTransferService.ImportSettings(context.Background(), &settingsTransferServicePackage.ImportSettingsInput{
		SettingsFilePath: settingsFilePath,
		Password:         settingsFilePassword,
	})
	require.NoError(t, err)

	var storedRelayCount int64
	require.NoError(t, importingComputer.testDependencies.Database.Model(&webhookRelayModel.WebhookRelay{}).Count(&storedRelayCount).Error)
	assert.Equal(t, int64(1), storedRelayCount)

	importedWebhookRelay, err := importingComputer.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "relay-uuid", importedWebhookRelay.Uuid)
}

func TestImportSettings_Failure_WhenPasswordIsWrong(t *testing.T) {
	settingsFilePath, _ := exportTestSettings(t)
	importingComputer := newSettingsTransferTestComputer(t)

	_, err := importingComputer.settingsTransferService.ImportSettings(context.Background(), &settingsTransferServicePackage.ImportSettingsInput{
		SettingsFilePath: settingsFilePath,
		Password:         "AAAA-AAAA-AAAA-AAAA-AAAA",
	})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.SettingsFileUnreadableErrCategory)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)
	assert.NoFileExists(t, bridgeSettingsFilePath)
}

func TestImportSettings_Success_WhenPasswordIsLowercaseWithoutDashes(t *testing.T) {
	settingsFilePath, settingsFilePassword := exportTestSettings(t)
	importingComputer := newSettingsTransferTestComputer(t)

	_, err := importingComputer.settingsTransferService.ImportSettings(context.Background(), &settingsTransferServicePackage.ImportSettingsInput{
		SettingsFilePath: settingsFilePath,
		Password:         " " + strings.ToLower(strings.ReplaceAll(settingsFilePassword, "-", "")) + "\n",
	})
	require.NoError(t, err)
}

func TestExportSettings_Failure_WhenFilePathIsEmpty(t *testing.T) {
	exportingComputer := newSettingsTransferTestComputer(t)

	_, err := exportingComputer.settingsTransferService.ExportSettings(context.Background(), &settingsTransferServicePackage.ExportSettingsInput{})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.InvalidSettingsExportInputErrCategory)
}

// exportTestSettings exports a computer with settings, a GitHub app key and a relay into a file outside its home folder, and returns the file path and the password.
func exportTestSettings(t *testing.T) (string, string) {
	t.Helper()

	exportingComputer := newSettingsTransferTestComputer(t)

	for settingName, settingValue := range exportedTestSettingValuesByName {
		t.Setenv(settingName, settingValue)
	}

	t.Setenv("FIDI_COMPUTER_ID", "computer-mac")
	t.Setenv("DATABASE_PATH", "/somewhere/else/bridge.db")

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(bridgeDataFolderPath, "github-apps"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bridgeDataFolderPath, "github-apps", "claude.pem"), []byte("claude key"), 0o600))

	require.NoError(t, exportingComputer.testDependencies.CentralRepo.WebhookRelayWriteRepo.SaveWebhookRelay(context.Background(), &webhookRelayModel.WebhookRelay{
		Uuid:                "relay-uuid",
		CloudflareAccountId: "account-1",
		WorkerUrl:           "https://relay.example.workers.dev",
		RelaySecret:         "relay-secret",
		WorkerDeployHash:    "deploy-hash",
		CreatedAt:           time.Now(),
		UpdatedAt:           time.Now(),
	}))

	settingsFilePath := filepath.Join(t.TempDir(), "fidi-settings.fidi")

	exportOutput, err := exportingComputer.settingsTransferService.ExportSettings(context.Background(), &settingsTransferServicePackage.ExportSettingsInput{
		SettingsFilePath: settingsFilePath,
	})
	require.NoError(t, err)
	require.Regexp(t, `^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){4}$`, exportOutput.Password)

	return settingsFilePath, exportOutput.Password
}
