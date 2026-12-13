CREATE TABLE received_issue_handoffs (
    linear_issue_uuid TEXT PRIMARY KEY,
    handoff_document TEXT NOT NULL,
    received_at DATETIME NOT NULL
);
