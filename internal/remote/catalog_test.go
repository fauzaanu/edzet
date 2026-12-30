package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

func TestCatalogKindsAndSource(t *testing.T) {
	t.Parallel()
	for _, k := range []model.DocumentKind{"note", "letter", "story", "essay", "article", "custom", "field_log-2"} {
		if !markdownKind(k) || pluginKind(k) != (k == "field_log-2") {
			t.Errorf("incorrect classification for %q", k)
		}
		private := "private"
		d := model.Document{Record: model.Record{Version: 7}, Kind: k, Body: "# Reef\n[Report](https://private.example/a)\n<!-- private -->\n[^1]: Footnote", HTMLCSS: &private, Layout: map[string]any{"dialect": 2, "plugin": private, "comments": map[string]any{"a": map[string]any{"text": private}}}}
		data := markdownSource(d)
		var got struct {
			OK           bool
			Version      int
			Body, Layout string
		}
		if json.Unmarshal(data, &got) != nil || !got.OK || got.Version != 7 || !strings.Contains(got.Body, "# Reef\n[Report]") || !strings.Contains(got.Body, "Footnote") || !strings.Contains(got.Layout, `"dialect":2`) || strings.Contains(string(data), private) {
			t.Errorf("source %s: %s", k, data)
		}
	}
	for _, k := range []model.DocumentKind{"browser", "presentation", "spreadsheet", "plugin:workspace", "", "BROWSER", "../note"} {
		if markdownKind(k) || pluginKind(k) || string(markdownSource(model.Document{Kind: k, Body: "private"})) != string(failure("denied")) {
			t.Errorf("accepted %q", k)
		}
	}
	if string(markdownSource(model.Document{Kind: "note", Body: strings.Repeat("x", 1<<20+1)})) != string(failure("too_large")) {
		t.Error("accepted oversized source")
	}
}

func TestCatalogSearch(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	ctx := t.Context()
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	doc := func(id string, k model.DocumentKind, title, body string) model.Document {
		return model.Document{Record: model.Record{ID: id}, ProjectID: f.Workspace.ID, Kind: k, Title: title, Body: body}
	}
	foreign := doc("outside", "note", "reef", "reef")
	foreign.ProjectID = "outside"
	deleted := doc("deleted", "note", "reef", "reef")
	when := "today"
	deleted.DeletedAt = &when
	deck, err := presentations.Parse("# Reef survey")
	if err != nil {
		t.Fatal(err)
	}
	deck.Slides[0].Notes = "private"
	wb := spreadsheets.NewWorkbook("Trips", false)
	wb.Sheets[0].Cells = map[string]string{"A1": "Reef", "B1": "=private()"}
	stored, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	docs := []model.Document{
		foreign, deleted, doc("invalid", "bad/kind", "reef", ""),
		doc("web", "browser", "Reef research", "private"),
		doc("trail", "browser", "Research", "reef"),
		doc("plugin", "field_log", "", strings.Repeat("ހ", 220)+" **Reef** ދިވެހި [report](https://private.example) <!--private--> https://private.example/reef"),
		doc("links", "note", "https://private.example/reef", "[report](https://private.example/reef)"),
		doc("deck", "presentation", "", presentations.Serialize(deck)),
		doc("sheet", "spreadsheet", "", stored),
	}
	ap := activeProject{path: f.Path, project: f.Workspace}
	find := func(q string) map[string]string {
		t.Helper()
		var out struct {
			OK       bool
			Snippets map[string]string
		}
		data := s.searchFiles(ctx, ap, docs, q)
		if json.Unmarshal(data, &out) != nil || !out.OK || out.Snippets == nil || strings.Contains(string(data), "private") {
			t.Fatalf("unexpected search result %s", data)
		}
		return out.Snippets
	}
	got := find("  rEeF ")
	if len(got) != 4 || got["web"] != "Reef research" || got["sheet"] != "Reef" || got["deck"] != "Reef survey" || !strings.Contains(got["plugin"], "Reef") || utf8.RuneCountInString(got["plugin"]) > 160 {
		t.Fatalf("unexpected matches %v", got)
	}
	if len(find("private")) != 0 || len(find("ދިވެހި")) != 1 {
		t.Error("hidden data or missing Thaana match")
	}
	for _, q := range []string{" ", strings.Repeat("ހ", 201)} {
		if string(s.searchFiles(ctx, ap, docs, q)) != string(failure("invalid")) {
			t.Error("invalid query accepted")
		}
	}
	openFolder(t, w)
	if string(s.searchFiles(ctx, ap, docs, "reef")) != string(failure("denied")) {
		t.Error("stale project authorized")
	}
}

func TestCatalogStyleProjection(t *testing.T) {
	t.Parallel()
	d := model.Document{Kind: model.DocumentNote, Layout: map[string]any{
		"dialect": 2,
		"styles": map[string]any{
			"Field":   map[string]any{"type": "character", "weight": 600, "plugin": "private"},
			"Caption": map[string]any{"basedOn": "Field"},
		},
	}}
	var response struct{ Layout string }
	if err := json.Unmarshal(markdownSource(d), &response); err != nil {
		t.Fatal(err)
	}
	var settings struct{ Styles map[string]map[string]any }
	if err := json.Unmarshal([]byte(response.Layout), &settings); err != nil || settings.Styles["Field"]["weight"] != float64(600) || settings.Styles["Caption"]["basedOn"] != "Field" || strings.Contains(response.Layout, "private") {
		t.Fatalf("style projection %q", response.Layout)
	}
}
