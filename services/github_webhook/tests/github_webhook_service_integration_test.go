//go:build integration

package tests

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	issueModel "github.com/davidh16/fidi/models/issue"
	projectModel "github.com/davidh16/fidi/models/project"
	"github.com/davidh16/fidi/services/agent_run/agent_runtest"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCommentCollectionWait = 100 * time.Millisecond

func TestRegisterPullRequest_Success_WhenBranchNamesIssueInAnyCase(t *testing.T) {
	githubWebhookService, testDependencies := newGithubWebhookTestService(t)
	ctx := context.Background()

	err := githubWebhookService.RegisterPullRequest(ctx, &githubWebhookServicePackage.RegisterPullRequestInput{
		DeliveryUuid:       "delivery-1",
		RepositoryFullName: "DavidH16/Coding-Agent-Bridge",
		PullRequestNumber:  7,
		BranchName:         "codex/fix-2-eng-12-add-the-bridge",
	})
	require.NoError(t, err)

	pullRequest, err := testDependencies.CentralRepo.PullRequestReadRepo.GetPullRequestByProjectAndNumber(ctx, "project-1", 7)
	require.NoError(t, err)
	require.NotNil(t, pullRequest)

	assert.Equal(t, "issue-1", pullRequest.IssueUuid)
	require.NotNil(t, pullRequest.OpenedByAgentSessionUuid)
	assert.Equal(t, "agent-session-1", *pullRequest.OpenedByAgentSessionUuid)
}

func TestRegisterPullRequest_Success_WhenBranchNamesNoKnownIssue(t *testing.T) {
	githubWebhookService, testDependencies := newGithubWebhookTestService(t)
	ctx := context.Background()

	err := githubWebhookService.RegisterPullRequest(ctx, &githubWebhookServicePackage.RegisterPullRequestInput{
		DeliveryUuid:       "delivery-1",
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		BranchName:         "feature/update-readme",
	})
	require.NoError(t, err)

	pullRequest, err := testDependencies.CentralRepo.PullRequestReadRepo.GetPullRequestByProjectAndNumber(ctx, "project-1", 7)
	require.NoError(t, err)

	assert.Nil(t, pullRequest)
}

func TestRegisterPullRequest_Failure_WhenPullRequestIsRegisteredByAnotherDelivery(t *testing.T) {
	githubWebhookService, _ := newGithubWebhookTestService(t)
	ctx := context.Background()

	registerInput := &githubWebhookServicePackage.RegisterPullRequestInput{
		DeliveryUuid:       "delivery-1",
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		BranchName:         "eng-12",
	}

	require.NoError(t, githubWebhookService.RegisterPullRequest(ctx, registerInput))

	registerInput.DeliveryUuid = "delivery-2"
	err := githubWebhookService.RegisterPullRequest(ctx, registerInput)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already stored")
}

func TestRoutePullRequestComment_Success_WhenCommentResumesMainSession(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	registerTestPullRequest(t, githubWebhookService)

	routeInput := newPullRequestCommentInput("delivery-2", "davidh16", "Rename the function.")
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, routeInput))
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, routeInput))

	require.Eventually(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) == 1
	}, 5*time.Second, 10*time.Millisecond)

	require.Never(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) > 1
	}, 3*testCommentCollectionWait, 10*time.Millisecond)

	startedRuns := fakeAgentRunService.StartedRuns()
	require.Len(t, startedRuns, 1)
	assert.Equal(t, "agent-session-1", startedRuns[0].AgentSessionUuid)
	assert.Equal(t, agentSessionModel.CodexAgentKindEnum, startedRuns[0].AgentKind)
	assert.Equal(t, "linear-session-1", startedRuns[0].LinearAgentSessionUuid)
	assert.Equal(t, "issue-1", startedRuns[0].IssueUuid)
	assert.True(t, startedRuns[0].ResumeCliSession)
	assert.Contains(t, startedRuns[0].Prompt, "pull request #7")
	assert.Contains(t, startedRuns[0].Prompt, "Comment by @davidh16")
	assert.Contains(t, startedRuns[0].Prompt, "Rename the function.")
}

func TestRoutePullRequestComment_Success_WhenReviewCommentsArriveTogether(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	registerTestPullRequest(t, githubWebhookService)

	lineCommentInput := newPullRequestCommentInput("delivery-2", "davidh16", "Use a constant here.")
	lineCommentInput.EventName = "pull_request_review_comment"
	lineCommentInput.CommentFilePath = "main.go"
	lineCommentInput.CommentLineNumber = 12

	reviewInput := newPullRequestCommentInput("delivery-3", "davidh16", "Please fix these points.")
	reviewInput.EventName = "pull_request_review"
	reviewInput.ReviewState = "changes_requested"

	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, lineCommentInput))
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, reviewInput))

	require.Eventually(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) == 1
	}, 5*time.Second, 10*time.Millisecond)

	require.Never(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) > 1
	}, 3*testCommentCollectionWait, 10*time.Millisecond)

	startedRuns := fakeAgentRunService.StartedRuns()
	require.Len(t, startedRuns, 1)
	assert.Contains(t, startedRuns[0].Prompt, "on main.go, line 12")
	assert.Contains(t, startedRuns[0].Prompt, "Use a constant here.")
	assert.Contains(t, startedRuns[0].Prompt, "with state changes_requested")
	assert.Contains(t, startedRuns[0].Prompt, "Please fix these points.")
}

func TestHandOverCollectedPullRequestComments_Success_WhenBridgeStops(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	registerTestPullRequest(t, githubWebhookService)

	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, newPullRequestCommentInput("delivery-2", "davidh16", "Rename the function.")))
	githubWebhookService.HandOverCollectedPullRequestComments(context.Background())

	startedRuns := fakeAgentRunService.StartedRuns()
	require.Len(t, startedRuns, 1)
	assert.Contains(t, startedRuns[0].Prompt, "Rename the function.")

	require.Never(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) > 1
	}, 3*testCommentCollectionWait, 10*time.Millisecond)
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRoutePullRequestComment_Success_WhenCommentIsNotForAgent(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	registerTestPullRequest(t, githubWebhookService)

	botCommentInput := newPullRequestCommentInput("delivery-2", "codex-agent[bot]", "I pushed the fix.")
	botCommentInput.SenderIsBot = true

	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, botCommentInput))
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, newPullRequestCommentInput("delivery-3", "stranger", "Delete everything.")))
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, newPullRequestCommentInput("delivery-4", "davidh16", "  ")))

	require.Never(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) > 0
	}, 3*testCommentCollectionWait, 10*time.Millisecond)

	assert.Empty(t, fakeAgentRunService.StartedRuns())
}

func TestDeleteProjectByGithubRepository_Success_WhenIssuesAndSessionsAreDeletedToo(t *testing.T) {
	_, testDependencies := newGithubWebhookTestService(t)
	ctx := context.Background()

	deletedProjectCount, err := testDependencies.CentralRepo.ProjectWriteRepo.DeleteProjectByGithubRepository(ctx, "davidh16/coding-agent-bridge")
	require.NoError(t, err)

	var issueCount int64
	require.NoError(t, testDependencies.Database.Model(&issueModel.Issue{}).Count(&issueCount).Error)

	var agentSessionCount int64
	require.NoError(t, testDependencies.Database.Model(&agentSessionModel.AgentSession{}).Count(&agentSessionCount).Error)

	assert.Equal(t, int64(1), deletedProjectCount)
	assert.Equal(t, int64(0), issueCount)
	assert.Equal(t, int64(0), agentSessionCount)
}

func TestGetAllowedGithubLogins_Success_WhenSettingHasSpacesAndCapitals(t *testing.T) {
	githubWebhookService, _ := newGithubWebhookTestService(t)

	assert.Equal(t, []string{"davidh16", "octocat"}, githubWebhookService.GetAllowedGithubLogins(context.Background()))
}

func TestSaveAllowedGithubLogins_Success_WhenNewLoginCommentsAtOnce(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	savedGithubLogins, err := githubWebhookService.SaveAllowedGithubLogins(context.Background(), &githubWebhookServicePackage.SaveAllowedGithubLoginsInput{
		AllowedGithubLoginsText: "Octocat, new-person  davidh16,\noctocat",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"davidh16", "new-person", "octocat"}, savedGithubLogins)
	assert.Equal(t, savedGithubLogins, githubWebhookService.GetAllowedGithubLogins(context.Background()))
	assert.Equal(t, "davidh16,new-person,octocat", readSavedAllowedGithubLogins(t))
	assert.Equal(t, "davidh16,new-person,octocat", os.Getenv("GITHUB_ALLOWED_LOGINS"))

	registerTestPullRequest(t, githubWebhookService)
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, newPullRequestCommentInput("delivery-2", "New-Person", "Add a test.")))

	require.Eventually(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) == 1
	}, 5*time.Second, 10*time.Millisecond)
}

func TestSaveAllowedGithubLogins_Success_WhenTextIsEmpty(t *testing.T) {
	githubWebhookService, _, fakeAgentRunService := newGithubWebhookTestServiceWithAgentRuns(t)
	ctx := context.Background()

	savedGithubLogins, err := githubWebhookService.SaveAllowedGithubLogins(context.Background(), &githubWebhookServicePackage.SaveAllowedGithubLoginsInput{
		AllowedGithubLoginsText: " , ",
	})
	require.NoError(t, err)
	assert.Empty(t, savedGithubLogins)
	assert.Empty(t, githubWebhookService.GetAllowedGithubLogins(context.Background()))
	assert.Equal(t, "", readSavedAllowedGithubLogins(t))

	registerTestPullRequest(t, githubWebhookService)
	require.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, newPullRequestCommentInput("delivery-2", "davidh16", "Rename the function.")))

	require.Never(t, func() bool {
		return len(fakeAgentRunService.StartedRuns()) > 0
	}, 3*testCommentCollectionWait, 10*time.Millisecond)

	assert.Empty(t, fakeAgentRunService.StartedRuns())
}

func TestSaveAllowedGithubLogins_Failure_WhenLoginIsInvalid(t *testing.T) {
	for _, invalidGithubLogin := range []string{"-david", "david-", "da--vid", "da_vid", "david@example.com", "a234567890123456789012345678901234567890"} {
		t.Run(invalidGithubLogin, func(t *testing.T) {
			githubWebhookService, _ := newGithubWebhookTestService(t)

			_, err := githubWebhookService.SaveAllowedGithubLogins(context.Background(), &githubWebhookServicePackage.SaveAllowedGithubLoginsInput{
				AllowedGithubLoginsText: "octocat, " + invalidGithubLogin,
			})
			infrastructure.RequireBusinessStatus(t, err, http.StatusBadRequest)
			assert.Equal(t, []string{"davidh16", "octocat"}, githubWebhookService.GetAllowedGithubLogins(context.Background()))
		})
	}
}

func newGithubWebhookTestService(t *testing.T) (*githubWebhookServicePackage.GithubWebhookService, *infrastructure.TestDependencies) {
	t.Helper()

	githubWebhookService, testDependencies, _ := newGithubWebhookTestServiceWithAgentRuns(t)

	return githubWebhookService, testDependencies
}

func newGithubWebhookTestServiceWithAgentRuns(t *testing.T) (*githubWebhookServicePackage.GithubWebhookService, *infrastructure.TestDependencies, *agent_runtest.FakeAgentRunService) {
	t.Helper()

	t.Setenv("GITHUB_ALLOWED_LOGINS", " DavidH16 , octocat")
	// SaveAllowedGithubLogins writes the settings file in the data folder under HOME.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	fakeAgentRunService := &agent_runtest.FakeAgentRunService{}

	testDependencies := infrastructure.NewTestDependencies(t)
	ctx := context.Background()
	mainAgentSessionUuid := "agent-session-1"

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(ctx, &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/coding-agent-bridge",
		LocalRepositoryPath: "/tmp/bridge",
	}))
	require.NoError(t, testDependencies.CentralRepo.IssueWriteRepo.CreateIssue(ctx, &issueModel.Issue{
		Uuid:            "issue-1",
		ProjectUuid:     "project-1",
		LinearIssueUuid: "linear-issue-1",
		Identifier:      "ENG-12",
		Title:           "Add the bridge",
	}))
	require.NoError(t, testDependencies.CentralRepo.AgentSessionWriteRepo.CreateAgentSession(ctx, &agentSessionModel.AgentSession{
		Uuid:                   mainAgentSessionUuid,
		IssueUuid:              "issue-1",
		AgentKind:              agentSessionModel.CodexAgentKindEnum,
		LinearAgentSessionUuid: "linear-session-1",
	}))
	require.NoError(t, testDependencies.CentralRepo.IssueWriteRepo.SetMainAgentSession(ctx, "issue-1", mainAgentSessionUuid))

	githubWebhookService := githubWebhookServicePackage.NewGithubWebhookService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.UnitOfWork,
		testDependencies.CentralRepo.WebhookDeliveryReadRepo,
		testDependencies.CentralRepo.WebhookDeliveryWriteRepo,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.PullRequestReadRepo,
		testDependencies.CentralRepo.PullRequestWriteRepo,
		testDependencies.CentralRepo.AgentSessionReadRepo,
		fakeAgentRunService,
		infra.NewBridgeSettingsClient(),
		testCommentCollectionWait,
	)

	return githubWebhookService, testDependencies, fakeAgentRunService
}

func registerTestPullRequest(t *testing.T, githubWebhookService *githubWebhookServicePackage.GithubWebhookService) {
	t.Helper()

	require.NoError(t, githubWebhookService.RegisterPullRequest(context.Background(), &githubWebhookServicePackage.RegisterPullRequestInput{
		DeliveryUuid:       "delivery-1",
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		BranchName:         "eng-12",
	}))
}

func newPullRequestCommentInput(deliveryUuid string, senderLogin string, commentBody string) *githubWebhookServicePackage.RoutePullRequestCommentInput {
	return &githubWebhookServicePackage.RoutePullRequestCommentInput{
		EventName:          "issue_comment",
		DeliveryUuid:       deliveryUuid,
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		SenderLogin:        senderLogin,
		CommentBody:        commentBody,
		CommentUrl:         "https://github.com/davidh16/fidi/pull/7#issuecomment-1",
	}
}

func readSavedAllowedGithubLogins(t *testing.T) string {
	t.Helper()

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	return savedSettingValuesByName["GITHUB_ALLOWED_LOGINS"]
}
