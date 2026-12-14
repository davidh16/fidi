package menubar

import (
	"fmt"
	"strconv"
	"time"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
)

// The menu shows the usage of these agents, in this order.
var usageAgentKinds = []agentSessionModel.AgentKindEnum{agentSessionModel.ClaudeAgentKindEnum, agentSessionModel.CodexAgentKindEnum}

type WebhookRelayStateEnum string

const (
	NotSetUpWebhookRelayStateEnum   WebhookRelayStateEnum = "not_set_up"
	ConnectingWebhookRelayStateEnum WebhookRelayStateEnum = "connecting"
	ConnectedWebhookRelayStateEnum  WebhookRelayStateEnum = "connected"
	RefusedWebhookRelayStateEnum    WebhookRelayStateEnum = "refused"
)

// BridgeMenuState is what the menu shows, read at one moment.
type BridgeMenuState struct {
	AgentRunStatuses             []agentRunServicePackage.AgentRunStatus
	LatestAgentUsagesByAgentKind map[agentSessionModel.AgentKindEnum]infra.AgentUsage
	WebhookRelayState            WebhookRelayStateEnum
	// WebhookRelayRefusalReason is the text of the relay when WebhookRelayState is refused.
	WebhookRelayRefusalReason string
	ReadAt                    time.Time
}

// BridgeMenuTitles holds the text of each part of the menu.
type BridgeMenuTitles struct {
	MenuBarTitle      string
	WebhookRelayTitle string
	// AgentRunTitles is empty when no run works or waits.
	AgentRunTitles   []string
	AgentUsageTitles []string
}

// BuildBridgeMenuTitles turns the state of the bridge into the text of the menu. Times are shown in the zone of ReadAt.
func BuildBridgeMenuTitles(bridgeMenuState *BridgeMenuState) BridgeMenuTitles {
	bridgeMenuTitles := BridgeMenuTitles{}

	activeAgentRunCount := 0

	for _, agentRunStatus := range bridgeMenuState.AgentRunStatuses {
		agentRunTitle := fmt.Sprintf("%s · %s · ", agentRunStatus.IssueIdentifier, agentRunStatus.AgentKind)

		switch agentRunStatus.State {
		case agentRunServicePackage.WorkingAgentRunStateEnum:
			activeAgentRunCount++
			agentRunTitle += "working"
		case agentRunServicePackage.WaitingForUsageLimitAgentRunStateEnum:
			activeAgentRunCount++
			agentRunTitle += "usage limit, continues " + formatMenuTime(agentRunStatus.ContinuesAt, bridgeMenuState.ReadAt)
		default:
			agentRunTitle += "queued"
		}

		bridgeMenuTitles.AgentRunTitles = append(bridgeMenuTitles.AgentRunTitles, agentRunTitle)
	}

	if activeAgentRunCount > 0 {
		bridgeMenuTitles.MenuBarTitle = strconv.Itoa(activeAgentRunCount)
	}

	switch bridgeMenuState.WebhookRelayState {
	case ConnectedWebhookRelayStateEnum:
		bridgeMenuTitles.WebhookRelayTitle = "Webhook relay: connected"
	case ConnectingWebhookRelayStateEnum:
		bridgeMenuTitles.WebhookRelayTitle = "Webhook relay: connecting…"
	case RefusedWebhookRelayStateEnum:
		bridgeMenuTitles.WebhookRelayTitle = "⚠ Webhook relay refused this computer: " + bridgeMenuState.WebhookRelayRefusalReason
	default:
		bridgeMenuTitles.WebhookRelayTitle = "Webhook relay: not set up"
	}

	for _, usageAgentKind := range usageAgentKinds {
		agentUsage, usageIsKnown := bridgeMenuState.LatestAgentUsagesByAgentKind[usageAgentKind]
		if !usageIsKnown {
			bridgeMenuTitles.AgentUsageTitles = append(bridgeMenuTitles.AgentUsageTitles, fmt.Sprintf("%s usage: not known yet", usageAgentKind))
			continue
		}

		agentUsageTitle := fmt.Sprintf("%s usage: %.0f%%", usageAgentKind, agentUsage.UsedPercent)

		if !agentUsage.ResetsAt.IsZero() {
			agentUsageTitle += ", resets " + formatMenuTime(agentUsage.ResetsAt, bridgeMenuState.ReadAt)
		}

		bridgeMenuTitles.AgentUsageTitles = append(bridgeMenuTitles.AgentUsageTitles, agentUsageTitle)
	}

	return bridgeMenuTitles
}

// formatMenuTime shows a time of today as "15:04", and a later time with its weekday, as "Mon 15:04".
func formatMenuTime(shownTime time.Time, readAt time.Time) string {
	shownTime = shownTime.In(readAt.Location())

	if shownTime.YearDay() == readAt.YearDay() && shownTime.Year() == readAt.Year() {
		return shownTime.Format("15:04")
	}

	return shownTime.Format("Mon 15:04")
}
