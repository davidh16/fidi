package agent_session

import "time"

type AgentSession struct {
	Uuid                   string        `gorm:"column:uuid;type:text;primaryKey"`
	IssueUuid              string        `gorm:"column:issue_uuid;type:text;not null"`
	AgentKind              AgentKindEnum `gorm:"column:agent_kind;type:text;not null"`
	LinearAgentSessionUuid string        `gorm:"column:linear_agent_session_uuid;type:text;not null"`
	CliSessionId           *string       `gorm:"column:cli_session_id;type:text"`
	CreatedAt              time.Time     `gorm:"column:created_at;not null"`
	UpdatedAt              time.Time     `gorm:"column:updated_at;not null"`
}

func (agentSession *AgentSession) TableName() string {
	return "agent_sessions"
}
