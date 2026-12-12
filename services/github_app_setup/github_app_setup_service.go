package github_app_setup

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"
	"github.com/davidh16/coding-agent-bridge/validator"
)

// GitHub accepts the one-time code of the manifest flow for one hour.
const githubAppSetupTimeout = time.Hour

const githubAppSetupPagePath = "/setup/github-app/"

// GithubAppSetupCallbackPath is where GitHub sends the browser back after the person creates the app.
const GithubAppSetupCallbackPath = "/setup/github-app/callback"

const bridgeHomepageURL = "https://github.com/davidh16/coding-agent-bridge"

// The permissions that the installation tokens of the bridge ask for. Metadata read is part of every app.
var githubAppPermissions = map[string]string{
	"contents":         "write",
	"pull_requests":    "write",
	"repository_hooks": "write",
	"metadata":         "read",
}

// githubAppSettingNames are the names of the settings that hold the GitHub App of one agent.
type githubAppSettingNames struct {
	appIdSettingName               string
	privateKeyPathSettingName      string
	defaultPrivateKeyPathInDataDir string
}

var githubAppSettingNamesByAgentKind = map[agentSessionModel.AgentKindEnum]githubAppSettingNames{
	agentSessionModel.ClaudeAgentKindEnum: {
		appIdSettingName:               "GITHUB_CLAUDE_APP_ID",
		privateKeyPathSettingName:      "GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH",
		defaultPrivateKeyPathInDataDir: "github-apps/claude.pem",
	},
	agentSessionModel.CodexAgentKindEnum: {
		appIdSettingName:               "GITHUB_CODEX_APP_ID",
		privateKeyPathSettingName:      "GITHUB_CODEX_APP_PRIVATE_KEY_PATH",
		defaultPrivateKeyPathInDataDir: "github-apps/codex.pem",
	},
}

type GithubAppSetupServiceInterface interface {
	IsGithubAppSetUp(agentKind agentSessionModel.AgentKindEnum) bool
	StartGithubAppSetup(ctx context.Context, input *StartGithubAppSetupInput) (*StartGithubAppSetupOutput, error)
	GetGithubAppManifestForm(ctx context.Context, input *GetGithubAppManifestFormInput) (*GithubAppManifestForm, error)
	FinishGithubAppSetup(ctx context.Context, input *FinishGithubAppSetupInput) (*FinishGithubAppSetupOutput, error)
}

// pendingGithubAppSetup is the one setup that waits for the browser. A new setup replaces it.
type pendingGithubAppSetup struct {
	setupState           string
	agentKind            agentSessionModel.AgentKindEnum
	startedAt            time.Time
	githubAppSetupResult chan GithubAppSetupResult
}

type GithubAppSetupService struct {
	inputValidator          *validator.Validator
	appLogger               *logger.Logger
	githubAppManifestClient infra.GithubAppManifestClientInterface
	pendingSetupMutex       sync.Mutex
	pendingSetup            *pendingGithubAppSetup
}

func NewGithubAppSetupService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	githubAppManifestClient infra.GithubAppManifestClientInterface,
) *GithubAppSetupService {
	return &GithubAppSetupService{
		inputValidator:          inputValidator,
		appLogger:               appLogger,
		githubAppManifestClient: githubAppManifestClient,
	}
}

// IsGithubAppSetUp is true when the settings of the bridge had an app ID for agentKind at the start.
func (githubAppSetupService *GithubAppSetupService) IsGithubAppSetUp(agentKind agentSessionModel.AgentKindEnum) bool {
	return os.Getenv(githubAppSettingNamesByAgentKind[agentKind].appIdSettingName) != ""
}

func (githubAppSetupService *GithubAppSetupService) StartGithubAppSetup(ctx context.Context, input *StartGithubAppSetupInput) (*StartGithubAppSetupOutput, error) {
	if err := githubAppSetupService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubAppSetupInputErrCategory,
			sentinel_errors.InvalidGithubAppSetupInputErrMessage,
			err,
		)
	}

	// A second app ID in the settings file would lose to the one in .env, so the bridge does not replace an app.
	if githubAppSetupService.IsGithubAppSetUp(input.AgentKind) {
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
		githubAppSetupResult: make(chan GithubAppSetupResult, 1),
	}

	githubAppSetupService.pendingSetupMutex.Lock()
	replacedSetup := githubAppSetupService.pendingSetup
	githubAppSetupService.pendingSetup = newPendingSetup
	githubAppSetupService.pendingSetupMutex.Unlock()

	if replacedSetup != nil {
		replacedSetup.githubAppSetupResult <- GithubAppSetupResult{
			AgentKind: replacedSetup.agentKind,
			Err:       context.Canceled,
		}
	}

	return &StartGithubAppSetupOutput{
		SetupPageURL:         "http://127.0.0.1:" + bridge_data.LocalServerPort() + githubAppSetupPagePath + setupState,
		GithubAppSetupResult: newPendingSetup.githubAppSetupResult,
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

	// The random part makes the name unique on GitHub. The person can change the name on the GitHub page.
	appNameSuffix, err := services.NewRandomHex(3)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	manifestJSON, err := json.Marshal(&infra.GithubAppManifest{
		Name:               fmt.Sprintf("%s agent %s", pendingSetup.agentKind, appNameSuffix),
		URL:                bridgeHomepageURL,
		Description:        fmt.Sprintf("Pushes branches and opens pull requests for the %s agent of a coding agent bridge.", pendingSetup.agentKind),
		RedirectURL:        "http://127.0.0.1:" + bridge_data.LocalServerPort() + GithubAppSetupCallbackPath,
		Public:             false,
		DefaultPermissions: githubAppPermissions,
		DefaultEvents:      []string{},
	})
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	return &GithubAppManifestForm{
		GithubFormURL: infra.GithubWebBaseURL + "/settings/apps/new?state=" + url.QueryEscape(pendingSetup.setupState),
		ManifestJSON:  string(manifestJSON),
	}, nil
}

// FinishGithubAppSetup gets the new app from GitHub, and saves its ID and private key for the next start.
// It also creates GITHUB_WEBHOOK_SECRET when the bridge has none.
func (githubAppSetupService *GithubAppSetupService) FinishGithubAppSetup(ctx context.Context, input *FinishGithubAppSetupInput) (*FinishGithubAppSetupOutput, error) {
	if err := githubAppSetupService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubAppSetupInputErrCategory,
			sentinel_errors.InvalidGithubAppSetupInputErrMessage,
			err,
		)
	}

	// The setup is taken out before the work, so a second answer with the same state cannot use it.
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

	githubAppSetupResult := GithubAppSetupResult{
		AgentKind: pendingSetup.agentKind,
		Err:       err,
	}

	if createdGithubApp != nil {
		githubAppSetupResult.AppSlug = createdGithubApp.Slug
	}

	pendingSetup.githubAppSetupResult <- githubAppSetupResult

	if err != nil {
		return nil, err
	}

	return &FinishGithubAppSetupOutput{
		InstallationURL: infra.GithubWebBaseURL + "/apps/" + url.PathEscape(createdGithubApp.Slug) + "/installations/new",
	}, nil
}

func (githubAppSetupService *GithubAppSetupService) saveCreatedGithubApp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, manifestCode string) (*infra.CreatedGithubApp, error) {
	createdGithubApp, err := githubAppSetupService.githubAppManifestClient.ConvertGithubAppManifestCode(ctx, manifestCode)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppCreationFailedErrCategory, err)
	}

	settingNames := githubAppSettingNamesByAgentKind[agentKind]

	privateKeyPath, err := bridge_data.PathSetting(settingNames.privateKeyPathSettingName, settingNames.defaultPrivateKeyPathInDataDir)
	if err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
	}

	if err := os.MkdirAll(filepath.Dir(privateKeyPath), 0o700); err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
	}

	if err := os.WriteFile(privateKeyPath, []byte(createdGithubApp.PrivateKeyPEM), 0o600); err != nil {
		return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
	}

	githubAppSettingValuesByName := map[string]string{
		settingNames.appIdSettingName: fmt.Sprint(createdGithubApp.Id),
	}

	if os.Getenv("GITHUB_WEBHOOK_SECRET") == "" {
		githubWebhookSecret, err := services.NewRandomHex(32)
		if err != nil {
			return nil, services.Internal(sentinel_errors.GithubAppSettingsStorageFailedErrCategory, err)
		}

		githubAppSettingValuesByName["GITHUB_WEBHOOK_SECRET"] = githubWebhookSecret

		// The next setup in this run must not make a second secret.
		os.Setenv("GITHUB_WEBHOOK_SECRET", githubWebhookSecret)
	}

	if err := bridge_data.SaveBridgeSettings(githubAppSettingValuesByName); err != nil {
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
		time.Since(pendingSetup.startedAt) < githubAppSetupTimeout
}
