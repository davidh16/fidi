package webhook_delivery

import "time"

type WebhookDelivery struct {
	Provider     WebhookProviderEnum `gorm:"column:provider;type:text;primaryKey"`
	DeliveryUuid string              `gorm:"column:delivery_uuid;type:text;primaryKey"`
	ReceivedAt   time.Time           `gorm:"column:received_at;not null"`
}

func (webhookDelivery *WebhookDelivery) TableName() string {
	return "webhook_deliveries"
}
