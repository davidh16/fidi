package agent_run

import (
	"time"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type StartAgentRunInput struct {
	AgentSessionUuid       string                          `validate:"required,uuid"`
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	LinearAgentSessionUuid string                          `validate:"required"`
	IssueUuid              string                          `validate:"required"`
	Prompt                 string                          `validate:"required"`
	// ResumeCliSession continues the CLI session of the agent session, when it has one.
	ResumeCliSession bool
}

type StartBlockedAgentRunInput struct {
	PendingAgentRunUuid string `validate:"required"`
}

// BlockedAgentRunOutput is a stored run that waits until no open Linear issue blocks its issue.
type BlockedAgentRunOutput struct {
	PendingAgentRunUuid    string
	AgentSessionUuid       string
	AgentKind              agentSessionModel.AgentKindEnum
	LinearAgentSessionUuid string
	IssueUuid              string
	LinearIssueUuid        string
	IssueIdentifier        string
}

type IssueHasAgentRunInput struct {
	IssueUuid string                          `validate:"required"`
	AgentKind agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
}

type RetryUsageLimitedAgentRunInput struct {
	IssueUuid string                          `validate:"required"`
	AgentKind agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
}

type SaveContextHandoffTokensInput struct {
	AgentKind            agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	ContextHandoffTokens int                             `validate:"min=50000,max=1000000"`
}

type StopAgentRunsInput struct {
	AgentSessionUuid       string                          `validate:"required,uuid"`
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	LinearAgentSessionUuid string                          `validate:"required"`
	IssueUuid              string                          `validate:"required"`
}

type StopIssueAgentRunsInput struct {
	IssueUuid string `validate:"required"`
	// StopReply goes to the agent session of the stopped active run.
	StopReply string `validate:"required"`
}

type HandOverIssueInput struct {
	IssueUuid string `validate:"required"`
}

type AgentRunStateEnum string

const (
	WorkingAgentRunStateEnum              AgentRunStateEnum = "working"
	WaitingForUsageLimitAgentRunStateEnum AgentRunStateEnum = "waiting_for_usage_limit"
	QueuedAgentRunStateEnum               AgentRunStateEnum = "queued"
)

// AgentRunStatus is one run that works or waits.
type AgentRunStatus struct {
	AgentKind       agentSessionModel.AgentKindEnum
	IssueIdentifier string
	ProjectName     string
	State           AgentRunStateEnum
	// UsageLimitWindow is set only for a run that waits for the usage limit, and empty when the window is not known.
	UsageLimitWindow infra.AgentUsageWindowEnum
	// ContinuesAt is set only for a run that waits for the usage limit.
	ContinuesAt time.Time
}
