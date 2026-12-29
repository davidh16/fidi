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
				ProjectName:     "Bridge",
				State:           agentRunServicePackage.WorkingAgentRunStateEnum,
			},
			{
				AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
				IssueIdentifier: "PER-28",
				ProjectName:     "Bridge",
				State:           agentRunServicePackage.QueuedAgentRunStateEnum,
			},
			{
				AgentKind:        agentSessionModel.CodexAgentKindEnum,
				IssueIdentifier:  "PER-31",
				ProjectName:      "Singenius engine",
				State:            agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
				UsageLimitWindow: infra.FiveHourAgentUsageWindowEnum,
				ContinuesAt:      time.Date(2026, 12, 12, 17, 1, 0, 0, time.UTC),
			},
			{
				AgentKind:        agentSessionModel.CodexAgentKindEnum,
				IssueIdentifier:  "PER-32",
				ProjectName:      "Singenius engine",
				State:            agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
				UsageLimitWindow: infra.WeeklyAgentUsageWindowEnum,
				ContinuesAt:      time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
			},
			{
				AgentKind:       agentSessionModel.ClaudeAgentKindEnum,
				IssueIdentifier: "PER-33",
				ProjectName:     "Bridge",
				State:           agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum,
				ContinuesAt:     time.Date(2026, 12, 12, 18, 1, 0, 0, time.UTC),
			},
		},
		LatestAgentUsagesByAgentKind: map[agentSessionModel.AgentKindEnum]infra.AgentUsage{
			agentSessionModel.ClaudeAgentKindEnum: {
				UsageWindow: infra.FiveHourAgentUsageWindowEnum,
				UsedPercent: 42.4,
				ResetsAt:    time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC),
			},
			agentSessionModel.CodexAgentKindEnum: {
				UsageWindow: infra.WeeklyAgentUsageWindowEnum,
				UsedPercent: 100,
			},
		},
		WebhookRelayState: menubar.ConnectedWebhookRelayStateEnum,
		ReadAt:            testMenuReadAt,
	})

	assert.Equal(t, menubar.BridgeMenuTitles{
		MenuBarTitle:      "4",
		WebhookRelayTitle: "Webhook relay: connected",
		AgentRunTitles: []string{
			"PER-28 · Bridge · Claude · working",
			"PER-28 · Bridge · Claude · queued",
			"PER-31 · Singenius engine · Codex · 5-hour limit, continues 17:01",
			"PER-32 · Singenius engine · Codex · weekly limit, continues Mon 09:00",
			"PER-33 · Bridge · Claude · usage limit, continues 18:01",
		},
		AgentUsageTitles: []string{"Claude 5-hour usage: 42%, resets 18:00", "Codex weekly usage: 100%"},
	}, bridgeMenuTitles)
}

func TestBuildBridgeMenuTitles_Success_WhenUsageWindowIsNotKnown(t *testing.T) {
	bridgeMenuTitles := menubar.BuildBridgeMenuTitles(&menubar.BridgeMenuState{
		LatestAgentUsagesByAgentKind: map[agentSessionModel.AgentKindEnum]infra.AgentUsage{
			agentSessionModel.ClaudeAgentKindEnum: {
				UsedPercent: 100,
				ResetsAt:    time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC),
			},
		},
		ReadAt: testMenuReadAt,
	})

	assert.Equal(t, []string{"Claude usage: 100%, resets 18:00", "Codex usage: not known yet"}, bridgeMenuTitles.AgentUsageTitles)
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
