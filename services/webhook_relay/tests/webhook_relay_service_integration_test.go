//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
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

type webhookRelayTestSetup struct {
	testDependencies    *infrastructure.TestDependencies
	webhookRelayService *webhookRelayServicePackage.WebhookRelayService
	fakeCloudflare      *infratest.FakeCloudflareClient
	claudeGithubApp     *infratest.FakeGithubAppClient
	codexGithubApp      *infratest.FakeGithubAppClient
	fakeComputersClient *infratest.FakeWebhookRelayComputersClient
}

func newWebhookRelayTestSetup(t *testing.T, fakeCloudflare *infratest.FakeCloudflareClient) *webhookRelayTestSetup {
	t.Helper()

	// Each test gets its own home folder.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("GITHUB_WEBHOOK_SECRET", "github-webhook-secret")

	for _, linearAppSettingName := range testLinearAppSettingNames {
		t.Setenv(linearAppSettingName, "")
	}

	testDependencies := infrastructure.NewTestDependencies(t)
	claudeGithubApp := &infratest.FakeGithubAppClient{
		AppInstalled:                   true,
		RepositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{},
	}

	codexGithubApp := &infratest.FakeGithubAppClient{
		AppInstalled:                   true,
		RepositoryWebhooksByRepository: map[string]*infra.GithubRepositoryWebhook{},
	}

	fakeComputersClient := &infratest.FakeWebhookRelayComputersClient{
		RelayComputers: []infra.RelayComputer{
			{
				Uuid: "computer-linux",
				Name: "linux",
			},
			{
				Uuid:      "computer-mac",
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

func TestSetUpWebhookRelay_Success_WhenAccountIsNew(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})

	setUpOutput := setUpTestWebhookRelay(t, testSetup)

	require.Len(t, testSetup.fakeCloudflare.CreatedSubdomains, 1)
	createdSubdomain := testSetup.fakeCloudflare.CreatedSubdomains[0]
	assert.Regexp(t, regexp.MustCompile(`^agent-bridge-[0-9a-f]{8}$`), createdSubdomain)

	workerUrl := "https://coding-agent-bridge-relay." + createdSubdomain + ".workers.dev"
	assert.Equal(t, workerUrl, setUpOutput.WorkerUrl)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]string{
		agentSessionModel.ClaudeAgentKindEnum: workerUrl + "/api/v1/webhooks/linear/claude",
		agentSessionModel.CodexAgentKindEnum:  workerUrl + "/api/v1/webhooks/linear/codex",
	}, setUpOutput.LinearWebhookUrlsByAgentKind)

	require.Len(t, testSetup.fakeCloudflare.WorkerUploads, 1)
	workerUpload := testSetup.fakeCloudflare.WorkerUploads[0]
	assert.Equal(t, relay.WebhookRelayWorkerScript, workerUpload.ModuleContent)
	assert.Equal(t, &infra.CloudflareWorkerMigration{
		NewTag:           "v1",
		NewSqliteClasses: []string{"WebhookRelay"},
	}, workerUpload.Metadata.Migrations)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.EnabledWorkerNames)

	webhookRelay := testSetup.storedWebhookRelay(t)
	assert.Equal(t, workerUrl, webhookRelay.WorkerUrl)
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

	assert.Equal(t, workerUrl+"/api/v1/webhooks/github", setUpOutput.GithubWebhookUrl)
}

func TestSetUpWebhookRelay_Success_WhenProjectWebhooksAreConnected(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	createTestProject(t, testSetup, "davidh16/second-repository")

	setUpOutput := setUpTestWebhookRelay(t, testSetup)

	assert.ElementsMatch(t, []string{"davidh16/political-spotlight", "davidh16/second-repository"}, setUpOutput.ConnectedGithubRepositories)
	assert.Equal(t, &infra.GithubRepositoryWebhook{
		Url:    "https://coding-agent-bridge-relay.david.workers.dev/api/v1/webhooks/github",
		Secret: "github-webhook-secret",
		Events: []string{"pull_request", "issue_comment", "pull_request_review", "pull_request_review_comment"},
	}, testSetup.claudeGithubApp.RepositoryWebhooksByRepository["davidh16/political-spotlight"])
	assert.Empty(t, testSetup.codexGithubApp.RepositoryWebhooksByRepository)
}

func TestSetUpWebhookRelay_Success_WhenRelayIsSetUpAgain(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	firstRelaySecret := testSetup.storedWebhookRelay(t).RelaySecret

	setUpOutput := setUpTestWebhookRelay(t, testSetup)

	assert.Empty(t, testSetup.fakeCloudflare.CreatedSubdomains)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", setUpOutput.WorkerUrl)
	assert.Equal(t, firstRelaySecret, testSetup.storedWebhookRelay(t).RelaySecret)

	require.Len(t, testSetup.fakeCloudflare.WorkerUploads, 2)
	assert.Nil(t, testSetup.fakeCloudflare.WorkerUploads[1].Metadata.Migrations)
}

func TestSetUpWebhookRelay_Success_WhenOnlyCodexAppHasWebhookPermission(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.RepositoryWebhookErr = errors.New("GitHub answered 403")

	setUpOutput := setUpTestWebhookRelay(t, testSetup)

	assert.Equal(t, []string{"davidh16/political-spotlight"}, setUpOutput.ConnectedGithubRepositories)
	assert.Contains(t, testSetup.codexGithubApp.RepositoryWebhooksByRepository, "davidh16/political-spotlight")
	assert.True(t, testSetup.storedProject(t, "davidh16/political-spotlight").GithubWebhookSet)
}

func TestSetUpWebhookRelay_Success_WhenNoAppHasWebhookPermission(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	testSetup.claudeGithubApp.RepositoryWebhookErr = errors.New("GitHub answered 403")
	testSetup.codexGithubApp.RepositoryWebhookErr = errors.New("GitHub answered 403")

	setUpOutput := setUpTestWebhookRelay(t, testSetup)

	assert.Empty(t, setUpOutput.ConnectedGithubRepositories)
	repositoryWebhookErr := setUpOutput.GithubWebhookErrorsByRepository["davidh16/political-spotlight"]
	require.Error(t, repositoryWebhookErr)
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Claude: GitHub answered 403")
	assert.Contains(t, repositoryWebhookErr.Error(), "GitHub App of Codex: GitHub answered 403")
	assert.False(t, testSetup.storedProject(t, "davidh16/political-spotlight").GithubWebhookSet)
}

func TestSetUpWebhookRelay_Success_WhenTokenIsSavedForUpdates(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Equal(t, "cloudflare-token", savedSettingValuesByName["CLOUDFLARE_API_TOKEN"])
}

func TestSetUpWebhookRelay_Failure_WhenTokenIsMissing(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	_, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{})
	infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
	assert.Empty(t, testSetup.fakeCloudflare.WorkerUploads)
}

func TestPrepareWebhookRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelay)
	assert.Empty(t, testSetup.fakeCloudflare.WorkerUploads)
	assert.False(t, testSetup.webhookRelayService.GetWebhookRelayConnectionState(context.Background()).RelayIsSetUp)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeIsCurrent(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerUrl)
	assert.Len(t, testSetup.fakeCloudflare.WorkerUploads, 1)

	webhookRelayConnectionState := testSetup.webhookRelayService.GetWebhookRelayConnectionState(context.Background())
	assert.True(t, webhookRelayConnectionState.RelayIsSetUp)
	assert.False(t, webhookRelayConnectionState.IsConnected)
	assert.NotEmpty(t, webhookRelayConnectionState.ComputerUuid)
}

func TestPrepareWebhookRelay_Success_WhenWorkerCodeChanged(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	currentDeployHash := testSetup.storedWebhookRelay(t).WorkerDeployHash
	markStoredWorkerCodeAsOld(t, testSetup)

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Len(t, testSetup.fakeCloudflare.WorkerUploads, 2)
	assert.Equal(t, currentDeployHash, webhookRelay.WorkerDeployHash)
	assert.Equal(t, currentDeployHash, testSetup.storedWebhookRelay(t).WorkerDeployHash)
}

func TestPrepareWebhookRelay_Success_WhenLinearAppSecretChanged(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	t.Setenv("LINEAR_CLAUDE_CLIENT_ID", "claude-client-id")
	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "claude-client-secret")
	setUpTestWebhookRelay(t, testSetup)
	firstDeployHash := testSetup.storedWebhookRelay(t).WorkerDeployHash

	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "new-claude-client-secret")
	t.Setenv("LINEAR_CODEX_WEBHOOK_SECRET", "codex-webhook-secret")

	_, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	require.Len(t, testSetup.fakeCloudflare.WorkerUploads, 2)
	assert.NotEqual(t, firstDeployHash, testSetup.storedWebhookRelay(t).WorkerDeployHash)

	newWorkerBindings := testSetup.fakeCloudflare.WorkerUploads[1].Metadata.Bindings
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
	assert.Len(t, testSetup.fakeCloudflare.WorkerUploads, 2)
}

func TestPrepareWebhookRelay_Success_WhenUpdateFailsOldWorkerStays(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	markStoredWorkerCodeAsOld(t, testSetup)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")

	webhookRelay, err := testSetup.webhookRelayService.PrepareWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://coding-agent-bridge-relay.david.workers.dev", webhookRelay.WorkerUrl)
	assert.Len(t, testSetup.fakeCloudflare.WorkerUploads, 1)
	assert.Equal(t, "old-hash", testSetup.storedWebhookRelay(t).WorkerDeployHash)
}

func TestGetWebhookRelayAddresses_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	webhookRelayAddresses, err := testSetup.webhookRelayService.GetWebhookRelayAddresses(context.Background())
	require.NoError(t, err)
	require.NotNil(t, webhookRelayAddresses)

	workerUrl := "https://coding-agent-bridge-relay.david.workers.dev"
	assert.Equal(t, &webhookRelayServicePackage.WebhookRelayAddresses{
		WorkerUrl: workerUrl,
		LinearWebhookUrlsByAgentKind: map[agentSessionModel.AgentKindEnum]string{
			agentSessionModel.ClaudeAgentKindEnum: workerUrl + "/api/v1/webhooks/linear/claude",
			agentSessionModel.CodexAgentKindEnum:  workerUrl + "/api/v1/webhooks/linear/codex",
		},
		GithubWebhookUrl: workerUrl + "/api/v1/webhooks/github",
	}, webhookRelayAddresses)
}

func TestGetWebhookRelayAddresses_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})

	webhookRelayAddresses, err := testSetup.webhookRelayService.GetWebhookRelayAddresses(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelayAddresses)
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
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
		testSetup.claudeGithubApp.RepositoryWebhooksByRepository["davidh16/new-repository"].Url,
	)
}

func TestConnectGithubRepositoryToRelay_Failure_WhenNoAppIsInstalled(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)
	createTestProject(t, testSetup, "davidh16/new-repository")
	testSetup.claudeGithubApp.RepositoryWebhookErr = fmt.Errorf("GitHub App 1 on davidh16/new-repository: %w", infra.ErrGithubAppNotInstalled)
	testSetup.codexGithubApp.RepositoryWebhookErr = fmt.Errorf("GitHub App 2 on davidh16/new-repository: %w", infra.ErrGithubAppNotInstalled)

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
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/unknown-repository",
	})

	assert.False(t, connectedToRelay)

	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.ProjectNotFoundErrCategory)
	assert.Empty(t, testSetup.claudeGithubApp.RepositoryWebhooksByRepository)
}

func TestConnectGithubRepositoryToRelay_Success_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})

	connectedToRelay, err := testSetup.webhookRelayService.ConnectGithubRepositoryToRelay(context.Background(), &webhookRelayServicePackage.ConnectGithubRepositoryToRelayInput{
		GithubRepository: "davidh16/new-repository",
	})
	require.NoError(t, err)
	assert.False(t, connectedToRelay)
	assert.Empty(t, testSetup.claudeGithubApp.RepositoryWebhooksByRepository)
}

func TestGetGithubAppInstallStates_Success_WhenOnlyCodexAppIsInstalled(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})
	testSetup.claudeGithubApp.AppInstallPageUrl = "https://github.com/apps/claude-agent/installations/new"
	testSetup.claudeGithubApp.AppInstalled = false
	testSetup.codexGithubApp.AppInstallPageUrl = "https://github.com/apps/codex-agent/installations/new"

	githubAppInstallStatesByAgentKind, err := testSetup.webhookRelayService.GetGithubAppInstallStates(context.Background(), &webhookRelayServicePackage.GetGithubAppInstallStatesInput{
		GithubRepository: "davidh16/new-repository",
	})
	require.NoError(t, err)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]*webhookRelayServicePackage.GithubAppInstallState{
		agentSessionModel.ClaudeAgentKindEnum: {
			Installed:      false,
			InstallPageUrl: "https://github.com/apps/claude-agent/installations/new",
		},
		agentSessionModel.CodexAgentKindEnum: {
			Installed:      true,
			InstallPageUrl: "https://github.com/apps/codex-agent/installations/new",
		},
	}, githubAppInstallStatesByAgentKind)
}

func TestListRelayComputers_Success_WhenRelayIsSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	relayComputers, err := testSetup.webhookRelayService.ListRelayComputers(context.Background())
	require.NoError(t, err)

	webhookRelay := testSetup.storedWebhookRelay(t)
	assert.Equal(t, []webhookRelayServicePackage.RelayComputer{
		{
			Uuid:               "computer-linux",
			Name:               "linux",
			GithubRepositories: []string{},
			LastSeenAt:         time.UnixMilli(0),
		},
		{
			Uuid:               "computer-mac",
			Name:               "mac",
			GithubRepositories: []string{},
			Connected:          true,
			LastSeenAt:         time.UnixMilli(0),
		},
	}, relayComputers)
	assert.Equal(t, []string{webhookRelay.WorkerUrl}, testSetup.fakeComputersClient.RequestRelayUrls)
	assert.Equal(t, []string{webhookRelay.RelaySecret}, testSetup.fakeComputersClient.RequestSecrets)
}

func TestListRelayComputers_NotFound_WhenRelayIsNotSetUp(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})

	_, err := testSetup.webhookRelayService.ListRelayComputers(context.Background())
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.WebhookRelayNotSetUpErrCategory)
}

func TestRemoveRelayComputer_Success_WhenComputerExists(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	require.NoError(t, testSetup.webhookRelayService.RemoveRelayComputer(context.Background(), &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerUuid: "computer-linux",
	}))

	assert.Equal(t, []infra.RelayComputer{{
		Uuid:      "computer-mac",
		Name:      "mac",
		Connected: true,
	}}, testSetup.fakeComputersClient.RelayComputers)
}

func TestRemoveRelayComputer_NotFound_WhenComputerIsUnknown(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{})
	setUpTestWebhookRelay(t, testSetup)

	err := testSetup.webhookRelayService.RemoveRelayComputer(context.Background(), &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerUuid: "computer-unknown",
	})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.RelayComputerNotFoundErrCategory)
}

func TestDeleteWebhookRelay_Success_WhenOnlyTheWorkerIsDeleted(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.RelayComputers = nil

	deleteOutput, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{})
	require.NoError(t, err)

	assert.Empty(t, deleteOutput.LeftOverItems)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.DeletedWorkerNames)
	assert.False(t, testSetup.fakeComputersClient.LabelsDeleted)
	assert.Contains(t, testSetup.claudeGithubApp.RepositoryWebhooksByRepository, "davidh16/political-spotlight")

	webhookRelay, err := testSetup.testDependencies.CentralRepo.WebhookRelayReadRepo.GetWebhookRelay(context.Background())
	require.NoError(t, err)
	assert.Nil(t, webhookRelay)
}

func TestDeleteWebhookRelay_Success_WhenEverythingIsDeleted(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.RelayComputers = nil

	deleteOutput, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: true,
	})
	require.NoError(t, err)

	assert.Empty(t, deleteOutput.LeftOverItems)
	assert.True(t, testSetup.fakeComputersClient.LabelsDeleted)
	assert.Empty(t, testSetup.claudeGithubApp.RepositoryWebhooksByRepository)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.DeletedWorkerNames)
}

func TestDeleteWebhookRelay_Success_WhenLabelsAndWebhooksFail(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	createTestProject(t, testSetup, "davidh16/political-spotlight")
	setUpTestWebhookRelay(t, testSetup)
	testSetup.fakeComputersClient.RelayComputers = nil
	testSetup.fakeComputersClient.LabelsDeleteErr = errors.New("Linear is down")
	testSetup.claudeGithubApp.RepositoryWebhookDeleteErr = errors.New("GitHub is down")
	testSetup.codexGithubApp.RepositoryWebhookDeleteErr = errors.New("GitHub is down")

	deleteOutput, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: true,
	})
	require.NoError(t, err)

	leftOverItemDescriptions := []string{}

	for _, leftOverItem := range deleteOutput.LeftOverItems {
		leftOverItemDescriptions = append(leftOverItemDescriptions, leftOverItem.ItemDescription)
	}

	assert.Equal(t, []string{"The Computer labels in Linear", "The relay webhook of davidh16/political-spotlight"}, leftOverItemDescriptions)
	assert.Equal(t, []string{"coding-agent-bridge-relay"}, testSetup.fakeCloudflare.DeletedWorkerNames)
}

func TestDeleteWebhookRelay_BadRequest_WhenComputersUseTheRelay(t *testing.T) {
	testSetup := newWebhookRelayTestSetup(t, &infratest.FakeCloudflareClient{
		WorkersSubdomain: "david",
	})

	setUpTestWebhookRelay(t, testSetup)

	_, err := testSetup.webhookRelayService.DeleteWebhookRelay(context.Background(), &webhookRelayServicePackage.DeleteWebhookRelayInput{})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.WebhookRelayHasComputersErrCategory)
	assert.Empty(t, testSetup.fakeCloudflare.DeletedWorkerNames)
	assert.NotNil(t, testSetup.storedWebhookRelay(t))
}

func setUpTestWebhookRelay(t *testing.T, testSetup *webhookRelayTestSetup) *webhookRelayServicePackage.SetUpWebhookRelayOutput {
	t.Helper()

	setUpOutput, err := testSetup.webhookRelayService.SetUpWebhookRelay(context.Background(), &webhookRelayServicePackage.SetUpWebhookRelayInput{
		CloudflareApiToken: "cloudflare-token",
	})
	require.NoError(t, err)

	return setUpOutput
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
