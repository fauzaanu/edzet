package store

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
)

const (
	DefaultSearchLimit = 20
	MaxSearchLimit     = 100
	maxSearchQuery     = 200
	snippetRunes       = 160
)

// SearchDocuments finds visible documents whose title or Markdown body
// contains query, ignoring case. An empty projectID searches every project and
// a non-nil folderID limits results to that folder. Title matches come first,
// then the most recently updated documents.
func (s *Store) SearchDocuments(ctx context.Context, projectID string, folderID *string, query string, limit int) ([]model.DocumentMatch, error) {
	query = strings.TrimSpace(query)
	if query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxSearchQuery {
		return nil, failure(model.ErrValidation, "enter a search query of 1 to %d characters", maxSearchQuery)
	}
	if limit < 0 || limit > MaxSearchLimit {
		return nil, failure(model.ErrValidation, "search limit must be 1 to %d", MaxSearchLimit)
	}
	if limit == 0 {
		limit = DefaultSearchLimit
	}
	// The index holds the folded title and body, so the folded query is a
	// plain substring of what is indexed. Three or more characters use the
	// trigram index; shorter queries scan the folded text, which trigrams
	// cannot serve. Either way only matching rows reach Go.
	needle := foldCase(query)
	filter, argument := "documents_fts MATCH ?1", `"`+strings.ReplaceAll(needle, `"`, `""`)+`"`
	if utf8.RuneCountInString(needle) < 3 || strings.ContainsRune(needle, 0) {
		filter, argument = "(instr(f.title, ?1) > 0 OR instr(f.body, ?1) > 0)", needle
	}
	rows, err := s.reader().QueryContext(ctx, `WITH matched AS (
		SELECT d.rowid AS doc_rowid, d.id, d.project_id, d.folder_id, d.kind, d.title, d.version, d.updated_at,
			(instr(f.title, ?4) > 0) AS title_hit
		FROM documents_fts f
		JOIN documents d ON d.rowid = f.rowid AND d.id = f.id
		JOIN projects p ON p.id = d.project_id
		WHERE `+filter+`
			AND (?2 = '' OR d.project_id = ?2)
			AND (?3 IS NULL OR d.folder_id = ?3)
			AND `+documentVisibleCondition+`
		ORDER BY title_hit DESC, d.updated_at DESC, d.id
		LIMIT ?5
	)
	SELECT m.id, m.project_id, m.folder_id, m.kind, m.title, m.version, m.updated_at, d.body, f.title, f.body
	FROM matched m
	JOIN documents d ON d.rowid = m.doc_rowid
	JOIN documents_fts f ON f.rowid = m.doc_rowid
	ORDER BY m.title_hit DESC, m.updated_at DESC, m.id`, argument, projectID, folderID, needle, limit)
	if err != nil {
		return nil, classify(err)
	}
	defer rows.Close()
	results := make([]model.DocumentMatch, 0, limit)
	for rows.Next() {
		var match model.DocumentMatch
		var body, foldedTitle, foldedBody string
		if err := rows.Scan(&match.ID, &match.ProjectID, &match.FolderID, &match.Kind, &match.Title, &match.Version,
			&match.UpdatedAt, &body, &foldedTitle, &foldedBody); err != nil {
			return nil, classify(err)
		}
		if !matchDocument(&match, body, foldedTitle, foldedBody, needle) {
			continue
		}
		results = append(results, match)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err)
	}
	return results, nil
}

// searchColumns selects only what a match needs, and the folded text from
// the index so it is not folded again. The join on both rowid and id drops an
// index row that no longer belongs to its document.
const searchColumns = `SELECT d.id, d.project_id, d.folder_id, d.kind, d.title, d.version, d.updated_at, d.body, f.title, f.body
	FROM documents_fts f JOIN documents x ON x.rowid = f.rowid AND x.id = f.id
	JOIN visible_documents d ON d.id = x.id WHERE `

// matchDocument confirms the match in the folded text and fills in the
// counts and the snippet.
func matchDocument(match *model.DocumentMatch, body, foldedTitle, foldedBody, needle string) bool {
	match.TitleMatch = strings.Contains(foldedTitle, needle)
	first := strings.Index(foldedBody, needle)
	match.BodyMatch = first >= 0
	if !match.TitleMatch && !match.BodyMatch {
		return false
	}
	match.Matches = strings.Count(foldedTitle, needle) + strings.Count(foldedBody, needle)
	snippetSource := body
	if match.Kind == model.DocumentDesign {
		snippetSource = design.ExtractSearchText(body)
		if match.BodyMatch {
			match.LayerID = design.MatchLayerID(body, needle)
		}
	}
	if match.Kind == model.DocumentCanvas {
		snippetSource = canvas.ExtractSearchText(body)
		if match.BodyMatch {
			match.ObjectID = canvas.MatchObjectID(body, needle)
		}
	}
	match.Snippet = snippet(snippetSource, foldedBody, first, len(needle))
	return true
}

// snippet returns about snippetRunes runes of original text around the match.
// folded must be foldCase(text); offsets map back by rune count, which folding
// preserves for the scripts Edzet writes. Only the window is copied.
func snippet(text, folded string, at, size int) string {
	total := utf8.RuneCountInString(text)
	start, end := 0, min(total, snippetRunes)
	if at >= 0 && utf8.RuneCountInString(folded) == total {
		hit := utf8.RuneCountInString(folded[:at])
		width := utf8.RuneCountInString(folded[at : at+size])
		start = max(0, hit-snippetRunes/3)
		end = min(total, max(start+snippetRunes, hit+width))
	}
	from := runeOffset(text, 0, start)
	to := runeOffset(text, from, end-start)
	out := strings.Join(strings.FieldsFunc(text[from:to], unicode.IsSpace), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < total {
		out += "…"
	}
	return out
}

// runeOffset returns the byte offset count runes after byte offset from.
func runeOffset(text string, from, count int) int {
	for ; count > 0 && from < len(text); count-- {
		_, width := utf8.DecodeRuneInString(text[from:])
		from += width
	}
	return from
}
