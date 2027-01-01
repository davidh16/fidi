//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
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

const testCodexAgentSessionUuid = "5d0e1a77-93c4-4b0e-8f7e-6a2b9c3d4e02"

type agentRunTestSetup struct {
	agentRunService         *agentRunServicePackage.AgentRunService
	stopAgentRunService     context.CancelFunc
	testDependencies        *infrastructure.TestDependencies
	fakeLinearClient        *infratest.FakeLinearClient
	fakeAgentCli            *infratest.FakeAgentCliClient
	linearClientRegistry    *infra.LinearClientRegistry
	githubAppClientRegistry *infra.GithubAppClientRegistry
	worktreesPath           string
}

// newAgentRunTestSetup creates an origin repository with one commit and a clone of it.
func newAgentRunTestSetup(t *testing.T, fakeAgentCli *infratest.FakeAgentCliClient) *agentRunTestSetup {
	t.Helper()

	return newAgentRunTestSetupWithGithubApps(t, fakeAgentCli, map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
		agentSessionModel.ClaudeAgentKindEnum: &infratest.FakeGithubAppClient{
			TokenLifetime: time.Hour,
		},
		agentSessionModel.CodexAgentKindEnum: &infratest.FakeGithubAppClient{
			TokenLifetime: time.Hour,
		},
	})
}

func newAgentRunTestSetupWithGithubApps(
	t *testing.T,
	fakeAgentCli *infratest.FakeAgentCliClient,
	githubAppClientsByAgentKind map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface,
) *agentRunTestSetup {
	t.Helper()

	infrastructure.SetTestGitIdentity(t)

	originRepositoryPath := infrastructure.NewTestOriginRepository(t)
	cloneRepositoryPath := filepath.Join(t.TempDir(), "clone")
	infrastructure.RunTestGit(t, "clone", "-q", originRepositoryPath, cloneRepositoryPath)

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

	fakeLinearClient := &infratest.FakeLinearClient{}

	testSetup := &agentRunTestSetup{
		testDependencies: testDependencies,
		fakeLinearClient: fakeLinearClient,
		fakeAgentCli:     fakeAgentCli,
		linearClientRegistry: infra.NewLinearClientRegistry(map[agentSessionModel.AgentKindEnum]infra.LinearClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: fakeLinearClient,
			agentSessionModel.CodexAgentKindEnum:  fakeLinearClient,
		}),
		githubAppClientRegistry: infra.NewGithubAppClientRegistry(githubAppClientsByAgentKind),
		worktreesPath:           worktreesPath,
	}

	testSetup.startAgentRunService(t)

	return testSetup
}

// newContextHandoffTestSetup starts the service with a separate limit for each agent, and a settings file under a temporary HOME.
func newContextHandoffTestSetup(t *testing.T, fakeAgentCli *infratest.FakeAgentCliClient) *agentRunTestSetup {
	t.Helper()

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CONTEXT_HANDOFF_CLAUDE_TOKENS", "")
	t.Setenv("CONTEXT_HANDOFF_CODEX_TOKENS", "300,000")

	return newAgentRunTestSetup(t, fakeAgentCli)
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
		testSetup.fakeAgentCli,
		testSetup.linearClientRegistry,
		testSetup.githubAppClientRegistry,
		infra.NewAgentGithubLoginClient(),
		infra.NewBridgeSettingsClient(),
	)
	require.NoError(t, err)

	testSetup.agentRunService = agentRunService
	testSetup.stopAgentRunService = cancelRunContext
}

func TestStartAgentRun_Success_WhenAgentRunsInNewWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		GhHostsFiles:     make(chan string, 1),
	})

	startTestAgentRun(t, testSetup)

	responseActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	expectedWorktreePath := filepath.Join(testSetup.worktreesPath, "davidh16", "political-spotlight", "per-28")

	issue, err := testSetup.testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(context.Background(), "issue-1")
	require.NoError(t, err)

	var agentSession agentSessionModel.AgentSession
	require.NoError(t, testSetup.testDependencies.Database.Where("uuid = ?", testAgentSessionUuid).First(&agentSession).Error)

	assert.Equal(t, "Opened pull request 7.", responseActivity.ActivityContent.Body)
	assert.Equal(t, expectedWorktreePath, agentRunRequest.WorkingDirectory)
	assert.Equal(t, "Fix the bug.", agentRunRequest.Prompt)
	assert.Contains(t, agentRunRequest.BridgeInstructions, "PER-28")
	assert.Equal(t, "per-28", infrastructure.RunTestGit(t, "-C", expectedWorktreePath, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.Empty(t, infrastructure.RunTestGit(t, "-C", expectedWorktreePath, "config", "--get", "--default", "", "branch.per-28.merge"))
	require.NotNil(t, issue.WorktreePath)
	assert.Equal(t, expectedWorktreePath, *issue.WorktreePath)
	require.NotNil(t, agentSession.CliSessionId)
	assert.Equal(t, "cli-session-1", *agentSession.CliSessionId)

	ghConfigFolderPath := environmentValue(agentRunRequest.AgentEnvironment, "GH_CONFIG_DIR")
	assert.Contains(t, <-testSetup.fakeAgentCli.GhHostsFiles, `oauth_token: "token-1"`)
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
		&infratest.FakeAgentCliClient{
			AgentRunRequests: make(chan infra.AgentRunRequest, 1),
			ReleaseRun:       make(chan struct{}),
		},
		map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: &infratest.FakeGithubAppClient{
				TokenLifetime: 15*time.Minute + 200*time.Millisecond,
			},
		},
	)

	startTestAgentRun(t, testSetup)
	agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	require.Eventually(t, func() bool {
		return strings.Contains(infratest.ReadGhHostsFile(&agentRunRequest), `oauth_token: "token-3"`)
	}, 10*time.Second, 20*time.Millisecond)

	close(testSetup.fakeAgentCli.ReleaseRun)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
}

func TestStartAgentRun_Failure_WhenAgentHasNoGithubApp(t *testing.T) {
	testSetup := newAgentRunTestSetupWithGithubApps(
		t,
		&infratest.FakeAgentCliClient{
			AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		},
		map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{},
	)

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "GitHub App")
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
}

func TestStartAgentRun_Success_WhenSecondRunReusesWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	startTestAgentRun(t, testSetup)

	require.Eventually(t, func() bool {
		return len(testSetup.fakeLinearClient.PostedActivities()) == 2
	}, 10*time.Second, 20*time.Millisecond)

	firstAgentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	secondAgentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	assert.Equal(t, firstAgentRunRequest.WorkingDirectory, secondAgentRunRequest.WorkingDirectory)
	assert.Equal(t, infra.ResponseLinearAgentActivityTypeEnum, testSetup.fakeLinearClient.PostedActivities()[1].ActivityContent.Type)
}

func TestStartAgentRun_Success_WhenFollowUpWaitsForActiveRun(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	firstAgentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	startTestFollowUpRun(t, testSetup)

	queuedActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ThoughtLinearAgentActivityTypeEnum)
	assert.Contains(t, queuedActivity.ActivityContent.Body, "An earlier run on this issue has not ended yet")
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)

	close(testSetup.fakeAgentCli.ReleaseRun)

	secondAgentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2
	}, 10*time.Second, 20*time.Millisecond)

	assert.Empty(t, firstAgentRunRequest.ResumeCliSessionId)
	assert.Equal(t, "Also add a test.", secondAgentRunRequest.Prompt)
	assert.Equal(t, "cli-session-1", secondAgentRunRequest.ResumeCliSessionId)
}

func TestStartAgentRun_Success_WhenFollowUpHasNoCliSessionYet(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	startTestFollowUpRun(t, testSetup)

	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	assert.Empty(t, agentRunRequest.ResumeCliSessionId)
}

func TestStartAgentRun_Success_WhenAgentAsksQuestion(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		FinalMessage:     "  QUESTION: Which page must show the new button?",
	})

	startTestAgentRun(t, testSetup)

	questionActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ElicitationLinearAgentActivityTypeEnum)
	agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	assert.Equal(t, "Which page must show the new button?", questionActivity.ActivityContent.Body)
	assert.Zero(t, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
	assert.Contains(t, agentRunRequest.BridgeInstructions, "QUESTION:")
}

func TestStartAgentRun_Success_WhenStepsArePostedBeforeAnswer(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		AgentSteps: []*infra.AgentStep{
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
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		AgentRunErr:      errors.New("usage limit reached"),
	})

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "usage limit reached")
}

func TestStartAgentRun_Success_WhenFinishedRunIsNoLongerStored(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	require.Eventually(t, func() bool {
		return len(listTestPendingAgentRuns(t, testSetup)) == 0
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStartAgentRun_Success_WhenShutdownKeepsInterruptedAndQueuedRuns(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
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
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	testSetup.stopAgentRunService()
	startTestAgentRun(t, testSetup)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	assert.Len(t, listTestPendingAgentRuns(t, testSetup), 1)
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
}

func TestContinuePendingAgentRuns_Success_WhenBridgeStartsAgain(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	testSetup.fakeAgentCli.ReleaseRun = nil
	testSetup.startAgentRunService(t)
	require.NoError(t, testSetup.agentRunService.ContinuePendingAgentRuns(context.Background()))

	continuedRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "cli-session-1", continuedRunRequest.ResumeCliSessionId)
	assert.Contains(t, continuedRunRequest.Prompt, "Fidi stopped while you worked")

	queuedRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "Also add a test.", queuedRunRequest.Prompt)

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2 &&
			len(listTestPendingAgentRuns(t, testSetup)) == 0
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStopAgentRuns_Success_WhenActiveAndWaitingRunsStop(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)

	stopTestAgentRuns(t, testSetup)

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "I stopped the work, as you asked. Write a new message to continue.", stopReply.ActivityContent.Body)

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
}

func TestStopAgentRuns_Success_WhenNothingRuns(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	stopTestAgentRuns(t, testSetup)

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "No work was running or waiting in this session, so there was nothing to stop.", stopReply.ActivityContent.Body)
}

func TestStopAgentRuns_Success_WhenRunAfterStopWorks(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	stopTestAgentRuns(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	close(testSetup.fakeAgentCli.ReleaseRun)
	startTestFollowUpRun(t, testSetup)

	followUpRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "cli-session-1", followUpRequest.ResumeCliSessionId)

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 2
	}, 5*time.Second, 10*time.Millisecond)
}

func TestStartAgentRun_Success_WhenFullContextIsHandedOff(t *testing.T) {
	t.Setenv("CONTEXT_HANDOFF_CLAUDE_TOKENS", "250000")

	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ContextTokens:    260000,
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

	firstRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "Fix the bug.", firstRunRequest.Prompt)

	handoffRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "Write a handoff document")

	freshCliSessionRequest := <-testSetup.fakeAgentCli.AgentRunRequests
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
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ContextTokens:    249999,
	})

	startTestAgentRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	assert.Len(t, testSetup.fakeAgentCli.AgentRunRequests, 1)
}

func TestStartAgentRun_Success_WhenFinishedRunIsAtUsageStop(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests:       make(chan infra.AgentRunRequest, 4),
		UsageReportsByRun:      [][]infra.AgentUsage{newTestFiveHourUsage(96)},
		FinishesAfterUsageStop: true,
		ContextTokens:          400000,
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	handoffRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "the other coding agent may continue your work")

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assertTestIssueHandoff(t, testSetup)
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenRunStopsAtUsageStop(t *testing.T) {
	testCases := map[string]struct {
		windowUsages        []infra.AgentUsage
		expectedUsageWindow infra.AgentUsageWindowEnum
		expectedStopMessage string
	}{
		"5-hour window": {
			windowUsages:        newTestFiveHourUsage(95),
			expectedUsageWindow: infra.FiveHourAgentUsageWindowEnum,
			expectedStopMessage: "I stopped at 95% of my 5-hour usage limit. I continue at ",
		},
		"5-hour window with a fuller weekly window": {
			windowUsages: append(newTestFiveHourUsage(95), infra.AgentUsage{
				UsageWindow: infra.WeeklyAgentUsageWindowEnum,
				UsedPercent: 98,
				ResetsAt:    time.Now().Add(72 * time.Hour),
			}),
			expectedUsageWindow: infra.FiveHourAgentUsageWindowEnum,
			expectedStopMessage: "I stopped at 95% of my 5-hour usage limit. I continue at ",
		},
		"both windows": {
			windowUsages: append(newTestFiveHourUsage(97), infra.AgentUsage{
				UsageWindow: infra.WeeklyAgentUsageWindowEnum,
				UsedPercent: 99,
				ResetsAt:    time.Now().Add(72 * time.Hour),
			}),
			expectedUsageWindow: infra.WeeklyAgentUsageWindowEnum,
			expectedStopMessage: "I stopped at 99% of my weekly usage limit. I continue at ",
		},
	}

	for testCaseName, testCase := range testCases {
		t.Run(testCaseName, func(t *testing.T) {
			testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
				AgentRunRequests:  make(chan infra.AgentRunRequest, 3),
				UsageReportsByRun: [][]infra.AgentUsage{testCase.windowUsages},
			})

			ctx := context.Background()

			startTestAgentRun(t, testSetup)
			<-testSetup.fakeAgentCli.AgentRunRequests

			handoffRequest := waitForAgentRunRequest(t, testSetup)
			assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
			assert.Contains(t, handoffRequest.Prompt, "Write a handoff document")

			waitForActivityBody(t, testSetup.fakeLinearClient, testCase.expectedStopMessage)
			waitForUsageLimitWait(t, testSetup)
			assertTestIssueHandoff(t, testSetup)

			agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(ctx)
			require.NoError(t, err)
			require.Len(t, agentRunStatuses, 1)
			assert.Equal(t, testCase.expectedUsageWindow, agentRunStatuses[0].UsageLimitWindow)

			assert.Never(t, func() bool {
				return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
			}, 300*time.Millisecond, 20*time.Millisecond)
			assert.Len(t, listTestPendingAgentRuns(t, testSetup), 1)

			testSetup.stopAgentRunService()
			require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
		})
	}
}

func TestStartAgentRun_Success_WhenUsageIsBelowStop(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		UsageReportsByRun: [][]infra.AgentUsage{
			append(newTestFiveHourUsage(94), infra.AgentUsage{
				UsageWindow: infra.WeeklyAgentUsageWindowEnum,
				UsedPercent: 98,
				ResetsAt:    time.Now().Add(72 * time.Hour),
			}),
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Equal(t, 1, countActivitiesWithBody(testSetup.fakeLinearClient, "linear-session-1", "Opened pull request 7."))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenRetriedRunIsStillAtUsageStop(t *testing.T) {
	windowUsages := newTestFiveHourUsage(96)

	// The second run writes the handoff.
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests:  make(chan infra.AgentRunRequest, 4),
		UsageReportsByRun: [][]infra.AgentUsage{windowUsages, nil, windowUsages},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForAgentRunRequest(t, testSetup)
	waitForUsageLimitWait(t, testSetup)

	startTestFollowUpRun(t, testSetup)

	retriedRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Contains(t, retriedRunRequest.Prompt, "stopped at the usage limit")
	waitForUsageLimitWait(t, testSetup)

	assert.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 20*time.Millisecond)
	assert.Len(t, listTestPendingAgentRuns(t, testSetup), 2)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
}

func TestStartAgentRun_Success_WhenAgentIsAtUsageStopBeforeStart(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests:  make(chan infra.AgentRunRequest, 4),
		UsageReportsByRun: [][]infra.AgentUsage{newTestFiveHourUsage(96)},
	})

	ctx := context.Background()
	secondAgentRunInput := &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       "7a1f9b60-2c35-4e0d-b1c8-0d9e8f7a6b03",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-2",
		IssueUuid:              "issue-2",
		Prompt:                 "Fix the second bug.",
	}

	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.CreateIssue(ctx, &issueModel.Issue{
		Uuid:            "issue-2",
		ProjectUuid:     "project-1",
		LinearIssueUuid: "linear-issue-2",
		Identifier:      "PER-29",
		Title:           "Fix the second bug",
	}))
	require.NoError(t, testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   secondAgentRunInput.AgentSessionUuid,
		IssueUuid:              "issue-2",
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-2",
	}))

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForAgentRunRequest(t, testSetup)
	waitForUsageLimitWait(t, testSetup)

	require.NoError(t, testSetup.agentRunService.StartAgentRun(ctx, secondAgentRunInput))
	waitForActivityBody(t, testSetup.fakeLinearClient, "I am at 96% of my 5-hour usage limit, so I start at ")
	assert.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 20*time.Millisecond)

	secondRunIsRetried, err := testSetup.agentRunService.RetryUsageLimitedAgentRun(ctx, &agentRunServicePackage.RetryUsageLimitedAgentRunInput{
		IssueUuid: "issue-2",
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)
	assert.True(t, secondRunIsRetried)

	secondRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, "Fix the second bug.", secondRunRequest.Prompt)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
}

func TestStartAgentRun_Success_WhenOtherAgentTakesOverAfterUsageStop(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests:  make(chan infra.AgentRunRequest, 3),
		UsageReportsByRun: [][]infra.AgentUsage{newTestFiveHourUsage(96)},
	})

	ctx := context.Background()

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForAgentRunRequest(t, testSetup)
	waitForUsageLimitWait(t, testSetup)

	makeCodexMainAgent(t, testSetup)
	startTestCodexRun(t, testSetup)

	codexRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, agentSessionModel.CodexAgentKindEnum, codexRunRequest.AgentKind)
	assert.Contains(t, codexRunRequest.Prompt, "<unfinished_messages>\nFix the bug.\n</unfinished_messages>")
	assert.Contains(t, codexRunRequest.Prompt, "<handoff>\nOpened pull request 7.\n</handoff>")

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))

	issue, err := testSetup.testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(ctx, "issue-1")
	require.NoError(t, err)
	assert.Nil(t, issue.HandoffDocument)
}

func TestStopAgentRuns_Success_WhenAgentWritesUsageHandoff(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests:  make(chan infra.AgentRunRequest, 3),
		ReleaseRun:        make(chan struct{}),
		UsageReportsByRun: [][]infra.AgentUsage{newTestFiveHourUsage(96)},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForAgentRunRequest(t, testSetup)

	stopTestAgentRuns(t, testSetup)

	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped the work, as you asked.")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenUsageLimitMakesRunWait(t *testing.T) {
	usageLimitResetsAt := time.Now().Add(time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind:    agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:     usageLimitResetsAt,
			LimitMessage: "You've hit your limit.",
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	require.NotNil(t, pendingAgentRuns[0].NotBefore)
	assert.Equal(t, usageLimitResetsAt.Add(time.Minute).Unix(), pendingAgentRuns[0].NotBefore.Unix())
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)

	stopTestAgentRuns(t, testSetup)
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped the work, as you asked.")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestContinuePendingAgentRuns_Success_WhenUsageLimitHasReset(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
		},
	})

	stopAtUsageLimitAndRestart(t, testSetup)

	continuedRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	assert.Equal(t, "cli-session-1", continuedRunRequest.ResumeCliSessionId)
	assert.Contains(t, continuedRunRequest.Prompt, "stopped at the usage limit")

	waitForActivityBody(t, testSetup.fakeLinearClient, "Opened pull request 7.")
	waitForActivityBody(t, testSetup.fakeLinearClient, "My usage limit has reset")
}

func TestContinuePendingAgentRuns_Success_WhenIssueWasDelegated(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
		},
	})

	makeCodexMainAgent(t, testSetup)
	stopAtUsageLimitAndRestart(t, testSetup)

	waitForActivityBody(t, testSetup.fakeLinearClient, "This issue now belongs to the other agent")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenOtherAgentTakesOverWaitingRun(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ReleaseRun:       make(chan struct{}),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)
	close(testSetup.fakeAgentCli.ReleaseRun)
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")

	makeCodexMainAgent(t, testSetup)
	startTestCodexRun(t, testSetup)

	codexRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, agentSessionModel.CodexAgentKindEnum, codexRunRequest.AgentKind)
	assert.Equal(t, `Work on PER-28.

The Claude agent worked on this issue before you, and it stopped at its usage limit. Continue its work on the same branch. It did not finish the messages below, so work on them too.

<unfinished_messages>
Fix the bug.

Also add a test.
</unfinished_messages>`, codexRunRequest.Prompt)

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Equal(t, 1, countActivitiesWithBody(testSetup.fakeLinearClient, "linear-session-1", "This issue now belongs to the other agent, so I do not continue."))
	assert.Equal(t, 1, countActivitiesWithBody(testSetup.fakeLinearClient, "linear-session-codex", "Opened pull request 7."))
}

func TestStartAgentRun_Success_WhenNewMessageRetriesWaitingRun(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ReleaseRun:       make(chan struct{}),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	ctx := context.Background()

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	testSetup.fakeAgentCli.ReleaseRun <- struct{}{}
	waitForUsageLimitWait(t, testSetup)

	startTestFollowUpRun(t, testSetup)

	retriedRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, "cli-session-1", retriedRunRequest.ResumeCliSessionId)
	assert.Contains(t, retriedRunRequest.Prompt, "stopped at the usage limit")
	waitForActivityBody(t, testSetup.fakeLinearClient, "I try again now, before the reset time of my usage limit.")

	agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(ctx)
	require.NoError(t, err)
	require.Len(t, agentRunStatuses, 2)
	assert.Equal(t, agentRunServicePackage.WorkingAgentRunStateEnum, agentRunStatuses[0].State)

	// After a restart, the retried run must not wait for the old reset time.
	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 2)
	require.NotNil(t, pendingAgentRuns[0].NotBefore)
	assert.False(t, pendingAgentRuns[0].NotBefore.After(time.Now()))

	close(testSetup.fakeAgentCli.ReleaseRun)

	followUpRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, "Also add a test.", followUpRunRequest.Prompt)

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenLimitStillAppliesAtRetry(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 4),
		AgentRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForUsageLimitWait(t, testSetup)

	startTestFollowUpRun(t, testSetup)
	waitForAgentRunRequest(t, testSetup)
	waitForUsageLimitWait(t, testSetup)

	assert.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 20*time.Millisecond)
	assert.Equal(t, 2, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))
	assert.Len(t, listTestPendingAgentRuns(t, testSetup), 2)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
}

func TestRetryUsageLimitedAgentRun_Success_WhenRunWaits(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	ctx := context.Background()
	claudeRetryInput := &agentRunServicePackage.RetryUsageLimitedAgentRunInput{
		IssueUuid: "issue-1",
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	}

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	workingRunIsRetried, err := testSetup.agentRunService.RetryUsageLimitedAgentRun(ctx, claudeRetryInput)
	require.NoError(t, err)
	assert.False(t, workingRunIsRetried)

	testSetup.fakeAgentCli.ReleaseRun <- struct{}{}
	waitForUsageLimitWait(t, testSetup)

	codexRunIsRetried, err := testSetup.agentRunService.RetryUsageLimitedAgentRun(ctx, &agentRunServicePackage.RetryUsageLimitedAgentRunInput{
		IssueUuid: "issue-1",
		AgentKind: agentSessionModel.CodexAgentKindEnum,
	})
	require.NoError(t, err)
	assert.False(t, codexRunIsRetried)
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)

	waitingRunIsRetried, err := testSetup.agentRunService.RetryUsageLimitedAgentRun(ctx, claudeRetryInput)
	require.NoError(t, err)
	assert.True(t, waitingRunIsRetried)
	waitForAgentRunRequest(t, testSetup)

	close(testSetup.fakeAgentCli.ReleaseRun)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestRetryUsageLimitedAgentRun_Failure_WhenIssueUuidIsMissing(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{})

	_, err := testSetup.agentRunService.RetryUsageLimitedAgentRun(context.Background(), &agentRunServicePackage.RetryUsageLimitedAgentRunInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
}

func TestStartAgentRun_Success_WhenWorkingAgentReachesLimitAfterTakeover(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	makeCodexMainAgent(t, testSetup)
	startTestCodexRun(t, testSetup)

	assert.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 20*time.Millisecond)

	close(testSetup.fakeAgentCli.ReleaseRun)

	codexRunRequest := waitForAgentRunRequest(t, testSetup)
	assert.Equal(t, agentSessionModel.CodexAgentKindEnum, codexRunRequest.AgentKind)
	assert.Contains(t, codexRunRequest.Prompt, "<unfinished_messages>\nFix the bug.\n</unfinished_messages>")

	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
}

func TestStartAgentRun_Success_WhenOtherAgentDoesNotOwnIssueOfWaitingRun(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
			ResetsAt:  time.Now().Add(time.Hour),
		},
	})

	ctx := context.Background()

	makeCodexMainAgent(t, testSetup)
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(ctx, "issue-1", testAgentSessionUuid))

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")
	startTestCodexRun(t, testSetup)

	assert.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 20*time.Millisecond)
	assert.Len(t, listTestPendingAgentRuns(t, testSetup), 2)

	testSetup.stopAgentRunService()
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
}

func TestContinuePendingAgentRuns_Success_WhenOtherAgentTookOverBeforeRestart(t *testing.T) {
	testCases := map[string]time.Duration{
		"limit has not reset": time.Hour,
		"limit has reset":     -time.Hour,
	}

	for testCaseName, timeUntilReset := range testCases {
		t.Run(testCaseName, func(t *testing.T) {
			testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
				AgentRunRequests: make(chan infra.AgentRunRequest, 3),
				FirstRunErr: &infra.AgentUsageLimitError{
					AgentKind: agentSessionModel.ClaudeAgentKindEnum,
					ResetsAt:  time.Now().Add(time.Hour),
				},
			})

			ctx := context.Background()

			startTestAgentRun(t, testSetup)
			<-testSetup.fakeAgentCli.AgentRunRequests
			waitForActivityBody(t, testSetup.fakeLinearClient, "I stopped because I reached my usage limit.")

			testSetup.stopAgentRunService()
			require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))

			pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
			require.Len(t, pendingAgentRuns, 1)
			require.NoError(t, testSetup.testDependencies.CentralRepo.PendingAgentRunWriteRepo.SetPendingAgentRunNotBefore(
				ctx,
				pendingAgentRuns[0].Uuid,
				time.Now().Add(timeUntilReset),
			))

			// A stopped bridge only stores the run.
			makeCodexMainAgent(t, testSetup)
			startTestCodexRun(t, testSetup)

			testSetup.startAgentRunService(t)
			require.NoError(t, testSetup.agentRunService.ContinuePendingAgentRuns(ctx))

			codexRunRequest := waitForAgentRunRequest(t, testSetup)
			assert.Equal(t, agentSessionModel.CodexAgentKindEnum, codexRunRequest.AgentKind)
			assert.Contains(t, codexRunRequest.Prompt, "<unfinished_messages>\nFix the bug.\n</unfinished_messages>")

			require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
			assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
			assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
		})
	}
}

func TestContinuePendingAgentRuns_Success_WhenRunOfNewOwnerIsBlocked(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind: agentSessionModel.ClaudeAgentKindEnum,
		},
	})

	stopAtUsageLimitAndRestart(t, testSetup)
	makeCodexMainAgent(t, testSetup)
	require.NoError(t, testSetup.agentRunService.StoreBlockedAgentRun(context.Background(), &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testCodexAgentSessionUuid,
		AgentKind:              agentSessionModel.CodexAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-codex",
		IssueUuid:              "issue-1",
		Prompt:                 "Work on PER-28.",
	}))

	waitForActivityBody(t, testSetup.fakeLinearClient, "This issue now belongs to the other agent")
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	assert.Equal(t, testCodexAgentSessionUuid, pendingAgentRuns[0].AgentSessionUuid)
	assert.Contains(t, pendingAgentRuns[0].Prompt, "<unfinished_messages>\nFix the bug.\n</unfinished_messages>")
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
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

func TestIssueHasAgentRun_Success_WhenRunWorksAndThenEnds(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
		ReleaseRun:       make(chan struct{}),
	})
	claudeRunInput := &agentRunServicePackage.IssueHasAgentRunInput{
		IssueUuid: "issue-1",
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	}

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	issueHasClaudeRun, err := testSetup.agentRunService.IssueHasAgentRun(context.Background(), claudeRunInput)
	require.NoError(t, err)
	assert.True(t, issueHasClaudeRun)

	issueHasCodexRun, err := testSetup.agentRunService.IssueHasAgentRun(context.Background(), &agentRunServicePackage.IssueHasAgentRunInput{
		IssueUuid: "issue-1",
		AgentKind: agentSessionModel.CodexAgentKindEnum,
	})
	require.NoError(t, err)
	assert.False(t, issueHasCodexRun)

	otherIssueHasClaudeRun, err := testSetup.agentRunService.IssueHasAgentRun(context.Background(), &agentRunServicePackage.IssueHasAgentRunInput{
		IssueUuid: "issue-2",
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)
	assert.False(t, otherIssueHasClaudeRun)

	close(testSetup.fakeAgentCli.ReleaseRun)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))

	issueHasClaudeRun, err = testSetup.agentRunService.IssueHasAgentRun(context.Background(), claudeRunInput)
	require.NoError(t, err)
	assert.False(t, issueHasClaudeRun)
}

func TestIssueHasAgentRun_Success_WhenRunIsBlocked(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{})
	storeTestBlockedAgentRun(t, testSetup)

	issueHasAgentRun, err := testSetup.agentRunService.IssueHasAgentRun(context.Background(), &agentRunServicePackage.IssueHasAgentRunInput{
		IssueUuid: "issue-1",
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)
	assert.True(t, issueHasAgentRun)
}

func TestIssueHasAgentRun_Failure_WhenIssueUuidIsMissing(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{})

	_, err := testSetup.agentRunService.IssueHasAgentRun(context.Background(), &agentRunServicePackage.IssueHasAgentRunInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
}

func TestListAgentRunStatuses_Success_WhenRunWorksAndFollowUpWaits(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ThoughtLinearAgentActivityTypeEnum)

	agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []agentRunServicePackage.AgentRunStatus{
		{
			AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
			IssueIdentifier: "PER-28",
			ProjectName:     "Bridge",
			State:           agentRunServicePackage.WorkingAgentRunStateEnum,
		},
		{
			AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
			IssueIdentifier: "PER-28",
			ProjectName:     "Bridge",
			State:           agentRunServicePackage.QueuedAgentRunStateEnum,
		},
	}, agentRunStatuses)

	close(testSetup.fakeAgentCli.ReleaseRun)
	<-testSetup.fakeAgentCli.AgentRunRequests

	require.Eventually(t, func() bool {
		agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())
		return err == nil && len(agentRunStatuses) == 0
	}, 10*time.Second, 20*time.Millisecond)
}

func TestListAgentRunStatuses_Success_WhenRunWaitsForUsageLimit(t *testing.T) {
	usageLimitResetsAt := time.Now().Add(time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		FirstRunErr: &infra.AgentUsageLimitError{
			AgentKind:   agentSessionModel.ClaudeAgentKindEnum,
			UsageWindow: infra.WeeklyAgentUsageWindowEnum,
			ResetsAt:    usageLimitResetsAt,
		},
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests

	var agentRunStatuses []agentRunServicePackage.AgentRunStatus
	require.Eventually(t, func() bool {
		var err error
		agentRunStatuses, err = testSetup.agentRunService.ListAgentRunStatuses(context.Background())
		return err == nil && len(agentRunStatuses) == 1 && agentRunStatuses[0].State == agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum
	}, 10*time.Second, 20*time.Millisecond)

	assert.Equal(t, agentRunServicePackage.AgentRunStatus{
		AgentKind:        agentSessionModel.ClaudeAgentKindEnum,
		IssueIdentifier:  "PER-28",
		ProjectName:      "Bridge",
		State:            agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
		UsageLimitWindow: infra.WeeklyAgentUsageWindowEnum,
		ContinuesAt:      usageLimitResetsAt.Add(time.Minute),
	}, agentRunStatuses[0])
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]infra.AgentUsage{
		agentSessionModel.ClaudeAgentKindEnum: {
			UsageWindow: infra.WeeklyAgentUsageWindowEnum,
			UsedPercent: 100,
			ResetsAt:    usageLimitResetsAt,
		},
	}, testSetup.agentRunService.GetLatestAgentUsages(context.Background()))

	stopTestAgentRuns(t, testSetup)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(context.Background()))
}

func TestGetLatestAgentUsages_Success_WhenRunReportsUsage(t *testing.T) {
	usageResetsAt := time.Now().Add(3 * time.Hour).Truncate(time.Second)

	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		UsageReportsByRun: [][]infra.AgentUsage{
			{
				{
					UsedPercent: 42,
					ResetsAt:    usageResetsAt,
				},
				{
					UsedPercent: 12,
					ResetsAt:    usageResetsAt,
				},
			},
		},
	})

	assert.Empty(t, testSetup.agentRunService.GetLatestAgentUsages(context.Background()))

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)

	require.Eventually(t, func() bool {
		return len(testSetup.agentRunService.GetLatestAgentUsages(context.Background())) == 1
	}, 10*time.Second, 20*time.Millisecond)

	assert.Equal(t, infra.AgentUsage{
		UsedPercent: 42,
		ResetsAt:    usageResetsAt,
	}, testSetup.agentRunService.GetLatestAgentUsages(context.Background())[agentSessionModel.ClaudeAgentKindEnum])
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
	testSetup := newContextHandoffTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	assert.Equal(t, map[agentSessionModel.AgentKindEnum]int{
		agentSessionModel.ClaudeAgentKindEnum: 250000,
		agentSessionModel.CodexAgentKindEnum:  300000,
	}, testSetup.agentRunService.GetContextHandoffTokens(context.Background()))
}

func TestSaveContextHandoffTokens_Success_WhenLimitIsInRange(t *testing.T) {
	testSetup := newContextHandoffTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	savedContextHandoffTokens, err := testSetup.agentRunService.SaveContextHandoffTokens(context.Background(), &agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:            agentSessionModel.ClaudeAgentKindEnum,
		ContextHandoffTokens: 180000,
	})
	require.NoError(t, err)
	assert.Equal(t, 180000, savedContextHandoffTokens)
	assert.Equal(t, map[agentSessionModel.AgentKindEnum]int{
		agentSessionModel.ClaudeAgentKindEnum: 180000,
		agentSessionModel.CodexAgentKindEnum:  300000,
	}, testSetup.agentRunService.GetContextHandoffTokens(context.Background()))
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
			testSetup := newContextHandoffTestSetup(t, &infratest.FakeAgentCliClient{
				AgentRunRequests: make(chan infra.AgentRunRequest, 1),
			})

			_, err := testSetup.agentRunService.SaveContextHandoffTokens(context.Background(), &agentRunServicePackage.SaveContextHandoffTokensInput{
				AgentKind:            agentSessionModel.CodexAgentKindEnum,
				ContextHandoffTokens: invalidContextHandoffTokens,
			})
			infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
			assert.Equal(t, 300000, testSetup.agentRunService.GetContextHandoffTokens(context.Background())[agentSessionModel.CodexAgentKindEnum])
		})
	}
}

func TestStartAgentRun_Success_WhenSavedLimitIsAboveContext(t *testing.T) {
	testSetup := newContextHandoffTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ContextTokens:    260000,
	})

	ctx := context.Background()

	_, err := testSetup.agentRunService.SaveContextHandoffTokens(context.Background(), &agentRunServicePackage.SaveContextHandoffTokensInput{
		AgentKind:            agentSessionModel.ClaudeAgentKindEnum,
		ContextHandoffTokens: 300000,
	})
	require.NoError(t, err)

	startTestAgentRun(t, testSetup)

	<-testSetup.fakeAgentCli.AgentRunRequests

	require.Eventually(t, func() bool {
		return countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, testSetup.agentRunService.WaitForAgentRuns(ctx))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
}

func TestHandOverIssue_Success_WhenRunsStopAndAgentWritesHandoff(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 3),
		ReleaseRun:       make(chan struct{}),
		FinalMessage:     "The parser is done. The tests are open.",
	})
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(context.Background(), "issue-1", testAgentSessionUuid))

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)

	handoffDocuments := make(chan string, 1)

	go func() {
		handoffDocument, err := testSetup.agentRunService.HandOverIssue(context.Background(), &agentRunServicePackage.HandOverIssueInput{
			IssueUuid: "issue-1",
		})
		assert.NoError(t, err)

		handoffDocuments <- handoffDocument
	}()

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "I stopped the work, because this issue moves to another computer.", stopReply.ActivityContent.Body)

	handoffRequest := <-testSetup.fakeAgentCli.AgentRunRequests
	close(testSetup.fakeAgentCli.ReleaseRun)

	assert.Equal(t, "The parser is done. The tests are open.", <-handoffDocuments)
	assert.Equal(t, "cli-session-1", handoffRequest.ResumeCliSessionId)
	assert.Contains(t, handoffRequest.Prompt, "push the branch to origin")
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
	assert.Equal(t, 1, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
}

func TestHandOverIssue_Success_WhenIssueHasNoCliSession(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(context.Background(), "issue-1", testAgentSessionUuid))

	handoffDocument, err := testSetup.agentRunService.HandOverIssue(context.Background(), &agentRunServicePackage.HandOverIssueInput{
		IssueUuid: "issue-1",
	})
	require.NoError(t, err)

	assert.Empty(t, handoffDocument)
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
}

func TestStopIssueAgentRuns_Success_WhenActiveRunEndsBeforeReturn(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 2),
		ReleaseRun:       make(chan struct{}),
	})

	startTestAgentRun(t, testSetup)
	<-testSetup.fakeAgentCli.AgentRunRequests
	startTestFollowUpRun(t, testSetup)

	require.NoError(t, testSetup.agentRunService.StopIssueAgentRuns(context.Background(), &agentRunServicePackage.StopIssueAgentRunsInput{
		IssueUuid: "issue-1",
		StopReply: "I stopped the work, because the pull request of this issue was merged.",
	}))

	agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())
	require.NoError(t, err)
	assert.Empty(t, agentRunStatuses)

	assert.Equal(t, 1, countActivitiesOfType(testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum))
	assert.Equal(t, 0, countActivitiesOfType(testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum))

	stopReply := waitForActivityType(t, testSetup.fakeLinearClient, infra.ResponseLinearAgentActivityTypeEnum)
	assert.Equal(t, "I stopped the work, because the pull request of this issue was merged.", stopReply.ActivityContent.Body)
	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
}

func TestContinuePendingAgentRuns_Success_WhenStoredRunIsBlocked(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	storeTestBlockedAgentRun(t, testSetup)

	testSetup.stopAgentRunService()
	testSetup.startAgentRunService(t)
	require.NoError(t, testSetup.agentRunService.ContinuePendingAgentRuns(context.Background()))

	pendingAgentRuns := listTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	assert.True(t, pendingAgentRuns[0].BlockedByIssues)
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)

	require.NoError(t, testSetup.agentRunService.StartBlockedAgentRun(context.Background(), &agentRunServicePackage.StartBlockedAgentRunInput{
		PendingAgentRunUuid: pendingAgentRuns[0].Uuid,
	}))

	assert.Equal(t, "Fix the bug.", (<-testSetup.fakeAgentCli.AgentRunRequests).Prompt)
}

func TestStopIssueAgentRuns_Success_WhenStoredRunIsBlocked(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	storeTestBlockedAgentRun(t, testSetup)

	require.NoError(t, testSetup.agentRunService.StopIssueAgentRuns(context.Background(), &agentRunServicePackage.StopIssueAgentRunsInput{
		IssueUuid: "issue-1",
		StopReply: "I stopped the work, because the pull request of this issue was merged.",
	}))

	assert.Empty(t, listTestPendingAgentRuns(t, testSetup))
	assert.Empty(t, testSetup.fakeLinearClient.PostedActivities())
}

func TestStartAgentRun_Success_WhenNewWorktreeStartsFromPushedBranch(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	project, err := testSetup.testDependencies.CentralRepo.ProjectReadRepo.GetProjectByUuid(context.Background(), "project-1")
	require.NoError(t, err)

	otherComputerClonePath := filepath.Join(t.TempDir(), "other-computer-clone")
	originRepositoryUrl := infrastructure.RunTestGit(t, "-C", project.LocalRepositoryPath, "remote", "get-url", "origin")
	infrastructure.RunTestGit(t, "clone", "-q", originRepositoryUrl, otherComputerClonePath)
	infrastructure.RunTestGit(t, "-C", otherComputerClonePath, "checkout", "-q", "-b", "per-28")
	require.NoError(t, os.WriteFile(filepath.Join(otherComputerClonePath, "parser.go"), []byte("package parser\n"), 0o600))
	infrastructure.RunTestGit(t, "-C", otherComputerClonePath, "add", ".")
	infrastructure.RunTestGit(t, "-C", otherComputerClonePath, "commit", "-q", "-m", "Work in progress")
	infrastructure.RunTestGit(t, "-C", otherComputerClonePath, "push", "-q", "origin", "per-28")

	startTestAgentRun(t, testSetup)

	agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests

	assert.FileExists(t, filepath.Join(agentRunRequest.WorkingDirectory, "parser.go"))
	assert.Empty(t, infrastructure.RunTestGit(t, "-C", agentRunRequest.WorkingDirectory, "config", "--get", "--default", "", "branch.per-28.merge"))
}

func TestStartAgentRun_Failure_WhenBranchIsCheckedOutInOtherWorktree(t *testing.T) {
	testSetup := newAgentRunTestSetup(t, &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 1),
	})

	project, err := testSetup.testDependencies.CentralRepo.ProjectReadRepo.GetProjectByUuid(context.Background(), "project-1")
	require.NoError(t, err)

	otherWorktreePath := filepath.Join(t.TempDir(), "other-worktree")
	infrastructure.RunTestGit(t, "-C", project.LocalRepositoryPath, "worktree", "add", "-q", "-b", "per-28", otherWorktreePath)

	startTestAgentRun(t, testSetup)

	errorActivity := waitForActivityType(t, testSetup.fakeLinearClient, infra.ErrorLinearAgentActivityTypeEnum)
	assert.Contains(t, errorActivity.ActivityContent.Body, "the branch per-28 is checked out in another folder: ")
	assert.Contains(t, errorActivity.ActivityContent.Body, "other-worktree. Switch that folder to another branch, then write to me again")
	assert.Empty(t, testSetup.fakeAgentCli.AgentRunRequests)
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

func startTestAgentRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(context.Background(), &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Fix the bug.",
	}))
}

func storeTestBlockedAgentRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StoreBlockedAgentRun(context.Background(), &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Fix the bug.",
	}))
}

func startTestFollowUpRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(context.Background(), &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
		Prompt:                 "Also add a test.",
		ResumeCliSession:       true,
	}))
}

// makeCodexMainAgent creates a session of Codex, and makes it the main session of the issue.
func makeCodexMainAgent(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	ctx := context.Background()

	require.NoError(t, testSetup.testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   testCodexAgentSessionUuid,
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.CodexAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-codex",
	}))
	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(ctx, "issue-1", testCodexAgentSessionUuid))
}

func startTestCodexRun(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.agentRunService.StartAgentRun(context.Background(), &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       testCodexAgentSessionUuid,
		AgentKind:              agentSessionModel.CodexAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-codex",
		IssueUuid:              "issue-1",
		Prompt:                 "Work on PER-28.",
	}))
}

// newTestFiveHourUsage returns a usage report with only the 5-hour window, which resets in one hour.
func newTestFiveHourUsage(usedPercent float64) []infra.AgentUsage {
	return []infra.AgentUsage{
		{
			UsageWindow: infra.FiveHourAgentUsageWindowEnum,
			UsedPercent: usedPercent,
			ResetsAt:    time.Now().Add(time.Hour),
		},
	}
}

func assertTestIssueHandoff(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	issue, err := testSetup.testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(context.Background(), "issue-1")
	require.NoError(t, err)
	require.NotNil(t, issue.HandoffDocument)
	assert.Equal(t, "Opened pull request 7.", *issue.HandoffDocument)
	assert.Equal(t, agentSessionModel.ClaudeAgentKindEnum, *issue.HandoffAgentKind)
}

// waitForUsageLimitWait returns when the active run of the issue waits for its usage limit.
func waitForUsageLimitWait(t *testing.T, testSetup *agentRunTestSetup) {
	t.Helper()

	require.Eventually(t, func() bool {
		agentRunStatuses, err := testSetup.agentRunService.ListAgentRunStatuses(context.Background())

		return err == nil && slices.ContainsFunc(agentRunStatuses, func(agentRunStatus agentRunServicePackage.AgentRunStatus) bool {
			return agentRunStatus.State == agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum
		})
	}, 10*time.Second, 20*time.Millisecond)
}

func waitForAgentRunRequest(t *testing.T, testSetup *agentRunTestSetup) infra.AgentRunRequest {
	t.Helper()

	select {
	case agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests:
		return agentRunRequest
	case <-time.After(10 * time.Second):
		require.FailNow(t, "no agent run started")
		return infra.AgentRunRequest{}
	}
}

func countActivitiesWithBody(fakeLinearClient *infratest.FakeLinearClient, linearAgentSessionUuid string, activityBody string) int {
	activityCount := 0

	for _, postedActivity := range fakeLinearClient.PostedActivities() {
		if postedActivity.LinearAgentSessionUuid == linearAgentSessionUuid && postedActivity.ActivityContent.Body == activityBody {
			activityCount++
		}
	}

	return activityCount
}

func countActivitiesOfType(fakeLinearClient *infratest.FakeLinearClient, activityType infra.LinearAgentActivityTypeEnum) int {
	activityCount := 0

	for _, postedActivity := range fakeLinearClient.PostedActivities() {
		if postedActivity.ActivityContent.Type == activityType {
			activityCount++
		}
	}

	return activityCount
}

func waitForActivityType(t *testing.T, fakeLinearClient *infratest.FakeLinearClient, activityType infra.LinearAgentActivityTypeEnum) infratest.PostedLinearActivity {
	t.Helper()

	var matchingActivity infratest.PostedLinearActivity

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

	require.NoError(t, testSetup.agentRunService.StopAgentRuns(context.Background(), &agentRunServicePackage.StopAgentRunsInput{
		AgentSessionUuid:       testAgentSessionUuid,
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
		IssueUuid:              "issue-1",
	}))
}

func waitForActivityBody(t *testing.T, fakeLinearClient *infratest.FakeLinearClient, bodyPrefix string) {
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
	<-testSetup.fakeAgentCli.AgentRunRequests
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
