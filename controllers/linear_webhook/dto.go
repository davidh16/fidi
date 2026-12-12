package linear_webhook

import agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

// LinearWebhookRequest keeps Linear's own camelCase JSON keys.
type LinearWebhookRequest struct {
	AgentKind    agentSessionModel.AgentKindEnum `param:"agent_kind" validate:"required"`
	DeliveryUuid string                          `header:"Linear-Delivery" validate:"required"`
	Type         string                          `json:"type" validate:"required"`
	Action       string                          `json:"action" validate:"required"`
	AgentSession *LinearAgentSession             `json:"agentSession" validate:"required_if=Type AgentSessionEvent"`
	// PromptContext is Linear's text form of the issue, its comments and its guidance for agents.
	PromptContext string `json:"promptContext"`
	// AgentActivity is the message that the person wrote, in a "prompted" event.
	AgentActivity *LinearAgentActivity `json:"agentActivity"`
}

// LinearAgentActivity holds the message in Content.Body. Body is a fallback for an older payload shape.
type LinearAgentActivity struct {
	Content struct {
		Body string `json:"body"`
	} `json:"content"`
	Body string `json:"body"`
	// Signal is "stop" when the person asks the agent to stop.
	Signal string `json:"signal"`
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
