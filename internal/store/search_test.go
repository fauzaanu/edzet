package store

import (
	"strings"
	"testing"

	"fusedocs/internal/model"
)

func TestSearchDocumentsTitleBodyFolderAndLimits(t *testing.T) {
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
