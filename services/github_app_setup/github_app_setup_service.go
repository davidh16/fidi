package github_app_setup

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"
)

// The maximum age of a pending setup.
const pendingGithubAppSetupMaxAge = time.Hour

const githubAppSetupPagePath = "/setup/github-app/"

// GithubAppSetupCallbackPath is where GitHub sends the browser back after the person creates the app.
const GithubAppSetupCallbackPath = "/setup/github-app/callback"

const bridgeHomepageUrl = "https://github.com/davidh16/fidi"

// The permissions that the installation tokens of the bridge ask for.
var githubAppPermissions = map[string]string{
	"contents":         "write",
	"pull_requests":    "write",
	"repository_hooks": "write",
	"metadata":         "read",
}

type GithubAppSetupServiceInterface interface {
	IsGithubAppSetUp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum) bool
	StartGithubAppSetup(ctx context.Context, input *StartGithubAppSetupInput) (*StartGithubAppSetupOutput, error)
	GetGithubAppManifestForm(ctx context.Context, input *GetGithubAppManifestFormInput) (*GithubAppManifestForm, error)
	FinishGithubAppSetup(ctx context.Context, input *FinishGithubAppSetupInput) (*FinishGithubAppSetupOutput, error)
}

// pendingGithubAppSetup is the one setup that waits for the browser, and a new setup replaces it.
type pendingGithubAppSetup struct {
	setupState           string
	agentKind            agentSessionModel.AgentKindEnum
	startedAt            time.Time
	githubAppSetupOutput chan GithubAppSetupOutput
}

type GithubAppSetupService struct {
	inputValidator          *validator.Validator
	appLogger               *logger.Logger
	githubAppManifestClient infra.GithubAppManifestClientInterface
	bridgeSettingsClient    infra.BridgeSettingsClientInterface
	pendingSetupMutex       sync.Mutex
	pendingSetup            *pendingGithubAppSetup
}

func NewGithubAppSetupService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	githubAppManifestClient infra.GithubAppManifestClientInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
) *GithubAppSetupService {
	return &GithubAppSetupService{
		inputValidator:          inputValidator,
		appLogger:               appLogger,
		githubAppManifestClient: githubAppManifestClient,
		bridgeSettingsClient:    bridgeSettingsClient,
	}
}

// IsGithubAppSetUp is true when the settings of the bridge had an app ID for agentKind at the start.
func (githubAppSetupService *GithubAppSetupService) IsGithubAppSetUp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum) bool {
	return githubAppSetupService.bridgeSettingsClient.ReadSetting(githubAppSetupService.bridgeSettingsClient.GithubAppIdSettingName(agentKind)) != ""
}

func (githubAppSetupService *GithubAppSetupService) StartGithubAppSetup(ctx context.Context, input *StartGithubAppSetupInput) (*StartGithubAppSetupOutput, error) {
	if err := githubAppSetupService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubAppSetupInputErrCategory,
			sentinel_errors.InvalidGithubAppSetupInputErrMessage,
			err,
		)
	}

	// The bridge does not replace an app.
	if githubAppSetupService.IsGithubAppSetUp(ctx, input.AgentKind) {
		return nil, services.Conflict(
			sentinel_errors.GithubAppAlreadySetUpErrCategory,
			sentinel_errors.GithubAppAlreadySetUpErrMessage,
			fmt.Errorf("agent %s", input.AgentKind),
		)
	}

	setupState, err := services.NewRandomHex(32)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	newPendingSetup := &pendingGithubAppSetup{
		setupState:           setupState,
		agentKind:            input.AgentKind,
		startedAt:            time.Now(),
		githubAppSetupOutput: make(chan GithubAppSetupOutput, 1),
	}

	githubAppSetupService.pendingSetupMutex.Lock()
	replacedSetup := githubAppSetupService.pendingSetup
	githubAppSetupService.pendingSetup = newPendingSetup
	githubAppSetupService.pendingSetupMutex.Unlock()

	if replacedSetup != nil {
		replacedSetup.githubAppSetupOutput <- GithubAppSetupOutput{
			AgentKind:  replacedSetup.agentKind,
			SetupError: context.Canceled,
		}
	}

	return &StartGithubAppSetupOutput{
		SetupPageUrl:         githubAppSetupService.bridgeSettingsClient.LocalServerBaseUrl() + githubAppSetupPagePath + setupState,
		GithubAppSetupOutput: newPendingSetup.githubAppSetupOutput,
	}, nil
}

// GetGithubAppManifestForm returns the form for the setup page of SetupState.
func (githubAppSetupService *GithubAppSetupService) GetGithubAppManifestForm(ctx context.Context, input *GetGithubAppManifestFormInput) (*GithubAppManifestForm, error) {
	if err := githubAppSetupService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubAppSetupInputErrCategory,
			sentinel_errors.InvalidGithubAppSetupInputErrMessage,
			err,
		)
	}

	githubAppSetupService.pendingSetupMutex.Lock()
	pendingSetup := githubAppSetupService.pendingSetup
	githubAppSetupService.pendingSetupMutex.Unlock()

	if !isPendingSetupFor(pendingSetup, input.SetupState) {
		return nil, services.NotFound(
			sentinel_errors.GithubAppSetupNotFoundErrCategory,
			sentinel_errors.GithubAppSetupNotFoundErrMessage,
			nil,
		)
	}

	// The name gets a random part.
	appNameSuffix, err := services.NewRandomHex(3)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	manifestJson, err := json.Marshal(&infra.GithubAppManifest{
		Name:               fmt.Sprintf("%s agent %s", pendingSetup.agentKind, appNameSuffix),
		Url:                bridgeHomepageUrl,
		Description:        fmt.Sprintf("Pushes branches and opens pull requests for the %s agent of Fidi.", pendingSetup.agentKind),
		RedirectUrl:        githubAppSetupService.bridgeSettingsClient.LocalServerBaseUrl() + GithubAppSetupCallbackPath,
		Public:             false,
		DefaultPermissions: githubAppPermissions,
		DefaultEvents:      []string{},
	})
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	return &GithubAppManifestForm{
		GithubFormUrl: infra.GithubWebBaseUrl + "/settings/apps/new?state=" + url.QueryEscape(pendingSetup.setupState),
		ManifestJson:  string(manifestJson),
	}, nil
}

// FinishGithubAppSetup saves the ID and the private key of the new app for the next start, and creates GITHUB_WEBHOOK_SECRET when the bridge has none.
func (githubAppSetupService *GithubAppSetupService) FinishGithubAppSetup(ctx context.Context, input *FinishGithubAppSetupInput) (*FinishGithubAppSetupOutput, error) {
	if err := githubAppSetupService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubAppSetupInputErrCategory,
			sentinel_errors.InvalidGithubAppSetupInputErrMessage,
			err,
		)
	}

	// The setup is taken out before the work.
	githubAppSetupService.pendingSetupMutex.Lock()
	pendingSetup := githubAppSetupService.pendingSetup

	if isPendingSetupFor(pendingSetup, input.SetupState) {
		githubAppSetupService.pendingSetup = nil
	}

	githubAppSetupService.pendingSetupMutex.Unlock()

	if !isPendingSetupFor(pendingSetup, input.SetupState) {
		return nil, services.NotFound(
			sentinel_errors.GithubAppSetupNotFoundErrCategory,
			sentinel_errors.GithubAppSetupNotFoundErrMessage,
			nil,
		)
	}

	createdGithubApp, err := githubAppSetupService.saveCreatedGithubApp(ctx, pendingSetup.agentKind, input.ManifestCode)

	githubAppSetupOutput := GithubAppSetupOutput{
		AgentKind:  pendingSetup.agentKind,
		SetupError: err,
	}

	if createdGithubApp != nil {
		githubAppSetupOutput.AppSlug = createdGithubApp.Slug
	}

	pendingSetup.githubAppSetupOutput <- githubAppSetupOutput

	if err != nil {
		return nil, err
	}

	return &FinishGithubAppSetupOutput{
		InstallationUrl: infra.GithubWebBaseUrl + "/apps/" + url.PathEscape(createdGithubApp.Slug) + "/installations/new",
	}, nil
}

func (githubAppSetupService *GithubAppSetupService) saveCreatedGithubApp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, manifestCode string) (*infra.CreatedGithubApp, error) {
	createdGithubApp, err := githubAppSetupService.githubAppManifestClient.ConvertGithubAppManifestCode(ctx, manifestCode)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	if err := githubAppSetupService.bridgeSettingsClient.SaveGithubAppPrivateKey(agentKind, createdGithubApp.PrivateKeyPem); err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
	}

	githubAppSettingValuesByName := map[string]string{
		githubAppSetupService.bridgeSettingsClient.GithubAppIdSettingName(agentKind): fmt.Sprint(createdGithubApp.Id),
	}

	if githubAppSetupService.bridgeSettingsClient.ReadSetting(infra.GithubWebhookSecretSettingName) == "" {
		githubWebhookSecret, err := services.NewRandomHex(32)
		if err != nil {
			return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
		}

		githubAppSettingValuesByName[infra.GithubWebhookSecretSettingName] = githubWebhookSecret

		// The process setting gives the secret to the next setup in this run.
		if err := githubAppSetupService.bridgeSettingsClient.SetProcessSetting(infra.GithubWebhookSecretSettingName, githubWebhookSecret); err != nil {
			return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
		}
	}

	if err := githubAppSetupService.bridgeSettingsClient.SaveBridgeSettings(githubAppSettingValuesByName); err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
	}

	githubAppSetupService.appLogger.Info().
		Str("agent_kind", string(agentKind)).
		Str("app_slug", createdGithubApp.Slug).
		Msg("github app created")

	return createdGithubApp, nil
}

// isPendingSetupFor is true when pendingSetup exists, has setupState and is not older than one hour.
func isPendingSetupFor(pendingSetup *pendingGithubAppSetup, setupState string) bool {
	return pendingSetup != nil &&
		subtle.ConstantTimeCompare([]byte(pendingSetup.setupState), []byte(setupState)) == 1 &&
		time.Since(pendingSetup.startedAt) < pendingGithubAppSetupMaxAge
}
