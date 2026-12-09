CREATE TABLE IF NOT EXISTS chat_threads (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) > 0),
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    -- Empty for a folder-level chat. A soft reference: a chat outlives a
    -- trashed document.
    document_id TEXT NOT NULL DEFAULT '',
    parent_thread_id TEXT REFERENCES chat_threads(id) ON DELETE CASCADE,
    relation TEXT NOT NULL DEFAULT 'chat' CHECK (relation IN ('chat', 'subagent')),
    root_thread_id TEXT NOT NULL,
    depth INTEGER NOT NULL DEFAULT 0 CHECK (depth BETWEEN 0 AND 1),
    title TEXT NOT NULL DEFAULT '',
    skill_mode TEXT NOT NULL DEFAULT 'manual' CHECK (skill_mode IN ('manual', 'auto')),
    -- JSON array of skill names. NULL means every skill, '[]' none.
    skill_names TEXT,
    subagents_enabled INTEGER NOT NULL DEFAULT 1 CHECK (subagents_enabled IN (0, 1)),
    harness TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    last_message_at TEXT,
    archived_at TEXT,
    CHECK ((relation = 'chat') = (parent_thread_id IS NULL)),
    CHECK ((depth = 0) = (relation = 'chat'))
);
CREATE INDEX IF NOT EXISTS chat_threads_scope ON chat_threads(project_id, document_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS chat_threads_parent ON chat_threads(parent_thread_id);

CREATE TABLE IF NOT EXISTS chat_messages (
    id TEXT PRIMARY KEY NOT NULL,
    thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL CHECK (seq > 0),
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    text TEXT NOT NULL DEFAULT '',
    harness TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    -- 'done', 'failed' or 'cancelled' for an assistant reply, else empty.
    status TEXT NOT NULL DEFAULT '',
    -- 'wake' marks the reply of a turn started by finished sub-agents.
    origin TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    attachments_json TEXT NOT NULL DEFAULT '[]',
    activity_json TEXT NOT NULL DEFAULT '[]',
    thoughts_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    UNIQUE (thread_id, seq)
);
-- One user message and one reply per run.
CREATE UNIQUE INDEX IF NOT EXISTS chat_messages_run ON chat_messages(thread_id, run_id, role) WHERE run_id <> '';

CREATE TABLE IF NOT EXISTS chat_thread_sessions (
    thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
    harness TEXT NOT NULL CHECK (length(harness) > 0),
    session_id TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (thread_id, harness)
);

CREATE TABLE IF NOT EXISTS chat_subagents (
    id TEXT PRIMARY KEY NOT NULL,
    parent_thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
    child_thread_id TEXT NOT NULL UNIQUE REFERENCES chat_threads(id) ON DELETE CASCADE,
    parent_run_id TEXT NOT NULL DEFAULT '',
    child_run_id TEXT NOT NULL DEFAULT '',
    client_request_id TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL CHECK (role IN ('general', 'research', 'review', 'image')),
    mode TEXT NOT NULL DEFAULT 'async' CHECK (mode IN ('async', 'wait')),
    title TEXT NOT NULL DEFAULT '',
    task TEXT NOT NULL,
    harness TEXT NOT NULL,
    model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    result TEXT NOT NULL DEFAULT '',
    result_truncated INTEGER NOT NULL DEFAULT 0 CHECK (result_truncated IN (0, 1)),
    error TEXT NOT NULL DEFAULT '',
    -- 'user' or 'agent' once someone asked to cancel the task.
    cancelled_by TEXT NOT NULL DEFAULT '' CHECK (cancelled_by IN ('', 'user', 'agent')),
    -- Set once the parent chat has been given the result.
    delivered_at TEXT,
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT
);
CREATE INDEX IF NOT EXISTS chat_subagents_parent ON chat_subagents(parent_thread_id, created_at);
CREATE INDEX IF NOT EXISTS chat_subagents_child_run ON chat_subagents(child_run_id);
-- A repeated request returns its task. Requests without an id may repeat.
CREATE UNIQUE INDEX IF NOT EXISTS chat_subagents_request ON chat_subagents(parent_thread_id, client_request_id)
    WHERE client_request_id <> '';

CREATE TABLE IF NOT EXISTS chat_imports (
    source_key TEXT PRIMARY KEY NOT NULL,
    thread_id TEXT REFERENCES chat_threads(id) ON DELETE SET NULL,
    imported_at TEXT NOT NULL
);
