package webhook_delivery

import (
	"context"

	webhookDeliveryModel "github.com/davidh16/coding-agent-bridge/models/webhook_delivery"

	"gorm.io/gorm"
)

type WebhookDeliveryReadRepoInterface interface {
	WebhookDeliveryExists(ctx context.Context, webhookProvider webhookDeliveryModel.WebhookProviderEnum, deliveryUuid string) (bool, error)
}

type WebhookDeliveryReadRepo struct {
	database *gorm.DB
}

func NewWebhookDeliveryReadRepo(database *gorm.DB) *WebhookDeliveryReadRepo {
	return &WebhookDeliveryReadRepo{
		database: database,
	}
}

func (webhookDeliveryReadRepo *WebhookDeliveryReadRepo) WebhookDeliveryExists(ctx context.Context, webhookProvider webhookDeliveryModel.WebhookProviderEnum, deliveryUuid string) (bool, error) {
	var webhookDeliveryCount int64

	err := webhookDeliveryReadRepo.database.WithContext(ctx).
		Model(&webhookDeliveryModel.WebhookDelivery{}).
		Where("provider = ? AND delivery_uuid = ?", webhookProvider, deliveryUuid).
		Count(&webhookDeliveryCount).Error
	if err != nil {
		return false, err
	}

	return webhookDeliveryCount > 0, nil
}
