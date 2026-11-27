CREATE TABLE vault_roots (
    project_id TEXT PRIMARY KEY REFERENCES projects(id),
    path TEXT NOT NULL UNIQUE,
    managed INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE vault_entries (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    path TEXT NOT NULL,
    directory INTEGER NOT NULL,
    file_key TEXT NOT NULL,
    hash TEXT NOT NULL
);
CREATE INDEX vault_entries_project ON vault_entries(project_id);
