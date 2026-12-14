package linear_app_setup

import (
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

// SaveLinearAppInput holds the values that the person copies from the new Linear app.
type SaveLinearAppInput struct {
	AgentKind     agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
	ClientId      string                          `validate:"required"`
	ClientSecret  string                          `validate:"required"`
	WebhookSecret string                          `validate:"required"`
}
