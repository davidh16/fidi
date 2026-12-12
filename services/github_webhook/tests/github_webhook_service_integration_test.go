//go:build integration

package tests

import (
	"context"
	"testing"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	githubWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/github_webhook"
	"github.com/davidh16/coding-agent-bridge/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newGithubWebhookTestService(t *testing.T) (*githubWebhookServicePackage.GithubWebhookService, *infrastructure.TestDependencies) {
	t.Helper()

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
	)

	return githubWebhookService, testDependencies
}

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

func TestRoutePullRequestComment_Success_WhenPullRequestIsKnown(t *testing.T) {
	githubWebhookService, _ := newGithubWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, githubWebhookService.RegisterPullRequest(ctx, &githubWebhookServicePackage.RegisterPullRequestInput{
		DeliveryUuid:       "delivery-1",
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		BranchName:         "eng-12",
	}))

	routeInput := &githubWebhookServicePackage.RoutePullRequestCommentInput{
		EventName:          "issue_comment",
		DeliveryUuid:       "delivery-2",
		RepositoryFullName: "davidh16/coding-agent-bridge",
		PullRequestNumber:  7,
		SenderLogin:        "davidh16",
	}

	assert.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, routeInput))
	assert.NoError(t, githubWebhookService.RoutePullRequestComment(ctx, routeInput))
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
