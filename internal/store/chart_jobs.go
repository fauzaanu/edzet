package store

import (
	"context"

	"edzet/internal/model"
)

// ChartSourceRevision uses the same visibility predicate as GetDocument but
// does not copy or decode the document body on every chart page.
func (s *Store) ChartSourceRevision(ctx context.Context, id string) (project string, version int, size int, err error) {
	var kind model.DocumentKind
	err = s.reader().QueryRowContext(ctx, visibleDocuments+`SELECT project_id,version,kind,octet_length(body) FROM visible_documents WHERE id=?`, id).Scan(&project, &version, &kind, &size)
	if err != nil {
		return "", 0, 0, classify(err)
	}
	if kind != model.DocumentSpreadsheet {
		return "", 0, 0, failure(model.ErrValidation, "the document is not a spreadsheet")
	}
	return
}
