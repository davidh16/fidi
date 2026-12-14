package settings_transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"
	webhookRelayRepo "github.com/davidh16/fidi/repos/webhook_relay"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"
)

const settingsTransferFormatVersion = 1

// The settings that every computer of one Fidi setup shares, and the only settings that the export and the import take.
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
	WorkerUrl           string `json:"workerUrl"`
	RelaySecret         string `json:"relaySecret"`
	WorkerDeployHash    string `json:"workerDeployHash"`
}

type SettingsTransferServiceInterface interface {
	// ExportSettings writes the shared settings, the GitHub app keys and the relay into a file that a new random password seals.
	ExportSettings(ctx context.Context, input *ExportSettingsInput) (*ExportSettingsOutput, error)
	// ImportSettings applies a file of ExportSettings for the next start of the bridge, and gives this computer a new computer ID.
	ImportSettings(ctx context.Context, input *ImportSettingsInput) (*ImportSettingsOutput, error)
}

type SettingsTransferService struct {
	inputValidator        *validator.Validator
	appLogger             *logger.Logger
	webhookRelayReadRepo  webhookRelayRepo.WebhookRelayReadRepoInterface
	webhookRelayWriteRepo webhookRelayRepo.WebhookRelayWriteRepoInterface
	bridgeSettingsClient  infra.BridgeSettingsClientInterface
	passwordSealClient    infra.PasswordSealClientInterface
}

func NewSettingsTransferService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	webhookRelayReadRepo webhookRelayRepo.WebhookRelayReadRepoInterface,
	webhookRelayWriteRepo webhookRelayRepo.WebhookRelayWriteRepoInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
	passwordSealClient infra.PasswordSealClientInterface,
) *SettingsTransferService {
	return &SettingsTransferService{
		inputValidator:        inputValidator,
		appLogger:             appLogger,
		webhookRelayReadRepo:  webhookRelayReadRepo,
		webhookRelayWriteRepo: webhookRelayWriteRepo,
		bridgeSettingsClient:  bridgeSettingsClient,
		passwordSealClient:    passwordSealClient,
	}
}

func (settingsTransferService *SettingsTransferService) ExportSettings(ctx context.Context, input *ExportSettingsInput) (*ExportSettingsOutput, error) {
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

	for _, agentKind := range settingsTransferService.bridgeSettingsClient.GithubAppAgentKinds() {
		privateKeyText, keyFileExists, err := settingsTransferService.bridgeSettingsClient.ReadGithubAppPrivateKey(agentKind)
		if err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("read the key of the GitHub app of %s: %w", agentKind, err))
		}

		if keyFileExists {
			transferFile.GithubAppPrivateKeysByAgentKind[string(agentKind)] = privateKeyText
		}
	}

	webhookRelay, err := settingsTransferService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	if webhookRelay != nil {
		transferFile.WebhookRelay = &transferredWebhookRelay{
			Uuid:                webhookRelay.Uuid,
			CloudflareAccountId: webhookRelay.CloudflareAccountId,
			WorkerUrl:           webhookRelay.WorkerUrl,
			RelaySecret:         webhookRelay.RelaySecret,
			WorkerDeployHash:    webhookRelay.WorkerDeployHash,
		}
	}

	transferFileJson, err := json.Marshal(transferFile)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	settingsFilePassword, err := settingsTransferService.passwordSealClient.GenerateSealPassword()
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	sealedSettings, err := settingsTransferService.passwordSealClient.SealWithPassword(transferFileJson, settingsFilePassword)
	if err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	if err := settingsTransferService.bridgeSettingsClient.WriteSettingsTransferFile(input.SettingsFilePath, sealedSettings); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("write the settings file: %w", err))
	}

	settingsTransferService.appLogger.Info().
		Strs("setting_names", slices.Sorted(maps.Keys(transferFile.SettingValuesByName))).
		Int("github_app_keys", len(transferFile.GithubAppPrivateKeysByAgentKind)).
		Bool("webhook_relay", transferFile.WebhookRelay != nil).
		Msg("settings exported")

	return &ExportSettingsOutput{
		Password: settingsFilePassword,
	}, nil
}

func (settingsTransferService *SettingsTransferService) ImportSettings(ctx context.Context, input *ImportSettingsInput) (*ImportSettingsOutput, error) {
	if err := settingsTransferService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidSettingsImportInputErrCategory,
			sentinel_errors.InvalidSettingsImportInputErrMessage,
			err,
		)
	}

	sealedSettings, err := settingsTransferService.bridgeSettingsClient.ReadSettingsTransferFile(input.SettingsFilePath)
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			err,
		)
	}

	transferFileJson, err := settingsTransferService.passwordSealClient.OpenWithPassword(sealedSettings, input.Password)
	if err != nil {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			err,
		)
	}

	var transferFile settingsTransferFile
	if err := json.Unmarshal(transferFileJson, &transferFile); err != nil || transferFile.FormatVersion != settingsTransferFormatVersion {
		return nil, services.BadRequest(
			sentinel_errors.SettingsFileUnreadableErrCategory,
			sentinel_errors.SettingsFileUnreadableErrMessage,
			errors.Join(err, fmt.Errorf("the file has format version %d", transferFile.FormatVersion)),
		)
	}

	importOutput := &ImportSettingsOutput{}

	for _, agentKind := range settingsTransferService.bridgeSettingsClient.GithubAppAgentKinds() {
		privateKeyText, fileHasKey := transferFile.GithubAppPrivateKeysByAgentKind[string(agentKind)]
		if !fileHasKey {
			continue
		}

		if err := settingsTransferService.bridgeSettingsClient.SaveGithubAppPrivateKey(agentKind, privateKeyText); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, fmt.Errorf("write the key of the GitHub app of %s: %w", agentKind, err))
		}

		importOutput.ImportedGithubAppAgentKinds = append(importOutput.ImportedGithubAppAgentKinds, string(agentKind))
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

	importOutput.ImportedSettingNames = slices.Sorted(maps.Keys(importedSettingValuesByName))

	// The import removes the old values from the .env file of the data folder.
	if err := settingsTransferService.bridgeSettingsClient.RemoveSettingsFromDataFolderEnvFile(importOutput.ImportedSettingNames); err != nil {
		return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
	}

	// The import also sets the values in the running bridge.
	for settingName, settingValue := range importedSettingValuesByName {
		if err := settingsTransferService.bridgeSettingsClient.SetProcessSetting(settingName, settingValue); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}
	}

	if err := settingsTransferService.bridgeSettingsClient.ForgetComputerUuid(); err != nil {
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
			WorkerUrl:           transferFile.WebhookRelay.WorkerUrl,
			RelaySecret:         transferFile.WebhookRelay.RelaySecret,
			WorkerDeployHash:    transferFile.WebhookRelay.WorkerDeployHash,
			CreatedAt:           importTime,
			UpdatedAt:           importTime,
		}); err != nil {
			return nil, services.Internal(sentinel_errors.SettingsTransferFailedErrCategory, err)
		}

		importOutput.ImportedWebhookRelay = true
	}

	slices.Sort(importOutput.ImportedGithubAppAgentKinds)

	settingsTransferService.appLogger.Info().
		Strs("setting_names", importOutput.ImportedSettingNames).
		Strs("github_app_agent_kinds", importOutput.ImportedGithubAppAgentKinds).
		Bool("webhook_relay", importOutput.ImportedWebhookRelay).
		Msg("settings imported")

	return importOutput, nil
}
