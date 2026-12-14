//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	projectModel "github.com/davidh16/fidi/models/project"
	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"
	"github.com/davidh16/fidi/relay"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testLinearAppSettingNames = []string{
	"LINEAR_CLAUDE_CLIENT_ID",
	"LINEAR_CLAUDE_CLIENT_SECRET",
	"LINEAR_CLAUDE_WEBHOOK_SECRET",
	"LINEAR_CODEX_CLIENT_ID",
	"LINEAR_CODEX_CLIENT_SECRET",
	"LINEAR_CODEX_WEBHOOK_SECRET",
}

// fakeCloudflareClient keeps one account with an optional workers.dev subdomain and an optional deployed Worker.
type fakeCloudflareClient struct {
	recordsMutex         sync.Mutex
	workersSubdomain     string
	createdSubdomains    []string
	deployedMigrationTag string
	workerUploads        []*infra.CloudflareWorkerUpload
	enabledWorkerNames   []string
	deletedWorkerNames   []string
}

func (fakeCloudflare *fakeCloudflareClient) ListAccountIds(ctx context.Context, apiToken string) ([]string, error) {
	return []string{"account-1"}, nil
}

func (fakeCloudflare *fakeCloudflareClient) GetWorkersSubdomain(ctx context.Context, apiToken string, accountId string) (string, error) {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	return fakeCloudflare.workersSubdomain, nil
}

func (fakeCloudflare *fakeCloudflareClient) CreateWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workersSubdomain string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.workersSubdomain = workersSubdomain
	fakeCloudflare.createdSubdomains = append(fakeCloudflare.createdSubdomains, workersSubdomain)

	return nil
}

func (fakeCloudflare *fakeCloudflareClient) GetWorkerMigrationTag(ctx context.Context, apiToken string, accountId string, workerName string) (string, error) {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	return fakeCloudflare.deployedMigrationTag, nil
}

func (fakeCloudflare *fakeCloudflareClient) UploadWorker(ctx context.Context, apiToken string, accountId string, workerName string, workerUpload *infra.CloudflareWorkerUpload) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.workerUploads = append(fakeCloudflare.workerUploads, workerUpload)

	if workerUpload.Metadata.Migrations != nil {
		fakeCloudflare.deployedMigrationTag = workerUpload.Metadata.Migrations.NewTag
	}

	return nil
}

func (fakeCloudflare *fakeCloudflareClient) EnableWorkerOnWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workerName string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.enabledWorkerNames = append(fakeCloudflare.enabledWorkerNames, workerName)

	return nil
}

func (fakeCloudflare *fakeCloudflareClient) DeleteWorker(ctx context.Context, apiToken string, accountId string, workerName string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.deletedWorkerNames = append(fakeCloudflare.deletedWorkerNames, workerName)

	return nil
}

// fakeGithubAppClient records the repository webhooks that it sets, or fails with repositoryWebhookErr.
type fakeGithubAppClient struct {
	repositoryWebhookErr           error
	repositoryWebhooksByRepository map[string]*infra.GithubRepositoryWebhook
	repositoryWebhookDeleteErr     error
	appInstallPageURL              string
	appInstalled                   bool
}

func (fakeGithubApp *fakeGithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*infra.GithubInstallationToken, error) {
	return nil, errors.New("not used")
}

func (fakeGithubApp *fakeGithubAppClient) GetBotIdentity(ctx context.Context) (*infra.GithubBotIdentity, error) {
	return nil, errors.New("not used")
}

func (fakeGithubApp *fakeGithubAppClient) GetAppInstallPageURL(ctx context.Context) (string, error) {
	return fakeGithubApp.appInstallPageURL, nil
}

func (fakeGithubApp *fakeGithubAppClient) IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error) {
	return fakeGithubApp.appInstalled, nil
}

func (fakeGithubApp *fakeGithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *infra.GithubRepositoryWebhook) error {
	if fakeGithubApp.repositoryWebhookErr != nil {
		return fakeGithubApp.repositoryWebhookErr
	}

	fakeGithubApp.repositoryWebhooksByRepository[githubRepository] = repositoryWebhook

	return nil
}

func (fakeGithubApp *fakeGithubAppClient) DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookURL string) error {
	if fakeGithubApp.repositoryWebhookDeleteErr != nil {
		return fakeGithubApp.repositoryWebhookDeleteErr
	}

	repositoryWebhook := fakeGithubApp.repositoryWebhooksByRepository[githubRepository]
	if repositoryWebhook != nil && repositoryWebhook.URL == webhookURL {
		delete(fakeGithubApp.repositoryWebhooksByRepository, githubRepository)
	}

	return nil
}

// fakeWebhookRelayComputersClient keeps the computers of the relay, and records the relay URL and secret of each request.
type fakeWebhookRelayComputersClient struct {
	relayComputers   []infra.RelayComputer
	requestRelayURLs []string
	requestSecrets   []string
	labelsDeleteErr  error
	labelsDeleted    bool
}

func (fakeComputersClient *fakeWebhookRelayComputersClient) DeleteRelayComputerLabels(ctx context.Context, relayURL string, relaySecret string) error {
	if fakeComputersClient.labelsDeleteErr != nil {
		return fakeComputersClient.labelsDeleteErr
	}

	fakeComputersClient.labelsDeleted = true

	return nil
}

func (fakeComputersClient *fakeWebhookRelayComputersClient) ListRelayComputers(ctx context.Context, relayURL string, relaySecret string) ([]infra.RelayComputer, error) {
	fakeComputersClient.requestRelayURLs = append(fakeComputersClient.requestRelayURLs, relayURL)
	fakeComputersClient.requestSecrets = append(fakeComputersClient.requestSecrets, relaySecret)

	return fakeComputersClient.relayComputers, nil
}

func (fakeComputersClient *fakeWebhookRelayComputersClient) RemoveRelayComputer(ctx context.Context, relayURL string, relaySecret string, relayComputerId string) error {
	fakeComputersClient.requestRelayURLs = append(fakeComputersClient.requestRelayURLs, relayURL)
	fakeComputersClient.requestSecrets = append(fakeComputersClient.requestSecrets, relaySecret)

	for relayComputerIndex, relayComputer := range fakeComputersClient.relayComputers {
		if relayComputer.Id == relayComputerId {
			fakeComputersClient.relayComputers = append(fakeComputersClient.relayComputers[:relayComputerIndex], fakeComputersClient.relayComputers[relayComputerIndex+1:]...)
			return nil
		}
	}

	return infra.ErrRelayComputerNotFound
}

type webhookRelayTestSetup struct {
	testDependencies    *infrastructure.TestDependencies
	webhookRelayService *webhookRelayServicePackage.WebhookRelayService
	fakeCloudflare      *fakeCloudflareClient
	claudeGithubApp     *fakeGithubAppClient
	codexGithubApp      *fakeGithubAppClient
	fakeComputersClient *fakeWebhookRelayComputersClient
}

func newWebhookRelayTestSetup(t *testing.T, fakeCloudflare *fakeCloudflareClient) *webhookRelayTestSetup {
	t.Helper()

	// The setup saves the token in the data folder, so each test gets its own home folder.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("GITHUB_WEBHOOK_SECRET", "github-webhook-secret")

	for _, linearAppSettingName := range testLinearAppSettingNames {
		t.Setenv(linearAppSettingName, "")
	}

	testDependencies := infrastructure.NewTestDependencies(t)
	claudeGithubApp := &fakeGithubAppClient{
		appInstalled:                   true,
		repositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{},
	}

	codexGithubApp := &fakeGithubAppClient{
		appInstalled:                   true,
		repositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{},
	}

	fakeComputersClient := &fakeWebhookRelayComputersClient{
		relayComputers: []infra.RelayComputer{
			{
				Id:   "computer-linux",
				Name: "linux",
			},
			{
				Id:        "computer-mac",
				Name:      "mac",
				Connected: true,
			},
		},
	}

	webhookRelayService := webhookRelayServicePackage.NewWebhookRelayService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.WebhookRelayReadRepo,
		testDependencies.CentralRepo.WebhookRelayWriteRepo,
		fakeCloudflare,
		infra.NewWebhookRelayClient(infra.NewWebhookRelayOutbox(), testDependencies.AppLogger),
		fakeComputersClient,
		infra.NewGithubAppClientRegistry(map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: claudeGithubApp,
			agentSessionModel.CodexAgentKindEnum:  codexGithubApp,
		}),
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.ProjectWriteRepo,
		infra.NewBridgeSettingsClient(),
	)

	return &webhookRelayTestSetup{
		testDependencies:    testDependencies,
		webhookRelayService: webhookRelayService,
		fakeCloudflare:      fakeCloudflare,
		claudeGithubApp:     claudeGithubApp,
		codexGithubApp:      codexGithubApp,
		fakeComputersClient: fakeComputersClient,
	}
}

func (testSetup *webhookRelayTestSetup) storedWebhookRelay(t *testing.T) *webhookRelayModel.WebhookRelay {
	t.Helper()

	webhookRelay, err := testSetup.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	require.NotNil(t, webhookRelay)

	return webhookRelay
}

func (testSetup *webhookRelayTestSetup) storedProject(t *testing.T, githubRepository string) *projectModel.Project {
	t.Helper()

	storedProject, err := testSetup.testDependencies.CentralRepo.ProjectReadRepo.GetProjectByGithubRepository(context.Background(), githubRepository)
	require.NoError(t, err)
	require.NotNil(t, storedProject)

	return storedProject
}

func setUpTestWebhookRelay(t *testing.T, testSetup *webhookRelayTestSetup) *webhookRelayServicePackage.SetUpWebhookRelayResult {
	t.Helper()

	setUpResult, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareAPIToken: "cloudflare-token",
	})
	require.NoError(t, err)

	return setUpResult
}

func createTestProject(t *testing.T, testSetup *webhookRelayTestSetup, githubRepository string) {
	t.Helper()

	require.NoError(t, testSetup.testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                uuid.NewString(),
		LinearProjectUuid:   uuid.NewString(),
		Name:                githubRepository,
		GithubRepository:    githubRepository,
		LocalRepositoryPath: t.TempDir(),
	}))
}

func markStoredWorkerCodeAsOld(t *testing.T, testSetup *webhookRelayTestSetup) {
	t.Helper()

	webhookRelay := testSetup.storedWebhookRelay(t)
	webhookRelay.WorkerDeployHash = "old-hash"
	require.NoError(t, testSetup.testDependencies.CentralRepo.WebhookRelayWriteRepo.SaveWebhookRelay(context.Background(), webhookRelay))
}

func TestSetUpWebhookRelay_Success_WhenAccountIsNew(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	require.Len(t, testSetup.fakeCloudflare.createdSubdomains, 1)
	createdSubdomain := testSetup.fakeCloudflare.createdSubdomains[0]
	assert.Regexp(t, regexp.MustCompile(`^agent-bridge-[0-9a-f]{8}$`), createdSubdomain)

	workerURL := "https://coding-agent-bridge-relay." + createdSubdomain + ".workers.dev"
	assert.Equal(t, workerURL, setUpResult.WorkerURL)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]string{
		agentSessionModel.ClaudeAgentKindEnum: workerURL + "/api/v1/webhooks/linear/claude",
		agentSessionModel.CodexAgentKindEnum:  workerURL + "/api/v1/webhooks/linear/codex",
	}, setUpResult.LinearWebhookURLsByAgentKind)

	require.Len(t, testSetup.fakeCloudflare.workerUploads, 1)
	workerUpload := testSetup.fakeCloudflare.workerUploads[0]
	assert.Equal(t, relay.WebhookRelayWorkerScript, workerUpload.ModuleContent)
	assert.Equal(t, &infra.CloudflareWorkerMigration{
		NewTag:           "v1",
		NewSqliteClasses: []string{"WebhookRelay"},
	}, workerUpload.Metadata.Migrations)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.enabledWorkerNames)

	webhookRelay := testSetup.storedWebhookRelay(t)
	assert.Equal(t, workerURL, webhookRelay.WorkerURL)
	assert.Equal(t, "account-1", webhookRelay.CloudflareAccountId)
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), webhookRelay.RelaySecret)
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), webhookRelay.WorkerDeployHash)
	assert.Equal(t, []infra.CloudflareWorkerBinding{
		{
			Type:      "durable_object_namespace",
			Name:      "WEBHOOK_RELAY",
			ClassName: "WebhookRelay",
		},
		{
			Type: "secret_text",
			Name: "RELAY_SECRET",
			Text: webhookRelay.RelaySecret,
		},
	}, workerUpload.Metadata.Bindings)

	assert.Equal(t, workerURL+"/api/v1/webhooks/github", setUpResult.GithubWebhookURL)
}

func TestSetUpWebhookRelay_Success_WhenProjectWebhooksAreConnected(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	createTestProject(t, testSetup, "davidh16/second-repository")

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.ElementsMatch(t, []string{"davidh16/political-spotlight", "davidh16/second-repository"}, setUpResult.ConnectedGithubRepositories)
	assert.Equal(t, &infra.GithubRepositoryWebhook{
		URL:    "https://coding-agent-bridge-relay.david.workers.dev/api/v1/webhooks/github",
		Secret: "github-webhook-secret",
		Events: []string{"pull_request", "issue_comment", "pull_request_review", "pull_request_review_comment"},
	}, testSetup.claudeGithubApp.repositoryWebhooksByRepository["davidh16/political-spotlight"])
	assert.Empty(t, testSetup.codexGithubApp.repositoryWebhooksByRepository)
}

func TestSetUpWebhookRelay_Success_WhenRelayIsSetUpAgain(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	firstRelaySecret := testSetup.storedWebhookRelay(t).RelaySecret

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.Empty(t, testSetup.fakeCloudflare.createdSubdomains)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", setUpResult.WorkerURL)
	assert.Equal(t, firstRelaySecret, testSetup.storedWebhookRelay(t).RelaySecret)

	require.Len(t, testSetup.fakeCloudflare.workerUploads, 2)
	assert.Nil(t, testSetup.fakeCloudflare.workerUploads[1].Metadata.Migrations)
}

func TestSetUpWebhookRelay_Success_WhenOnlyCodexAppHasWebhookPermission(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.Equal(t, []string{"davidh16/political-spotlight"}, setUpResult.ConnectedGithubRepositories)
	assert.Contains(t, testSetup.codexGithubApp.repositoryWebhooksByRepository, "davidh16/political-spotlight")
	assert.True(t, testSetup.storedProject(t, "davidh16/political-spotlight").GithubWebhookSet)
}

func TestSetUpWebhookRelay_Success_WhenNoAppHasWebhookPermission(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")
	testSetup.codexGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.Empty(t, setUpResult.ConnectedGithubRepositories)
	repositoryWebhookErr := setUpResult.GithubWebhookErrorsByRepository["davidh16/political-spotlight"]
	require.Error(t, repositoryWebhookErr)
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Claude: GitHub answered 403")
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Codex: GitHub answered 403")
	assert.False(t, testSetup.storedProject(t, "davidh16/political-spotlight").GithubWebhookSet)
}

func TestSetUpWebhookRelay_Success_WhenTokenIsSavedForUpdates(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Equal(t, "cloudflare-token", savedSettingValuesByName["CLOUDFLARE_API_TOKEN"])
}

func TestSetUpWebhookRelay_Failure_WhenTokenIsMissing(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	_, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{})
	infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
	assert.Empty(t, testSetup.fakeCloudflare.workerUploads)
}

func TestPrepareWebhookRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelay)
	assert.Empty(t, testSetup.fakeCloudflare.workerUploads)
	assert.False(t, testSetup.webhookRelayService.GetWebhookRelayConnectionState().RelayIsSetUp)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeIsCurrent(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerURL)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 1)

	webhookRelayConnectionState := testSetup.webhookRelayService.GetWebhookRelayConnectionState()
	assert.True(t, webhookRelayConnectionState.RelayIsSetUp)
	assert.False(t, webhookRelayConnectionState.IsConnected)
	assert.NotEmpty(t, webhookRelayConnectionState.ComputerId)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeChanged(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	currentDeployHash := testSetup.storedWebhookRelay(t).WorkerDeployHash
	markStoredWorkerCodeAsOld(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 2)
	assert.Equal(t, currentDeployHash, webhookRelay.WorkerDeployHash)
	assert.Equal(t, currentDeployHash, testSetup.storedWebhookRelay(t).WorkerDeployHash)
}

func TestPrepareWebhookRelay_Success_WhenLinearAppSecretChanged(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	t.Setenv("LINEAR_CLAUDE_CLIENT_ID", "claude-client-id")
	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "claude-client-secret")
	setUpTestWebhookRelay(t, testSetup)
	firstDeployHash := testSetup.storedWebhookRelay(t).WorkerDeployHash

	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "new-claude-client-secret")
	t.Setenv("LINEAR_CODEX_WEBHOOK_SECRET", "codex-webhook-secret")

	_, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	require.Len(t, testSetup.fakeCloudflare.workerUploads, 2)
	assert.NotEqual(t, firstDeployHash, testSetup.storedWebhookRelay(t).WorkerDeployHash)

	newWorkerBindings := testSetup.fakeCloudflare.workerUploads[1].Metadata.Bindings
	assert.Equal(t, []infra.CloudflareWorkerBinding{
		{
			Type: "secret_text",
			Name: "LINEAR_CLAUDE_CLIENT_ID",
			Text: "claude-client-id",
		},
		{
			Type: "secret_text",
			Name: "LINEAR_CLAUDE_CLIENT_SECRET",
			Text: "new-claude-client-secret",
		},
		{
			Type: "secret_text",
			Name: "LINEAR_CODEX_WEBHOOK_SECRET",
			Text: "codex-webhook-secret",
		},
	}, newWorkerBindings[2:])

	_, err = testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 2)
}

func TestPrepareWebhookRelay_Success_WhenUpdateFailsOldWorkerStays(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	markStoredWorkerCodeAsOld(t, testSetup)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerURL)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 1)
	assert.Equal(t, "old-hash", testSetup.storedWebhookRelay(t).WorkerDeployHash)
}

func TestGetWebhookRelayAddresses_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	webhookRelayAddresses, err := testSetup.webhookRelayService.GetWebhookRelayAddresses(context.Background())
	require.NoError(t, err)
	require.NotNil(t, webhookRelayAddresses)

	workerURL := "https://coding-agent-bridge-relay.david.workers.dev"
	assert.Equal(t, &webhookRelayServicePackage.WebhookRelayAddresses{
		WorkerURL: workerURL,
		LinearWebhookURLsByAgentKind: map[agentSessionModel.AgentKindEnum]string{
			agentSessionModel.ClaudeAgentKindEnum: workerURL + "/api/v1/webhooks/linear/claude",
			agentSessionModel.CodexAgentKindEnum:  workerURL + "/api/v1/webhooks/linear/codex",
		},
		GithubWebhookURL: workerURL + "/api/v1/webhooks/github",
	}, webhookRelayAddresses)
}

func TestGetWebhookRelayAddresses_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	webhookRelayAddresses, err := testSetup.webhookRelayService.GetWebhookRelayAddresses(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelayAddresses)
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	createTestProject(t, testSetup, "davidh16/new-repository")

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/new-repository",
	})
	require.NoError(t, err)
	assert.True(t, connectedToRelay)
	assert.True(t, testSetup.storedProject(t, "davidh16/new-repository").GithubWebhookSet)
	assert.Equal(
		t,
		"https://coding-agent-bridge-relay.david.workers.dev/api/v1/webhooks/github",
		testSetup.claudeGithubApp.repositoryWebhooksByRepository["davidh16/new-repository"].URL,
	)
}

func TestConnectGithubRepositoryToRelay_Failure_WhenNoAppIsInstalled(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	createTestProject(t, testSetup, "davidh16/new-repository")
	testSetup.claudeGithubApp.repositoryWebhookErr = fmt.Errorf("GitHub App 1 on davidh16/new-repository: %w", infra.ErrGithubAppNotInstalled)
	testSetup.codexGithubApp.repositoryWebhookErr = fmt.Errorf("GitHub App 2 on davidh16/new-repository: %w", infra.ErrGithubAppNotInstalled)

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/new-repository",
	})

	assert.False(t, connectedToRelay)
	assert.ErrorIs(t, err, infra.ErrGithubAppNotInstalled)

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, sentinel_errors.GithubAppNotInstalledErrCategory, businessError.ErrorCategory)
	assert.Equal(t, "The GitHub apps of the agents are not installed on davidh16/new-repository.", businessError.Message)
	assert.False(t, testSetup.storedProject(t, "davidh16/new-repository").GithubWebhookSet)
}

func TestConnectGithubRepositoryToRelay_Failure_WhenProjectIsUnknown(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/unknown-repository",
	})

	assert.False(t, connectedToRelay)

	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.ProjectNotFoundErrCategory)
	assert.Empty(t, testSetup.claudeGithubApp.repositoryWebhooksByRepository)
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/new-repository",
	})
	require.NoError(t, err)
	assert.False(t, connectedToRelay)
	assert.Empty(t, testSetup.claudeGithubApp.repositoryWebhooksByRepository)
}

func TestGetGithubAppInstallStates_Success_WhenOnlyCodexAppIsInstalled(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})
	testSetup.claudeGithubApp.appInstallPageURL = "https://github.com/apps/claude-agent/installations/new"
	testSetup.claudeGithubApp.appInstalled = false
	testSetup.codexGithubApp.appInstallPageURL = "https://github.com/apps/codex-agent/installations/new"

	githubAppInstallStatesByAgentKind, err := testSetup.webhookRelayService.GetGithubAppInstallStates(context.Background(), &webhookRelayServicePackage.GetGithubAppInstallStatesInput{
		GithubRepository: "davidh16/new-repository",
	})
	require.NoError(t, err)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]*webhookRelayServicePackage.GithubAppInstallState{
		agentSessionModel.ClaudeAgentKindEnum: {
			Installed:      false,
			InstallPageURL: "https://github.com/apps/claude-agent/installations/new",
		},
		agentSessionModel.CodexAgentKindEnum: {
			Installed:      true,
			InstallPageURL: "https://github.com/apps/codex-agent/installations/new",
		},
	}, githubAppInstallStatesByAgentKind)
}

func TestListRelayComputers_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	relayComputers, err := testSetup.webhookRelayService.ListRelayComputers(context.Background())
	require.NoError(t, err)

	webhookRelay := testSetup.storedWebhookRelay(t)
	assert.Equal(t, []webhookRelayServicePackage.RelayComputer{
		{
			Id:                 "computer-linux",
			Name:               "linux",
			GithubRepositories: []string{},
			LastSeenAt:         time.UnixMilli(0),
		},
		{
			Id:                 "computer-mac",
			Name:               "mac",
			GithubRepositories: []string{},
			Connected:          true,
			LastSeenAt:         time.UnixMilli(0),
		},
	}, relayComputers)
	assert.Equal(t, []string{webhookRelay.WorkerURL}, testSetup.fakeComputersClient.requestRelayURLs)
	assert.Equal(t, []string{webhookRelay.RelaySecret}, testSetup.fakeComputersClient.requestSecrets)
}

func TestListRelayComputers_NotFound_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	_, err := testSetup.webhookRelayService.ListRelayComputers(context.Background())
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.WebhookRelayNotSetUpErrCategory)
}

func TestRemoveRelayComputer_Success_WhenComputerExists(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	require.NoError(t, testSetup.webhookRelayService.RemoveRelayComputer(context.Background(), &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerId: "computer-linux",
	}))

	assert.Equal(t, []infra.RelayComputer{{
		Id:        "computer-mac",
		Name:      "mac",
		Connected: true,
	}}, testSetup.fakeComputersClient.relayComputers)
}

func TestRemoveRelayComputer_NotFound_WhenComputerIsUnknown(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	err := testSetup.webhookRelayService.RemoveRelayComputer(context.Background(), &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerId: "computer-unknown",
	})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.RelayComputerNotFoundErrCategory)
}

func TestDeleteWebhookRelay_Success_WhenOnlyTheWorkerIsDeleted(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.relayComputers = nil

	deleteResult, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{})
	require.NoError(t, err)

	assert.Empty(t, deleteResult.LeftOverItems)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.deletedWorkerNames)
	assert.False(t, testSetup.fakeComputersClient.labelsDeleted)
	assert.Contains(t, testSetup.claudeGithubApp.repositoryWebhooksByRepository, "davidh16/political-spotlight")

	webhookRelay, err := testSetup.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelay)
}

func TestDeleteWebhookRelay_Success_WhenEverythingIsDeleted(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.relayComputers = nil

	deleteResult, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: true,
	})
	require.NoError(t, err)

	assert.Empty(t, deleteResult.LeftOverItems)
	assert.True(t, testSetup.fakeComputersClient.labelsDeleted)
	assert.Empty(t, testSetup.claudeGithubApp.repositoryWebhooksByRepository)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.deletedWorkerNames)
}

func TestDeleteWebhookRelay_Success_WhenLabelsAndWebhooksFail(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.relayComputers = nil
	testSetup.fakeComputersClient.labelsDeleteErr = errors.New("Linear is down")
	testSetup.claudeGithubApp.repositoryWebhookDeleteErr = errors.New("GitHub is down")
	testSetup.codexGithubApp.repositoryWebhookDeleteErr = errors.New("GitHub is down")

	deleteResult, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: true,
	})
	require.NoError(t, err)

	leftOverItemDescriptions := []string{}

	for _, leftOverItem := range deleteResult.LeftOverItems {
		leftOverItemDescriptions = append(leftOverItemDescriptions, leftOverItem.ItemDescription)
	}

	assert.Equal(t, []string{"The Computer labels in Linear", "The relay webhook of davidh16/political-spotlight"}, leftOverItemDescriptions)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.deletedWorkerNames)
}

func TestDeleteWebhookRelay_BadRequest_WhenComputersUseTheRelay(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{
		workersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	_, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.WebhookRelayHasComputersErrCategory)
	assert.Empty(t, testSetup.fakeCloudflare.deletedWorkerNames)
	assert.NotNil(t, testSetup.storedWebhookRelay(t))
}
