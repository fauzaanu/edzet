ALTER TABLE revisions ADD COLUMN kind TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE revisions ADD COLUMN run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN thread_id TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN parent_run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN harness TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN summary TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN tools_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tools_json));
ALTER TABLE revisions ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE revisions ADD COLUMN byte_size INTEGER NOT NULL DEFAULT 0;

UPDATE revisions SET byte_size = LENGTH(CAST(snapshot_json AS BLOB)) WHERE byte_size = 0;

CREATE INDEX IF NOT EXISTS revisions_doc_created ON revisions(document_id, created_at DESC, id);
CREATE INDEX IF NOT EXISTS revisions_run ON revisions(run_id) WHERE run_id <> '';
CREATE INDEX IF NOT EXISTS revisions_parent_run ON revisions(parent_run_id) WHERE parent_run_id <> '';
CREATE INDEX IF NOT EXISTS revisions_thread ON revisions(thread_id) WHERE thread_id <> '';
