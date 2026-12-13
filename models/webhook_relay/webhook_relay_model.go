package webhook_relay

import "time"

// WebhookRelay is the Cloudflare Worker that keeps the webhooks for the bridge. The bridge has at most one.
type WebhookRelay struct {
	Uuid                string `gorm:"column:uuid;type:text;primaryKey"`
	CloudflareAccountId string `gorm:"column:cloudflare_account_id;type:text;not null"`
	// WorkerURL is the https address of the Worker, with no path.
	WorkerURL   string `gorm:"column:worker_url;type:text;not null"`
	RelaySecret string `gorm:"column:relay_secret;type:text;not null"`
	// WorkerDeployHash is the SHA-256 of the deployed Worker code and its secrets.
	WorkerDeployHash string    `gorm:"column:worker_deploy_hash;type:text;not null"`
	CreatedAt        time.Time `gorm:"column:created_at;not null"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null"`
}

func (webhookRelay *WebhookRelay) TableName() string {
	return "webhook_relays"
}
