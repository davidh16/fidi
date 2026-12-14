//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	issueModel "github.com/davidh16/fidi/models/issue"
	projectModel "github.com/davidh16/fidi/models/project"
	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"
	"github.com/davidh16/fidi/services/agent_run/agent_runtest"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegisterAgentSession_Success_WhenFirstSessionBecomesMain(t *testing.T) {
	linearWebhookService, testDependencies, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	err := linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1"))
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
	require.Len(t, fakeLinearClient.PostedActivities(), 1)
	assert.Equal(t, "linear-session-1", fakeLinearClient.PostedActivities()[0].LinearAgentSessionUuid)
	assert.Equal(t, infra.ThoughtLinearAgentActivityTypeEnum, fakeLinearClient.PostedActivities()[0].ActivityContent.Type)
	require.Len(t, fakeAgentRunService.StartedRuns(), 1)
	assert.Equal(t, agentSession.Uuid, fakeAgentRunService.StartedRuns()[0].AgentSessionUuid)
	assert.Equal(t, issue.Uuid, fakeAgentRunService.StartedRuns()[0].IssueUuid)
	assert.Equal(t, "Work on Linear issue ENG-1: Add the bridge", fakeAgentRunService.StartedRuns()[0].Prompt)
}

func TestRegisterAgentSession_Success_WhenSecondSessionBecomesMain(t *testing.T) {
	linearWebhookService, testDependencies, _, _ := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-2", agentSessionModel.CodexAgentKindEnum, "linear-session-2", "linear-issue-1")))

	firstAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-1")
	require.NoError(t, err)

	secondAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-2")
	require.NoError(t, err)

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)

	assert.Equal(t, firstAgentSession.IssueUuid, secondAgentSession.IssueUuid)
	assert.Equal(t, secondAgentSession.Uuid, *issue.MainAgentSessionUuid)
}

func TestRegisterAgentSession_Success_WhenNewMentionContinuesCliSessionOfSameAgent(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.CodexAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, testDependencies.CentralRepo.AgentSessionWriteRepo.SetCliSessionId(ctx, fakeAgentRunService.StartedRuns()[0].AgentSessionUuid, "codex-thread-1"))

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-3", agentSessionModel.CodexAgentKindEnum, "linear-session-3", "linear-issue-1")))

	claudeAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-2")
	require.NoError(t, err)

	secondCodexAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-3")
	require.NoError(t, err)

	require.Len(t, fakeAgentRunService.StartedRuns(), 3)
	assert.Nil(t, claudeAgentSession.CliSessionId)
	assert.False(t, fakeAgentRunService.StartedRuns()[1].ResumeCliSession)
	require.NotNil(t, secondCodexAgentSession.CliSessionId)
	assert.Equal(t, "codex-thread-1", *secondCodexAgentSession.CliSessionId)
	assert.True(t, fakeAgentRunService.StartedRuns()[2].ResumeCliSession)
}

func TestRegisterAgentSession_Success_WhenDeliveryIsRepeated(t *testing.T) {
	linearWebhookService, testDependencies, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	var agentSessionCount int64
	require.NoError(t, testDependencies.Database.Model(&agentSessionModel.AgentSession{}).Count(&agentSessionCount).Error)

	assert.Equal(t, int64(1), agentSessionCount)
	assert.Len(t, fakeLinearClient.PostedActivities(), 1)
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenProjectIsNotSetUp(t *testing.T) {
	linearWebhookService, testDependencies, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)

	err := linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-2"))
	require.NoError(t, err)

	var issueCount int64
	require.NoError(t, testDependencies.Database.Model(&issueModel.Issue{}).Count(&issueCount).Error)

	assert.Equal(t, int64(0), issueCount)
	require.Len(t, fakeLinearClient.PostedActivities(), 1)
	assert.Equal(t, infra.ErrorLinearAgentActivityTypeEnum, fakeLinearClient.PostedActivities()[0].ActivityContent.Type)
	assert.Empty(t, fakeAgentRunService.StartedRuns())
}

func TestRegisterAgentSession_Failure_WhenAgentKindIsMissing(t *testing.T) {
	linearWebhookService, _, _, _ := newLinearWebhookTestService(t)

	err := linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.NoneAgentKindEnum, "linear-session-1", "linear-issue-1"))
	require.Error(t, err)
}

func TestRegisterAgentSession_Success_WhenOtherAgentTakesOverHandoff(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	issueUuid := fakeAgentRunService.StartedRuns()[0].IssueUuid
	require.NoError(t, testDependencies.CentralRepo.IssueWriteRepo.SetIssueHandoff(ctx, issueUuid, agentSessionModel.ClaudeAgentKindEnum, "The tests still fail."))

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-2", agentSessionModel.CodexAgentKindEnum, "linear-session-2", "linear-issue-1")))

	codexRun := fakeAgentRunService.StartedRuns()[1]
	assert.Contains(t, codexRun.Prompt, "The Claude agent worked on this issue before you")
	assert.Contains(t, codexRun.Prompt, "<handoff>\nThe tests still fail.\n</handoff>")

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(ctx, issueUuid)
	require.NoError(t, err)
	assert.Nil(t, issue.HandoffDocument)
}

func TestRegisterAgentSession_Success_WhenSameAgentIgnoresOwnHandoff(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	issueUuid := fakeAgentRunService.StartedRuns()[0].IssueUuid
	require.NoError(t, testDependencies.CentralRepo.IssueWriteRepo.SetIssueHandoff(ctx, issueUuid, agentSessionModel.ClaudeAgentKindEnum, "The tests still fail."))

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")))

	assert.NotContains(t, fakeAgentRunService.StartedRuns()[1].Prompt, "<handoff>")

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByUuid(ctx, issueUuid)
	require.NoError(t, err)
	assert.NotNil(t, issue.HandoffDocument)
}

func TestRouteAgentSessionPrompt_Success_WhenMessageResumesSession(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-2",
		LinearAgentSessionUuid: "linear-session-1",
		PromptBody:             "Also add a test.",
	}))

	require.Len(t, fakeAgentRunService.StartedRuns(), 2)
	followUpRun := fakeAgentRunService.StartedRuns()[1]
	assert.True(t, followUpRun.ResumeCliSession)
	assert.Equal(t, fakeAgentRunService.StartedRuns()[0].AgentSessionUuid, followUpRun.AgentSessionUuid)
	assert.Equal(t, "linear-session-1", followUpRun.LinearAgentSessionUuid)
	assert.Contains(t, followUpRun.Prompt, "Also add a test.")
}

func TestRouteAgentSessionPrompt_Success_WhenStopSignalStopsSession(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-2",
		LinearAgentSessionUuid: "linear-session-1",
		PromptBody:             "Stop.",
		Signal:                 "stop",
	}))

	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)

	stoppedRuns := fakeAgentRunService.StoppedRuns()
	require.Len(t, stoppedRuns, 1)
	assert.Equal(t, fakeAgentRunService.StartedRuns()[0].AgentSessionUuid, stoppedRuns[0].AgentSessionUuid)
	assert.Equal(t, "linear-session-1", stoppedRuns[0].LinearAgentSessionUuid)
}

func TestRouteAgentSessionPrompt_Success_WhenPromptHasNoMessageForAgent(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-3",
		LinearAgentSessionUuid: "linear-session-1",
	}))

	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
	assert.Empty(t, fakeAgentRunService.StoppedRuns())
}

func TestRouteAgentSessionPrompt_Success_WhenSessionIsUnknown(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)

	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(context.Background(), &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-1",
		LinearAgentSessionUuid: "linear-session-unknown",
		PromptBody:             "Also add a test.",
	}))

	assert.Empty(t, fakeAgentRunService.StartedRuns())
}

func TestRouteAgentSessionPrompt_Success_WhenSessionMovedFromOtherComputer(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, testDependencies.CentralRepo.ReceivedIssueHandoffWriteRepo.SaveReceivedIssueHandoff(ctx, &receivedIssueHandoffModel.ReceivedIssueHandoff{
		LinearIssueUuid: "linear-issue-1",
		HandoffDocument: "The parser is done. The tests are open.",
		ReceivedAt:      time.Now(),
	}))

	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-1",
		LinearAgentSessionUuid: "linear-session-of-other-computer",
		PromptBody:             "Also add a test.",
		LinearIssueUuid:        "linear-issue-1",
		IssueIdentifier:        "ENG-1",
		IssueTitle:             "Add the bridge",
	}))

	agentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-of-other-computer")
	require.NoError(t, err)
	require.NotNil(t, agentSession)

	receivedIssueHandoff, err := testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo.GetReceivedIssueHandoffByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)
	assert.Nil(t, receivedIssueHandoff)

	require.Len(t, fakeAgentRunService.StartedRuns(), 1)
	assert.Equal(t, agentSession.Uuid, fakeAgentRunService.StartedRuns()[0].AgentSessionUuid)
	assert.Contains(t, fakeAgentRunService.StartedRuns()[0].Prompt, "Also add a test.")
	assert.Contains(t, fakeAgentRunService.StartedRuns()[0].Prompt, "<handoff>\nThe parser is done. The tests are open.\n</handoff>")
}

func TestRouteAgentSessionPrompt_Success_WhenStopIsForSessionOfOtherComputer(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-1",
		LinearAgentSessionUuid: "linear-session-of-other-computer",
		PromptBody:             "Stop.",
		Signal:                 "stop",
		LinearIssueUuid:        "linear-issue-1",
		IssueIdentifier:        "ENG-1",
	}))

	agentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-of-other-computer")
	require.NoError(t, err)
	assert.Nil(t, agentSession)
	assert.Empty(t, fakeAgentRunService.StartedRuns())
	assert.Empty(t, fakeAgentRunService.StoppedRuns())
}

func newLinearWebhookTestService(t *testing.T) (
	*linearWebhookServicePackage.LinearWebhookService,
	*infrastructure.TestDependencies,
	*infratest.FakeLinearClient,
	*agent_runtest.FakeAgentRunService,
) {
	t.Helper()

	testDependencies := infrastructure.NewTestDependencies(t)

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/coding-agent-bridge",
		LocalRepositoryPath: "/tmp/bridge",
	}))

	fakeAgentRunService := &agent_runtest.FakeAgentRunService{}

	fakeLinearClient := &infratest.FakeLinearClient{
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
		testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo,
		testDependencies.CentralRepo.ReceivedIssueHandoffWriteRepo,
		fakeLinearClient,
		infra.NewLinearClientRegistry(map[agentSessionModel.AgentKindEnum]infra.LinearClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: fakeLinearClient,
			agentSessionModel.CodexAgentKindEnum:  fakeLinearClient,
		}),
		fakeAgentRunService,
	)

	return linearWebhookService, testDependencies, fakeLinearClient, fakeAgentRunService
}

func newRegisterAgentSessionInput(
	deliveryUuid string,
	agentKind agentSessionModel.AgentKindEnum,
	linearAgentSessionUuid string,
	linearIssueUuid string,
) *linearWebhookServicePackage.RegisterAgentSessionInput {
	return &linearWebhookServicePackage.RegisterAgentSessionInput{
		AgentKind:              agentKind,
		DeliveryUuid:           deliveryUuid,
		LinearAgentSessionUuid: linearAgentSessionUuid,
		LinearIssueUuid:        linearIssueUuid,
		IssueIdentifier:        "ENG-1",
		IssueTitle:             "Add the bridge",
	}
}
