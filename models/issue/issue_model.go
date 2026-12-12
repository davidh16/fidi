package issue

import (
	"time"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

type Issue struct {
	Uuid                 string  `gorm:"column:uuid;type:text;primaryKey"`
	ProjectUuid          string  `gorm:"column:project_uuid;type:text;not null"`
	LinearIssueUuid      string  `gorm:"column:linear_issue_uuid;type:text;not null"`
	Identifier           string  `gorm:"column:identifier;type:text;not null"`
	Title                string  `gorm:"column:title;type:text;not null"`
	MainAgentSessionUuid *string `gorm:"column:main_agent_session_uuid;type:text"`
	WorktreePath         *string `gorm:"column:worktree_path;type:text"`
	BranchName           *string `gorm:"column:branch_name;type:text"`
	// HandoffDocument is the last handoff of an agent near its usage limit, for the other agent.
	HandoffDocument  *string                          `gorm:"column:handoff_document;type:text"`
	HandoffAgentKind *agentSessionModel.AgentKindEnum `gorm:"column:handoff_agent_kind;type:text"`
	CreatedAt        time.Time                        `gorm:"column:created_at;not null"`
	UpdatedAt        time.Time                        `gorm:"column:updated_at;not null"`
}

func (issue *Issue) TableName() string {
	return "issues"
}
