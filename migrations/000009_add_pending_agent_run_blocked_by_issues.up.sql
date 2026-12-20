ALTER TABLE pending_agent_runs ADD COLUMN blocked_by_issues BOOLEAN NOT NULL DEFAULT FALSE;
