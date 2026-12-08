-- Presentations (and, ahead of the parallel Spreadsheets module, spreadsheets)
-- are documents of their own kind. SQLite cannot change a CHECK constraint in
-- place, so the documents table is rebuilt with every column and index it has
-- gained since 002. The full-text triggers belong to the old table and are
-- dropped with it; the store runs 008_document_search.sql again right after
-- this migration to recreate them and repopulate the index.
CREATE TABLE documents_v3 (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    folder_id TEXT,
    kind TEXT NOT NULL CHECK (kind IN ('letter', 'story', 'essay', 'article', 'note', 'custom', 'presentation', 'spreadsheet')),
    custom_type_id TEXT REFERENCES content_types(id),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    style_id TEXT REFERENCES style_profiles(id),
    position INTEGER NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    html_css TEXT,
    direction TEXT NOT NULL DEFAULT 'auto',
    CHECK ((kind = 'custom') = (custom_type_id IS NOT NULL)),
    FOREIGN KEY (project_id, folder_id) REFERENCES folders(project_id, id)
);

INSERT INTO documents_v3 (rowid, id, project_id, folder_id, kind, custom_type_id, title, body, style_id, position, version, created_at, updated_at, deleted_at, html_css, direction)
SELECT rowid, id, project_id, folder_id, kind, custom_type_id, title, body, style_id, position, version, created_at, updated_at, deleted_at, html_css, direction FROM documents;
DROP TABLE documents;
ALTER TABLE documents_v3 RENAME TO documents;
CREATE INDEX documents_position ON documents(project_id, folder_id, position, id);
CREATE INDEX documents_custom_type ON documents(custom_type_id);
