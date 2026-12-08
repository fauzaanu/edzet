-- Allow extensible plugin-defined document kinds while preserving legacy
-- custom_type_id invariants and the FTS5 search index.
CREATE TABLE documents_v3 (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    folder_id TEXT,
    kind TEXT NOT NULL CHECK (length(kind) > 0),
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

INSERT INTO documents_v3 (id, project_id, folder_id, kind, custom_type_id, title, body, style_id, position, version, created_at, updated_at, deleted_at, html_css, direction)
SELECT id, project_id, folder_id, kind, custom_type_id, title, body, style_id, position, version, created_at, updated_at, deleted_at, html_css, direction FROM documents;

DROP TABLE documents;
ALTER TABLE documents_v3 RENAME TO documents;
CREATE INDEX documents_position ON documents(project_id, folder_id, position, id);
CREATE INDEX documents_custom_type ON documents(custom_type_id);

DELETE FROM documents_fts;
INSERT INTO documents_fts(rowid, id, title, body)
SELECT rowid, id, edzet_fold(title), edzet_fold(body) FROM documents;

CREATE TRIGGER IF NOT EXISTS documents_fts_insert AFTER INSERT ON documents BEGIN
    INSERT INTO documents_fts(rowid, id, title, body)
    VALUES (new.rowid, new.id, edzet_fold(new.title), edzet_fold(new.body));
END;

CREATE TRIGGER IF NOT EXISTS documents_fts_update AFTER UPDATE OF id, title, body ON documents BEGIN
    DELETE FROM documents_fts WHERE rowid = old.rowid;
    INSERT INTO documents_fts(rowid, id, title, body)
    VALUES (new.rowid, new.id, edzet_fold(new.title), edzet_fold(new.body));
END;

CREATE TRIGGER IF NOT EXISTS documents_fts_delete AFTER DELETE ON documents BEGIN
    DELETE FROM documents_fts WHERE rowid = old.rowid;
END;

CREATE TABLE templates_v2 (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT REFERENCES projects(id),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (length(kind) > 0),
    content_json TEXT NOT NULL CHECK (json_valid(content_json)),
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);

INSERT INTO templates_v2 (id, project_id, name, kind, content_json, version, created_at, updated_at, deleted_at)
SELECT id, project_id, name, kind, content_json, version, created_at, updated_at, deleted_at FROM templates;

DROP TABLE templates;
ALTER TABLE templates_v2 RENAME TO templates;
CREATE INDEX templates_name ON templates(project_id, name, id);
