//go:build integration

package tests

import (
	"context"
	"testing"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"
	projectModel "github.com/davidh16/coding-agent-bridge/models/project"
	linearWebhookServicePackage "github.com/davidh16/coding-agent-bridge/services/linear_webhook"
	"github.com/davidh16/coding-agent-bridge/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLinearWebhookTestService(t *testing.T) (*linearWebhookServicePackage.LinearWebhookService, *infrastructure.TestDependencies) {
	t.Helper()

	testDependencies := infrastructure.NewTestDependencies(t)

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/coding-agent-bridge",
		LocalRepositoryPath: "/tmp/bridge",
	}))

	fakeLinearClient := &infrastructure.FakeLinearClient{
		ProjectUuidsByIssueUuid: map[string]string{
			"linear-issue-1": "linear-project-1",
			"linear-issue-2": "linear-project-unknown",
		},
	}

	linearWebhookService := linearWebhookServicePackage.NewLinearWebhookService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.UnitOfWork,
		testDependencies.CentralRepo.WebhookDeliveryReadRepo,
		testDependencies.CentralRepo.WebhookDeliveryWriteRepo,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.IssueWriteRepo,
		testDependencies.CentralRepo.AgentSessionReadRepo,
		testDependencies.CentralRepo.AgentSessionWriteRepo,
		fakeLinearClient,
	)

	return linearWebhookService, testDependencies
}

func registerInput(deliveryUuid string, agentKind agentSessionModel.AgentKindEnum, linearAgentSessionUuid string, linearIssueUuid string) *linearWebhookServicePackage.RegisterAgentSessionInput {
	return &linearWebhookServicePackage.RegisterAgentSessionInput{
		AgentKind:              agentKind,
		DeliveryUuid:           deliveryUuid,
		LinearAgentSessionUuid: linearAgentSessionUuid,
		LinearIssueUuid:        linearIssueUuid,
		IssueIdentifier:        "ENG-1",
		IssueTitle:             "Add the bridge",
	}
}

func TestRegisterAgentSession_Success_WhenFirstSessionBecomesMain(t *testing.T) {
	linearWebhookService, testDependencies := newLinearWebhookTestService(t)
	ctx := context.Background()

	err := linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1"))
	require.NoError(t, err)

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)
	require.NotNil(t, issue)

	agentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-1")
	require.NoError(t, err)
	require.NotNil(t, agentSession)

	assert.Equal(t, "project-1", issue.ProjectUuid)
	require.NotNil(t, issue.MainAgentSessionUuid)
	assert.Equal(t, agentSession.Uuid, *issue.MainAgentSessionUuid)
}

func TestRegisterAgentSession_Success_WhenSecondSessionKeepsFirstAsMain(t *testing.T) {
	linearWebhookService, testDependencies := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-2", agentSessionModel.CodexAgentKindEnum, "linear-session-2", "linear-issue-1")))

	firstAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-1")
	require.NoError(t, err)

	secondAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-2")
	require.NoError(t, err)

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)

	assert.Equal(t, firstAgentSession.IssueUuid, secondAgentSession.IssueUuid)
	assert.Equal(t, firstAgentSession.Uuid, *issue.MainAgentSessionUuid)
}

func TestRegisterAgentSession_Success_WhenDeliveryIsRepeated(t *testing.T) {
	linearWebhookService, testDependencies := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	var agentSessionCount int64
	require.NoError(t, testDependencies.Database.Model(&agentSessionModel.AgentSession{}).Count(&agentSessionCount).Error)

	assert.Equal(t, int64(1), agentSessionCount)
}

func TestRegisterAgentSession_Success_WhenProjectIsNotSetUp(t *testing.T) {
	linearWebhookService, testDependencies := newLinearWebhookTestService(t)

	err := linearWebhookService.RegisterAgentSession(context.Background(), registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-2"))
	require.NoError(t, err)

	var issueCount int64
	require.NoError(t, testDependencies.Database.Model(&issueModel.Issue{}).Count(&issueCount).Error)

	assert.Equal(t, int64(0), issueCount)
}

func TestRegisterAgentSession_Failure_WhenAgentKindIsMissing(t *testing.T) {
	linearWebhookService, _ := newLinearWebhookTestService(t)

	err := linearWebhookService.RegisterAgentSession(context.Background(), registerInput("delivery-1", agentSessionModel.NoneAgentKindEnum, "linear-session-1", "linear-issue-1"))

	require.Error(t, err)
}

func TestRouteAgentSessionPrompt_Success_WhenSessionIsKnownOrUnknown(t *testing.T) {
	linearWebhookService, _ := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, registerInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assert.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-2",
		LinearAgentSessionUuid: "linear-session-1",
	}))
	assert.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-3",
		LinearAgentSessionUuid: "linear-session-unknown",
	}))
}
