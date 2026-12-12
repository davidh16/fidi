package webhook_relay

import (
	"context"

	webhookRelayModel "github.com/davidh16/coding-agent-bridge/models/webhook_relay"

	"gorm.io/gorm"
)

type WebhookRelayWriteRepoInterface interface {
	SaveWebhookRelay(ctx context.Context, webhookRelay *webhookRelayModel.WebhookRelay) error
}

type WebhookRelayWriteRepo struct {
	database *gorm.DB
}

func NewWebhookRelayWriteRepo(database *gorm.DB) *WebhookRelayWriteRepo {
	return &WebhookRelayWriteRepo{
		database: database,
	}
}

// SaveWebhookRelay creates the relay, or updates it when its UUID exists.
func (webhookRelayWriteRepo *WebhookRelayWriteRepo) SaveWebhookRelay(ctx context.Context, webhookRelay *webhookRelayModel.WebhookRelay) error {
	return webhookRelayWriteRepo.database.WithContext(ctx).Save(webhookRelay).Error
}
