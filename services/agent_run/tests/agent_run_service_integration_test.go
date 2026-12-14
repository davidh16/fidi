//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	issueModel "github.com/davidh16/fidi/models/issue"
	pendingAgentRunModel "github.com/davidh16/fidi/models/pending_agent_run"
	projectModel "github.com/davidh16/fidi/models/project"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testAgentSessionUuid = "0b6f3c52-4f6e-4c1a-9a51-2f7d6c1e8a01"

// fakeGithubAppClient hands out the tokens "token-1", "token-2", and so on, which expire after tokenLifetime.
type fakeGithubAppClient struct {
	tokenLifetime   time.Duration
	tokenCountMutex sync.Mutex
	tokenCount      int
}

func (fakeGithubApp *fakeGithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*infra.GithubInstallationToken, error) {
	fakeGithubApp.tokenCountMutex.Lock()
	defer fakeGithubApp.tokenCountMutex.Unlock()

	fakeGithubApp.tokenCount++

	return &infra.GithubInstallationToken{
		Token:     fmt.Sprintf("token-%d", fakeGithubApp.tokenCount),
		ExpiresAt: time.Now().Add(fakeGithubApp.tokenLifetime),
	}, nil
}

func (fakeGithubApp *fakeGithubAppClient) GetBotIdentity(ctx context.Context) (*infra.GithubBotIdentity, error) {
	return &infra.GithubBotIdentity{
		Login: "claude-agent[bot]",
		Email: "99+claude-agent[bot]@users.noreply.github.com",
	}, nil
}

func (fakeGithubApp *fakeGithubAppClient) GetAppInstallPageURL(ctx context.Context) (string, error) {
	return "https://github.com/apps/claude-agent/installations/new", nil
}

func (fakeGithubApp *fakeGithubAppClient) IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error) {
	return true, nil
}

func (fakeGithubApp *fakeGithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *infra.GithubRepositoryWebhook) error {
	return nil
}

func (fakeGithubApp *fakeGithubAppClient) DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookURL string) error {
	return nil
}

// fakeAgentCLIClient records each request. It waits for releaseRun when releaseRun is set, or until ctx ends.
type fakeAgentCLIClient struct {
	agentRunRequests chan infra.AgentRunRequest
	ghHostsFiles     chan string
	releaseRun       chan struct{}
	agentRunErr      error
	// Empty means "Opened pull request 7."
	finalMessage  string
	agentSteps    []*infra.AgentStep
	contextTokens int
	usage         *infra.AgentUsage
	// firstRunErr fails only the first run.
	firstRunErr error
	runCount    atomic.Int32
	// newCliSessionCount numbers the new CLI sessions: cli-session-1, cli-session-2, and so on.
	newCliSessionCount atomic.Int32
}

func (fakeAgentCLI *fakeAgentCLIClient) RunAgent(ctx context.Context, agentRunRequest *infra.AgentRunRequest) (*infra.AgentRunResult, error) {
	cliSessionId := agentRunRequest.ResumeCliSessionId
	if cliSessionId == "" {
		cliSessionId = fmt.Sprintf("cli-session-%d", fakeAgentCLI.newCliSessionCount.Add(1))
	}

	agentRunRequest.CliSessionStarted(cliSessionId)
	fakeAgentCLI.agentRunRequests <- *agentRunRequest

	for _, agentStep := range fakeAgentCLI.agentSteps {
		agentRunRequest.AgentStepTaken(agentStep)
	}

	if fakeAgentCLI.ghHostsFiles != nil {
		fakeAgentCLI.ghHostsFiles <- readGhHostsFile(agentRunRequest)
	}

	if fakeAgentCLI.releaseRun != nil {
		select {
		case <-fakeAgentCLI.releaseRun:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	if fakeAgentCLI.agentRunErr != nil {
		return nil, fakeAgentCLI.agentRunErr
	}

	if fakeAgentCLI.runCount.Add(1) == 1 && fakeAgentCLI.firstRunErr != nil {
		return nil, fakeAgentCLI.firstRunErr
	}

	finalMessage := fakeAgentCLI.finalMessage
	if finalMessage == "" {
		finalMessage = "Opened pull request 7."
	}

	return &infra.AgentRunResult{
		CliSessionId:  cliSessionId,
		FinalMessage:  finalMessage,
		ContextTokens: fakeAgentCLI.contextTokens,
		Usage:         fakeAgentCLI.usage,
	}, nil
}

type agentRunTestSetup struct {
	agentRunService         *agentRunServicePackage.AgentRunService
	stopAgentRunService     context.CancelFunc
	testDependencies        *infrastructure.TestDependencies
	fakeLinearClient        *infrastructure.FakeLinearClient
	fakeAgentCLI            *fakeAgentCLIClient
	linearClientRegistry    *infra.LinearClientRegistry
	githubAppClientRegistry *infra.GithubAppClientRegistry
	worktreesPath           string
}

// startAgentRunService builds a new service on the same database, as a start of the bridge does.
func (testSetup *agentRunTestSetup) startAgentRunService(t *testing.T) {
	t.Helper()

	runContext, cancelRunContext := context.WithCancel(context.Background())
	t.Cleanup(cancelRunContext)

	agentRunService, err := agentRunServicePackage.NewAgentRunService(
		runContext,
		testSetup.testDependencies.InputValidator,
		testSetup.testDependencies.AppLogger,
		testSetup.testDependencies.CentralRepo.ProjectReadRepo,
		testSetup.testDependencies.CentralRepo.IssueReadRepo,
		testSetup.testDependencies.CentralRepo.IssueWriteRepo,
		testSetup.testDependencies.CentralRepo.AgentSessionReadRepo,
		testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo,
		testSetup.testDependencies.CentralRepo.PendingAgentRunReadRepo,
		testSetup.testDependencies.CentralRepo.PendingAgentRunWriteRepo,
		infra.NewGitClient(),
		testSetup.fakeAgentCLI,
		testSetup.linearClientRegistry,
		testSetup.githubAppClientRegistry,
		infra.NewAgentGithubLoginClient(),
		infra.NewBridgeSettingsClient(),
	)
	require.NoError(t, err)

	testSetup.agentRunService = agentRunService
	testSetup.stopAgentRunService = cancelRunContext
}

func readGhHostsFile(agentRunRequest *infra.AgentRunRequest) string {
	for _, environmentEntry := range agentRunRequest.AgentEnvironment {
		ghConfigFolderPath, found := strings.CutPrefix(environmentEntry, "GH_CONFIG_DIR=")
		if found {
			ghHostsFile, _ := os.ReadFile(filepath.Join(ghConfigFolderPath, "hosts.yml"))
			return string(ghHostsFile)
		}
	}

	return ""
}

func environmentValue(agentEnvironment []string, environmentKey string) string {
	for _, environmentEntry := range agentEnvironment {
		entryValue, found := strings.CutPrefix(environmentEntry, environmentKey+"=")
		if found {
			return entryValue
		}
	}

	return ""
}

func runTestGit(t *testing.T, gitArgs ...string) string {
	t.Helper()

	gitOutput, err := exec.Command("git", gitArgs...).CombinedOutput()
	require.NoError(t, err, string(gitOutput))

	return strings.TrimSpace(string(gitOutput))
}

// newAgentRunTestSetup creates an origin repository with one commit and a clone of it.
func newAgentRunTestSetup(t *testing.T, fakeAgentCLI *fakeAgentCLIClient) *agentRunTestSetup {
	t.Helper()

	return newAgentRunTestSetupWithGithubApps(t, fakeAgentCLI, map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
		agentSessionModel.ClaudeAgentKindEnum: &fakeGithubAppClient{
			tokenLifetime: time.Hour,
		},
	})
}

func newAgentRunTestSetupWithGithubApps(
	t *testing.T,
	fakeAgentCLI *fakeAgentCLIClient,
	githubAppClientsByAgentKind map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface,
) *agentRunTestSetup {
	t.Helper()

	t.Setenv("GIT_AUTHOR_NAME", "Bridge Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "bridge-test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Bridge Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "bridge-test@example.com")

	repositoriesPath := t.TempDir()
	seedRepositoryPath := filepath.Join(repositoriesPath, "seed")
	originRepositoryPath := filepath.Join(repositoriesPath, "origin.git")
	cloneRepositoryPath := filepath.Join(repositoriesPath, "clone")

	runTestGit(t, "init", "-q", "-b", "main", seedRepositoryPath)
	require.NoError(t, os.WriteFile(filepath.Join(seedRepositoryPath, "README.md"), []byte("seed\n"), 0o600))
	runTestGit(t, "-C", seedRepositoryPath, "add", ".")
	runTestGit(t, "-C", seedRepositoryPath, "commit", "-q", "-m", "Seed")
	runTestGit(t, "clone", "-q", "--bare", seedRepositoryPath, originRepositoryPath)
	runTestGit(t, "clone", "-q", originRepositoryPath, cloneRepositoryPath)

	worktreesPath := filepath.Join(t.TempDir(), "worktrees")
	t.Setenv("WORKTREES_PATH", worktreesPath)

	testDependencies := infrastructure.NewTestDependencies(t)
	ctx := context.Background()

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(ctx, &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/political-spotlight",
		LocalRepositoryPath: cloneRepositoryPath,
	}))
	require.NoError(t, testDependencies.CentralRepo.IssueWriteRepo.CreateIssue(ctx, &issueModel.Issue{
		Uuid:            "issue-1",
		ProjectUuid:     "project-1",
		LinearIssueUuid: "linear-issue-1",
		Identifier:      "PER-28",
		Title:           "Add the bridge",
	}))
	require.NoError(t, testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   testAgentSessionUuid,
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
	}))

	fakeLinearClient := &infrastructure.FakeLinearClient{}

	testSetup := &agentRunTestSetup{
		testDependencies: testDependencies,
		fakeLinearClient: fakeLinearClient,
		fakeAgentCLI:     fakeAgentCLI,
		linearClientRegistry: infra.NewLinearClientRegistry(map[agentSessionModel.AgentKindEnum]infra.LinearClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: fakeLinearClient,
		}),
		githubAppClientRegistry: infra.NewGithubAppClientRegistry(githubAppClientsByAgentKind),
		worktreesPath:           worktreesPath,
	}

	testSetup.startAgentRunService(t)

	return testSetup
}

func startTestAgentRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(&agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Fix the bug.",
	}))
}

func startTestFollowUpRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(&agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Also add a test.",
		ResumeCliSession:       true,
	}))
}

func countActivitiesOfType(fakeLinearClient *infrastructure.FakeLinearClient, activityType infra.LinearAgentActivityTypeEnum) int {
	activityCount := 0

	for _, postedActivity := range fakeLinearClient.PostedActivities() {
		if postedActivity.ActivityContent.Type == activityType {
			activityCount++
		}
	}

	return activityCount
}

func waitForActivityType(t *testing.T, fakeLinearClient *infrastructure.FakeLinearClient, activityType infra.LinearAgentActivityTypeEnum) infrastructure.PostedLinearActivity {
	t.Helper()

	var matchingActivity infrastructure.PostedLinearActivity

	require.Eventually(t, func() bool {
		for _, postedActivity := range fakeLinearClient.PostedActivities() {
			if postedActivity.ActivityContent.Type == activityType {
				matchingActivity = postedActivity
				return true
			}
		}

		return false
	}, 10*time.Second, 20*time.Millisecond)

	return matchingActivity
}

func listTestPendingAgentRuns(t *testing.T, testSetup *agentRunTestSetup) []pendingAgentRunModel.PendingAgentRun {
	t.Helper()

	pendingAgentRuns, err := testSetup.testDependencies.CentralRepo.PendingAgentRunReadRepo.ListPendingAgentRuns(context.Background())
	require.NoError(t, err)

	return pendingAgentRuns
}

func stopTestAgentRuns(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StopAgentRuns(&agentRunServicePackage.StopAgentRunsInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
	}))
}

func waitForActivityBody(t *testing.T, fakeLinearClient *infrastructure.FakeLinearClient, bodyPrefix string) {
	t.Helper()

	require.Eventually(t, func() bool {
		for _, postedActivity := range fakeLinearClient.PostedActivities() {
			if strings.HasPrefix(postedActivity.ActivityContent.Body, bodyPrefix) {
				return true
			}
		}

		return false
	}, 5*time.Second, 10*time.Millisecond)
}

// stopAtUsageLimitAndRestart lets the first run reach the usage limit, and starts the bridge again after the reset time.
func stopAtUsageLimitAndRestart(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	require.NoError(t, testSetup.testDependencies.CentralRepo.PendingAgentRunWriteRepo.SetPendingAgentRunNotBefore(
		context.Background(),
		pendingAgentRuns[0].Uuid,
		time.Now().Add(50*time.Millisecond),
	))

	testSetup.startAgentRunService(t)
	require.NoError(t, testSetup.agentRunService.ContinuePendingAgentRuns(context.Background()))
}

// newContextHandoffTestSetup starts the service with a separate limit for each agent, and a settings file under a temporary HOME.
func newContextHandoffTestSetup(t *testing.T, fakeAgentCLI *fakeAgentCLIClient) *agentRunTestSetup {
	t.Helper()

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CONTEXT_HANDOFF_CLAUDE_TOKENS", "")
	t.Setenv("CONTEXT_HANDOFF_CODEX_TOKENS", "300,000")

	return newAgentRunTestSetup(t, fakeAgentCLI)
}

func TestStartAgentRun_Success_WhenAgentRunsInNewWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
		ghHostsFiles:     make(chan string, 1),
	})

	startTestAgentRun(t, testSetup)

	responseActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	expectedWorktreePath := filepath.Join(testSetup.worktreesPath, "davidh16", "political-spotlight", "per-28")

	issue, err := testSetup.testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(context.Background(), "issue-1")
	require.NoError(t, err)

	var agentSession agentSessionModel.AgentSession
	require.NoError(t, testSetup.testDependencies.Database.Where("uuid = ?", testAgentSessionUuid).First(&agentSession).Error)

	assert.Equal(t, "Opened pull request 7.", responseActivity.ActivityContent.Body)
	assert.Equal(t, expectedWorktreePath, agentRunRequest.WorkingDirectory)
	assert.Equal(t, "Fix the bug.", agentRunRequest.Prompt)
	assert.Contains(t, agentRunRequest.BridgeInstructions, "PER-28")
	assert.Equal(t, "per-28", runTestGit(t, "-C", expectedWorktreePath, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.Empty(t, runTestGit(t, "-C", expectedWorktreePath, "config", "--get", "--default", "", "branch.per-28.merge"))
	require.NotNil(t, issue.WorktreePath)
	assert.Equal(t, expectedWorktreePath, *issue.WorktreePath)
	require.NotNil(t, agentSession.CliSessionId)
	assert.Equal(t, "cli-session-1", *agentSession.CliSessionId)

	ghConfigFolderPath := environmentValue(agentRunRequest.AgentEnvironment, "GH_CONFIG_DIR")
	assert.Contains(t, <-testSetup.fakeAgentCLI.ghHostsFiles, `oauth_token: "token-1"`)
	assert.Equal(t, "claude-agent[bot]", environmentValue(agentRunRequest.AgentEnvironment, "GIT_AUTHOR_NAME"))
	assert.Equal(t, "99+claude-agent[bot]@users.noreply.github.com", environmentValue(agentRunRequest.AgentEnvironment, "GIT_COMMITTER_EMAIL"))
	assert.Equal(t, "1", environmentValue(agentRunRequest.AgentEnvironment, "GIT_CONFIG_NOSYSTEM"))
	assert.Contains(t, agentRunRequest.BridgeInstructions, "claude-agent[bot]")
	assert.NoDirExists(t, ghConfigFolderPath)
}

func TestStartAgentRun_Success_WhenTokenIsRenewedDuringRun(t *testing.T) {
	// A token that expires 15 minutes and 200 ms from now is renewed after about 200 ms.
	testSetup := newAgentRunTestSetupWithGithubApps(
		t,
		&fakeAgentCLIClient{
			agentRunRequests: make(chan infra.AgentRunRequest, 1),
			releaseRun:       make(chan struct{}),
		},
		map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: &fakeGithubAppClient{
				tokenLifetime: 15*time.Minute + 200*time.Millisecond,
			},
		},
	)

	startTestAgentRun(t, testSetup)
	agentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	require.Eventually(t, func() bool {
		return strings.Contains(readGhHostsFile(&agentRunRequest), `oauth_token: "token-3"`)
	}, 10*time.Second, 20*time.Millisecond)

	close(testSetup.fakeAgentCLI.releaseRun)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
}

func TestStartAgentRun_Failure_WhenAgentHasNoGithubApp(t *testing.T) {
	testSetup := newAgentRunTestSetupWithGithubApps(
		t,
		&fakeAgentCLIClient{
			agentRunRequests: make(chan infra.AgentRunRequest, 1),
		},
		map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{},
	)

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "GitHub App")
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
}

func TestStartAgentRun_Success_WhenSecondRunReusesWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	startTestAgentRun(t, testSetup)

	require.Eventually(t, func() bool {
		return len(testSetup.fakeLinearClient.PostedActivities()) == 2
	}, 10*time.Second, 20*time.Millisecond)

	firstAgentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	secondAgentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	assert.Equal(t, firstAgentRunRequest.WorkingDirectory, secondAgentRunRequest.WorkingDirectory)
	assert.Equal(t, infra.ResponseLinearAgentActivityTypeEnum, testSetup.fakeLinearClient.PostedActivities()[1].ActivityContent.Type)
}

func TestStartAgentRun_Success_WhenFollowUpWaitsForActiveRun(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	firstAgentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	startTestFollowUpRun(t, testSetup)

	queuedActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ThoughtLinearAgentActivityTypeEnum)
	assert.Contains(t, queuedActivity.ActivityContent.Body, "when the current run ends")
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)

	close(testSetup.fakeAgentCLI.releaseRun)

	secondAgentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2
	}, 10*time.Second, 20*time.Millisecond)

	assert.Empty(t, firstAgentRunRequest.ResumeCliSessionId)
	assert.Equal(t, "Also add a test.", secondAgentRunRequest.Prompt)
	assert.Equal(t, "cli-session-1", secondAgentRunRequest.ResumeCliSessionId)
}

func TestStartAgentRun_Success_WhenFollowUpHasNoCliSessionYet(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	startTestFollowUpRun(t, testSetup)

	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	assert.Empty(t, agentRunRequest.ResumeCliSessionId)
}

func TestStartAgentRun_Success_WhenAgentAsksQuestion(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
		finalMessage:     "  QUESTION: Which page must show the new button?",
	})

	startTestAgentRun(t, testSetup)

	questionActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ElicitationLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	assert.Equal(t, "Which page must show the new button?", questionActivity.ActivityContent.Body)
	assert.Zero(t, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
	assert.Contains(t, agentRunRequest.BridgeInstructions, "QUESTION:")
}

func TestStartAgentRun_Success_WhenStepsArePostedBeforeAnswer(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
		agentSteps: []*infra.AgentStep{
			{
				Message: "I will run the tests.",
			},
			{
				Action:    "Ran",
				Parameter: "go test ./...",
			},
			{
				Action:    "Edited",
				Parameter: "",
			},
		},
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	postedContents := []infra.LinearAgentActivityContent{}

	for _, postedActivity := range testSetup.fakeLinearClient.PostedActivities() {
		postedContents = append(postedContents, postedActivity.ActivityContent)
	}

	assert.Equal(t, []infra.LinearAgentActivityContent{
		{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: "I will run the tests.",
		},
		{
			Type:      infra.ActionLinearAgentActivityTypeEnum,
			Action:    "Ran",
			Parameter: "go test ./...",
		},
		{
			Type: infra.ResponseLinearAgentActivityTypeEnum,
			Body: "Opened pull request 7.",
		},
	}, postedContents)
}

func TestStartAgentRun_Failure_WhenAgentFails(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
		agentRunErr:      errors.New("usage limit reached"),
	})

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "usage limit reached")
}

func TestStartAgentRun_Success_WhenFinishedRunIsNoLongerStored(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	require.Eventually(t, func() bool {
		return len(listTestPendingAgentRuns(t, testSetup)) == 0
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStartAgentRun_Success_WhenShutdownKeepsInterruptedAndQueuedRuns(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	startTestFollowUpRun(t, testSetup)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 2)
	assert.NotNil(t, pendingAgentRuns[0].StartedAt)
	assert.Nil(t, pendingAgentRuns[1].StartedAt)
	assert.Equal(t, "Also add a test.", pendingAgentRuns[1].Prompt)

	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))

	postedActivities := testSetup.fakeLinearClient.PostedActivities()
	assert.Equal(t, "Fidi stopped. I will continue the work when it starts again.", postedActivities[len(postedActivities)-1].ActivityContent.Body)
}

func TestStartAgentRun_Success_WhenRunArrivesAfterShutdown(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	testSetup.stopAgentRunService()
	startTestAgentRun(t, testSetup)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	assert.Len(t, listTestPendingAgentRuns(t, testSetup), 1)
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
}

func TestContinuePendingAgentRuns_Success_WhenBridgeStartsAgain(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	startTestFollowUpRun(t, testSetup)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	testSetup.fakeAgentCLI.releaseRun = nil
	testSetup.startAgentRunService(t)
	require.NoError(t, testSetup.agentRunService.ContinuePendingAgentRuns(context.Background()))

	continuedRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "cli-session-1", continuedRunRequest.ResumeCliSessionId)
	assert.Contains(t, continuedRunRequest.Prompt, "Fidi stopped while you worked")

	queuedRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "Also add a test.", queuedRunRequest.Prompt)

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2 &&
			len(listTestPendingAgentRuns(t, testSetup)) == 0
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStopAgentRuns_Success_WhenActiveAndWaitingRunsStop(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	startTestFollowUpRun(t, testSetup)

	stopTestAgentRuns(t, testSetup)

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "I stopped the work, as you asked. Write a new message to continue.", stopReply.ActivityContent.Body)

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
}

func TestStopAgentRuns_Success_WhenNothingRuns(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	stopTestAgentRuns(t, testSetup)

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "No work was running or waiting in this session, so there was nothing to stop.", stopReply.ActivityContent.Body)
}

func TestStopAgentRuns_Success_WhenRunAfterStopWorks(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	stopTestAgentRuns(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	close(testSetup.fakeAgentCLI.releaseRun)
	startTestFollowUpRun(t, testSetup)

	followUpRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "cli-session-1", followUpRequest.ResumeCliSessionId)

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStartAgentRun_Success_WhenFullContextIsHandedOff(t *testing.T) {
	t.Setenv("CONTEXT_HANDOFF_CLAUDE_TOKENS", "250000")

	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 3),
		contextTokens:    260000,
	})

	ctx := context.Background()

	require.NoError(t, testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   "agent-session-older",
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-older",
	}))
	require.NoError(t, testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo.SetCliSessionId(ctx, "agent-session-older", "cli-session-1"))

	startTestAgentRun(t, testSetup)

	firstRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "Fix the bug.", firstRunRequest.Prompt)

	handoffRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "Write a handoff document")

	freshCliSessionRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Empty(t, freshCliSessionRequest.ResumeCliSessionId)
	assert.Contains(t, freshCliSessionRequest.Prompt, "<handoff>\nOpened pull request 7.\n</handoff>")

	require.Eventually(t, func() bool {
		for _, postedActivity := range testSetup.fakeLinearClient.PostedActivities() {
			if postedActivity.ActivityContent.Body == "I continue in a fresh session. It starts from my handoff." {
				return true
			}
		}

		return false
	}, 5*time.Second, 10*time.Millisecond)

	for _, agentSessionUuid := range []string{testAgentSessionUuid, "agent-session-older"} {
		agentSession, err := testSetup.testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByUuid(ctx, agentSessionUuid)
		require.NoError(t, err)
		require.NotNil(t, agentSession.CliSessionId)
		assert.Equal(t, "cli-session-2", *agentSession.CliSessionId)
	}

	postedActivities := testSetup.fakeLinearClient.PostedActivities()
	assert.Equal(t, infra.ResponseLinearAgentActivityTypeEnum, postedActivities[len(postedActivities)-1].ActivityContent.Type)
	assert.Equal(t, 2, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
}

func TestStartAgentRun_Success_WhenSmallContextStays(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 3),
		contextTokens:    249999,
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	assert.Len(t, testSetup.fakeAgentCLI.agentRunRequests, 1)
}

func TestStartAgentRun_Success_WhenUsageNearLimitWritesHandoff(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		usage: &infra.AgentUsage{
			UsedPercent: 96,
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests

	handoffRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "the other coding agent may continue your work")

	waitForActivityBody(t, testSetup.fakeLinearClient, "I wrote a handoff.")

	issue, err := testSetup.testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(context.Background(), "issue-1")
	require.NoError(t, err)
	require.NotNil(t, issue.HandoffDocument)
	assert.Equal(t, "Opened pull request 7.", *issue.HandoffDocument)
	assert.Equal(t, agentSessionModel.ClaudeAgentKindEnum, *issue.HandoffAgentKind)
}

func TestStartAgentRun_Success_WhenUsageLimitMakesRunWait(t *testing.T) {
	usageLimitResetsAt := time.Now().Add(time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		firstRunErr: &infra.AgentUsageLimitError{
			AgentKind:    agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:     usageLimitResetsAt,
			LimitMessage: "You've hit your limit.",
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	require.NotNil(t, pendingAgentRuns[0].NotBefore)
	assert.Equal(t, usageLimitResetsAt.Add(time.Minute).Unix(), pendingAgentRuns[0].NotBefore.Unix())
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)

	stopTestAgentRuns(t, testSetup)
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped the work, as you asked.")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestContinuePendingAgentRuns_Success_WhenUsageLimitHasReset(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		firstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
		},
	})

	stopAtUsageLimitAndRestart(t, testSetup)

	continuedRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	assert.Equal(t, "cli-session-1", continuedRunRequest.ResumeCliSessionId)
	assert.Contains(t, continuedRunRequest.Prompt, "stopped at the usage limit")

	waitForActivityBody(t, testSetup.fakeLinearClient, "Opened pull request 7.")
	waitForActivityBody(t, testSetup.fakeLinearClient, "My usage limit has reset")
}

func TestContinuePendingAgentRuns_Success_WhenIssueWasDelegated(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		firstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
		},
	})

	ctx := context.Background()

	require.NoError(t, testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   "agent-session-codex",
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.CodexAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-codex",
	}))
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(ctx, "issue-1", "agent-session-codex"))

	stopAtUsageLimitAndRestart(t, testSetup)

	waitForActivityBody(t, testSetup.fakeLinearClient, "This issue now belongs to the other agent")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestNewAgentRunService_Failure_WhenWorktreesPathIsRelative(t *testing.T) {
	t.Setenv("WORKTREES_PATH", "worktrees")

	_, err := agentRunServicePackage.NewAgentRunService(
		context.Background(),
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		infra.NewBridgeSettingsClient(),
	)
	require.Error(t, err)
}

func TestListAgentRunStatuses_Success_WhenRunWorksAndFollowUpWaits(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		releaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	startTestFollowUpRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ThoughtLinearAgentActivityTypeEnum)

	agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []agentRunServicePackage.AgentRunStatus{
		{
			AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
			IssueIdentifier: "PER-28",
			State:           agentRunServicePackage.WorkingAgentRunStateEnum,
		},
		{
			AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
			IssueIdentifier: "PER-28",
			State:           agentRunServicePackage.QueuedAgentRunStateEnum,
		},
	}, agentRunStatuses)

	close(testSetup.fakeAgentCLI.releaseRun)
	<-testSetup.fakeAgentCLI.agentRunRequests

	require.Eventually(t, func() bool {
		agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())
		return err == nil && len(agentRunStatuses) == 0
	}, 10*time.Second, 20*time.Millisecond)
}

func TestListAgentRunStatuses_Success_WhenRunWaitsForUsageLimit(t *testing.T) {
	usageLimitResetsAt := time.Now().Add(time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		firstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  usageLimitResetsAt,
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests

	var agentRunStatuses []agentRunServicePackage.AgentRunStatus
	require.Eventually(t, func() bool {
		var err error
		agentRunStatuses, err = testSetup.agentRunService.ListAgentRunStatuses(context.Background())
		return err == nil && len(agentRunStatuses) == 1 && agentRunStatuses[0].State == agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum
	}, 10*time.Second, 20*time.Millisecond)

	assert.Equal(t, usageLimitResetsAt.Add(time.Minute), agentRunStatuses[0].ContinuesAt)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]infra.AgentUsage{
		agentSessionModel.ClaudeAgentKindEnum: {
			UsedPercent: 100,
			ResetsAt:    usageLimitResetsAt,
		},
	}, testSetup.agentRunService.GetLatestAgentUsages())

	stopTestAgentRuns(t, testSetup)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
}

func TestGetLatestAgentUsages_Success_WhenRunReportsUsage(t *testing.T) {
	usageResetsAt := time.Now().Add(3 * time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 2),
		usage: &infra.AgentUsage{
			UsedPercent: 42,
			ResetsAt:    usageResetsAt,
		},
	})

	assert.Empty(t, testSetup.agentRunService.GetLatestAgentUsages())

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	require.Eventually(t, func() bool {
		return len(testSetup.agentRunService.GetLatestAgentUsages()) == 1
	}, 10*time.Second, 20*time.Millisecond)

	assert.Equal(t, infra.AgentUsage{
		UsedPercent: 42,
		ResetsAt:    usageResetsAt,
	}, testSetup.agentRunService.GetLatestAgentUsages()[agentSessionModel.ClaudeAgentKindEnum])
}

func TestNewAgentRunService_Failure_WhenContextHandoffTokensAreOutOfRange(t *testing.T) {
	t.Setenv("WORKTREES_PATH", t.TempDir())
	t.Setenv("CONTEXT_HANDOFF_CODEX_TOKENS", "1000")

	_, err := agentRunServicePackage.NewAgentRunService(
		context.Background(),
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		infra.NewBridgeSettingsClient(),
	)
	require.ErrorContains(t, err, "CONTEXT_HANDOFF_CODEX_TOKENS")
}

func TestGetContextHandoffTokens_Success_WhenEachAgentHasItsOwnLimit(t *testing.T) {
	testSetup := newContextHandoffTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	assert.Equal(t, map[agentSessionModel.AgentKindEnum]int{
		agentSessionModel.ClaudeAgentKindEnum: 250000,
		agentSessionModel.CodexAgentKindEnum:  300000,
	}, testSetup.agentRunService.GetContextHandoffTokens())
}

func TestSaveContextHandoffTokens_Success_WhenLimitIsInRange(t *testing.T) {
	testSetup := newContextHandoffTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	savedContextHandoffTokens, err := testSetup.agentRunService.SaveContextHandoffTokens(&agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:            agentSessionModel.ClaudeAgentKindEnum,
		ContextHandoffTokens: 180000,
	})
	require.NoError(t, err)
	assert.Equal(t, 180000, savedContextHandoffTokens)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]int{
		agentSessionModel.ClaudeAgentKindEnum: 180000,
		agentSessionModel.CodexAgentKindEnum:  300000,
	}, testSetup.agentRunService.GetContextHandoffTokens())
	assert.Equal(t, "180000", os.Getenv("CONTEXT_HANDOFF_CLAUDE_TOKENS"))

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"CONTEXT_HANDOFF_CLAUDE_TOKENS": "180000"}, savedSettingValuesByName)
}

func TestSaveContextHandoffTokens_Failure_WhenLimitIsOutOfRange(t *testing.T) {
	outOfRangeContextHandoffTokens := []int{0, 49999, 1000001}

	for _, invalidContextHandoffTokens := range outOfRangeContextHandoffTokens {
		t.Run(strconv.Itoa(invalidContextHandoffTokens), func(t *testing.T) {
			testSetup := newContextHandoffTestSetup(t, &fakeAgentCLIClient{
				agentRunRequests: make(chan infra.AgentRunRequest, 1),
			})

			_, err := testSetup.agentRunService.SaveContextHandoffTokens(&agentRunServicePackage.SaveContextHandoffTokensInput{
				AgentKind:            agentSessionModel.CodexAgentKindEnum,
				ContextHandoffTokens: invalidContextHandoffTokens,
			})
			infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
			assert.Equal(t, 300000, testSetup.agentRunService.GetContextHandoffTokens()[agentSessionModel.CodexAgentKindEnum])
		})
	}
}

func TestStartAgentRun_Success_WhenSavedLimitIsAboveContext(t *testing.T) {
	testSetup := newContextHandoffTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 3),
		contextTokens:    260000,
	})

	ctx := context.Background()

	_, err := testSetup.agentRunService.SaveContextHandoffTokens(&agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:            agentSessionModel.ClaudeAgentKindEnum,
		ContextHandoffTokens: 300000,
	})
	require.NoError(t, err)

	startTestAgentRun(t, testSetup)

	<-testSetup.fakeAgentCLI.agentRunRequests

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
}

func TestHandOverIssue_Success_WhenRunsStopAndAgentWritesHandoff(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 3),
		releaseRun:       make(chan struct{}),
		finalMessage:     "The parser is done. The tests are open.",
	})
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(context.Background(), "issue-1", testAgentSessionUuid))

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCLI.agentRunRequests
	startTestFollowUpRun(t, testSetup)

	handoffDocuments := make(chan string, 1)

	go func() {
		handoffDocument, err := testSetup.agentRunService.HandOverIssue(&agentRunServicePackage.HandOverIssueInput{
			IssueUuid: "issue-1",
		})
		assert.NoError(t, err)

		handoffDocuments <- handoffDocument
	}()

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "I stopped the work, because this issue moves to another computer.", stopReply.ActivityContent.Body)

	handoffRequest := <-testSetup.fakeAgentCLI.agentRunRequests
	close(testSetup.fakeAgentCLI.releaseRun)

	assert.Equal(t, "The parser is done. The tests are open.", <-handoffDocuments)
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "push the branch to origin")
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
	assert.Equal(t, 1, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
}

func TestHandOverIssue_Success_WhenIssueHasNoCliSession(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(context.Background(), "issue-1", testAgentSessionUuid))

	handoffDocument, err := testSetup.agentRunService.HandOverIssue(&agentRunServicePackage.HandOverIssueInput{
		IssueUuid: "issue-1",
	})
	require.NoError(t, err)

	assert.Empty(t, handoffDocument)
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
}

func TestStartAgentRun_Success_WhenNewWorktreeStartsFromPushedBranch(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{
		agentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	project, err := testSetup.testDependencies.CentralRepo.ProjectReadRepo.GetProjectByUuid(context.Background(), "project-1")
	require.NoError(t, err)

	otherComputerClonePath := filepath.Join(t.TempDir(), "other-computer-clone")
	originRepositoryURL := runTestGit(t, "-C", project.LocalRepositoryPath, "remote", "get-url", "origin")
	runTestGit(t, "clone", "-q", originRepositoryURL, otherComputerClonePath)
	runTestGit(t, "-C", otherComputerClonePath, "checkout", "-q", "-b", "per-28")
	require.NoError(t, os.WriteFile(filepath.Join(otherComputerClonePath, "parser.go"), []byte("package parser\n"), 0o600))
	runTestGit(t, "-C", otherComputerClonePath, "add", ".")
	runTestGit(t, "-C", otherComputerClonePath, "commit", "-q", "-m", "Work in progress")
	runTestGit(t, "-C", otherComputerClonePath, "push", "-q", "origin", "per-28")

	startTestAgentRun(t, testSetup)

	agentRunRequest := <-testSetup.fakeAgentCLI.agentRunRequests

	assert.FileExists(t, filepath.Join(agentRunRequest.WorkingDirectory, "parser.go"))
	assert.Empty(t, runTestGit(t, "-C", agentRunRequest.WorkingDirectory, "config", "--get", "--default", "", "branch.per-28.merge"))
}
