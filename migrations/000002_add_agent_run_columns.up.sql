ALTER TABLE agent_sessions ADD COLUMN cli_session_id TEXT;

ALTER TABLE issues ADD COLUMN worktree_path TEXT;

ALTER TABLE issues ADD COLUMN branch_name TEXT;
