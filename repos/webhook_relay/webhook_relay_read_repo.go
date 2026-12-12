package webhook_relay

import (
	"context"

	webhookRelayModel "github.com/davidh16/coding-agent-bridge/models/webhook_relay"

	"gorm.io/gorm"
)

type WebhookRelayReadRepoInterface interface {
	GetWebhookRelay(ctx context.Context) (*webhookRelayModel.WebhookRelay, error)
}

type WebhookRelayReadRepo struct {
	database *gorm.DB
}

func NewWebhookRelayReadRepo(database *gorm.DB) *WebhookRelayReadRepo {
	return &WebhookRelayReadRepo{
		database: database,
	}
}

// GetWebhookRelay returns nil and no error when the relay is not set up.
func (webhookRelayReadRepo *WebhookRelayReadRepo) GetWebhookRelay(ctx context.Context) (*webhookRelayModel.WebhookRelay, error) {
	var webhookRelays []webhookRelayModel.WebhookRelay

	err := webhookRelayReadRepo.database.WithContext(ctx).
		Order("created_at ASC").
		Limit(1).
		Find(&webhookRelays).Error
	if err != nil || len(webhookRelays) == 0 {
		return nil, err
	}

	return &webhookRelays[0], nil
}
