package sentinel_errors

const (
	InvalidAgentRunInputErrCategory = "INVALID_AGENT_RUN_INPUT"
	InvalidAgentRunInputErrMessage  = "The agent run input does not meet the service contract."

	AgentRunStorageFailedErrCategory = "AGENT_RUN_STORAGE_FAILED"

	IssueHandoffFailedErrCategory = "ISSUE_HANDOFF_FAILED"

	AgentRunsStopTimedOutErrCategory = "AGENT_RUNS_STOP_TIMED_OUT"
)
