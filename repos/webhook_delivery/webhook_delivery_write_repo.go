package webhook_delivery

import (
	"context"

	webhookDeliveryModel "github.com/davidh16/coding-agent-bridge/models/webhook_delivery"

	"gorm.io/gorm"
)

type WebhookDeliveryWriteRepoInterface interface {
	WithTx(tx *gorm.DB) WebhookDeliveryWriteRepoInterface
	CreateWebhookDelivery(ctx context.Context, webhookDelivery *webhookDeliveryModel.WebhookDelivery) error
}

type WebhookDeliveryWriteRepo struct {
	database *gorm.DB
}

func NewWebhookDeliveryWriteRepo(database *gorm.DB) *WebhookDeliveryWriteRepo {
	return &WebhookDeliveryWriteRepo{
		database: database,
	}
}

func (webhookDeliveryWriteRepo *WebhookDeliveryWriteRepo) WithTx(tx *gorm.DB) WebhookDeliveryWriteRepoInterface {
	return &WebhookDeliveryWriteRepo{
		database: tx,
	}
}

// CreateWebhookDelivery returns gorm.ErrDuplicatedKey when the delivery is already recorded.
func (webhookDeliveryWriteRepo *WebhookDeliveryWriteRepo) CreateWebhookDelivery(ctx context.Context, webhookDelivery *webhookDeliveryModel.WebhookDelivery) error {
	return webhookDeliveryWriteRepo.database.WithContext(ctx).Create(webhookDelivery).Error
}
