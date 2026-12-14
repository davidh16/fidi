package webhook_relay

import (
	"context"

	"github.com/davidh16/fidi/repos/optional_row"

	webhookRelayModel "github.com/davidh16/fidi/models/webhook_relay"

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
	return optional_row.FindOptionalRow[webhookRelayModel.WebhookRelay](
		webhookRelayReadRepo.database.WithContext(ctx).
			Order("created_at ASC"),
	)
}
