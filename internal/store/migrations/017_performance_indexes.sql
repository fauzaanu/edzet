-- Performance indexes and guarded FTS5 update trigger.
-- Every statement is idempotent so re-running is safe.

-- Supports upward/downward folder parent lookups without runtime automatic indexes.
CREATE INDEX IF NOT EXISTS folders_parent ON folders(parent_id) WHERE parent_id IS NOT NULL;

-- Serves ListChatThreads(AllDocuments=true) without temp B-tree sorting and
-- covers ProjectCounts active chat counts per project.
CREATE INDEX IF NOT EXISTS chat_threads_project_active
    ON chat_threads(project_id, relation, updated_at DESC, id DESC)
    WHERE archived_at IS NULL;

-- Eliminates full chat_threads scan in CountChatSubagents.
CREATE INDEX IF NOT EXISTS chat_threads_root ON chat_threads(root_thread_id);

-- Eliminates full chat_subagents scan in FailLiveChatSubagents on startup.
CREATE INDEX IF NOT EXISTS chat_subagents_live
    ON chat_subagents(status)
    WHERE status IN ('queued', 'running');

-- Eliminates full chat_imports scan on chat_threads DELETE (ON DELETE SET NULL FK).
CREATE INDEX IF NOT EXISTS chat_imports_thread
    ON chat_imports(thread_id)
    WHERE thread_id IS NOT NULL;

-- Drop duplicate index on revisions (revisions_doc_created covers both ASC and DESC).
DROP INDEX IF EXISTS revisions_created;

-- Guard FTS5 update trigger so metadata/position/layout/version-only updates skip re-indexing.
DROP TRIGGER IF EXISTS documents_fts_update;
CREATE TRIGGER documents_fts_update AFTER UPDATE OF id, kind, title, body ON documents
WHEN old.id IS NOT new.id OR old.kind IS NOT new.kind OR old.title IS NOT new.title OR old.body IS NOT new.body
BEGIN
    DELETE FROM documents_fts WHERE rowid = old.rowid;
    INSERT INTO documents_fts(rowid, id, title, body)
    VALUES (new.rowid, new.id, edzet_fold(new.title), edzet_search_body(new.kind, new.body));
END;
