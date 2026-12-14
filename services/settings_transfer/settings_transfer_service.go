package settings_transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"
	webhookRelayRepo "github.com/davidh16/fidi/repos/webhook_relay"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"
)

const settingsTransferFormatVersion = 1

// The settings that every computer of one Fidi setup shares. The export takes only these, and the import accepts only these.
var sharedSettingNames = []string{
	"LINEAR_CLAUDE_WEBHOOK_SECRET",
	"LINEAR_CLAUDE_CLIENT_ID",
	"LINEAR_CLAUDE_CLIENT_SECRET",
	"LINEAR_CODEX_WEBHOOK_SECRET",
	"LINEAR_CODEX_CLIENT_ID",
	"LINEAR_CODEX_CLIENT_SECRET",
	"GITHUB_WEBHOOK_SECRET",
	"GITHUB_CLAUDE_APP_ID",
	"GITHUB_CODEX_APP_ID",
	"GITHUB_ALLOWED_LOGINS",
	"CLOUDFLARE_API_TOKEN",
	"CONTEXT_HANDOFF_CLAUDE_TOKENS",
	"CONTEXT_HANDOFF_CODEX_TOKENS",
}

type SettingsTransferServiceInterface interface {
	// ExportSettings writes the shared settings, the GitHub app keys and the relay into a file that a new random password seals.
	ExportSettings(ctx context.Context, input *ExportSettingsInput) (*ExportSettingsResult, error)
	// ImportSettings applies a file of ExportSettings to this computer, and gives this computer a new computer ID.
	// The settings take effect at the next start of the bridge.
	ImportSettings(ctx context.Context, input *ImportSettingsInput) (*ImportSettingsResult, error)
}

type SettingsTransferService struct {
	inputValidator        *validator.Validator
	appLogger             *logger.Logger
	webhookRelayReadRepo  webhookRelayRepo.WebhookRelayReadRepoInterface
	webhookRelayWriteRepo webhookRelayRepo.WebhookRelayWriteRepoInterface
	bridgeSettingsClient  infra.BridgeSettingsClientInterface
}

func NewSettingsTransferService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	webhookRelayReadRepo webhookRelayRepo.WebhookRelayReadRepoInterface,
	webhookRelayWriteRepo webhookRelayRepo.WebhookRelayWriteRepoInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
) *SettingsTransferService {
	return &SettingsTransferService{
		inputValidator:        inputValidator,
		appLogger:             appLogger,
		webhookRelayReadRepo:  webhookRelayReadRepo,
		webhookRelayWriteRepo: webhookRelayWriteRepo,
		bridgeSettingsClient:  bridgeSettingsClient,
	}
}

func (settingsTransferService *SettingsTransferService) ExportSettings(ctx context.Context, input *ExportSettingsInput) (*ExportSettingsResult, error) {
	if err := settingsTransferService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidSettingsExportInputErrCategory,
			sentinel_errors.InvalidSettingsExportInputErrMessage,
			err,
		)
	}

	transferFile := settingsTransferFile{
		FormatVersion:                   settingsTransferFormatVersion,
		SettingValuesByName:             map[string]string{},
		GithubAppPrivateKeysByAgentKind: map[string]string{},
	}

	for _, sharedSettingName := range sharedSettingNames {
		settingValue := settingsTransferService.bridgeSettingsClient.ReadSetting(sharedSettingName)
		if settingValue != "" {
			transferFile.SettingValuesByName[sharedSettingName] = settingValue
		}
	}

	for agentKind, githubAppSettings := range bridge_data.GithubAppSettingsByAgentKind {
		privateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
		if err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		privateKeyBytes, err := os.ReadFile(privateKeyPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("read the key of the GitHub app of %s: %w", agentKind, err))
		}

		transferFile.GithubAppPrivateKeysByAgentKind[string(agentKind)] = string(privateKeyBytes)
	}

	webhookRelay, err := settingsTransferService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	if webhookRelay != nil {
		transferFile.WebhookRelay = &transferredWebhookRelay{
			Uuid:                webhookRelay.Uuid,
			CloudflareAccountId: webhookRelay.CloudflareAccountId,
			WorkerURL:           webhookRelay.WorkerURL,
			RelaySecret:         webhookRelay.RelaySecret,
			WorkerDeployHash:    webhookRelay.WorkerDeployHash,
		}
	}

	transferFileJSON, err := json.Marshal(transferFile)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	settingsFilePassword, err := infra.GenerateSealPassword()
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	sealedSettings, err := infra.SealWithPassword(transferFileJSON, settingsFilePassword)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	if err := os.WriteFile(input.SettingsFilePath, sealedSettings, 0o600); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("write the settings file: %w", err))
	}

	// WriteFile keeps the mode of a file that exists, so the export sets it again.
	if err := os.Chmod(input.SettingsFilePath, 0o600); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	settingsTransferService.appLogger.Info().
		Strs("setting_names", slices.Sorted(maps.Keys(transferFile.SettingValuesByName))).
		Int("github_app_keys", len(transferFile.GithubAppPrivateKeysByAgentKind)).
		Bool("webhook_relay", transferFile.WebhookRelay != nil).
		Msg("settings exported")

	return &ExportSettingsResult{
		Password: settingsFilePassword,
	}, nil
}

func (settingsTransferService *SettingsTransferService) ImportSettings(ctx context.Context, input *ImportSettingsInput) (*ImportSettingsResult, error) {
	if err := settingsTransferService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidSettingsImportInputErrCategory,
			sentinel_errors.InvalidSettingsImportInputErrMessage,
			err,
		)
	}

	sealedSettings, err := os.ReadFile(input.SettingsFilePath)
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			err,
		)
	}

	transferFileJSON, err := infra.OpenWithPassword(sealedSettings, input.Password)
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			err,
		)
	}

	var transferFile settingsTransferFile
	if err := json.Unmarshal(transferFileJSON, &transferFile); err != nil || transferFile.FormatVersion != settingsTransferFormatVersion {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			errors.Join(err, fmt.Errorf("the file has format version %d", transferFile.FormatVersion)),
		)
	}

	importResult := &ImportSettingsResult{}

	for agentKind, githubAppSettings := range bridge_data.GithubAppSettingsByAgentKind {
		privateKeyText, fileHasKey := transferFile.GithubAppPrivateKeysByAgentKind[string(agentKind)]
		if !fileHasKey {
			continue
		}

		privateKeyPath, err := bridge_data.PathSetting(githubAppSettings.PrivateKeyPathSettingName, githubAppSettings.DefaultPrivateKeyPathInDataFolder)
		if err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		if err := os.MkdirAll(filepath.Dir(privateKeyPath), 0o700); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		if err := os.WriteFile(privateKeyPath, []byte(privateKeyText), 0o600); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("write the key of the GitHub app of %s: %w", agentKind, err))
		}

		importResult.ImportedGithubAppAgentKinds = append(importResult.ImportedGithubAppAgentKinds, string(agentKind))
	}

	importedSettingValuesByName := map[string]string{}

	for settingName, settingValue := range transferFile.SettingValuesByName {
		if slices.Contains(sharedSettingNames, settingName) {
			importedSettingValuesByName[settingName] = settingValue
		}
	}

	if err := settingsTransferService.bridgeSettingsClient.SaveBridgeSettings(importedSettingValuesByName); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	importResult.ImportedSettingNames = slices.Sorted(maps.Keys(importedSettingValuesByName))

	// A value in the .env file of the data folder wins over the settings file, so the import removes the old value there.
	if err := settingsTransferService.bridgeSettingsClient.RemoveSettingsFromDataFolderEnvFile(importResult.ImportedSettingNames); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	// A restart of the bridge on Linux keeps the environment of the old bridge, so the import also sets the values there.
	for settingName, settingValue := range importedSettingValuesByName {
		os.Setenv(settingName, settingValue)
	}

	if err := settingsTransferService.bridgeSettingsClient.ForgetComputerId(); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	// The imported relay replaces the stored relay.
	if transferFile.WebhookRelay != nil {
		storedWebhookRelay, err := settingsTransferService.webhookRelayReadRepo.GetWebhookRelay(ctx)
		if err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		if storedWebhookRelay != nil {
			if err := settingsTransferService.webhookRelayWriteRepo.DeleteWebhookRelay(ctx, storedWebhookRelay.Uuid); err != nil {
				return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
			}
		}

		importTime := time.Now()

		if err := settingsTransferService.webhookRelayWriteRepo.SaveWebhookRelay(ctx, &webhookRelayModel.WebhookRelay{
			Uuid:                transferFile.WebhookRelay.Uuid,
			CloudflareAccountId: transferFile.WebhookRelay.CloudflareAccountId,
			WorkerURL:           transferFile.WebhookRelay.WorkerURL,
			RelaySecret:         transferFile.WebhookRelay.RelaySecret,
			WorkerDeployHash:    transferFile.WebhookRelay.WorkerDeployHash,
			CreatedAt:           importTime,
			UpdatedAt:           importTime,
		}); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		importResult.ImportedWebhookRelay = true
	}

	slices.Sort(importResult.ImportedGithubAppAgentKinds)

	settingsTransferService.appLogger.Info().
		Strs("setting_names", importResult.ImportedSettingNames).
		Strs("github_app_agent_kinds", importResult.ImportedGithubAppAgentKinds).
		Bool("webhook_relay", importResult.ImportedWebhookRelay).
		Msg("settings imported")

	return importResult, nil
}

// settingsTransferFile is the JSON inside a sealed settings file.
type settingsTransferFile struct {
	FormatVersion                   int                      `json:"formatVersion"`
	SettingValuesByName             map[string]string        `json:"settingValuesByName"`
	GithubAppPrivateKeysByAgentKind map[string]string        `json:"githubAppPrivateKeysByAgentKind"`
	WebhookRelay                    *transferredWebhookRelay `json:"webhookRelay,omitempty"`
}

type transferredWebhookRelay struct {
	Uuid                string `json:"uuid"`
	CloudflareAccountId string `json:"cloudflareAccountId"`
	WorkerURL           string `json:"workerUrl"`
	RelaySecret         string `json:"relaySecret"`
	WorkerDeployHash    string `json:"workerDeployHash"`
}
