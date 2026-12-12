//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	agentRunServicePackage "github.com/davidh16/coding-agent-bridge/services/agent_run"
	"github.com/davidh16/coding-agent-bridge/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// fakeAgentCLIClient records each request. It waits for releaseRun when releaseRun is set.
type fakeAgentCLIClient struct {
	agentRunRequests chan infra.AgentRunRequest
	ghHostsFiles     chan string
	releaseRun       chan struct{}
	agentRunErr      error
	// Empty means "Opened pull request 7."
	finalMessage string
	agentSteps   []*infra.AgentStep
}

func (fakeAgentCLI *fakeAgentCLIClient) RunAgent(ctx context.Context, agentRunRequest *infra.AgentRunRequest) (*infra.AgentRunResult, error) {
	agentRunRequest.CliSessionStarted("cli-session-1")
	fakeAgentCLI.agentRunRequests <- *agentRunRequest

	for _, agentStep := range fakeAgentCLI.agentSteps {
		agentRunRequest.AgentStepTaken(agentStep)
	}

	if fakeAgentCLI.ghHostsFiles != nil {
		fakeAgentCLI.ghHostsFiles <- readGhHostsFile(agentRunRequest)
	}

	if fakeAgentCLI.releaseRun != nil {
		<-fakeAgentCLI.releaseRun
	}

	if fakeAgentCLI.agentRunErr != nil {
		return nil, fakeAgentCLI.agentRunErr
	}

	finalMessage := fakeAgentCLI.finalMessage
	if finalMessage == "" {
		finalMessage = "Opened pull request 7."
	}

	return &infra.AgentRunResult{
		CliSessionId: "cli-session-1",
		FinalMessage: finalMessage,
	}, nil
}

type agentRunTestSetup struct {
	agentRunService  *agentRunServicePackage.AgentRunService
	testDependencies *infrastructure.TestDependencies
	fakeLinearClient *infrastructure.FakeLinearClient
	fakeAgentCLI     *fakeAgentCLIClient
	worktreesPath    string
}

func readGhHostsFile(agentRunRequest *infra.AgentRunRequest) string {
	for _, environmentEntry := range agentRunRequest.AgentEnvironment {
		if ghConfigFolderPath, found := strings.CutPrefix(environmentEntry, "GH_CONFIG_DIR="); found {
			ghHostsFile, _ := os.ReadFile(filepath.Join(ghConfigFolderPath, "hosts.yml"))
			return string(ghHostsFile)
		}
	}

	return ""
}

func environmentValue(agentEnvironment []string, environmentKey string) string {
	for _, environmentEntry := range agentEnvironment {
		if environmentValue, found := strings.CutPrefix(environmentEntry, environmentKey+"="); found {
			return environmentValue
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
		agentSessionModel.ClaudeAgentKindEnum: &fakeGithubAppClient{tokenLifetime: time.Hour},
	})
}

func newAgentRunTestSetupWithGithubApps(t *testing.T, fakeAgentCLI *fakeAgentCLIClient, githubAppClientsByAgentKind map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface) *agentRunTestSetup {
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
		Uuid:                   "agent-session-1",
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
	}))

	fakeLinearClient := &infrastructure.FakeLinearClient{}

	runContext, cancelRunContext := context.WithCancel(context.Background())
	t.Cleanup(cancelRunContext)

	agentRunService, err := agentRunServicePackage.NewAgentRunService(
		runContext,
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.IssueWriteRepo,
		testDependencies.CentralRepo.AgentSessionReadRepo,
		testDependencies.CentralRepo.AgentSessionWriteRepo,
		infra.NewGitClient(),
		fakeAgentCLI,
		infra.NewLinearClientRegistry(map[agentSessionModel.AgentKindEnum]infra.LinearClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: fakeLinearClient,
		}),
		infra.NewGithubAppClientRegistry(githubAppClientsByAgentKind),
	)
	require.NoError(t, err)

	return &agentRunTestSetup{
		agentRunService:  agentRunService,
		testDependencies: testDependencies,
		fakeLinearClient: fakeLinearClient,
		fakeAgentCLI:     fakeAgentCLI,
		worktreesPath:    worktreesPath,
	}
}

func startTestAgentRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(&agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       "agent-session-1",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Fix the bug.",
	}))
}

func startTestFollowUpRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(&agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       "agent-session-1",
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
	require.NoError(t, testSetup.testDependencies.Database.Where("uuid = ?", "agent-session-1").First(&agentSession).Error)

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
			agentSessionModel.ClaudeAgentKindEnum: &fakeGithubAppClient{tokenLifetime: 15*time.Minute + 200*time.Millisecond},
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
		&fakeAgentCLIClient{agentRunRequests: make(chan infra.AgentRunRequest, 1)},
		map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{},
	)

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "GitHub App")
	assert.Empty(t, testSetup.fakeAgentCLI.agentRunRequests)
}

func TestStartAgentRun_Success_WhenSecondRunReusesWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{agentRunRequests: make(chan infra.AgentRunRequest, 2)})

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
	testSetup := newAgentRunTestSetup(t, &fakeAgentCLIClient{agentRunRequests: make(chan infra.AgentRunRequest, 1)})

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
			{Message: "I will run the tests."},
			{Action: "Ran", Parameter: "go test ./..."},
			{Action: "Edited", Parameter: ""},
		},
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	postedContents := []infra.LinearAgentActivityContent{}
	for _, postedActivity := range testSetup.fakeLinearClient.PostedActivities() {
		postedContents = append(postedContents, postedActivity.ActivityContent)
	}

	assert.Equal(t, []infra.LinearAgentActivityContent{
		{Type: infra.ThoughtLinearAgentActivityTypeEnum, Body: "I will run the tests."},
		{Type: infra.ActionLinearAgentActivityTypeEnum, Action: "Ran", Parameter: "go test ./..."},
		{Type: infra.ResponseLinearAgentActivityTypeEnum, Body: "Opened pull request 7."},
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

func TestNewAgentRunService_Failure_WhenWorktreesPathIsRelative(t *testing.T) {
	t.Setenv("WORKTREES_PATH", "worktrees")

	_, err := agentRunServicePackage.NewAgentRunService(context.Background(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	require.Error(t, err)
}
