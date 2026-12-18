-- Canvas-aware document search index triggers.
-- edzet_search_body(kind, body) is registered by internal/store/search_index.go:
-- for kind = 'canvas' it extracts only visible board text (notes, text objects,
-- shape labels, frame titles, connector labels, card titles/descriptions) and
-- case-folds it; for all other kinds it case-folds body directly.
DROP TRIGGER IF EXISTS documents_fts_insert;
DROP TRIGGER IF EXISTS documents_fts_update;
DROP TRIGGER IF EXISTS documents_fts_delete;

DELETE FROM documents_fts;
INSERT INTO documents_fts(rowid, id, title, body)
SELECT rowid, id, edzet_fold(title), edzet_search_body(kind, body) FROM documents;

CREATE TRIGGER documents_fts_insert AFTER INSERT ON documents BEGIN
    INSERT INTO documents_fts(rowid, id, title, body)
    VALUES (new.rowid, new.id, edzet_fold(new.title), edzet_search_body(new.kind, new.body));
END;

CREATE TRIGGER documents_fts_update AFTER UPDATE OF id, kind, title, body ON documents BEGIN
    DELETE FROM documents_fts WHERE rowid = old.rowid;
    INSERT INTO documents_fts(rowid, id, title, body)
    VALUES (new.rowid, new.id, edzet_fold(new.title), edzet_search_body(new.kind, new.body));
END;

CREATE TRIGGER documents_fts_delete AFTER DELETE ON documents BEGIN
    DELETE FROM documents_fts WHERE rowid = old.rowid;
END;
