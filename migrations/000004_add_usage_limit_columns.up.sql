ALTER TABLE pending_agent_runs ADD COLUMN not_before DATETIME;

ALTER TABLE issues ADD COLUMN handoff_document TEXT;

ALTER TABLE issues ADD COLUMN handoff_agent_kind TEXT CHECK (handoff_agent_kind IN ('claude', 'codex'));
