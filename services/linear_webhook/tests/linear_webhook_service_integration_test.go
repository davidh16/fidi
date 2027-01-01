//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	issueModel "github.com/davidh16/fidi/models/issue"
	pendingAgentRunModel "github.com/davidh16/fidi/models/pending_agent_run"
	projectModel "github.com/davidh16/fidi/models/project"
	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"
	webhookDeliveryModel "github.com/davidh16/fidi/models/webhook_delivery"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/services/agent_run/agent_runtest"
	linearWebhookServicePackage "github.com/davidh16/fidi/services/linear_webhook"
	"github.com/davidh16/fidi/services/sentinel_errors"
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

func TestRegisterAgentSession_Success_WhenIssueHasNoAssigneeAndNoDelegate(t *testing.T) {
	linearWebhookService, _, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)

	require.NoError(t, linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assert.Equal(t, []string{"linear-issue-1"}, fakeLinearClient.DelegatedLinearIssueUuids())
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenIssueHasAssigneeOrDelegate(t *testing.T) {
	linearWebhookService, _, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	fakeLinearClient.OwnedLinearIssueUuids = map[string]bool{"linear-issue-1": true}

	require.NoError(t, linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assert.Empty(t, fakeLinearClient.DelegatedLinearIssueUuids())
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenAssigneeAndDelegateCannotBeRead(t *testing.T) {
	linearWebhookService, _, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	fakeLinearClient.AssigneeOrDelegateErr = errors.New("linear is down")

	require.NoError(t, linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assert.Empty(t, fakeLinearClient.DelegatedLinearIssueUuids())
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenIssueCannotBeDelegated(t *testing.T) {
	linearWebhookService, _, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	fakeLinearClient.DelegateIssueErr = errors.New("linear is down")

	require.NoError(t, linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenAssignedIssueAlreadyHasRunOfAgent(t *testing.T) {
	linearWebhookService, testDependencies, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.AgentKindsWithIssueRun = map[agentSessionModel.AgentKindEnum]bool{agentSessionModel.ClaudeAgentKindEnum: true}

	assignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")
	assignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput))
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput))

	firstAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-1")
	require.NoError(t, err)

	assignedAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-2")
	require.NoError(t, err)

	issue, err := testDependencies.CentralRepo.IssueReadRepo.GetIssueByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)

	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
	assert.Nil(t, assignedAgentSession)
	assert.Equal(t, firstAgentSession.Uuid, *issue.MainAgentSessionUuid)

	postedActivities := fakeLinearClient.PostedActivities()
	require.Len(t, postedActivities, 2)
	assert.Equal(t, "linear-session-2", postedActivities[1].LinearAgentSessionUuid)
	assert.Equal(t, infra.ResponseLinearAgentActivityTypeEnum, postedActivities[1].ActivityContent.Type)
	assert.Equal(t, "I already work on this issue in my other session. I continue there.", postedActivities[1].ActivityContent.Body)
}

func TestRegisterAgentSession_Success_WhenAssignmentRetriesWaitingRun(t *testing.T) {
	linearWebhookService, _, fakeLinearClient, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.AgentKindsWithIssueRun = map[agentSessionModel.AgentKindEnum]bool{agentSessionModel.ClaudeAgentKindEnum: true}
	fakeAgentRunService.UsageLimitedRunIsRetried = true

	assignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")
	assignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput))

	postedActivities := fakeLinearClient.PostedActivities()
	require.Len(t, postedActivities, 2)
	assert.Equal(t, "linear-session-2", postedActivities[1].LinearAgentSessionUuid)
	assert.Equal(t, "My other session on this issue waits for my usage limit. I try again there now.", postedActivities[1].ActivityContent.Body)
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRegisterAgentSession_Success_WhenMentionedIssueAlreadyHasRunOfAgent(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.AgentKindsWithIssueRun = map[agentSessionModel.AgentKindEnum]bool{agentSessionModel.ClaudeAgentKindEnum: true}

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")))

	assert.Len(t, fakeAgentRunService.StartedRuns(), 2)
}

func TestRegisterAgentSession_Success_WhenAssignedIssueHasNoRun(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))

	assignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")
	assignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput))

	assert.Len(t, fakeAgentRunService.StartedRuns(), 2)
}

func TestRegisterAgentSession_Success_WhenIssueWithRunIsAssignedToOtherAgent(t *testing.T) {
	linearWebhookService, _, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.AgentKindsWithIssueRun = map[agentSessionModel.AgentKindEnum]bool{agentSessionModel.ClaudeAgentKindEnum: true}

	codexAssignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.CodexAgentKindEnum, "linear-session-2", "linear-issue-1")
	codexAssignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, codexAssignmentInput))

	// The issue belongs to Codex now, so the waiting run of Claude does not continue.
	claudeAssignmentInput := newRegisterAgentSessionInput("delivery-3", agentSessionModel.ClaudeAgentKindEnum, "linear-session-3", "linear-issue-1")
	claudeAssignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, claudeAssignmentInput))

	startedRuns := fakeAgentRunService.StartedRuns()
	require.Len(t, startedRuns, 3)
	assert.Equal(t, agentSessionModel.CodexAgentKindEnum, startedRuns[1].AgentKind)
	assert.Equal(t, agentSessionModel.ClaudeAgentKindEnum, startedRuns[2].AgentKind)
}

func TestRegisterAgentSession_Failure_WhenRunsOfAssignedIssueCannotBeRead(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.IssueHasAgentRunErr = errors.New("the database is locked")

	assignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")
	assignmentInput.StartedByAssignment = true
	require.ErrorIs(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput), fakeAgentRunService.IssueHasAgentRunErr)

	deliveryExists, err := testDependencies.CentralRepo.WebhookDeliveryReadRepo.WebhookDeliveryExists(ctx, webhookDeliveryModel.LinearWebhookProviderEnum, "delivery-2")
	require.NoError(t, err)
	assert.False(t, deliveryExists)
	assert.Len(t, fakeAgentRunService.StartedRuns(), 1)
}

func TestRouteAgentSessionPrompt_Success_WhenPersonWritesInClosedAssignmentSession(t *testing.T) {
	linearWebhookService, testDependencies, _, fakeAgentRunService := newLinearWebhookTestService(t)
	ctx := context.Background()

	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1")))
	fakeAgentRunService.AgentKindsWithIssueRun = map[agentSessionModel.AgentKindEnum]bool{agentSessionModel.ClaudeAgentKindEnum: true}

	assignmentInput := newRegisterAgentSessionInput("delivery-2", agentSessionModel.ClaudeAgentKindEnum, "linear-session-2", "linear-issue-1")
	assignmentInput.StartedByAssignment = true
	require.NoError(t, linearWebhookService.RegisterAgentSession(ctx, assignmentInput))

	require.NoError(t, linearWebhookService.RouteAgentSessionPrompt(ctx, &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           "delivery-3",
		LinearAgentSessionUuid: "linear-session-2",
		PromptBody:             "Also add a test.",
		LinearIssueUuid:        "linear-issue-1",
		IssueIdentifier:        "ENG-1",
		IssueTitle:             "Add the bridge",
	}))

	writtenAgentSession, err := testDependencies.CentralRepo.AgentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, "linear-session-2")
	require.NoError(t, err)
	require.NotNil(t, writtenAgentSession)

	startedRuns := fakeAgentRunService.StartedRuns()
	require.Len(t, startedRuns, 2)
	assert.Equal(t, writtenAgentSession.Uuid, startedRuns[1].AgentSessionUuid)
	assert.Contains(t, startedRuns[1].Prompt, "Also add a test.")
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

func TestRegisterAgentSession_Success_WhenOpenIssuesBlockIssue(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "started",
		},
		{
			Identifier: "PER-13",
			StateType:  "completed",
		},
		{
			Identifier: "PER-14",
			StateType:  "unstarted",
		},
		{
			Identifier: "PER-15",
			StateType:  "canceled",
		},
	})

	registerBlockedTestSession(t, testSetup)

	postedActivities := testSetup.fakeLinearClient.PostedActivities()
	require.Len(t, postedActivities, 1)
	assert.Equal(t, infra.ThoughtLinearAgentActivityTypeEnum, postedActivities[0].ActivityContent.Type)
	assert.Equal(t, "This issue is blocked by PER-12, PER-14. I will start when it is done.", postedActivities[0].ActivityContent.Body)

	pendingAgentRuns := listBlockedTestPendingAgentRuns(t, testSetup)
	require.Len(t, pendingAgentRuns, 1)
	assert.True(t, pendingAgentRuns[0].BlockedByIssues)
	assert.Equal(t, "Work on Linear issue ENG-1: Add the bridge", pendingAgentRuns[0].Prompt)
	assert.Equal(t, []string{"linear-issue-1"}, testSetup.fakeLinearClient.DelegatedLinearIssueUuids())
	requireNoAgentRunStart(t, testSetup)
}

func TestRegisterAgentSession_Success_WhenAllBlockingIssuesAreDone(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "completed",
		},
	})

	registerBlockedTestSession(t, testSetup)

	agentRunRequest := waitForAgentRunStart(t, testSetup)
	assert.Equal(t, "Work on Linear issue ENG-1: Add the bridge", agentRunRequest.Prompt)
	assert.Equal(t, "I received the issue, and I will start to work on it.", testSetup.fakeLinearClient.PostedActivities()[0].ActivityContent.Body)
}

func TestRegisterAgentSession_Failure_WhenBlockingIssuesCannotBeRead(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	testSetup.fakeLinearClient.BlockingIssuesErr = errors.New("linear is down")

	err := testSetup.linearWebhookService.RegisterAgentSession(context.Background(), newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1"))
	infrastructure.RequireBusinessStatus(t, err, http.StatusInternalServerError)
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.LinearIssueLookupFailedErrCategory)

	var agentSessionCount int64
	require.NoError(t, testSetup.testDependencies.Database.Model(&agentSessionModel.AgentSession{}).Count(&agentSessionCount).Error)

	assert.Equal(t, int64(0), agentSessionCount)
	assert.Empty(t, testSetup.fakeLinearClient.PostedActivities())
	assert.Empty(t, listBlockedTestPendingAgentRuns(t, testSetup))
}

func TestStartUnblockedAgentRuns_Success_WhenBlockingIssueIsDone(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	setTestBlockingIssueState(testSetup, "started")
	registerBlockedTestSession(t, testSetup)

	setTestBlockingIssueState(testSetup, "completed")
	startTestUnblockedAgentRuns(t, testSetup, "delivery-2")

	agentRunRequest := waitForAgentRunStart(t, testSetup)
	assert.Equal(t, "Work on Linear issue ENG-1: Add the bridge", agentRunRequest.Prompt)

	startTestUnblockedAgentRuns(t, testSetup, "delivery-2")
	requireNoAgentRunStart(t, testSetup)
}

func TestStartUnblockedAgentRuns_Success_WhenSecondBlockingIssueIsStillOpen(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "started",
		},
		{
			Identifier: "PER-13",
			StateType:  "started",
		},
	})
	registerBlockedTestSession(t, testSetup)

	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "completed",
		},
		{
			Identifier: "PER-13",
			StateType:  "started",
		},
	})
	startTestUnblockedAgentRuns(t, testSetup, "delivery-2")

	requireNoAgentRunStart(t, testSetup)
	assert.Len(t, listBlockedTestPendingAgentRuns(t, testSetup), 1)

	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "completed",
		},
		{
			Identifier: "PER-13",
			StateType:  "canceled",
		},
	})
	startTestUnblockedAgentRuns(t, testSetup, "delivery-3")

	waitForAgentRunStart(t, testSetup)
	assert.Empty(t, listBlockedTestPendingAgentRuns(t, testSetup))
}

func TestStartUnblockedAgentRuns_Success_WhenBlockedIssueItselfIsDone(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	setTestBlockingIssueState(testSetup, "started")
	registerBlockedTestSession(t, testSetup)

	require.NoError(t, testSetup.linearWebhookService.StartUnblockedAgentRuns(context.Background(), &linearWebhookServicePackage.StartUnblockedAgentRunsInput{
		DeliveryUuid:            "delivery-2",
		FinishedLinearIssueUuid: "linear-issue-1",
		FinishedIssueIdentifier: "ENG-1",
	}))

	assert.Empty(t, listBlockedTestPendingAgentRuns(t, testSetup))

	setTestBlockingIssueState(testSetup, "completed")
	startTestUnblockedAgentRuns(t, testSetup, "delivery-3")

	requireNoAgentRunStart(t, testSetup)
}

func TestRouteAgentSessionPrompt_Success_WhenAgentRunIsBlocked(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	setTestBlockingIssueState(testSetup, "started")
	registerBlockedTestSession(t, testSetup)

	routeTestPrompt(t, testSetup, "delivery-2", "Also add a test.", "")

	requireNoAgentRunStart(t, testSetup)

	postedActivities := testSetup.fakeLinearClient.PostedActivities()
	require.Len(t, postedActivities, 2)
	assert.Equal(t, infra.ThoughtLinearAgentActivityTypeEnum, postedActivities[1].ActivityContent.Type)
	assert.Equal(t, "This issue is blocked by PER-12. I will start when it is done.", postedActivities[1].ActivityContent.Body)

	setTestBlockingIssueState(testSetup, "completed")
	routeTestPrompt(t, testSetup, "delivery-3", "Also add a test.", "")

	assert.Equal(t, "Work on Linear issue ENG-1: Add the bridge", waitForAgentRunStart(t, testSetup).Prompt)
	assert.Contains(t, waitForAgentRunStart(t, testSetup).Prompt, "Also add a test.")
}

func TestRouteAgentSessionPrompt_Success_WhenStopRemovesBlockedAgentRun(t *testing.T) {
	testSetup := newBlockedIssueTestSetup(t)
	setTestBlockingIssueState(testSetup, "started")
	registerBlockedTestSession(t, testSetup)

	routeTestPrompt(t, testSetup, "delivery-2", "Stop.", "stop")

	postedActivities := testSetup.fakeLinearClient.PostedActivities()
	require.Len(t, postedActivities, 2)
	assert.Equal(t, "I stopped the work, as you asked. Write a new message to continue.", postedActivities[1].ActivityContent.Body)
	assert.Empty(t, listBlockedTestPendingAgentRuns(t, testSetup))

	setTestBlockingIssueState(testSetup, "completed")
	startTestUnblockedAgentRuns(t, testSetup, "delivery-3")

	requireNoAgentRunStart(t, testSetup)
}

type blockedIssueTestSetup struct {
	linearWebhookService *linearWebhookServicePackage.LinearWebhookService
	testDependencies     *infrastructure.TestDependencies
	fakeLinearClient     *infratest.FakeLinearClient
	fakeAgentCli         *infratest.FakeAgentCliClient
}

// newBlockedIssueTestSetup uses the real agent run service, with a fake agent CLI and a clone of a local origin repository.
func newBlockedIssueTestSetup(t *testing.T) *blockedIssueTestSetup {
	t.Helper()

	infrastructure.SetTestGitIdentity(t)
	originRepositoryPath := infrastructure.NewTestOriginRepository(t)
	cloneRepositoryPath := filepath.Join(t.TempDir(), "clone")
	infrastructure.RunTestGit(t, "clone", "-q", originRepositoryPath, cloneRepositoryPath)
	t.Setenv("WORKTREES_PATH", filepath.Join(t.TempDir(), "worktrees"))

	testDependencies := infrastructure.NewTestDependencies(t)

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/coding-agent-bridge",
		LocalRepositoryPath: cloneRepositoryPath,
	}))

	fakeLinearClient := &infratest.FakeLinearClient{
		ProjectUuidsByIssueUuid: map[string]string{
			"linear-issue-1": "linear-project-1",
		},
	}
	linearClientRegistry := infra.NewLinearClientRegistry(map[agentSessionModel.AgentKindEnum]infra.LinearClientInterface{
		agentSessionModel.ClaudeAgentKindEnum: fakeLinearClient,
	})
	fakeAgentCli := &infratest.FakeAgentCliClient{
		AgentRunRequests: make(chan infra.AgentRunRequest, 4),
	}

	runContext, cancelRunContext := context.WithCancel(context.Background())

	agentRunService, err := agentRunServicePackage.NewAgentRunService(
		runContext,
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.IssueWriteRepo,
		testDependencies.CentralRepo.AgentSessionReadRepo,
		testDependencies.CentralRepo.AgentSessionWriteRepo,
		testDependencies.CentralRepo.PendingAgentRunReadRepo,
		testDependencies.CentralRepo.PendingAgentRunWriteRepo,
		infra.NewGitClient(),
		fakeAgentCli,
		linearClientRegistry,
		infra.NewGithubAppClientRegistry(map[agentSessionModel.AgentKindEnum]infra.GithubAppClientInterface{
			agentSessionModel.ClaudeAgentKindEnum: &infratest.FakeGithubAppClient{
				TokenLifetime: time.Hour,
			},
		}),
		infra.NewAgentGithubLoginClient(),
		infra.NewBridgeSettingsClient(),
	)
	require.NoError(t, err)

	t.Cleanup(func() {
		cancelRunContext()
		assert.NoError(t, agentRunService.WaitForAgentRuns(context.Background()))
	})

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
		linearClientRegistry,
		agentRunService,
	)

	return &blockedIssueTestSetup{
		linearWebhookService: linearWebhookService,
		testDependencies:     testDependencies,
		fakeLinearClient:     fakeLinearClient,
		fakeAgentCli:         fakeAgentCli,
	}
}

// setTestBlockingIssueState makes PER-12 the only blocking issue of ENG-1, in a state of stateType.
func setTestBlockingIssueState(testSetup *blockedIssueTestSetup, stateType string) {
	testSetup.fakeLinearClient.SetBlockingIssues("linear-issue-1", []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  stateType,
		},
	})
}

func registerBlockedTestSession(t *testing.T, testSetup *blockedIssueTestSetup) {
	t.Helper()

	require.NoError(t, testSetup.linearWebhookService.RegisterAgentSession(
		context.Background(),
		newRegisterAgentSessionInput("delivery-1", agentSessionModel.ClaudeAgentKindEnum, "linear-session-1", "linear-issue-1"),
	))
}

func routeTestPrompt(t *testing.T, testSetup *blockedIssueTestSetup, deliveryUuid string, promptBody string, signal string) {
	t.Helper()

	require.NoError(t, testSetup.linearWebhookService.RouteAgentSessionPrompt(context.Background(), &linearWebhookServicePackage.RouteAgentSessionPromptInput{
		AgentKind:              agentSessionModel.ClaudeAgentKindEnum,
		DeliveryUuid:           deliveryUuid,
		LinearAgentSessionUuid: "linear-session-1",
		PromptBody:             promptBody,
		Signal:                 signal,
	}))
}

func startTestUnblockedAgentRuns(t *testing.T, testSetup *blockedIssueTestSetup, deliveryUuid string) {
	t.Helper()

	require.NoError(t, testSetup.linearWebhookService.StartUnblockedAgentRuns(context.Background(), &linearWebhookServicePackage.StartUnblockedAgentRunsInput{
		DeliveryUuid:            deliveryUuid,
		FinishedLinearIssueUuid: "linear-issue-12",
		FinishedIssueIdentifier: "PER-12",
	}))
}

func listBlockedTestPendingAgentRuns(t *testing.T, testSetup *blockedIssueTestSetup) []pendingAgentRunModel.PendingAgentRun {
	t.Helper()

	blockedPendingAgentRuns, err := testSetup.testDependencies.CentralRepo.PendingAgentRunReadRepo.ListBlockedPendingAgentRuns(context.Background())
	require.NoError(t, err)

	return blockedPendingAgentRuns
}

func waitForAgentRunStart(t *testing.T, testSetup *blockedIssueTestSetup) infra.AgentRunRequest {
	t.Helper()

	select {
	case agentRunRequest := <-testSetup.fakeAgentCli.AgentRunRequests:
		return agentRunRequest
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the agent run did not start")

		return infra.AgentRunRequest{}
	}
}

func requireNoAgentRunStart(t *testing.T, testSetup *blockedIssueTestSetup) {
	t.Helper()

	require.Never(t, func() bool {
		return len(testSetup.fakeAgentCli.AgentRunRequests) > 0
	}, 300*time.Millisecond, 10*time.Millisecond)
}
