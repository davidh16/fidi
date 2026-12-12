//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"testing"

	"github.com/davidh16/coding-agent-bridge/bridge_data"
	"github.com/davidh16/coding-agent-bridge/infra"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	webhookRelayModel "github.com/davidh16/coding-agent-bridge/models/webhook_relay"
	"github.com/davidh16/coding-agent-bridge/relay"
	"github.com/davidh16/coding-agent-bridge/services"
	webhookRelayServicePackage "github.com/davidh16/coding-agent-bridge/services/webhook_relay"
	"github.com/davidh16/coding-agent-bridge/tests/infrastructure"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCloudflareClient keeps one account with an optional workers.dev subdomain and an optional deployed Worker.
type fakeCloudflareClient struct {
	mutex                sync.Mutex
	workersSubdomain     string
	createdSubdomains    []string
	deployedMigrationTag string
	workerUploads        []*infra.CloudflareWorkerUpload
	enabledWorkerNames   []string
}

func (fakeCloudflare *fakeCloudflareClient) ListAccountIds(ctx context.Context, apiToken string) ([]string, error) {
	return []string{"account-1"}, nil
}

func (fakeCloudflare *fakeCloudflareClient) GetWorkersSubdomain(ctx context.Context, apiToken string, accountId string) (string, error) {
	fakeCloudflare.mutex.Lock()
	defer fakeCloudflare.mutex.Unlock()

	return fakeCloudflare.workersSubdomain, nil
}

func (fakeCloudflare *fakeCloudflareClient) CreateWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workersSubdomain string) error {
	fakeCloudflare.mutex.Lock()
	defer fakeCloudflare.mutex.Unlock()

	fakeCloudflare.workersSubdomain = workersSubdomain
	fakeCloudflare.createdSubdomains = append(fakeCloudflare.createdSubdomains, workersSubdomain)

	return nil
}

func (fakeCloudflare *fakeCloudflareClient) GetWorkerMigrationTag(ctx context.Context, apiToken string, accountId string, workerName string) (string, error) {
	fakeCloudflare.mutex.Lock()
	defer fakeCloudflare.mutex.Unlock()

	return fakeCloudflare.deployedMigrationTag, nil
}

func (fakeCloudflare *fakeCloudflareClient) UploadWorker(ctx context.Context, apiToken string, accountId string, workerName string, workerUpload *infra.CloudflareWorkerUpload) error {
	fakeCloudflare.mutex.Lock()
	defer fakeCloudflare.mutex.Unlock()

	fakeCloudflare.workerUploads = append(fakeCloudflare.workerUploads, workerUpload)

	if workerUpload.Metadata.Migrations != nil {
		fakeCloudflare.deployedMigrationTag = workerUpload.Metadata.Migrations.NewTag
	}

	return nil
}

func (fakeCloudflare *fakeCloudflareClient) EnableWorkerOnWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workerName string) error {
	fakeCloudflare.mutex.Lock()
	defer fakeCloudflare.mutex.Unlock()

	fakeCloudflare.enabledWorkerNames = append(fakeCloudflare.enabledWorkerNames, workerName)

	return nil
}

// fakeGithubAppClient records the repository webhooks that it sets, or fails with repositoryWebhookErr.
type fakeGithubAppClient struct {
	repositoryWebhookErr           error
	repositoryWebhooksByRepository map[string]*infra.GithubRepositoryWebhook
}

func (fakeGithubApp *fakeGithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*infra.GithubInstallationToken, error) {
	return nil, errors.New("not used")
}

func (fakeGithubApp *fakeGithubAppClient) GetBotIdentity(ctx context.Context) (*infra.GithubBotIdentity, error) {
	return nil, errors.New("not used")
}

func (fakeGithubApp *fakeGithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *infra.GithubRepositoryWebhook) error {
	if fakeGithubApp.repositoryWebhookErr != nil {
		return fakeGithubApp.repositoryWebhookErr
	}

	fakeGithubApp.repositoryWebhooksByRepository[githubRepository] = repositoryWebhook

	return nil
}

type webhookRelayTestSetup struct {
	testDependencies    *infrastructure.TestDependencies
	webhookRelayService *webhookRelayServicePackage.WebhookRelayService
	fakeCloudflare      *fakeCloudflareClient
	claudeGithubApp     *fakeGithubAppClient
	codexGithubApp      *fakeGithubAppClient
}

func newWebhookRelayTestSetup(t *testing.T, fakeCloudflare *fakeCloudflareClient) *webhookRelayTestSetup {
	t.Helper()

	// The setup saves the token in the data folder, so each test gets its own home folder.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLOUDFLARE_API_TOKEN", "")

	testDependencies := infrastructure.NewTestDependencies(t)
	claudeGithubApp := &fakeGithubAppClient{repositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{}}
	codexGithubApp := &fakeGithubAppClient{repositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{}}

	webhookRelayService := webhookRelayServicePackage.NewWebhookRelayService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.WebhookRelayReadRepo,
		testDependencies.CentralRepo.WebhookRelayWriteRepo,
		fakeCloudflare,
		infra.NewGithubAppClientRegistry(map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: claudeGithubApp,
			agentSessionModel.CodexAgentKindEnum:  codexGithubApp,
		}),
		testDependencies.CentralRepo.ProjectReadRepo,
		"github-webhook-secret",
	)

	return &webhookRelayTestSetup{
		testDependencies:    testDependencies,
		webhookRelayService: webhookRelayService,
		fakeCloudflare:      fakeCloudflare,
		claudeGithubApp:     claudeGithubApp,
		codexGithubApp:      codexGithubApp,
	}
}

func (testSetup *webhookRelayTestSetup) storedWebhookRelay(t *testing.T) *webhookRelayModel.WebhookRelay {
	t.Helper()

	webhookRelay, err := testSetup.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	require.NotNil(t, webhookRelay)

	return webhookRelay
}

func setUpTestWebhookRelay(t *testing.T, testSetup *webhookRelayTestSetup) *webhookRelayServicePackage.SetUpWebhookRelayResult {
	t.Helper()

	setUpResult, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareAPIToken: "cloudflare-token",
	})
	require.NoError(t, err)

	return setUpResult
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
	assert.Equal(t, &infra.CloudflareWorkerMigration{NewTag: "v1", NewSqliteClasses: []string{"WebhookRelay"}}, workerUpload.Metadata.Migrations)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.enabledWorkerNames)

	webhookRelay := testSetup.storedWebhookRelay(t)
	assert.Equal(t, workerURL, webhookRelay.WorkerURL)
	assert.Equal(t, "account-1", webhookRelay.CloudflareAccountId)
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), webhookRelay.RelaySecret)
	assert.Equal(t, relay.WebhookRelayWorkerScriptHash(), webhookRelay.WorkerScriptHash)
	assert.Equal(t, "secret_text", workerUpload.Metadata.Bindings[1].Type)
	assert.Equal(t, webhookRelay.RelaySecret, workerUpload.Metadata.Bindings[1].Text)

	assert.Equal(t, workerURL+"/api/v1/webhooks/github", setUpResult.GithubWebhookURL)
}

func TestSetUpWebhookRelay_Success_WhenProjectWebhooksAreConnected(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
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
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})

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
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.Equal(t, []string{"davidh16/political-spotlight"}, setUpResult.ConnectedGithubRepositories)
	assert.Contains(t, testSetup.codexGithubApp.repositoryWebhooksByRepository, "davidh16/political-spotlight")
}

func TestSetUpWebhookRelay_Success_WhenNoAppHasWebhookPermission(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")
	testSetup.codexGithubApp.repositoryWebhookErr = errors.New("GitHub answered 403")

	setUpResult := setUpTestWebhookRelay(t, testSetup)

	assert.Empty(t, setUpResult.ConnectedGithubRepositories)
	repositoryWebhookErr := setUpResult.GithubWebhookErrorsByRepository["davidh16/political-spotlight"]
	require.Error(t, repositoryWebhookErr)
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Claude: GitHub answered 403")
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Codex: GitHub answered 403")
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	setUpTestWebhookRelay(t, testSetup)

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), "davidh16/new-repository")

	require.NoError(t, err)
	assert.True(t, connectedToRelay)
	assert.Equal(
		t,
		"https://coding-agent-bridge-relay.david.workers.dev/api/v1/webhooks/github",
		testSetup.claudeGithubApp.repositoryWebhooksByRepository["davidh16/new-repository"].URL,
	)
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), "davidh16/new-repository")

	require.NoError(t, err)
	assert.False(t, connectedToRelay)
	assert.Empty(t, testSetup.claudeGithubApp.repositoryWebhooksByRepository)
}

func TestPrepareWebhookRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{})

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())

	require.NoError(t, err)
	assert.Nil(t, webhookRelay)
	assert.Empty(t, testSetup.fakeCloudflare.workerUploads)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeIsCurrent(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	setUpTestWebhookRelay(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerURL)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 1)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeChanged(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	setUpTestWebhookRelay(t, testSetup)
	markStoredWorkerCodeAsOld(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())

	require.NoError(t, err)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 2)
	assert.Equal(t, relay.WebhookRelayWorkerScriptHash(), webhookRelay.WorkerScriptHash)
	assert.Equal(t, relay.WebhookRelayWorkerScriptHash(), testSetup.storedWebhookRelay(t).WorkerScriptHash)
}

func TestPrepareWebhookRelay_Success_WhenUpdateFailsOldWorkerStays(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
	setUpTestWebhookRelay(t, testSetup)
	markStoredWorkerCodeAsOld(t, testSetup)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerURL)
	assert.Len(t, testSetup.fakeCloudflare.workerUploads, 1)
	assert.Equal(t, "old-hash", testSetup.storedWebhookRelay(t).WorkerScriptHash)
}

func markStoredWorkerCodeAsOld(t *testing.T, testSetup *webhookRelayTestSetup) {
	t.Helper()

	webhookRelay := testSetup.storedWebhookRelay(t)
	webhookRelay.WorkerScriptHash = "old-hash"
	require.NoError(t, testSetup.testDependencies.CentralRepo.WebhookRelayWriteRepo.SaveWebhookRelay(context.Background(), webhookRelay))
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

func TestSetUpWebhookRelay_Success_WhenTokenIsSavedForUpdates(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})

	setUpTestWebhookRelay(t, testSetup)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Equal(t, "cloudflare-token", savedSettingValuesByName["CLOUDFLARE_API_TOKEN"])
}

func TestSetUpWebhookRelay_Failure_WhenTokenIsMissing(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})

	_, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{})

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, http.StatusBadRequest, businessError.Status)
	assert.Empty(t, testSetup.fakeCloudflare.workerUploads)
}

func TestGetWebhookRelayAddresses_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &fakeCloudflareClient{workersSubdomain: "david"})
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
