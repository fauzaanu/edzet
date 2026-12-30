package vault_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/vault"
)

func TestFileLayoutKeepsUnknownKeys(t *testing.T) {
	t.Parallel()
	input := "---\nedzet: 1\ntitle: Notes\nkeep: {a: 1}\n# about the layout\nedzet_layout:\n  dialect: 2\n  page: {size: A4}\n  future: [x, 2]\n---\n\nBody\n"
	file := require[vault.File](t)(vault.Parse("Notes.edzet", []byte(input)))
	got := string(file.Layout())
	if got != `{"dialect":2,"future":["x",2],"page":{"size":"A4"}}` {
		t.Fatalf("layout = %s", got)
	}
	// Saving the same layout leaves the YAML exactly as written.
	check(t, file.SetLayout(json.RawMessage(` {"page":{"size":"A4"},"future":["x",2],"dialect":2}`)))
	same := string(require[[]byte](t)(file.Bytes()))
	if !strings.Contains(same, "page: {size: A4}") || !strings.Contains(same, "# about the layout") {
		t.Fatalf("unchanged layout was rewritten:\n%s", same)
	}
	check(t, file.SetLayout(json.RawMessage(`{"dialect":2,"page":{"size":"Letter"},"future":["x",2]}`)))
	changed := require[vault.File](t)(vault.Parse("Notes.edzet", require[[]byte](t)(file.Bytes())))
	if string(changed.Layout()) != `{"dialect":2,"future":["x",2],"page":{"size":"Letter"}}` || changed.String("keep") != "" && !changed.Has("keep") {
		t.Fatalf("layout after change = %s", changed.Layout())
	}
	out := string(require[[]byte](t)(changed.Bytes()))
	if !strings.Contains(out, "keep:") || !strings.Contains(out, "title: Notes") {
		t.Fatalf("unknown keys lost:\n%s", out)
	}
	check(t, changed.SetLayout(nil))
	if changed.Has(vault.LayoutKey) || !changed.Has("keep") {
		t.Fatal("nil layout must remove only edzet_layout")
	}
	if err := changed.SetLayout(json.RawMessage(`[1]`)); err == nil {
		t.Fatal("a non-object layout was accepted")
	}
	// A value that is not a layout object is reported as none and kept.
	odd := require[vault.File](t)(vault.Parse("Odd.edzet", []byte("---\nedzet_layout: plain\n---\n\nx")))
	check(t, odd.SetLayout(nil))
	if odd.Layout() != nil || odd.String(vault.LayoutKey) != "plain" {
		t.Fatal("an unreadable edzet_layout must stay untouched")
	}
}

// Files of every format that the app reads but does not change keep every
// byte, and documents saved through the app keep their unknown keys.
func TestLayoutRoundTripThroughWorkspace(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx := t.Context()
	files := map[string]string{
		"Old.dives":  "---\ndives: 1\ntitle: Old\nextra: [1, 2]\n---\n\nOld body {.x}\n",
		"Mid.fuse":   "---\nfuse: 1\ntitle: Mid\n---\n\nMid body\n",
		"Laid.edzet": "---\nedzet: 1\ntitle: Laid\nfoo: bar\nedzet_layout:\n  dialect: 2\n  styles:\n    Lead: {basedOn: Normal, size: 14pt}\n  later: {kept: true}\n---\n\nLead text\n{.Lead}\n",
	}
	for name, body := range files {
		check(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	for name, body := range files {
		if got := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, name)))); got != body {
			t.Errorf("refresh rewrote %s: %q", name, got)
		}
	}
	docs := require[[]model.Document](t)(w.ListProjectDocuments(ctx, opened.Workspace.ID))
	byTitle := map[string]model.Document{}
	for _, doc := range docs {
		byTitle[doc.Title] = doc
	}
	laid := byTitle["Laid"]
	if laid.Layout["dialect"] != float64(2) || laid.Layout["later"] == nil {
		t.Fatalf("indexed layout = %#v", laid.Layout)
	}
	if byTitle["Old"].Layout != nil {
		t.Fatalf("a file without layout got one: %#v", byTitle["Old"].Layout)
	}

	// A layout patch keeps the file's unknown keys and the layout's unknown keys.
	edit := require[app.DocumentEdit](t)(w.UpdateDocumentLayout(ctx, laid.ID, laid.Version,
		map[string]any{"page": map[string]any{"size": "A5"}}))
	if edit.RevisionID != "" {
		t.Fatal("a dialect-2 document must not be snapshotted for an upgrade")
	}
	raw := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, "Laid.edzet"))))
	file := require[vault.File](t)(vault.Parse("Laid.edzet", []byte(raw)))
	if file.String("foo") != "bar" || !strings.Contains(string(file.Layout()), `"later":{"kept":true}`) ||
		!strings.Contains(string(file.Layout()), `"size":"A5"`) {
		t.Fatalf("saved file:\n%s", raw)
	}
	if _, err := w.UpdateDocumentLayout(ctx, laid.ID, laid.Version, map[string]any{"page": map[string]any{"size": "A4"}}); err == nil {
		t.Fatal("a stale version was accepted")
	}
	if _, err := w.UpdateDocumentLayout(ctx, laid.ID, edit.Document.Version, map[string]any{"page": map[string]any{"size": "B9000"}}); err == nil {
		t.Fatal("an invalid page size was accepted")
	}

	// Block edits on a dialect-1 file upgrade it after saving a revision.
	old := byTitle["Old"]
	blocks := require[app.DocumentBlocks](t)(w.GetDocumentBlocks(ctx, old.ID, 0, 0))
	if !blocks.Upgraded || blocks.Total != 1 || len(blocks.Blocks) != 1 {
		t.Fatalf("blocks = %+v", blocks)
	}
	result := require[app.DocumentEdit](t)(w.EditDocumentBlocks(ctx, old.ID, old.Version, []docmodel.EditOp{
		{Op: "set_attributes", Ref: blocks.Blocks[0].Ref, Attrs: map[string]any{"align": "center"}},
	}))
	if result.RevisionID == "" || result.Document.Layout["dialect"] != float64(2) {
		t.Fatalf("upgrade result = %+v", result)
	}
	revisions := require[[]model.Revision](t)(w.ListRevisions(ctx, old.ID))
	if len(revisions) != 1 || revisions[0].Snapshot.Body != "Old body {.x}\n" || revisions[0].Snapshot.Layout != nil {
		t.Fatalf("revisions = %+v", revisions)
	}
	saved := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, "Old.dives"))))
	if !strings.Contains(saved, "dives: 1") || !strings.Contains(saved, "extra:") || !strings.Contains(saved, "edzet_layout:") ||
		!strings.Contains(saved, `Old body \{.x}`) || !strings.Contains(saved, "{align=center}") {
		t.Fatalf("upgraded file:\n%s", saved)
	}
	if _, err := w.EditDocumentBlocks(ctx, old.ID, result.Document.Version, []docmodel.EditOp{
		{Op: "delete", Ref: blocks.Blocks[0].Ref},
	}); err == nil {
		t.Fatal("a stale ref was accepted")
	}

	report := require[app.DocumentReport](t)(w.GetDocumentReport(ctx, laid.ID))
	if report.Dialect != 2 || report.Version != edit.Document.Version {
		t.Fatalf("report = %+v", report)
	}
}

func TestNewDocumentsUseDialectTwoAndPresets(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx := t.Context()
	plain := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: "Plain", Body: "Text"}))
	if len(plain.Layout) != 1 || plain.Layout["dialect"] != float64(2) {
		t.Fatalf("new layout = %#v", plain.Layout)
	}
	raw := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, "Plain.edzet"))))
	if !strings.Contains(raw, "edzet_layout:\n  dialect: 2\n") {
		t.Fatalf("new file:\n%s", raw)
	}
	letter := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: "Letter",
		Preset: "letter-dv", Layout: map[string]any{"page": map[string]any{"size": "A5"}}}))
	presetLayout, direction, ok := docmodel.Preset("letter-dv")
	if !ok {
		t.Fatal("letter-dv preset missing")
	}
	page, _ := letter.Layout["page"].(map[string]any)
	if letter.Layout["dialect"] != float64(2) || page["size"] != "A5" || letter.Preset != "" {
		t.Fatalf("preset layout = %#v", letter.Layout)
	}
	if direction != "" && string(letter.Direction) != direction {
		t.Fatalf("direction = %s, want %s", letter.Direction, direction)
	}
	var preset map[string]any
	check(t, json.Unmarshal(presetLayout, &preset))
	if styles, ok := preset["styles"]; ok && letter.Layout["styles"] == nil {
		t.Fatalf("preset styles lost: %v", styles)
	}
	if _, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: "Bad", Preset: "nope"}); err == nil {
		t.Fatal("an unknown preset was accepted")
	}
	if _, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: "Bad",
		Layout: map[string]any{"page": map[string]any{"size": 7}}}); err == nil {
		t.Fatal("an invalid layout was accepted")
	}
	deck := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: "Deck", Kind: model.DocumentPresentation}))
	if deck.Layout != nil {
		t.Fatalf("presentation got a layout: %#v", deck.Layout)
	}
	// Duplicates and templates carry the layout.
	copied := require[model.Document](t)(w.DuplicateDocument(ctx, letter.ID))
	if copied.Layout["dialect"] != float64(2) || copied.Layout["page"] == nil {
		t.Fatalf("duplicate layout = %#v", copied.Layout)
	}
}

func TestPortableProfileSnapshot(t *testing.T) {
	t.Parallel()
	file := require[vault.File](t)(vault.Parse("Profile.edzet", []byte("---\nedzet: 1\ntitle: Profile\n---\n\n# Title\n")))
	raw := json.RawMessage(`{"dialect":2,"profile":{"defaults":{},"id":"review","name":"Review","styles":{"Heading1":{"dvFont":"MV Waheed"}}}}`)
	check(t, file.SetLayout(raw))
	reopened := require[vault.File](t)(vault.Parse("Profile.edzet", require[[]byte](t)(file.Bytes())))
	if string(reopened.Layout()) != string(raw) {
		t.Fatalf("profile round trip: %s", reopened.Layout())
	}
	layout, warnings := docmodel.ParseLayoutJSON(reopened.Layout())
	if len(warnings) > 0 || layout.Styles["Heading1"].Props["dvFont"] != "MV Waheed" {
		t.Fatalf("reopened profile: %+v %v", layout, warnings)
	}
}
