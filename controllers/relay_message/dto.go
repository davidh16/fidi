package relay_message

// StartIssueHandoverRequest is the request of the relay to stop the work on an issue that moves to another computer.
type StartIssueHandoverRequest struct {
	LinearIssueUuid string `json:"issue_uuid" validate:"required"`
}

// IssueHandoverRequest is the handoff of an issue that moved to this computer.
type IssueHandoverRequest struct {
	LinearIssueUuid string `json:"issue_uuid" validate:"required"`
	HandoffDocument string `json:"handoff_document" validate:"omitempty"`
}
