package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"edzet/internal/canvas"
	"edzet/internal/model"
)

func TestSearchDocumentsTitleBodyFolderAndLimits(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	p := createProject(t, s, "Search")
	other := createProject(t, s, "Other")
	folder, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(projectID string, folderID *string, title, body string) model.Document {
		t.Helper()
		doc, err := s.CreateDocument(ctx, model.Document{ProjectID: projectID, FolderID: folderID, Kind: model.DocumentNote, Title: title, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	long := strings.Repeat("filler words ", 40) + "The Lighthouse keeper waited." + strings.Repeat(" more filler", 40)
	bodyHit := create(p.ID, &folder.ID, "Harbour notes", long)
	titleHit := create(p.ID, nil, "Lighthouse plan", "No match in this body.")
	thaana := create(p.ID, nil, "ދިވެހި", "މި ލިޔުމުގައި ރާއްޖެ ހިމެނޭ")
	create(other.ID, nil, "Lighthouse elsewhere", "")
	deleted := create(p.ID, nil, "Lighthouse deleted", "")
	if err := s.DeleteDocument(ctx, deleted.ID, deleted.Version); err != nil {
		t.Fatal(err)
	}

	results, err := s.SearchDocuments(ctx, p.ID, nil, "  lighthouse ", 0)
	if err != nil || len(results) != 2 {
		t.Fatalf("results = %+v, err = %v", results, err)
	}
	if results[0].ID != titleHit.ID || !results[0].TitleMatch || results[1].ID != bodyHit.ID || results[1].TitleMatch || !results[1].BodyMatch {
		t.Fatalf("title matches must come first: %+v", results)
	}
	if !strings.Contains(results[1].Snippet, "Lighthouse keeper") || !strings.HasPrefix(results[1].Snippet, "…") || len([]rune(results[1].Snippet)) > 170 {
		t.Fatalf("snippet = %q", results[1].Snippet)
	}
	inFolder, err := s.SearchDocuments(ctx, p.ID, &folder.ID, "LIGHTHOUSE", 10)
	if err != nil || len(inFolder) != 1 || inFolder[0].ID != bodyHit.ID {
		t.Fatalf("folder results = %+v, err = %v", inFolder, err)
	}
	all, err := s.SearchDocuments(ctx, "", nil, "lighthouse", 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all projects = %+v, err = %v", all, err)
	}
	limited, err := s.SearchDocuments(ctx, "", nil, "lighthouse", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited = %+v, err = %v", limited, err)
	}
	dhivehi, err := s.SearchDocuments(ctx, p.ID, nil, "ރާއްޖެ", 0)
	if err != nil || len(dhivehi) != 1 || dhivehi[0].ID != thaana.ID || !strings.Contains(dhivehi[0].Snippet, "ރާއްޖެ") {
		t.Fatalf("thaana results = %+v, err = %v", dhivehi, err)
	}
	accented := create(p.ID, nil, "ÉCOLE", "")
	folded, err := s.SearchDocuments(ctx, p.ID, nil, "école", 0)
	if err != nil || len(folded) != 1 || folded[0].ID != accented.ID {
		t.Fatalf("unicode case folding = %+v, err = %v", folded, err)
	}
	none, err := s.SearchDocuments(ctx, p.ID, nil, "50%_", 0)
	if err != nil || len(none) != 0 {
		t.Fatalf("wildcards must be literal: %+v, %v", none, err)
	}
	for _, bad := range []struct {
		query string
		limit int
	}{{"", 0}, {"   ", 0}, {"x", -1}, {"x", MaxSearchLimit + 1}, {strings.Repeat("x", 201), 0}} {
		if _, err := s.SearchDocuments(ctx, p.ID, nil, bad.query, bad.limit); err == nil {
			t.Fatalf("query %q limit %d should fail", bad.query, bad.limit)
		} else {
			wantError(t, model.ErrValidation, err)
		}
	}
}

func searchIDs(t *testing.T, s *Store, project, query string) []string {
	t.Helper()
	results, err := s.SearchDocuments(t.Context(), project, nil, query, 0)
	if err != nil {
		t.Fatalf("search %q: %v", query, err)
	}
	ids := make([]string, len(results))
	for i, result := range results {
		ids[i] = result.ID
	}
	return ids
}

func TestSearchIndexFollowsEveryDocumentWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	ctx := t.Context()
	p := createProject(t, s, "Index")
	found := func(query string, want ...string) {
		t.Helper()
		got := searchIDs(t, s, p.ID, query)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("search %q = %v, want %v", query, got, want)
		}
	}
	english, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Harbour Report", Body: "The Lighthouse keeper waited."})
	if err != nil {
		t.Fatal(err)
	}
	dhivehi, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "ދިވެހި ލިޔުން", Body: "މި ލިޔުމުގައި ރާއްޖޭގެ ވާހަކަ ހިމެނޭ"})
	if err != nil {
		t.Fatal(err)
	}
	// Create, for left-to-right and right-to-left text, in any letter case.
	found("lighthouse", english.ID)
	found("LIGHTHOUSE KEEPER", english.ID)
	found("harbour rep", english.ID)
	found("ރާއްޖޭގެ", dhivehi.ID)
	found("ދިވެހި ލި", dhivehi.ID)
	found("no such text")

	// Update replaces what is indexed.
	english.Body = "The Beacon keeper waited."
	if english, err = s.UpdateDocument(ctx, english, english.Version); err != nil {
		t.Fatal(err)
	}
	found("lighthouse")
	found("beacon", english.ID)
	dhivehi.Title = "އާ ނަން"
	if dhivehi, err = s.UpdateDocument(ctx, dhivehi, dhivehi.Version); err != nil {
		t.Fatal(err)
	}
	found("ދިވެހި ލި")
	found("އާ ނަން", dhivehi.ID)

	// A soft-deleted document is not found, and is found again once restored.
	if err := s.DeleteDocument(ctx, english.ID, english.Version); err != nil {
		t.Fatal(err)
	}
	found("beacon")
	err = s.Atomic(ctx, func(tx *Store) error {
		_, err := tx.ImportVaultDocument(ctx, model.Document{Record: model.Record{ID: english.ID, Version: 1}, ProjectID: p.ID,
			Kind: model.DocumentNote, Title: "Harbour Report", Body: "The Beacon keeper came back."}, "", nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	found("beacon keeper came", english.ID)

	// A document imported from a vault file is indexed.
	var imported model.Document
	err = s.Atomic(ctx, func(tx *Store) error {
		imported, err = tx.ImportVaultDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote,
			Title: "From disk", Body: "ފައިލުން އައި ލިޔުން with Mixed Script"}, "", nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	found("ފައިލުން އައި", imported.ID)
	found("mixed script", imported.ID)

	// Queries too short for trigrams, and query syntax, match literally.
	found("be", english.ID)
	found("ލި", imported.ID, dhivehi.ID)
	short, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: `He said "go" AND left*`, Body: "a-b OR c NEAR(d) col:x"})
	if err != nil {
		t.Fatal(err)
	}
	found(`said "go" and`, short.ID)
	found("left*", short.ID)
	found("a-b or c", short.ID)
	found("near(d) col:x", short.ID)
	found(`"`, short.ID)
	found("xyz* OR beacon")

	// The index holds exactly one row per document, under its rowid and id.
	var documents, indexed int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM documents), (SELECT count(*) FROM documents_fts f
		JOIN documents d ON d.rowid = f.rowid AND d.id = f.id AND f.title = edzet_fold(d.title) AND f.body = edzet_fold(d.body))`).Scan(&documents, &indexed); err != nil || documents != 4 || indexed != 4 {
		t.Fatalf("index holds %d of %d documents: %v", indexed, documents, err)
	}

	// A workspace from before the index is indexed when it is opened, and
	// an index that no longer lines up with its documents is rebuilt.
	if _, err := s.db.ExecContext(ctx, `DROP TRIGGER documents_fts_insert; DROP TRIGGER documents_fts_update;
		DROP TRIGGER documents_fts_delete; DROP TABLE documents_fts; PRAGMA user_version = 8`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s = openTestStore(t, dir)
	found("beacon keeper came", english.ID)
	found("އާ ނަން", dhivehi.ID)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM documents_fts WHERE id = ?", english.ID); err != nil {
		t.Fatal(err)
	}
	found("beacon keeper came")
	_ = s.Close()
	s = openTestStore(t, dir)
	found("beacon keeper came", english.ID)
}

func TestSearchUsesTheFullTextIndex(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	plan := func(filter string) string {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+visibleDocuments+searchColumns+filter+`
			AND (?2 = '' OR d.project_id = ?2) AND (?3 IS NULL OR d.folder_id = ?3) ORDER BY d.updated_at DESC, d.id`, `"lighthouse"`, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var steps []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			steps = append(steps, detail)
		}
		return strings.Join(steps, "\n")
	}
	// The search starts from the full-text index and reaches each matching
	// document through an index, never by scanning the documents table.
	indexed := plan("documents_fts MATCH ?")
	if !strings.HasPrefix(indexed, "SCAN f VIRTUAL TABLE INDEX") {
		t.Fatalf("a 3+ character search does not start from the full-text index:\n%s", indexed)
	}
	for _, alias := range []string{"d", "x"} {
		if !strings.Contains(indexed, "SEARCH "+alias+" USING ") || strings.Contains(indexed, "SCAN "+alias+"\n") || strings.HasSuffix(indexed, "SCAN "+alias) {
			t.Fatalf("a 3+ character search scans the documents table:\n%s", indexed)
		}
	}
}

func TestSnippetCopiesOnlyItsWindow(t *testing.T) {
	text := strings.Repeat("ދިވެހި ", 400) + "The Needle is here" + strings.Repeat(" ލިޔުން", 400)
	folded := foldCase(text)
	at := strings.Index(folded, "needle")
	got := snippet(text, folded, at, len("needle"))
	if !strings.Contains(got, "Needle is here") || !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") || len([]rune(got)) > snippetRunes+2 {
		t.Fatalf("snippet = %q", got)
	}
	if got := snippet("Short text", "short text", 0, 5); got != "Short text" {
		t.Fatalf("short snippet = %q", got)
	}
	if got := snippet("", "", -1, 3); got != "" {
		t.Fatalf("empty snippet = %q", got)
	}
	// A title-only match shows the start of the body.
	long := strings.Repeat("word ", 100)
	if got := snippet(long, long, -1, 4); !strings.HasPrefix(got, "word word") || !strings.HasSuffix(got, "…") || len([]rune(got)) > snippetRunes+1 {
		t.Fatalf("leading snippet = %q", got)
	}
	if allocs := testing.AllocsPerRun(20, func() { snippet(text, folded, at, len("needle")) }); allocs > 8 {
		t.Fatalf("snippet allocated %v times for one window", allocs)
	}
}

func BenchmarkSearchDocuments(b *testing.B) {
	s, err := Open(b.Context(), b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	ctx := b.Context()
	p, err := s.CreateProject(ctx, model.Project{Name: "Bench"})
	if err != nil {
		b.Fatal(err)
	}
	filler := strings.Repeat("Ordinary writing fills this paragraph of the document. ދިވެހި ލިޔުން މިތާ ހުރޭ. ", 60)
	err = s.Atomic(ctx, func(tx *Store) error {
		for i := range 1000 {
			body := filler
			if i%100 == 7 {
				body += "The lighthouse keeper waited."
			}
			if i%100 == 8 {
				body += "ރާއްޖޭގެ ތާރީޚު"
			}
			if _, err := tx.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: fmt.Sprintf("Document %d", i), Body: body}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	for name, query := range map[string]string{"english": "lighthouse keeper", "thaana": "ރާއްޖޭގެ ތާރީޚު", "missing": "zebra crossing"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				results, err := s.SearchDocuments(ctx, p.ID, nil, query, 0)
				if err != nil || (len(results) != 10) == (name != "missing") {
					b.Fatalf("search %q = %d results, %v", query, len(results), err)
				}
			}
		})
	}
}

func TestSearchCanvasExcludesGeometryAndIndexesVisibleText(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	p := createProject(t, s, "CanvasSearch")

	scene := canvas.NewScene()
	scene.Objects = []canvas.Object{
		{ID: "secret_obj_token_987", Type: canvas.TypeNote, X: 44444, Y: 55555, Width: 200, Height: 100, Text: "Atoll Coral Reef Plan"},
		{ID: "frame_1", Type: canvas.TypeFrame, X: 0, Y: 0, Width: 600, Height: 400, Title: "ދިވެހި ބޯޑު"},
		{ID: "card_url", Type: canvas.TypeCard, CardKind: canvas.CardURL, URL: "https://opaque-url-token.example/path", Title: "Marine Report"},
	}
	body, err := canvas.Serialize(scene)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID,
		Kind:      model.DocumentCanvas,
		Title:     "Field Board",
		Body:      body,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Visible English & Dhivehi text match and produce clean text snippets (not raw JSON).
	hits, err := s.SearchDocuments(ctx, p.ID, nil, "Coral Reef", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != doc.ID {
		t.Fatalf("coral reef hits = %+v, err = %v", hits, err)
	}
	if strings.Contains(hits[0].Snippet, "edzet-canvas") || strings.Contains(hits[0].Snippet, "44444") {
		t.Fatalf("canvas snippet leaked raw JSON: %q", hits[0].Snippet)
	}
	if !strings.Contains(hits[0].Snippet, "Atoll Coral Reef Plan") {
		t.Fatalf("canvas snippet missing visible text: %q", hits[0].Snippet)
	}
	dvHits, err := s.SearchDocuments(ctx, p.ID, nil, "ދިވެހި ބޯޑު", 10)
	if err != nil || len(dvHits) != 1 || dvHits[0].ID != doc.ID {
		t.Fatalf("dhivehi canvas hits = %+v, err = %v", dvHits, err)
	}

	// Geometry, IDs, URLs, and JSON syntax must NOT match.
	for _, hidden := range []string{"secret_obj_token_987", "44444", "55555", "opaque-url-token", "edzet-canvas"} {
		noHits, err := s.SearchDocuments(ctx, p.ID, nil, hidden, 10)
		if err != nil || len(noHits) != 0 {
			t.Fatalf("query %q unexpectedly matched canvas: %+v, err = %v", hidden, noHits, err)
		}
	}
}
