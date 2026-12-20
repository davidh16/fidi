package pending_agent_run

import "time"

// PendingAgentRun is an agent run that waits or runs, and the bridge deletes it when the run ends.
type PendingAgentRun struct {
	Uuid             string `gorm:"column:uuid;type:text;primaryKey"`
	IssueUuid        string `gorm:"column:issue_uuid;type:text;not null"`
	AgentSessionUuid string `gorm:"column:agent_session_uuid;type:text;not null"`
	Prompt           string `gorm:"column:prompt;type:text;not null"`
	ResumeCliSession bool   `gorm:"column:resume_cli_session;not null"`
	// StartedAt is set while the agent runs.
	StartedAt *time.Time `gorm:"column:started_at"`
	// NotBefore is the time at which the usage limit of the agent resets, and nil means at once.
	NotBefore *time.Time `gorm:"column:not_before"`
	// BlockedByIssues is set while an open Linear issue blocks the issue of the run, and such a run does not start.
	BlockedByIssues bool      `gorm:"column:blocked_by_issues;not null"`
	CreatedAt       time.Time `gorm:"column:created_at;not null"`
	UpdatedAt       time.Time `gorm:"column:updated_at;not null"`
}

func (pendingAgentRun *PendingAgentRun) TableName() string {
	return "pending_agent_runs"
}
