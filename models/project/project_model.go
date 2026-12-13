package project

import "time"

type Project struct {
	Uuid                string `gorm:"column:uuid;type:text;primaryKey"`
	LinearProjectUuid   string `gorm:"column:linear_project_uuid;type:text;not null"`
	Name                string `gorm:"column:name;type:text;not null"`
	GithubRepository    string `gorm:"column:github_repository;type:text;not null"`
	LocalRepositoryPath string `gorm:"column:local_repository_path;type:text;not null"`
	// GithubWebhookSet is true when the repository webhook sends to the relay.
	GithubWebhookSet bool      `gorm:"column:github_webhook_set;not null"`
	CreatedAt        time.Time `gorm:"column:created_at;not null"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null"`
}

func (project *Project) TableName() string {
	return "projects"
}
