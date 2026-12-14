package tests

import (
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/menubar"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"

	"github.com/stretchr/testify/assert"
)

var testMenuReadAt = time.Date(2026, 12, 12, 14, 30, 0, 0, time.UTC)

func TestBuildBridgeMenuTitles_Success_WhenBridgeIsIdle(t *testing.T) {
	bridgeMenuTitles := menubar.BuildBridgeMenuTitles(&menubar.BridgeMenuState{
		WebhookRelayState: menubar.NotSetUpWebhookRelayStateEnum,
		ReadAt:            testMenuReadAt,
	})

	assert.Equal(t, menubar.BridgeMenuTitles{
		MenuBarTitle:      "",
		WebhookRelayTitle: "Webhook relay: not set up",
		AgentUsageTitles:  []string{"Claude usage: not known yet", "Codex usage: not known yet"},
	}, bridgeMenuTitles)
}

func TestBuildBridgeMenuTitles_Success_WhenRunsWorkAndWait(t *testing.T) {
	bridgeMenuTitles := menubar.BuildBridgeMenuTitles(&menubar.BridgeMenuState{
		AgentRunStatuses: []agentRunServicePackage.AgentRunStatus{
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
			{
				AgentKind:       agentSessionModel.CodexAgentKindEnum,
				IssueIdentifier: "PER-31",
				State:           agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
				ContinuesAt:     time.Date(2026, 12, 12, 17, 1, 0, 0, time.UTC),
			},
			{
				AgentKind:       agentSessionModel.CodexAgentKindEnum,
				IssueIdentifier: "PER-32",
				State:           agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
				ContinuesAt:     time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
			},
		},
		LatestAgentUsagesByAgentKind: map[agentSessionModel.AgentKindEnum]infra.AgentUsage{
			agentSessionModel.ClaudeAgentKindEnum: {
				UsedPercent: 42.4,
				ResetsAt:    time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC),
			},
			agentSessionModel.CodexAgentKindEnum: {
				UsedPercent: 100,
			},
		},
		WebhookRelayState: menubar.ConnectedWebhookRelayStateEnum,
		ReadAt:            testMenuReadAt,
	})

	assert.Equal(t, menubar.BridgeMenuTitles{
		MenuBarTitle:      "3",
		WebhookRelayTitle: "Webhook relay: connected",
		AgentRunTitles: []string{
			"PER-28 · Claude · working",
			"PER-28 · Claude · queued",
			"PER-31 · Codex · usage limit, continues 17:01",
			"PER-32 · Codex · usage limit, continues Mon 09:00",
		},
		AgentUsageTitles: []string{"Claude usage: 42%, resets 18:00", "Codex usage: 100%"},
	}, bridgeMenuTitles)
}

func TestBuildBridgeMenuTitles_Success_WhenRelayConnects(t *testing.T) {
	bridgeMenuTitles := menubar.BuildBridgeMenuTitles(&menubar.BridgeMenuState{
		WebhookRelayState: menubar.ConnectingWebhookRelayStateEnum,
		ReadAt:            testMenuReadAt,
	})

	assert.Equal(t, "Webhook relay: connecting…", bridgeMenuTitles.WebhookRelayTitle)
}

func TestBuildBridgeMenuTitles_Success_WhenRelayRefusesComputer(t *testing.T) {
	bridgeMenuTitles := menubar.BuildBridgeMenuTitles(&menubar.BridgeMenuState{
		WebhookRelayState:         menubar.RefusedWebhookRelayStateEnum,
		WebhookRelayRefusalReason: `Another computer has the name "mac". Choose another name.`,
		ReadAt:                    testMenuReadAt,
	})

	assert.Equal(t, `⚠ Webhook relay refused this computer: Another computer has the name "mac". Choose another name.`, bridgeMenuTitles.WebhookRelayTitle)
}
