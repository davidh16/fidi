package relay_message

// IssueHandoverRequestRequest is the request of the relay to stop the work on an issue that moves to another computer.
type IssueHandoverRequestRequest struct {
	LinearIssueUuid string `json:"issueUuid" validate:"required"`
}

// IssueHandoverRequest is the handoff of an issue that moved to this computer.
type IssueHandoverRequest struct {
	LinearIssueUuid string `json:"issueUuid" validate:"required"`
	HandoffDocument string `json:"handoffDocument"`
}
