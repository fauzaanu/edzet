CREATE TABLE projects (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    default_style_id TEXT REFERENCES style_profiles(id),
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);

CREATE TABLE folders (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    parent_id TEXT,
    name TEXT NOT NULL,
    position INTEGER NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    UNIQUE (project_id, id),
    FOREIGN KEY (project_id, parent_id) REFERENCES folders(project_id, id)
);
CREATE INDEX folders_position ON folders(project_id, parent_id, position, id);

CREATE TABLE documents (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    folder_id TEXT,
    kind TEXT NOT NULL CHECK (kind IN ('letter', 'story', 'essay', 'article', 'note')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    style_id TEXT REFERENCES style_profiles(id),
    position INTEGER NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    FOREIGN KEY (project_id, folder_id) REFERENCES folders(project_id, id)
);
CREATE INDEX documents_position ON documents(project_id, folder_id, position, id);

CREATE TABLE letter_metadata (
    document_id TEXT PRIMARY KEY NOT NULL REFERENCES documents(id),
    variant TEXT NOT NULL CHECK (variant IN ('official', 'personal')),
    sender TEXT NOT NULL,
    recipient TEXT NOT NULL,
    letter_date TEXT NOT NULL,
    subject TEXT NOT NULL,
    closing TEXT NOT NULL
);

CREATE TABLE story_outlines (
    document_id TEXT PRIMARY KEY NOT NULL REFERENCES documents(id),
    plot TEXT NOT NULL,
    outline TEXT NOT NULL
);

CREATE TABLE sections (
    id TEXT PRIMARY KEY NOT NULL,
    document_id TEXT NOT NULL REFERENCES documents(id),
    kind TEXT NOT NULL CHECK (kind IN ('chapter', 'section')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    position INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX sections_position ON sections(document_id, position, id);

CREATE TABLE style_profiles (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT REFERENCES projects(id),
    name TEXT NOT NULL,
    register TEXT NOT NULL CHECK (register IN ('highest', 'formal', 'ordinary', 'literary')),
    instructions TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX styles_name ON style_profiles(project_id, name, id);

CREATE TABLE glossary_entries (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT REFERENCES projects(id),
    term TEXT NOT NULL,
    preferred_spelling TEXT NOT NULL,
    definition TEXT NOT NULL,
    example TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX glossary_term ON glossary_entries(project_id, term, id);

CREATE TABLE reference_notes (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT REFERENCES projects(id),
    title TEXT NOT NULL,
    source_label TEXT NOT NULL,
    excerpt TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX references_title ON reference_notes(project_id, title, id);

CREATE TABLE templates (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT REFERENCES projects(id),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('letter', 'story', 'essay', 'article', 'note')),
    content_json TEXT NOT NULL CHECK (json_valid(content_json)),
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
CREATE INDEX templates_name ON templates(project_id, name, id);

CREATE TABLE revisions (
    id TEXT PRIMARY KEY NOT NULL,
    document_id TEXT NOT NULL REFERENCES documents(id),
    version INTEGER NOT NULL CHECK (version > 0),
    label TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('user', 'ai', 'mcp', 'restore')),
    snapshot_json TEXT NOT NULL CHECK (json_valid(snapshot_json)),
    created_at TEXT NOT NULL
);
CREATE INDEX revisions_created ON revisions(document_id, created_at, id);

CREATE TABLE settings (
    key TEXT PRIMARY KEY NOT NULL,
    value_json TEXT NOT NULL CHECK (json_valid(value_json)),
    version INTEGER NOT NULL CHECK (version > 0),
    updated_at TEXT NOT NULL
);
