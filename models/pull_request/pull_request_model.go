package pull_request

import "time"

type PullRequest struct {
	Uuid                     string    `gorm:"column:uuid;type:text;primaryKey"`
	ProjectUuid              string    `gorm:"column:project_uuid;type:text;not null"`
	IssueUuid                string    `gorm:"column:issue_uuid;type:text;not null"`
	OpenedByAgentSessionUuid *string   `gorm:"column:opened_by_agent_session_uuid;type:text"`
	Number                   int       `gorm:"column:number;not null"`
	Branch                   string    `gorm:"column:branch;type:text;not null"`
	CreatedAt                time.Time `gorm:"column:created_at;not null"`
	UpdatedAt                time.Time `gorm:"column:updated_at;not null"`
}

func (pullRequest *PullRequest) TableName() string {
	return "pull_requests"
}
