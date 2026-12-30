package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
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

// extractSearchBodyText returns the human-searchable text for a document body.
// Prose/Markdown documents keep their body intact; structured document types
// extract only human-visible text so raw JSON/YAML syntax, keys, coordinates,
// styles, formulas, and base64 blobs do not bloat the FTS5 trigram index.
// Must remain strictly deterministic because edzet_search_body is registered
// as a deterministic SQLite scalar function.
func extractSearchBodyText(kind, body string) string {
	switch model.DocumentKind(kind) {
	case model.DocumentDesign:
		return design.ExtractSearchText(body)
	case model.DocumentCanvas:
		return canvas.ExtractSearchText(body)
	case model.DocumentSpreadsheet:
		return extractSpreadsheetSearchText(body)
	case model.DocumentPresentation:
		return extractPresentationSearchText(body)
	case model.DocumentBrowser:
		return extractBrowserSearchText(body)
	case "", model.DocumentNote, model.DocumentLetter, model.DocumentStory,
		model.DocumentEssay, model.DocumentArticle, model.DocumentKindCustom:
		return body
	default:
		return extractStructuredOrProseSearchText(body)
	}
}

func searchBodyText(kind, body string) string {
	return foldCase(extractSearchBodyText(kind, body))
}

func isBase64DataURI(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "data:") && strings.Contains(lower, ";base64,")
}

func isSpreadsheetLiteralScalar(s string) bool {
	if strings.EqualFold(s, "true") || strings.EqualFold(s, "false") {
		return true
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func unescapeSpreadsheetCell(value string) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	var out strings.Builder
	out.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 == len(value) {
			out.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		default:
			out.WriteByte(value[i])
		}
	}
	return out.String()
}

func extractSpreadsheetSearchText(body string) string {
	meta, cellBody := spreadsheets.SplitStored(body)
	var parts []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || isBase64DataURI(s) {
			return
		}
		parts = append(parts, s)
	}
	seenSheets := make(map[string]bool, len(meta.Sheets))
	for _, sheet := range meta.Sheets {
		if name := strings.TrimSpace(sheet.Name); name != "" {
			add(name)
			seenSheets[name] = true
		}
		for _, ch := range sheet.Charts {
			add(ch.Title)
			add(ch.Description)
		}
		for _, db := range sheet.Dashboards {
			add(db.Title)
			add(db.Description)
		}
		for _, st := range sheet.Stories {
			add(st.Title)
			add(st.Description)
		}
	}
	rest := cellBody
	for {
		var line string
		var more bool
		line, rest, more = strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		if name, ok := strings.CutPrefix(line, "## "); ok {
			name = strings.TrimSpace(name)
			if name != "" && !seenSheets[name] {
				add(name)
				seenSheets[name] = true
			}
		} else if _, rawVal, ok := strings.Cut(line, "\t"); ok {
			val := strings.TrimSpace(unescapeSpreadsheetCell(rawVal))
			val = strings.TrimPrefix(val, "'")
			val = strings.TrimSpace(val)
			if val != "" && !strings.HasPrefix(val, "=") && !isSpreadsheetLiteralScalar(val) {
				add(val)
			}
		}
		if !more {
			break
		}
	}
	return strings.Join(parts, "\n")
}

var presentationSlotSkipKeys = map[string]bool{
	"align": true, "background": true, "color": true, "data": true,
	"fit": true, "focus": true, "frame": true, "h": true, "headers": true,
	"icon": true, "id": true, "image": true, "layout": true, "opacity": true,
	"radius": true, "range": true, "role": true, "series": true, "shadow": true,
	"sourceSheet": true, "src": true, "style": true, "type": true,
	"values": true, "variant": true, "w": true, "x": true, "y": true,
}

func extractPresentationSlotValue(key string, v any, add func(string)) {
	if presentationSlotSkipKeys[key] {
		return
	}
	switch val := v.(type) {
	case string:
		if strings.HasPrefix(strings.TrimSpace(val), "assets/") {
			return
		}
		add(val)
	case []any:
		for _, item := range val {
			extractPresentationSlotValue("", item, add)
		}
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			extractPresentationSlotValue(k, val[k], add)
		}
	}
}

func stripHTMLComments(s string) string {
	var out strings.Builder
	rest := s
	for {
		idx := strings.Index(rest, "<!--")
		if idx < 0 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:idx])
		end := strings.Index(rest[idx+4:], "-->")
		if end < 0 {
			break
		}
		rest = rest[idx+4+end+3:]
	}
	return strings.TrimSpace(out.String())
}

func extractPresentationSearchText(body string) string {
	var parts []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || isBase64DataURI(s) {
			return
		}
		parts = append(parts, s)
	}
	deck, err := presentations.Parse(body)
	if err != nil {
		cleaned := stripHTMLComments(body)
		if cleaned != "" && !isBase64DataURI(cleaned) {
			return cleaned
		}
		return ""
	}
	for _, sec := range deck.Settings.Sections {
		add(sec.Title)
	}
	for _, slide := range deck.Slides {
		if len(slide.Slots) > 0 {
			keys := make([]string, 0, len(slide.Slots))
			for k := range slide.Slots {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				extractPresentationSlotValue(k, slide.Slots[k], add)
			}
		}
		for _, el := range slide.Elements {
			add(el.Text)
			add(el.Alt)
			for _, row := range el.Table {
				for _, cell := range row {
					add(cell)
				}
			}
			if el.Chart != nil {
				add(el.Chart.Title)
				for _, label := range el.Chart.Labels {
					add(label)
				}
				for _, series := range el.Chart.Series {
					add(series.Name)
				}
			}
		}
		add(slide.Notes)
	}
	return strings.Join(parts, "\n")
}

func extractBrowserSearchText(body string) string {
	doc, err := trail.Parse(body)
	if err != nil {
		return ""
	}
	var parts []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || isBase64DataURI(s) {
			return
		}
		parts = append(parts, s)
	}
	var walkChildren func([]*trail.TrailNode)
	walkChildren = func(nodes []*trail.TrailNode) {
		for _, n := range nodes {
			if n == nil {
				continue
			}
			add(n.Title)
			add(n.URL)
			walkChildren(n.Children)
		}
	}
	for i := range doc.Nodes {
		n := &doc.Nodes[i]
		add(n.Title)
		add(n.URL)
		walkChildren(n.Children)
	}
	for _, ann := range doc.Annotations {
		add(ann.ElementLabel)
		add(ann.Quote)
		add(ann.Body)
	}
	return strings.Join(parts, "\n")
}

var structuredProseKeys = map[string]bool{
	"author": true, "body": true, "caption": true, "contact": true,
	"content": true, "cta": true, "description": true, "excerpt": true,
	"heading": true, "label": true, "name": true, "note": true,
	"notes": true, "quote": true, "statement": true, "subtitle": true,
	"summary": true, "takeaway": true, "text": true, "title": true,
	"url": true,
}

func walkStructuredJSON(v any, allowString bool, add func(string)) {
	switch val := v.(type) {
	case string:
		if allowString {
			add(val)
		}
	case []any:
		for _, item := range val {
			walkStructuredJSON(item, allowString, add)
		}
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			walkStructuredJSON(val[k], structuredProseKeys[strings.ToLower(k)], add)
		}
	}
}

func extractStructuredOrProseSearchText(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	if (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid([]byte(trimmed)) {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			var parts []string
			add := func(s string) {
				s = strings.TrimSpace(s)
				if s == "" || isBase64DataURI(s) {
					return
				}
				parts = append(parts, s)
			}
			walkStructuredJSON(parsed, false, add)
			return strings.Join(parts, "\n")
		}
	}
	return body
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
