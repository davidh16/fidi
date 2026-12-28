package linear_webhook

import agentSessionModel "github.com/davidh16/fidi/models/agent_session"

// LinearWebhookRequest keeps Linear's own camelCase JSON keys.
type LinearWebhookRequest struct {
	AgentKind    agentSessionModel.AgentKindEnum `json:"agent_kind" param:"agent_kind" validate:"required"`
	DeliveryUuid string                          `header:"Linear-Delivery" validate:"required"`
	Type         string                          `json:"type" validate:"required"`
	Action       string                          `json:"action" validate:"required"`
	AgentSession *LinearAgentSession             `json:"agentSession" validate:"required_if=Type AgentSessionEvent"`
	// PromptContext is Linear's text form of the issue, its comments and its guidance for agents.
	PromptContext string `json:"promptContext" validate:"omitempty"`
	// AgentActivity is the message that the person wrote, in a "prompted" event.
	AgentActivity *LinearAgentActivity `json:"agentActivity" validate:"omitempty"`
	// IssueData is the issue after the change, in an "Issue" event.
	IssueData *LinearIssueData `json:"data" validate:"omitempty"`
	// UpdatedFrom holds the earlier values of the changed fields, in an "update" event.
	UpdatedFrom *LinearIssueUpdatedFrom `json:"updatedFrom" validate:"omitempty"`
}

type LinearIssueData struct {
	Uuid       string               `json:"id" validate:"omitempty"`
	Identifier string               `json:"identifier" validate:"omitempty"`
	State      *LinearWorkflowState `json:"state" validate:"omitempty"`
}

// LinearWorkflowState has a Type such as "started", "completed" or "canceled".
type LinearWorkflowState struct {
	Type string `json:"type" validate:"omitempty"`
}

// LinearIssueUpdatedFrom has a StateUuid only when the state of the issue changed.
type LinearIssueUpdatedFrom struct {
	StateUuid *string `json:"stateId" validate:"omitempty"`
}

// LinearAgentActivity holds the message in Content.Body, or in Body for an older payload shape.
type LinearAgentActivity struct {
	Content struct {
		Body string `json:"body" validate:"omitempty"`
	} `json:"content" validate:"omitempty"`
	Body string `json:"body" validate:"omitempty"`
	// Signal is "stop" when the person asks the agent to stop.
	Signal string `json:"signal" validate:"omitempty"`
}

// LinearAgentSession has a comment only when a mention started it, and SourceCommentUuid when the comment is in another thread.
type LinearAgentSession struct {
	Uuid              string         `json:"id" validate:"required"`
	Issue             *LinearIssue   `json:"issue" validate:"omitempty"`
	Comment           *LinearComment `json:"comment" validate:"omitempty"`
	CommentUuid       string         `json:"commentId" validate:"omitempty"`
	SourceCommentUuid string         `json:"sourceCommentId" validate:"omitempty"`
}

type LinearComment struct {
	Uuid string `json:"id" validate:"omitempty"`
}

type LinearIssue struct {
	Uuid       string `json:"id" validate:"required"`
	Identifier string `json:"identifier" validate:"required"`
	Title      string `json:"title" validate:"omitempty"`
}
