package pending_agent_run

import "time"

// PendingAgentRun is an agent run that waits or runs. The bridge deletes it when the run ends.
type PendingAgentRun struct {
	Uuid             string `gorm:"column:uuid;type:text;primaryKey"`
	IssueUuid        string `gorm:"column:issue_uuid;type:text;not null"`
	AgentSessionUuid string `gorm:"column:agent_session_uuid;type:text;not null"`
	Prompt           string `gorm:"column:prompt;type:text;not null"`
	ResumeCliSession bool   `gorm:"column:resume_cli_session;not null"`
	// StartedAt is set while the agent runs. A row with StartedAt at startup was stopped in the middle.
	StartedAt *time.Time `gorm:"column:started_at"`
	// NotBefore is the time at which the usage limit of the agent resets. Nil means at once.
	NotBefore *time.Time `gorm:"column:not_before"`
	CreatedAt time.Time  `gorm:"column:created_at;not null"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null"`
}

func (pendingAgentRun *PendingAgentRun) TableName() string {
	return "pending_agent_runs"
}
