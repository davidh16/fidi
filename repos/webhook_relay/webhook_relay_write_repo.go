package webhook_relay

import (
	"context"

	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"

	"gorm.io/gorm"
)

type WebhookRelayWriteRepoInterface interface {
	SaveWebhookRelay(ctx context.Context, webhookRelay *webhookRelayModel.WebhookRelay) error
	DeleteWebhookRelay(ctx context.Context, webhookRelayUuid string) error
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

func (webhookRelayWriteRepo *WebhookRelayWriteRepo) DeleteWebhookRelay(ctx context.Context, webhookRelayUuid string) error {
	return webhookRelayWriteRepo.database.WithContext(ctx).Delete(&webhookRelayModel.WebhookRelay{}, "uuid = ?", webhookRelayUuid).Error
}
