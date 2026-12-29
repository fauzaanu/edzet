package store

import (
	"context"

	"edzet/internal/model"
)

// ChartSourceRevision uses the same visibility predicate as GetDocument but
// does not copy or decode the document body on every chart page.
func (s *Store) ChartSourceRevision(ctx context.Context, id string) (project string, version int, size int, err error) {
	var kind model.DocumentKind
	err = s.reader().QueryRowContext(ctx,
		`SELECT d.project_id, d.version, d.kind, octet_length(d.body)
		FROM documents d JOIN projects p ON p.id = d.project_id
		WHERE d.id = ?1 AND `+documentVisibleCondition, id).Scan(&project, &version, &kind, &size)
	if err != nil {
		return "", 0, 0, classify(err)
	}
	if kind != model.DocumentSpreadsheet {
		return "", 0, 0, failure(model.ErrValidation, "the document is not a spreadsheet")
	}
	return
}
