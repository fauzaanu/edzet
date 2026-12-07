package store

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"fusedocs/internal/model"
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
	// SQLite's lower() folds ASCII only, so it narrows the rows and Go applies
	// full Unicode case folding to confirm each match and build the snippet.
	needle := strings.ToLower(query)
	folds := strings.ContainsFunc(query, func(r rune) bool { return r > unicode.MaxASCII && unicode.SimpleFold(r) != r })
	rows, err := list(ctx, s.reader(), scanDocument, visibleDocuments+"SELECT "+documentColumns+` FROM visible_documents
		WHERE (? = '' OR project_id = ?) AND (? IS NULL OR folder_id = ?)
		AND (instr(lower(title), lower(?)) > 0 OR instr(lower(body), lower(?)) > 0 OR ?)
		ORDER BY updated_at DESC, id`, projectID, projectID, folderID, folderID, query, query, folds)
	if err != nil {
		return nil, err
	}
	titled := make([]model.DocumentMatch, 0, limit)
	bodied := make([]model.DocumentMatch, 0, limit)
	for _, row := range rows {
		match, ok := matchDocument(row, needle)
		if !ok {
			continue
		}
		if match.TitleMatch {
			titled = append(titled, match)
		} else {
			bodied = append(bodied, match)
		}
		if len(titled) >= limit {
			break
		}
	}
	results := append(titled, bodied...)
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func matchDocument(d model.Document, needle string) (model.DocumentMatch, bool) {
	title := strings.ToLower(d.Title)
	body := strings.ToLower(d.Body)
	match := model.DocumentMatch{ID: d.ID, ProjectID: d.ProjectID, FolderID: d.FolderID, Kind: d.Kind,
		Title: d.Title, Version: d.Version, UpdatedAt: d.UpdatedAt,
		TitleMatch: strings.Contains(title, needle), Matches: strings.Count(title, needle) + strings.Count(body, needle)}
	first := strings.Index(body, needle)
	match.BodyMatch = first >= 0
	if !match.TitleMatch && !match.BodyMatch {
		return match, false
	}
	match.Snippet = snippet(d.Body, body, first, len(needle))
	return match, true
}

// snippet returns about snippetRunes runes of original text around the match.
// lowered must be strings.ToLower(text); offsets map back by rune count, which
// ToLower preserves for the scripts Fusedocs writes.
func snippet(text, lowered string, at, size int) string {
	runes := []rune(text)
	start, end := 0, min(len(runes), snippetRunes)
	if at >= 0 && utf8.RuneCountInString(lowered) == len(runes) {
		hit := utf8.RuneCountInString(lowered[:at])
		width := utf8.RuneCountInString(lowered[at : at+size])
		start = max(0, hit-snippetRunes/3)
		end = min(len(runes), max(start+snippetRunes, hit+width))
	}
	out := strings.Join(strings.FieldsFunc(string(runes[start:end]), unicode.IsSpace), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
