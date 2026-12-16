CREATE TABLE IF NOT EXISTS chat_schedules (
    thread_id TEXT PRIMARY KEY REFERENCES chat_threads(id) ON DELETE CASCADE,
    id TEXT NOT NULL UNIQUE,
    due_at TEXT NOT NULL,
    task TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS chat_schedules_due ON chat_schedules(due_at);

CREATE TRIGGER IF NOT EXISTS chat_cancel_on_archive
AFTER UPDATE OF archived_at ON chat_threads WHEN NEW.archived_at IS NOT NULL
BEGIN
    DELETE FROM chat_schedules WHERE thread_id = NEW.id;
END;
