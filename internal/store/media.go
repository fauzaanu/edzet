package store

import (
	"context"
	"strings"
)

// DocumentBody is a document reduced to its id and Markdown body.
type DocumentBody struct {
	ID   string
	Body string
}

// mediaDocuments limits a query to the visible documents of one project at
// the vault root or in a top-level folder, in sidebar order: root documents
// first, then each folder's documents.
const mediaDocuments = ` FROM documents d
	JOIN projects p ON p.id = d.project_id
	LEFT JOIN folders f ON f.id = d.folder_id AND f.project_id = d.project_id AND f.parent_id IS NULL AND f.deleted_at IS NULL
	WHERE d.project_id = ? AND d.deleted_at IS NULL AND p.deleted_at IS NULL
	AND (d.folder_id IS NULL OR f.id IS NOT NULL) AND `

// ListDocumentBodies returns, in one query, the id and body of every document
// of a project whose body contains marker. Documents that cannot reference
// what the caller looks for are filtered out by SQLite and never loaded.
func (s *Store) ListDocumentBodies(ctx context.Context, projectID, marker string) ([]DocumentBody, error) {
	return list(ctx, s.reader(), func(row scanner) (DocumentBody, error) {
		var document DocumentBody
		err := row.Scan(&document.ID, &document.Body)
		return document, err
	}, "SELECT d.id, d.body"+mediaDocuments+`instr(d.body, ?) > 0
		ORDER BY d.folder_id IS NOT NULL, f.position, f.id, d.position, d.id`, projectID, marker)
}

// CountDocumentsContaining counts the documents of a project whose body
// contains any of the given texts, without loading a body.
func (s *Store) CountDocumentsContaining(ctx context.Context, projectID string, texts []string) (int, error) {
	if len(texts) == 0 {
		return 0, nil
	}
	args := make([]any, 0, len(texts)+1)
	args = append(args, projectID)
	for _, text := range texts {
		args = append(args, text)
	}
	var count int
	err := s.reader().QueryRowContext(ctx, "SELECT count(*)"+mediaDocuments+"("+
		strings.TrimSuffix(strings.Repeat("instr(d.body, ?) > 0 OR ", len(texts)), " OR ")+")", args...).Scan(&count)
	return count, classify(err)
}
