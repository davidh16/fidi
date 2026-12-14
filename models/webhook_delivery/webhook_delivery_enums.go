package webhook_delivery

import (
	"encoding/json"
	"fmt"
)

type WebhookProviderEnum string

const (
	NoneWebhookProviderEnum   WebhookProviderEnum = ""
	LinearWebhookProviderEnum WebhookProviderEnum = "linear"
	GithubWebhookProviderEnum WebhookProviderEnum = "github"
)

var webhookProviderEnumMap = map[WebhookProviderEnum]struct{}{
	NoneWebhookProviderEnum:   {},
	LinearWebhookProviderEnum: {},
	GithubWebhookProviderEnum: {},
}

var webhookProviderEnumDisplayNames = map[WebhookProviderEnum]string{
	NoneWebhookProviderEnum:   "None",
	LinearWebhookProviderEnum: "Linear",
	GithubWebhookProviderEnum: "GitHub",
}

func (webhookProvider WebhookProviderEnum) String() string {
	return webhookProviderEnumDisplayNames[webhookProvider]
}

func (webhookProvider *WebhookProviderEnum) UnmarshalJSON(jsonBytes []byte) error {
	var webhookProviderText string
	if err := json.Unmarshal(jsonBytes, &webhookProviderText); err != nil {
		return err
	}

	return webhookProvider.webhookProviderText(webhookProviderText)
}

func (webhookProvider *WebhookProviderEnum) webhookProviderText(param string) error {
	parsedWebhookProvider := WebhookProviderEnum(param)
	_, known := webhookProviderEnumMap[parsedWebhookProvider]
	if !known {
		return fmt.Errorf("unknown webhook provider %q", param)
	}

	*webhookProvider = parsedWebhookProvider

	return nil
}
