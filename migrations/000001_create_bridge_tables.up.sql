CREATE TABLE projects (
    uuid TEXT PRIMARY KEY,
    linear_project_uuid TEXT NOT NULL,
    name TEXT NOT NULL,
    github_repository TEXT NOT NULL COLLATE NOCASE,
    local_repository_path TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    CONSTRAINT projects_linear_project_uuid_key UNIQUE (linear_project_uuid),
    CONSTRAINT projects_github_repository_key UNIQUE (github_repository)
);

CREATE TABLE issues (
    uuid TEXT PRIMARY KEY,
    project_uuid TEXT NOT NULL REFERENCES projects (uuid) ON DELETE CASCADE,
    linear_issue_uuid TEXT NOT NULL,
    identifier TEXT NOT NULL COLLATE NOCASE,
    title TEXT NOT NULL,
    main_agent_session_uuid TEXT REFERENCES agent_sessions (uuid) ON DELETE SET NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    CONSTRAINT issues_linear_issue_uuid_key UNIQUE (linear_issue_uuid)
);

CREATE INDEX issues_project_uuid_identifier_idx ON issues (project_uuid, identifier);

CREATE TABLE agent_sessions (
    uuid TEXT PRIMARY KEY,
    issue_uuid TEXT NOT NULL REFERENCES issues (uuid) ON DELETE CASCADE,
    agent_kind TEXT NOT NULL CHECK (agent_kind IN ('claude', 'codex')),
    linear_agent_session_uuid TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    CONSTRAINT agent_sessions_linear_agent_session_uuid_key UNIQUE (linear_agent_session_uuid)
);

CREATE INDEX agent_sessions_issue_uuid_idx ON agent_sessions (issue_uuid);

CREATE TABLE pull_requests (
    uuid TEXT PRIMARY KEY,
    project_uuid TEXT NOT NULL REFERENCES projects (uuid) ON DELETE CASCADE,
    issue_uuid TEXT NOT NULL REFERENCES issues (uuid) ON DELETE CASCADE,
    opened_by_agent_session_uuid TEXT REFERENCES agent_sessions (uuid) ON DELETE SET NULL,
    number INTEGER NOT NULL,
    branch TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    CONSTRAINT pull_requests_project_uuid_number_key UNIQUE (project_uuid, number)
);

CREATE INDEX pull_requests_issue_uuid_idx ON pull_requests (issue_uuid);

CREATE TABLE webhook_deliveries (
    provider TEXT NOT NULL CHECK (provider IN ('linear', 'github')),
    delivery_uuid TEXT NOT NULL,
    received_at DATETIME NOT NULL,
    PRIMARY KEY (provider, delivery_uuid)
);
