package webhook_relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"
	"github.com/davidh16/fidi/relay"
	projectRepo "github.com/davidh16/fidi/repos/project"
	webhookRelayRepo "github.com/davidh16/fidi/repos/webhook_relay"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"

	"github.com/google/uuid"
)

const webhookRelayWorkerName = "coding-agent-bridge-relay"

// The setting that holds the Cloudflare API token.
const cloudflareAPITokenSettingName = "CLOUDFLARE_API_TOKEN"

const githubWebhookSecretSettingName = "GITHUB_WEBHOOK_SECRET"

// CloudflareAPITokenPageURL opens the Cloudflare page that creates an API token, with the permissions of the relay filled in.
const CloudflareAPITokenPageURL = "https://dash.cloudflare.com/profile/api-tokens" +
	"?permissionGroupKeys=%5B%7B%22key%22%3A%22workers_scripts%22%2C%22type%22%3A%22edit%22%7D%2C%7B%22key%22%3A%22account_settings%22%2C%22type%22%3A%22read%22%7D%5D" +
	"&accountId=*&zoneId=all&name=fidi"

// The settings that relay/wrangler.toml holds for local development.
const (
	webhookRelayCompatibilityDate  = "2026-12-01"
	webhookRelayObjectBindingName  = "WEBHOOK_RELAY"
	webhookRelayObjectClassName    = "WebhookRelay"
	webhookRelaySecretBindingName  = "RELAY_SECRET"
	webhookRelayWorkerMigrationTag = "v1"
)

// A new workers.dev subdomain gets this prefix and a random part.
const workersSubdomainPrefix = "agent-bridge-"

const (
	linearWebhookPathFormat = "/api/v1/webhooks/linear/%s"
	githubWebhookPath       = "/api/v1/webhooks/github"
)

// The types of the Cloudflare Worker bindings that the relay uses.
const (
	durableObjectWorkerBindingType = "durable_object_namespace"
	secretTextWorkerBindingType    = "secret_text"
)

// githubAppErrorFormat names the agent of the GitHub App that failed.
const githubAppErrorFormat = "GitHub App of %s: %w"

// The relay gets the Linear app of each agent as Worker secrets with the names of the settings.
var linearAppWorkerSecretSettingNames = []string{
	"LINEAR_CLAUDE_CLIENT_ID",
	"LINEAR_CLAUDE_CLIENT_SECRET",
	"LINEAR_CLAUDE_WEBHOOK_SECRET",
	"LINEAR_CODEX_CLIENT_ID",
	"LINEAR_CODEX_CLIENT_SECRET",
	"LINEAR_CODEX_WEBHOOK_SECRET",
}

// A new repository webhook sends the events that the GitHub webhook controller handles.
var githubRepositoryWebhookEvents = []string{"pull_request", "issue_comment", "pull_request_review", "pull_request_review_comment"}

type WebhookRelayServiceInterface interface {
	// SetUpWebhookRelay deploys the relay Worker, stores it, and points the GitHub Apps at it.
	SetUpWebhookRelay(ctx context.Context, input *SetUpWebhookRelayInput) (*SetUpWebhookRelayResult, error)
	// PrepareWebhookRelay returns the stored relay, or nil. It deploys the Worker again when its code or its secrets changed.
	// It then gives the relay client the stored relay and the identity of this computer.
	PrepareWebhookRelay(ctx context.Context) (*webhookRelayModel.WebhookRelay, error)
	// GetWebhookRelayConnectionState returns the state of the connection of this computer to the relay.
	GetWebhookRelayConnectionState() *WebhookRelayConnectionState
	// GetWebhookRelayAddresses returns the addresses of the stored relay, or nil when no relay is set up.
	GetWebhookRelayAddresses(ctx context.Context) (*WebhookRelayAddresses, error)
	// ConnectGithubRepositoryToRelay points the webhook of the project of the repository at the relay, and stores whether it worked.
	// It returns false when no relay is set up.
	// It returns the category GITHUB_APP_NOT_INSTALLED when no GitHub App of an agent is installed on the repository.
	ConnectGithubRepositoryToRelay(ctx context.Context, input *ConnectGithubRepositoryToRelayInput) (bool, error)
	// GetGithubAppInstallStates asks GitHub whether the app of each agent that has one is installed on the repository.
	GetGithubAppInstallStates(ctx context.Context, input *GetGithubAppInstallStatesInput) (map[agentSessionModel.AgentKindEnum]*GithubAppInstallState, error)
	// ListRelayComputers returns the computers in the registry of the relay.
	ListRelayComputers(ctx context.Context) ([]RelayComputer, error)
	// RemoveRelayComputer removes a computer from the relay. The relay refuses its connections from then on.
	RemoveRelayComputer(ctx context.Context, input *RemoveRelayComputerInput) error
	// DeleteWebhookRelay deletes the Worker and the stored relay. It refuses while a computer uses the relay.
	// A failed delete of a GitHub webhook or of the Linear labels does not stop it. The result lists them.
	DeleteWebhookRelay(ctx context.Context, input *DeleteWebhookRelayInput) (*DeleteWebhookRelayResult, error)
}

type WebhookRelayService struct {
	inputValidator              *validator.Validator
	appLogger                   *logger.Logger
	webhookRelayReadRepo        webhookRelayRepo.WebhookRelayReadRepoInterface
	webhookRelayWriteRepo       webhookRelayRepo.WebhookRelayWriteRepoInterface
	cloudflareClient            infra.CloudflareClientInterface
	webhookRelayClient          infra.WebhookRelayClientInterface
	webhookRelayComputersClient infra.WebhookRelayComputersClientInterface
	githubAppClientRegistry     infra.GithubAppClientRegistryInterface
	projectReadRepo             projectRepo.ProjectReadRepoInterface
	projectWriteRepo            projectRepo.ProjectWriteRepoInterface
	bridgeSettingsClient        infra.BridgeSettingsClientInterface
	githubWebhookSecret         string
}

// NewWebhookRelayService reads GITHUB_WEBHOOK_SECRET once, for the repository webhooks.
func NewWebhookRelayService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	webhookRelayReadRepo webhookRelayRepo.WebhookRelayReadRepoInterface,
	webhookRelayWriteRepo webhookRelayRepo.WebhookRelayWriteRepoInterface,
	cloudflareClient infra.CloudflareClientInterface,
	webhookRelayClient infra.WebhookRelayClientInterface,
	webhookRelayComputersClient infra.WebhookRelayComputersClientInterface,
	githubAppClientRegistry infra.GithubAppClientRegistryInterface,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	projectWriteRepo projectRepo.ProjectWriteRepoInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
) *WebhookRelayService {
	return &WebhookRelayService{
		inputValidator:              inputValidator,
		appLogger:                   appLogger,
		webhookRelayReadRepo:        webhookRelayReadRepo,
		webhookRelayWriteRepo:       webhookRelayWriteRepo,
		cloudflareClient:            cloudflareClient,
		webhookRelayClient:          webhookRelayClient,
		webhookRelayComputersClient: webhookRelayComputersClient,
		githubAppClientRegistry:     githubAppClientRegistry,
		projectReadRepo:             projectReadRepo,
		projectWriteRepo:            projectWriteRepo,
		bridgeSettingsClient:        bridgeSettingsClient,
		githubWebhookSecret:         bridgeSettingsClient.ReadSetting(githubWebhookSecretSettingName),
	}
}

func (webhookRelayService *WebhookRelayService) SetUpWebhookRelay(ctx context.Context, input *SetUpWebhookRelayInput) (*SetUpWebhookRelayResult, error) {
	if err := webhookRelayService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidWebhookRelayInputErrCategory,
			sentinel_errors.InvalidWebhookRelayInputErrMessage,
			err,
		)
	}

	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	// A second setup keeps the relay secret.
	if webhookRelay == nil {
		relaySecret, err := services.NewRandomHex(32)
		if err != nil {
			return nil, services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
		}

		webhookRelay = &webhookRelayModel.WebhookRelay{
			Uuid:        uuid.NewString(),
			RelaySecret: relaySecret,
		}
	}

	if err := webhookRelayService.deployWebhookRelayWorker(ctx, input.CloudflareAPIToken, webhookRelay); err != nil {
		return nil, err
	}

	if err := webhookRelayService.bridgeSettingsClient.SaveBridgeSettings(map[string]string{cloudflareAPITokenSettingName: input.CloudflareAPIToken}); err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	// The token works in this run too, until the next start loads the settings file.
	webhookRelayService.bridgeSettingsClient.SetProcessSetting(cloudflareAPITokenSettingName, input.CloudflareAPIToken)

	setUpResult := &SetUpWebhookRelayResult{
		WebhookRelayAddresses:           buildWebhookRelayAddresses(webhookRelay.WorkerURL),
		GithubWebhookErrorsByRepository: map[string]error{},
	}

	projects, err := webhookRelayService.projectReadRepo.ListProjects(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	// A failed repository keeps its old webhook, and the result shows it.
	for _, project := range projects {
		githubWebhookErr := webhookRelayService.setGithubRepositoryWebhook(ctx, project.GithubRepository, setUpResult.GithubWebhookURL)

		if err := webhookRelayService.projectWriteRepo.UpdateProjectGithubWebhookSet(ctx, project.GithubRepository, githubWebhookErr == nil); err != nil {
			return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
		}

		if githubWebhookErr != nil {
			setUpResult.GithubWebhookErrorsByRepository[project.GithubRepository] = githubWebhookErr
			continue
		}

		setUpResult.ConnectedGithubRepositories = append(setUpResult.ConnectedGithubRepositories, project.GithubRepository)
	}

	webhookRelayService.appLogger.Info().
		Str("worker_url", webhookRelay.WorkerURL).
		Msg("webhook relay set up")

	return setUpResult, nil
}

func (webhookRelayService *WebhookRelayService) PrepareWebhookRelay(ctx context.Context) (*webhookRelayModel.WebhookRelay, error) {
	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return nil, nil
	}

	// A failed update keeps the old Worker.
	if webhookRelay.WorkerDeployHash != webhookRelayWorkerDeployHash(webhookRelayService.webhookRelayWorkerSecretBindings(webhookRelay)) {
		cloudflareAPIToken := webhookRelayService.bridgeSettingsClient.ReadSetting(cloudflareAPITokenSettingName)

		if cloudflareAPIToken == "" {
			webhookRelayService.appLogger.Warn().Msg("the webhook relay has new code or secrets, but the bridge has no Cloudflare API token; set up the relay again")
		} else if err := webhookRelayService.deployWebhookRelayWorker(ctx, cloudflareAPIToken, webhookRelay); err != nil {
			webhookRelayService.appLogger.Warn().
				Err(err).
				Msg("failed to deploy the new code and secrets of the webhook relay, the old ones stay")
		} else {
			webhookRelayService.appLogger.Info().Msg("new code and secrets of the webhook relay deployed")
		}
	}

	computerIdentity, err := webhookRelayService.bridgeSettingsClient.LoadComputerIdentity()
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, fmt.Errorf("read the identity of this computer: %w", err))
	}

	webhookRelayService.webhookRelayClient.PrepareWebhookRelayConnection(&infra.WebhookRelayConnectionSettings{
		RelayURL:             webhookRelay.WorkerURL,
		RelaySecret:          webhookRelay.RelaySecret,
		ComputerId:           computerIdentity.ComputerId,
		ComputerName:         computerIdentity.ComputerName,
		ListComputerProjects: webhookRelayService.listComputerProjects,
	})

	return webhookRelay, nil
}

func (webhookRelayService *WebhookRelayService) GetWebhookRelayConnectionState() *WebhookRelayConnectionState {
	webhookRelayConnectionState := &WebhookRelayConnectionState{
		RelayIsSetUp: webhookRelayService.webhookRelayClient.IsPrepared(),
		IsConnected:  webhookRelayService.webhookRelayClient.IsConnected(),
		ComputerId:   webhookRelayService.webhookRelayClient.ComputerId(),
	}

	relayRefusal := webhookRelayService.webhookRelayClient.RelayRefusal()
	if relayRefusal != nil {
		webhookRelayConnectionState.IsRefused = true
		webhookRelayConnectionState.RefusalReason = relayRefusal.RefusalReason
	}

	return webhookRelayConnectionState
}

func (webhookRelayService *WebhookRelayService) GetWebhookRelayAddresses(ctx context.Context) (*WebhookRelayAddresses, error) {
	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return nil, nil
	}

	webhookRelayAddresses := buildWebhookRelayAddresses(webhookRelay.WorkerURL)

	return &webhookRelayAddresses, nil
}

func (webhookRelayService *WebhookRelayService) ConnectGithubRepositoryToRelay(ctx context.Context, input *ConnectGithubRepositoryToRelayInput) (bool, error) {
	if err := webhookRelayService.inputValidator.Struct(input); err != nil {
		return false, services.BadRequest(
			sentinel_errors.InvalidGithubRepositoryErrCategory,
			sentinel_errors.InvalidGithubRepositoryErrMessage,
			err,
		)
	}

	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return false, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return false, nil
	}

	project, err := webhookRelayService.projectReadRepo.GetProjectByGithubRepository(ctx, input.GithubRepository)
	if err != nil {
		return false, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if project == nil {
		return false, services.NotFound(sentinel_errors.ProjectNotFoundErrCategory, sentinel_errors.ProjectNotFoundErrMessage, nil)
	}

	githubWebhookErr := webhookRelayService.setGithubRepositoryWebhook(ctx, project.GithubRepository, webhookRelay.WorkerURL+githubWebhookPath)

	if err := webhookRelayService.projectWriteRepo.UpdateProjectGithubWebhookSet(ctx, project.GithubRepository, githubWebhookErr == nil); err != nil {
		return false, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if errors.Is(githubWebhookErr, infra.ErrGithubAppNotInstalled) {
		return false, services.BadRequest(
			sentinel_errors.GithubAppNotInstalledErrCategory,
			fmt.Sprintf(sentinel_errors.GithubAppNotInstalledErrMessageFormat, project.GithubRepository),
			githubWebhookErr,
		)
	}

	if githubWebhookErr != nil {
		return false, services.Internal(sentinel_errors.GithubRepositoryWebhookFailedErrCategory, githubWebhookErr)
	}

	return true, nil
}

func (webhookRelayService *WebhookRelayService) GetGithubAppInstallStates(
	ctx context.Context,
	input *GetGithubAppInstallStatesInput,
) (map[agentSessionModel.AgentKindEnum]*GithubAppInstallState, error) {
	if err := webhookRelayService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubRepositoryErrCategory,
			sentinel_errors.InvalidGithubRepositoryErrMessage,
			err,
		)
	}

	githubAppInstallStatesByAgentKind := map[agentSessionModel.AgentKindEnum]*GithubAppInstallState{}

	for githubAppAgentKind, githubAppClient := range webhookRelayService.githubAppClientRegistry.GithubAppClientsByAgentKind() {
		githubAppInstallPageURL, err := githubAppClient.GetAppInstallPageURL(ctx)
		if err != nil {
			return nil, services.Internal(sentinel_errors.GithubAppInstallStateFailedErrCategory, fmt.Errorf(githubAppErrorFormat, githubAppAgentKind, err))
		}

		githubAppInstalled, err := githubAppClient.IsAppInstalledOnRepository(ctx, input.GithubRepository)
		if err != nil {
			return nil, services.Internal(sentinel_errors.GithubAppInstallStateFailedErrCategory, fmt.Errorf(githubAppErrorFormat, githubAppAgentKind, err))
		}

		githubAppInstallStatesByAgentKind[githubAppAgentKind] = &GithubAppInstallState{
			Installed:      githubAppInstalled,
			InstallPageURL: githubAppInstallPageURL,
		}
	}

	return githubAppInstallStatesByAgentKind, nil
}

func (webhookRelayService *WebhookRelayService) ListRelayComputers(ctx context.Context) ([]RelayComputer, error) {
	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return nil, services.NotFound(
			sentinel_errors.WebhookRelayNotSetUpErrCategory,
			sentinel_errors.WebhookRelayNotSetUpErrMessage,
			nil,
		)
	}

	listedRelayComputers, err := webhookRelayService.webhookRelayComputersClient.ListRelayComputers(ctx, webhookRelay.WorkerURL, webhookRelay.RelaySecret)
	if err != nil {
		return nil, services.Internal(sentinel_errors.RelayComputersRequestFailedErrCategory, err)
	}

	relayComputers := make([]RelayComputer, 0, len(listedRelayComputers))

	for _, listedRelayComputer := range listedRelayComputers {
		githubRepositories := make([]string, 0, len(listedRelayComputer.Projects))

		for _, computerProject := range listedRelayComputer.Projects {
			githubRepositories = append(githubRepositories, computerProject.GithubRepository)
		}

		relayComputers = append(relayComputers, RelayComputer{
			Id:                 listedRelayComputer.Id,
			Name:               listedRelayComputer.Name,
			GithubRepositories: githubRepositories,
			Connected:          listedRelayComputer.Connected,
			LastSeenAt:         time.UnixMilli(listedRelayComputer.LastSeenAtMilliseconds),
		})
	}

	return relayComputers, nil
}

func (webhookRelayService *WebhookRelayService) RemoveRelayComputer(ctx context.Context, input *RemoveRelayComputerInput) error {
	if err := webhookRelayService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookRelayInputErrCategory,
			sentinel_errors.InvalidWebhookRelayInputErrMessage,
			err,
		)
	}

	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return services.NotFound(
			sentinel_errors.WebhookRelayNotSetUpErrCategory,
			sentinel_errors.WebhookRelayNotSetUpErrMessage,
			nil,
		)
	}

	err = webhookRelayService.webhookRelayComputersClient.RemoveRelayComputer(
		ctx,
		webhookRelay.WorkerURL,
		webhookRelay.RelaySecret,
		input.RelayComputerId,
	)
	if errors.Is(err, infra.ErrRelayComputerNotFound) {
		return services.NotFound(
			sentinel_errors.RelayComputerNotFoundErrCategory,
			sentinel_errors.RelayComputerNotFoundErrMessage,
			err,
		)
	}

	if err != nil {
		return services.Internal(sentinel_errors.RelayComputersRequestFailedErrCategory, err)
	}

	webhookRelayService.appLogger.Info().Str("relay_computer_id", input.RelayComputerId).Msg("computer removed from the webhook relay")

	return nil
}

func (webhookRelayService *WebhookRelayService) DeleteWebhookRelay(ctx context.Context, input *DeleteWebhookRelayInput) (*DeleteWebhookRelayResult, error) {
	if err := webhookRelayService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidWebhookRelayDeleteInputErrCategory,
			sentinel_errors.InvalidWebhookRelayDeleteInputErrMessage,
			err,
		)
	}

	webhookRelay, err := webhookRelayService.webhookRelayReadRepo.GetWebhookRelay(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	if webhookRelay == nil {
		return nil, services.NotFound(
			sentinel_errors.WebhookRelayNotSetUpErrCategory,
			sentinel_errors.WebhookRelayNotSetUpErrMessage,
			nil,
		)
	}

	relayComputers, err := webhookRelayService.webhookRelayComputersClient.ListRelayComputers(ctx, webhookRelay.WorkerURL, webhookRelay.RelaySecret)
	if err != nil {
		return nil, services.Internal(sentinel_errors.RelayComputersRequestFailedErrCategory, err)
	}

	if len(relayComputers) > 0 {
		return nil, services.BadRequest(
			sentinel_errors.WebhookRelayHasComputersErrCategory,
			sentinel_errors.WebhookRelayHasComputersErrMessage,
			nil,
		)
	}

	deleteResult := &DeleteWebhookRelayResult{}

	if input.DeletesGithubWebhooksAndLinearLabels {
		if err := webhookRelayService.webhookRelayComputersClient.DeleteRelayComputerLabels(ctx, webhookRelay.WorkerURL, webhookRelay.RelaySecret); err != nil {
			deleteResult.LeftOverItems = append(deleteResult.LeftOverItems, LeftOverRelayItem{
				ItemDescription: "The Computer labels in Linear",
				DeleteFailure:   err,
			})
		}

		projects, err := webhookRelayService.projectReadRepo.ListProjects(ctx)
		if err != nil {
			return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
		}

		githubAppClientsByAgentKind := webhookRelayService.githubAppClientRegistry.GithubAppClientsByAgentKind()

		for _, project := range projects {
			githubAppErrors := []error{}
			githubWebhookDeleted := false

			// The first GitHub App that can delete the webhook deletes it.
			for _, githubAppAgentKind := range slices.Sorted(maps.Keys(githubAppClientsByAgentKind)) {
				err := githubAppClientsByAgentKind[githubAppAgentKind].DeleteRepositoryWebhook(ctx, project.GithubRepository, webhookRelay.WorkerURL+githubWebhookPath)
				if err == nil {
					githubWebhookDeleted = true
					break
				}

				githubAppErrors = append(githubAppErrors, fmt.Errorf(githubAppErrorFormat, githubAppAgentKind, err))
			}

			if !githubWebhookDeleted {
				deleteResult.LeftOverItems = append(deleteResult.LeftOverItems, LeftOverRelayItem{
					ItemDescription: "The relay webhook of " + project.GithubRepository,
					DeleteFailure:   errors.Join(append(githubAppErrors, errors.New("no GitHub App deleted the webhook"))...),
				})

				continue
			}

			if err := webhookRelayService.projectWriteRepo.UpdateProjectGithubWebhookSet(ctx, project.GithubRepository, false); err != nil {
				return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
			}
		}
	}

	cloudflareAPIToken := webhookRelayService.bridgeSettingsClient.ReadSetting(cloudflareAPITokenSettingName)

	if cloudflareAPIToken == "" {
		deleteResult.LeftOverItems = append(deleteResult.LeftOverItems, LeftOverRelayItem{
			ItemDescription: "The Worker " + webhookRelayWorkerName + " in Cloudflare",
			DeleteFailure:   errors.New("Fidi has no Cloudflare API token"),
		})
	} else if err := webhookRelayService.cloudflareClient.DeleteWorker(
		ctx,
		cloudflareAPIToken,
		webhookRelay.CloudflareAccountId,
		webhookRelayWorkerName,
	); err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayDeleteFailedErrCategory, err)
	}

	if err := webhookRelayService.webhookRelayWriteRepo.DeleteWebhookRelay(ctx, webhookRelay.Uuid); err != nil {
		return nil, services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	webhookRelayService.appLogger.Info().
		Bool("deletes_github_webhooks_and_linear_labels", input.DeletesGithubWebhooksAndLinearLabels).
		Int("left_over_items", len(deleteResult.LeftOverItems)).
		Msg("webhook relay deleted")

	return deleteResult, nil
}

// setGithubRepositoryWebhook tries the GitHub App of each agent in a fixed order.
// listComputerProjects returns the projects of this computer for the relay client.
func (webhookRelayService *WebhookRelayService) listComputerProjects(ctx context.Context) ([]infra.ComputerProject, error) {
	projects, err := webhookRelayService.projectReadRepo.ListProjects(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.ProjectStorageFailedErrCategory, err)
	}

	computerProjects := make([]infra.ComputerProject, 0, len(projects))

	for _, project := range projects {
		computerProjects = append(computerProjects, infra.ComputerProject{
			LinearProjectUuid: project.LinearProjectUuid,
			GithubRepository:  project.GithubRepository,
		})
	}

	return computerProjects, nil
}

func (webhookRelayService *WebhookRelayService) setGithubRepositoryWebhook(ctx context.Context, githubRepository string, githubWebhookURL string) error {
	githubAppClientsByAgentKind := webhookRelayService.githubAppClientRegistry.GithubAppClientsByAgentKind()
	githubAppErrors := []error{}

	for _, githubAppAgentKind := range slices.Sorted(maps.Keys(githubAppClientsByAgentKind)) {
		err := githubAppClientsByAgentKind[githubAppAgentKind].SetRepositoryWebhook(ctx, githubRepository, &infra.GithubRepositoryWebhook{
			URL:    githubWebhookURL,
			Secret: webhookRelayService.githubWebhookSecret,
			Events: githubRepositoryWebhookEvents,
		})
		if err == nil {
			return nil
		}

		githubAppErrors = append(githubAppErrors, fmt.Errorf(githubAppErrorFormat, githubAppAgentKind, err))
	}

	if len(githubAppErrors) == 0 {
		return errors.New("the bridge has no GitHub App")
	}

	return errors.Join(githubAppErrors...)
}

// deployWebhookRelayWorker uploads the Worker to the workers.dev subdomain of the account, and stores the relay.
func (webhookRelayService *WebhookRelayService) deployWebhookRelayWorker(ctx context.Context, cloudflareAPIToken string, webhookRelay *webhookRelayModel.WebhookRelay) error {
	accountIds, err := webhookRelayService.cloudflareClient.ListAccountIds(ctx, cloudflareAPIToken)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
	}

	if webhookRelay.CloudflareAccountId == "" {
		if len(accountIds) == 0 {
			return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, errors.New("the Cloudflare login has no account"))
		}

		webhookRelay.CloudflareAccountId = accountIds[0]
	}

	if !slices.Contains(accountIds, webhookRelay.CloudflareAccountId) {
		return services.Internal(
			sentinel_errors.WebhookRelayDeployFailedErrCategory,
			errors.New("the Cloudflare login has no access to the account of the relay"),
		)
	}

	accountId := webhookRelay.CloudflareAccountId

	workersSubdomain, err := webhookRelayService.cloudflareClient.GetWorkersSubdomain(ctx, cloudflareAPIToken, accountId)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
	}

	if workersSubdomain == "" {
		randomSubdomainPart, err := services.NewRandomHex(4)
		if err != nil {
			return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
		}

		workersSubdomain = workersSubdomainPrefix + randomSubdomainPart

		if err := webhookRelayService.cloudflareClient.CreateWorkersSubdomain(
			ctx,
			cloudflareAPIToken,
			accountId,
			workersSubdomain,
		); err != nil {
			return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
		}
	}

	deployedMigrationTag, err := webhookRelayService.cloudflareClient.GetWorkerMigrationTag(
		ctx,
		cloudflareAPIToken,
		accountId,
		webhookRelayWorkerName,
	)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
	}

	workerSecretBindings := webhookRelayService.webhookRelayWorkerSecretBindings(webhookRelay)

	workerObjectBinding := infra.CloudflareWorkerBinding{
		Type:      durableObjectWorkerBindingType,
		Name:      webhookRelayObjectBindingName,
		ClassName: webhookRelayObjectClassName,
	}

	workerMetadata := infra.CloudflareWorkerMetadata{
		MainModule:        relay.WebhookRelayWorkerModuleName,
		CompatibilityDate: webhookRelayCompatibilityDate,
		Bindings:          append([]infra.CloudflareWorkerBinding{workerObjectBinding}, workerSecretBindings...),
	}

	// The migration creates the Durable Object class once. A Worker with the tag has the class already.
	if deployedMigrationTag != webhookRelayWorkerMigrationTag {
		workerMetadata.Migrations = &infra.CloudflareWorkerMigration{
			OldTag:           deployedMigrationTag,
			NewTag:           webhookRelayWorkerMigrationTag,
			NewSqliteClasses: []string{webhookRelayObjectClassName},
		}
	}

	workerUpload := &infra.CloudflareWorkerUpload{
		ModuleName:    relay.WebhookRelayWorkerModuleName,
		ModuleContent: relay.WebhookRelayWorkerScript,
		Metadata:      workerMetadata,
	}

	if err := webhookRelayService.cloudflareClient.UploadWorker(ctx, cloudflareAPIToken, accountId, webhookRelayWorkerName, workerUpload); err != nil {
		return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
	}

	if err := webhookRelayService.cloudflareClient.EnableWorkerOnWorkersSubdomain(
		ctx,
		cloudflareAPIToken,
		accountId,
		webhookRelayWorkerName,
	); err != nil {
		return services.Internal(sentinel_errors.WebhookRelayDeployFailedErrCategory, err)
	}

	webhookRelay.WorkerURL = fmt.Sprintf("https://%s.%s.workers.dev", webhookRelayWorkerName, workersSubdomain)
	webhookRelay.WorkerDeployHash = webhookRelayWorkerDeployHash(workerSecretBindings)

	if err := webhookRelayService.webhookRelayWriteRepo.SaveWebhookRelay(ctx, webhookRelay); err != nil {
		return services.Internal(sentinel_errors.WebhookRelayStorageFailedErrCategory, err)
	}

	return nil
}

// buildWebhookRelayAddresses gives a Linear address to each agent, also to an agent with no Linear app yet.
func buildWebhookRelayAddresses(workerURL string) WebhookRelayAddresses {
	webhookRelayAddresses := WebhookRelayAddresses{
		WorkerURL:                    workerURL,
		LinearWebhookURLsByAgentKind: map[agentSessionModel.AgentKindEnum]string{},
		GithubWebhookURL:             workerURL + githubWebhookPath,
	}

	for _, linearAgentKind := range []agentSessionModel.AgentKindEnum{agentSessionModel.ClaudeAgentKindEnum, agentSessionModel.CodexAgentKindEnum} {
		webhookRelayAddresses.LinearWebhookURLsByAgentKind[linearAgentKind] = workerURL + fmt.Sprintf(linearWebhookPathFormat, string(linearAgentKind))
	}

	return webhookRelayAddresses
}

// webhookRelayWorkerSecretBindings returns the relay secret, and each Linear app setting that has a value.
func (webhookRelayService *WebhookRelayService) webhookRelayWorkerSecretBindings(webhookRelay *webhookRelayModel.WebhookRelay) []infra.CloudflareWorkerBinding {
	workerSecretBindings := []infra.CloudflareWorkerBinding{
		{
			Type: secretTextWorkerBindingType,
			Name: webhookRelaySecretBindingName,
			Text: webhookRelay.RelaySecret,
		},
	}

	for _, linearAppSettingName := range linearAppWorkerSecretSettingNames {
		linearAppSettingValue := webhookRelayService.bridgeSettingsClient.ReadSetting(linearAppSettingName)
		if linearAppSettingValue == "" {
			continue
		}

		workerSecretBindings = append(workerSecretBindings, infra.CloudflareWorkerBinding{
			Type: secretTextWorkerBindingType,
			Name: linearAppSettingName,
			Text: linearAppSettingValue,
		})
	}

	return workerSecretBindings
}

// webhookRelayWorkerDeployHash changes with each change of the Worker code or of a Worker secret.
func webhookRelayWorkerDeployHash(workerSecretBindings []infra.CloudflareWorkerBinding) string {
	deployHasher := sha256.New()
	deployHasher.Write([]byte(relay.WebhookRelayWorkerScriptHash()))

	for _, workerSecretBinding := range workerSecretBindings {
		fmt.Fprintf(deployHasher, "\n%s=%s", workerSecretBinding.Name, workerSecretBinding.Text)
	}

	return hex.EncodeToString(deployHasher.Sum(nil))
}
