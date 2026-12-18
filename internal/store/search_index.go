package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"strings"

	"edzet/internal/canvas"
	"edzet/internal/model"
	"modernc.org/sqlite"
)

//go:embed migrations/008_document_search.sql
var documentSearchMigration string

//go:embed migrations/016_canvas_search.sql
var canvasSearchMigration string

// foldCase is the one case folding used by document search: the index stores
// foldCase(title) and foldCase(body), and a query is folded the same way
// before it is matched. SQLite's own lower() folds ASCII only.
func foldCase(text string) string { return strings.ToLower(text) }

func searchBodyText(kind, body string) string {
	if model.DocumentKind(kind) == model.DocumentCanvas {
		return foldCase(canvas.ExtractSearchText(body))
	}
	return foldCase(body)
}

func valueToString(v driver.Value) (string, bool) {
	switch value := v.(type) {
	case string:
		return value, true
	case []byte:
		return string(value), true
	default:
		return "", false
	}
}

func init() {
	// The documents_fts triggers call edzet_fold and edzet_search_body on every document write.
	sqlite.MustRegisterDeterministicScalarFunction("edzet_fold", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if s, ok := valueToString(args[0]); ok {
				return foldCase(s), nil
			}
			return args[0], nil
		})
	sqlite.MustRegisterDeterministicScalarFunction("edzet_search_body", 2,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			kind, _ := valueToString(args[0])
			body, ok := valueToString(args[1])
			if !ok {
				return args[1], nil
			}
			return searchBodyText(kind, body), nil
		})
}

const repopulateSearchIndex = `DELETE FROM documents_fts;
	INSERT INTO documents_fts(rowid, id, title, body)
	SELECT rowid, id, edzet_fold(title), edzet_search_body(kind, body) FROM documents;`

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
