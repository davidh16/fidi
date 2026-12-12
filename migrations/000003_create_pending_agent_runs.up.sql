CREATE TABLE pending_agent_runs (
    uuid TEXT PRIMARY KEY,
    issue_uuid TEXT NOT NULL REFERENCES issues (uuid) ON DELETE CASCADE,
    agent_session_uuid TEXT NOT NULL REFERENCES agent_sessions (uuid) ON DELETE CASCADE,
    prompt TEXT NOT NULL,
    resume_cli_session BOOLEAN NOT NULL,
    started_at DATETIME,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE INDEX pending_agent_runs_created_at_idx ON pending_agent_runs (created_at);
