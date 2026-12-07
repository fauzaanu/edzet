-- Full-text index for document search. Each row holds the case-folded title
-- and body of the document with the same rowid, so a trigram match is exactly
-- a case-insensitive substring match. edzet_fold is registered by the store
-- (search_index.go) and folds case the way the search confirms its matches.
-- The triggers keep the index in step with every write to documents inside
-- the same transaction. Rows of soft-deleted documents stay indexed and are
-- filtered by visibility when searching, so restoring a document needs no
-- reindex. Every statement can run again on a database that already has the
-- index. A future migration that rebuilds the documents table must run the
-- repopulating INSERT below again.
CREATE VIRTUAL TABLE IF NOT EXISTS documents_fts USING fts5(
    id UNINDEXED,
    title,
    body,
    tokenize = 'trigram case_sensitive 1'
);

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
