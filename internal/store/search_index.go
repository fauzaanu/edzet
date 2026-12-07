package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"strings"

	"modernc.org/sqlite"
)

//go:embed migrations/008_document_search.sql
var documentSearchMigration string

// foldCase is the one case folding used by document search: the index stores
// foldCase(title) and foldCase(body), and a query is folded the same way
// before it is matched. SQLite's own lower() folds ASCII only.
func foldCase(text string) string { return strings.ToLower(text) }

func init() {
	// The documents_fts triggers call edzet_fold on every document write.
	sqlite.MustRegisterDeterministicScalarFunction("edzet_fold", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			switch value := args[0].(type) {
			case string:
				return foldCase(value), nil
			case []byte:
				return foldCase(string(value)), nil
			}
			return args[0], nil
		})
}

const repopulateSearchIndex = `DELETE FROM documents_fts;
	INSERT INTO documents_fts(rowid, id, title, body)
	SELECT rowid, id, edzet_fold(title), edzet_fold(body) FROM documents;`

// repairSearchIndex rebuilds the index if it no longer lines up with the
// documents table. The triggers keep the two in step; this covers a database
// whose rowids were renumbered outside Edzet, for example by VACUUM.
func repairSearchIndex(ctx context.Context, db *sql.DB) error {
	var documents, indexed int
	err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM documents),
		(SELECT count(*) FROM documents_fts f JOIN documents d ON d.rowid = f.rowid AND d.id = f.id)`).Scan(&documents, &indexed)
	if err != nil {
		return err
	}
	var total int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM documents_fts").Scan(&total); err != nil {
		return err
	}
	if documents == indexed && total == documents {
		return nil
	}
	// One transaction, so another process never sees or writes into a
	// half-built index.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, repopulateSearchIndex); err != nil {
		return err
	}
	return tx.Commit()
}
