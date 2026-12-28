package linear_webhook

import agentSessionModel "github.com/davidh16/fidi/models/agent_session"

type RegisterAgentSessionInput struct {
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	DeliveryUuid           string                          `validate:"required"`
	LinearAgentSessionUuid string                          `validate:"required"`
	LinearIssueUuid        string
	IssueIdentifier        string `validate:"required_with=LinearIssueUuid"`
	IssueTitle             string
	PromptContext          string
	// StartedByAssignment is true when a person assigned the issue to the agent and wrote no comment to it.
	StartedByAssignment bool
}

type RouteAgentSessionPromptInput struct {
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	DeliveryUuid           string                          `validate:"required"`
	LinearAgentSessionUuid string                          `validate:"required"`
	PromptBody             string
	Signal                 string
	// The issue fields are empty when the agent session has no issue.
	LinearIssueUuid string
	IssueIdentifier string
	IssueTitle      string
}

// StartUnblockedAgentRunsInput names the Linear issue that moved to a completed or canceled state.
type StartUnblockedAgentRunsInput struct {
	DeliveryUuid            string `validate:"required"`
	FinishedLinearIssueUuid string `validate:"required"`
	FinishedIssueIdentifier string
}
