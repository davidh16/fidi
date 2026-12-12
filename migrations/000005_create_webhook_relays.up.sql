CREATE TABLE webhook_relays (
    uuid TEXT PRIMARY KEY,
    cloudflare_account_id TEXT NOT NULL,
    worker_url TEXT NOT NULL,
    relay_secret TEXT NOT NULL,
    worker_script_hash TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);
