package agent_run

import agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

type StartAgentRunInput struct {
	AgentSessionUuid       string                          `validate:"required"`
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	LinearAgentSessionUuid string                          `validate:"required"`
	IssueUuid              string                          `validate:"required"`
	Prompt                 string                          `validate:"required"`
	// ResumeCliSession continues the CLI session of the agent session, when it has one.
	ResumeCliSession bool
}

type StopAgentRunsInput struct {
	AgentSessionUuid       string                          `validate:"required"`
	AgentKind              agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	LinearAgentSessionUuid string                          `validate:"required"`
	IssueUuid              string                          `validate:"required"`
}
