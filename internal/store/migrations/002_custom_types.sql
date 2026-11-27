CREATE TABLE content_types (
    id TEXT PRIMARY KEY,
    project_id TEXT REFERENCES projects(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX content_types_project_name ON content_types(project_id, name);

CREATE TABLE documents_v2 (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    folder_id TEXT,
    kind TEXT NOT NULL CHECK (kind IN ('letter', 'story', 'essay', 'article', 'note', 'custom')),
    custom_type_id TEXT REFERENCES content_types(id),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    style_id TEXT REFERENCES style_profiles(id),
    position INTEGER NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    CHECK ((kind = 'custom') = (custom_type_id IS NOT NULL)),
    FOREIGN KEY (project_id, folder_id) REFERENCES folders(project_id, id)
);

INSERT INTO documents_v2 (id, project_id, folder_id, kind, title, body, style_id, position, version, created_at, updated_at, deleted_at)
SELECT id, project_id, folder_id, kind, title, body, style_id, position, version, created_at, updated_at, deleted_at FROM documents;
DROP TABLE documents;
ALTER TABLE documents_v2 RENAME TO documents;
CREATE INDEX documents_position ON documents(project_id, folder_id, position, id);
CREATE INDEX documents_custom_type ON documents(custom_type_id);
