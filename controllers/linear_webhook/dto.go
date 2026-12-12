package linear_webhook

import agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

// LinearWebhookRequest keeps Linear's own camelCase JSON keys.
type LinearWebhookRequest struct {
	AgentKind    agentSessionModel.AgentKindEnum `param:"agent_kind" validate:"required"`
	DeliveryUuid string                          `header:"Linear-Delivery" validate:"required"`
	Type         string                          `json:"type" validate:"required"`
	Action       string                          `json:"action" validate:"required"`
	AgentSession *LinearAgentSession             `json:"agentSession" validate:"required_if=Type AgentSessionEvent"`
}

type LinearAgentSession struct {
	Uuid  string       `json:"id" validate:"required"`
	Issue *LinearIssue `json:"issue"`
}

type LinearIssue struct {
	Uuid       string `json:"id" validate:"required"`
	Identifier string `json:"identifier" validate:"required"`
	Title      string `json:"title"`
}
