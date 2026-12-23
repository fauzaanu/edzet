DROP TRIGGER IF EXISTS chat_cancel_on_archive;

CREATE TABLE chat_schedules_v2 (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT '',
    thread_id TEXT REFERENCES chat_threads(id) ON DELETE CASCADE,
    target_mode TEXT NOT NULL DEFAULT 'existing_thread',
    document_id TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    task TEXT NOT NULL,
    due_at TEXT NOT NULL,
    paused INTEGER NOT NULL DEFAULT 0,
    harness TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    skill_mode TEXT NOT NULL DEFAULT '',
    skill_names TEXT,
    subagents_enabled INTEGER NOT NULL DEFAULT 1,
    chain_depth INTEGER NOT NULL DEFAULT 0,
    source_thread_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT ''
);

INSERT INTO chat_schedules_v2 (
    id, project_id, thread_id, target_mode, document_id, title, task, due_at,
    paused, harness, model, effort, skill_mode, skill_names, subagents_enabled,
    created_at, updated_at
)
SELECT
    s.id,
    COALESCE(t.project_id, ''),
    s.thread_id,
    'existing_thread',
    COALESCE(s.document_id, ''),
    COALESCE(t.title, ''),
    s.task,
    s.due_at,
    0,
    COALESCE(t.harness, ''),
    COALESCE(t.model, ''),
    COALESCE(t.effort, ''),
    COALESCE(t.skill_mode, ''),
    t.skill_names,
    COALESCE(t.subagents_enabled, 1),
    COALESCE(t.created_at, s.due_at),
    COALESCE(t.updated_at, s.due_at)
FROM chat_schedules s
LEFT JOIN chat_threads t ON t.id = s.thread_id;

DROP TABLE chat_schedules;
ALTER TABLE chat_schedules_v2 RENAME TO chat_schedules;

CREATE INDEX IF NOT EXISTS chat_schedules_due ON chat_schedules(paused, due_at);
CREATE INDEX IF NOT EXISTS chat_schedules_thread ON chat_schedules(thread_id);
CREATE INDEX IF NOT EXISTS chat_schedules_project ON chat_schedules(project_id);
CREATE INDEX IF NOT EXISTS chat_schedules_source_thread ON chat_schedules(source_thread_id);

CREATE TRIGGER IF NOT EXISTS chat_cancel_on_archive
AFTER UPDATE OF archived_at ON chat_threads WHEN NEW.archived_at IS NOT NULL
BEGIN
    DELETE FROM chat_schedules WHERE thread_id = NEW.id AND target_mode = 'existing_thread';
END;
