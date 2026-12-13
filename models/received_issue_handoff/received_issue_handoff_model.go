package received_issue_handoff

import "time"

// ReceivedIssueHandoff is the handoff of an issue that moved to this computer. The next agent session of the issue starts from it.
type ReceivedIssueHandoff struct {
	LinearIssueUuid string    `gorm:"column:linear_issue_uuid;type:text;primaryKey"`
	HandoffDocument string    `gorm:"column:handoff_document;type:text;not null"`
	ReceivedAt      time.Time `gorm:"column:received_at;not null"`
}

func (receivedIssueHandoff *ReceivedIssueHandoff) TableName() string {
	return "received_issue_handoffs"
}
