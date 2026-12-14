package linear_app_setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"
)

// LinearNewAppPageUrl is the Linear page that creates an OAuth app.
const LinearNewAppPageUrl = "https://linear.app/settings/api/applications/new"

// linearAppSettingNames are the names of the settings that hold the Linear app of one agent.
type linearAppSettingNames struct {
	clientIdSettingName      string
	clientSecretSettingName  string
	webhookSecretSettingName string
}

type LinearAppSetupServiceInterface interface {
	IsLinearAppSetUp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum) bool
	// SaveLinearApp checks the client ID and secret with Linear, and saves the app in the settings file.
	SaveLinearApp(ctx context.Context, input *SaveLinearAppInput) error
}

type LinearAppSetupService struct {
	inputValidator              *validator.Validator
	appLogger                   *logger.Logger
	linearAppCredentialsChecker infra.LinearAppCredentialsCheckerInterface
	bridgeSettingsClient        infra.BridgeSettingsClientInterface
}

func NewLinearAppSetupService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	linearAppCredentialsChecker infra.LinearAppCredentialsCheckerInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
) *LinearAppSetupService {
	return &LinearAppSetupService{
		inputValidator:              inputValidator,
		appLogger:                   appLogger,
		linearAppCredentialsChecker: linearAppCredentialsChecker,
		bridgeSettingsClient:        bridgeSettingsClient,
	}
}

// IsLinearAppSetUp is true when the settings of the bridge had the client ID, the client secret and the webhook secret of agentKind at the start.
func (linearAppSetupService *LinearAppSetupService) IsLinearAppSetUp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum) bool {
	settingNames := linearAppSettingNamesOfAgent(agentKind)

	return linearAppSetupService.bridgeSettingsClient.ReadSetting(settingNames.clientIdSettingName) != "" &&
		linearAppSetupService.bridgeSettingsClient.ReadSetting(settingNames.clientSecretSettingName) != "" &&
		linearAppSetupService.bridgeSettingsClient.ReadSetting(settingNames.webhookSecretSettingName) != ""
}

func (linearAppSetupService *LinearAppSetupService) SaveLinearApp(ctx context.Context, input *SaveLinearAppInput) error {
	input.ClientId = strings.TrimSpace(input.ClientId)
	input.ClientSecret = strings.TrimSpace(input.ClientSecret)
	input.WebhookSecret = strings.TrimSpace(input.WebhookSecret)

	if err := linearAppSetupService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidLinearAppSetupInputErrCategory,
			sentinel_errors.InvalidLinearAppSetupInputErrMessage,
			err,
		)
	}

	settingNames := linearAppSettingNamesOfAgent(input.AgentKind)

	// The bridge does not replace a Linear app.
	if linearAppSetupService.bridgeSettingsClient.ReadSetting(settingNames.clientIdSettingName) != "" {
		return services.Conflict(
			sentinel_errors.LinearAppAlreadySetUpErrCategory,
			sentinel_errors.LinearAppAlreadySetUpErrMessage,
			fmt.Errorf("agent %s", input.AgentKind),
		)
	}

	if err := linearAppSetupService.linearAppCredentialsChecker.CheckLinearAppCredentials(ctx, input.ClientId, input.ClientSecret); err != nil {
		return services.BadRequest(
			sentinel_errors.LinearAppCredentialsRefusedErrCategory,
			sentinel_errors.LinearAppCredentialsRefusedErrMessage,
			err,
		)
	}

	if err := linearAppSetupService.bridgeSettingsClient.SaveBridgeSettings(map[string]string{
		settingNames.clientIdSettingName:      input.ClientId,
		settingNames.clientSecretSettingName:  input.ClientSecret,
		settingNames.webhookSecretSettingName: input.WebhookSecret,
	}); err != nil {
		return services.Internal(sentinel_errors.LinearAppSettingsStorageFailedErrCategory, err)
	}

	linearAppSetupService.appLogger.Info().Str("agent_kind", string(input.AgentKind)).Msg("Linear app saved")

	return nil
}

func linearAppSettingNamesOfAgent(agentKind agentSessionModel.AgentKindEnum) linearAppSettingNames {
	linearAppSettingPrefix := "LINEAR_" + strings.ToUpper(string(agentKind)) + "_"

	return linearAppSettingNames{
		clientIdSettingName:      linearAppSettingPrefix + "CLIENT_ID",
		clientSecretSettingName:  linearAppSettingPrefix + "CLIENT_SECRET",
		webhookSecretSettingName: linearAppSettingPrefix + "WEBHOOK_SECRET",
	}
}
