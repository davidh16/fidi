package issue_move

type StartIssueHandoverInput struct {
	LinearIssueUuid string `validate:"required"`
}

type ReceiveIssueHandoverInput struct {
	LinearIssueUuid string `validate:"required"`
	// HandoffDocument is empty when the old computer sent no handoff.
	HandoffDocument string
}
