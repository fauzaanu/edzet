package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"strings"

	"edzet/internal/canvas"
	"edzet/internal/design"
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
	if model.DocumentKind(kind) == model.DocumentDesign {
		return foldCase(design.ExtractSearchText(body))
	}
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
	// Fast path: scan a compact secondary index on documents (avoiding multi-MB
	// inline body pages) and compare count/sum/min/max rowids against the
	// integer-PK documents_fts_docsize shadow table, plus O(log N) boundary id checks.
	var docCount, docSum, docMin, docMax int64
	err := db.QueryRowContext(ctx,
		`SELECT count(*), COALESCE(SUM(rowid), 0), COALESCE(MIN(rowid), 0), COALESCE(MAX(rowid), 0)
		FROM documents INDEXED BY documents_custom_type`).
		Scan(&docCount, &docSum, &docMin, &docMax)
	var ftsCount, ftsSum, ftsMin, ftsMax int64
	if err == nil {
		err = db.QueryRowContext(ctx,
			`SELECT count(*), COALESCE(SUM(id), 0), COALESCE(MIN(id), 0), COALESCE(MAX(id), 0)
			FROM documents_fts_docsize`).
			Scan(&ftsCount, &ftsSum, &ftsMin, &ftsMax)
	}
	if err == nil && docCount == ftsCount && docSum == ftsSum && docMin == ftsMin && docMax == ftsMax {
		if docCount == 0 {
			return nil
		}
		var firstDocID, firstFtsID, lastDocID, lastFtsID sql.NullString
		spotErr := db.QueryRowContext(ctx, `SELECT
			(SELECT id FROM documents WHERE rowid = ?1),
			(SELECT id FROM documents_fts WHERE rowid = ?1),
			(SELECT id FROM documents WHERE rowid = ?2),
			(SELECT id FROM documents_fts WHERE rowid = ?2)`, docMin, docMax).
			Scan(&firstDocID, &firstFtsID, &lastDocID, &lastFtsID)
		if spotErr == nil && firstDocID.Valid && firstDocID.String == firstFtsID.String &&
			lastDocID.Valid && lastDocID.String == lastFtsID.String {
			return nil
		}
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
