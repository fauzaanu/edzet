-- Allow unlinked (cross-folder / standalone) chat threads where project_id is NULL
-- while preserving the foreign key to projects(id) for all folder-linked threads.
DROP TRIGGER IF EXISTS chat_cancel_on_archive;

CREATE TABLE chat_threads_v2 (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) > 0),
    project_id TEXT REFERENCES projects(id) ON DELETE CASCADE CHECK (project_id IS NULL OR length(project_id) > 0),
    -- Empty for a folder-level or unlinked chat. A soft reference: a chat outlives a
    -- trashed document.
    document_id TEXT NOT NULL DEFAULT '',
    parent_thread_id TEXT REFERENCES chat_threads_v2(id) ON DELETE CASCADE,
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
    scheduled_chain_depth INTEGER NOT NULL DEFAULT 0,
    CHECK ((relation = 'chat') = (parent_thread_id IS NULL)),
    CHECK ((depth = 0) = (relation = 'chat'))
);

INSERT INTO chat_threads_v2 (
    id, project_id, document_id, parent_thread_id, relation, root_thread_id, depth,
    title, skill_mode, skill_names, subagents_enabled, harness, model, effort,
    created_at, updated_at, last_message_at, archived_at, scheduled_chain_depth
)
SELECT
    id,
    CASE WHEN project_id = '' THEN NULL ELSE project_id END,
    document_id, parent_thread_id, relation, root_thread_id, depth,
    title, skill_mode, skill_names, subagents_enabled, harness, model, effort,
    created_at, updated_at, last_message_at, archived_at, scheduled_chain_depth
FROM chat_threads;

DROP TABLE chat_threads;
ALTER TABLE chat_threads_v2 RENAME TO chat_threads;

CREATE INDEX IF NOT EXISTS chat_threads_scope ON chat_threads(project_id, document_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS chat_threads_parent ON chat_threads(parent_thread_id);
CREATE INDEX IF NOT EXISTS chat_threads_project_active
    ON chat_threads(project_id, relation, updated_at DESC, id DESC)
    WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS chat_threads_root ON chat_threads(root_thread_id);

CREATE TRIGGER IF NOT EXISTS chat_cancel_on_archive
AFTER UPDATE OF archived_at ON chat_threads WHEN NEW.archived_at IS NOT NULL
BEGIN
    DELETE FROM chat_schedules WHERE thread_id = NEW.id AND target_mode = 'existing_thread';
END;
