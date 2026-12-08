package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
)

func TestDocumentMetaAndCustomKindsAndPluginImport(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	var events []WorkspaceChangedEvent
	w := NewWorkspace(s, EventPublisher(func(e WorkspaceChangedEvent) { events = append(events, e) }))

	var lastVault string
	w.SetOnVaultChange(func(root string) { lastVault = root })

	vaultDir := t.TempDir()
	opened, err := w.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	if lastVault != opened.Path {
		t.Fatalf("SetOnVaultChange got %q, want %q", lastVault, opened.Path)
	}

	w.SetPluginDocumentKinds(func() []plugins.DocumentKindSpec {
		return []plugins.DocumentKindSpec{
			{ID: "deck", Label: "Slide Deck", Icon: "Presentation"},
			{ID: "note", Label: "Duplicate Builtin"},
		}
	})
	kinds := w.ListDocumentKinds()
	foundDeck := false
	for _, k := range kinds {
		if k.ID == "deck" && k.Label == "Slide Deck" {
			foundDeck = true
		}
	}
	if !foundDeck {
		t.Fatalf("ListDocumentKinds missing plugin kind deck: %+v", kinds)
	}

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      "deck",
		Title:     "Quarterly Slides",
		Body:      "# Slide 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != "deck" {
		t.Fatalf("CreateDocument kind = %q, want deck", doc.Kind)
	}

	meta, err := w.SetDocumentMeta(ctx, doc.ID, "slides", map[string]any{"theme": "midnight", "ratio": "16:9"})
	if err != nil {
		t.Fatal(err)
	}
	if meta["theme"] != "midnight" {
		t.Fatalf("SetDocumentMeta = %+v", meta)
	}
	gotMeta, err := w.GetDocumentMeta(ctx, doc.ID, "slides")
	if err != nil {
		t.Fatal(err)
	}
	if gotMeta["ratio"] != "16:9" {
		t.Fatalf("GetDocumentMeta = %+v", gotMeta)
	}

	imported, err := w.ImportPluginDocument(ctx, "", "Imported Sheet", "| A | B |\n|---|---|\n| 1 | 2 |", "sheet", map[string]any{
		"grid": map[string]any{"frozenRows": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if imported.Kind != "sheet" {
		t.Fatalf("ImportPluginDocument kind = %q, want sheet", imported.Kind)
	}
	sheetMeta, err := w.GetDocumentMeta(ctx, imported.ID, "grid")
	if err != nil {
		t.Fatal(err)
	}
	if sheetMeta["frozenRows"] != 1 {
		t.Fatalf("ImportPluginDocument meta = %+v", sheetMeta)
	}
}

func TestPluginTemplateAndStylePacks(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	w := NewWorkspace(s, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	snapBytes, _ := json.Marshal(model.DocumentSnapshot{
		Kind:  "deck",
		Title: "Default Deck",
		Body:  "# Opening Slide",
	})
	w.SetPluginPacks(
		func() []model.Template {
			return []model.Template{{
				Record:  model.Record{ID: "plugin:decks:starter"},
				Name:    "Starter Deck",
				Kind:    "deck",
				Content: snapBytes,
			}}
		},
		func() []model.StyleProfile {
			return []model.StyleProfile{{
				Record:       model.Record{ID: "plugin:decks:crisp"},
				Name:         "Crisp Presenter",
				Register:     model.RegisterFormal,
				Instructions: "Keep bullet points short.",
			}}
		},
	)

	templates, err := w.ListTemplates(ctx, nil)
	if err != nil || len(templates) == 0 {
		t.Fatalf("ListTemplates = %+v, %v", templates, err)
	}
	if _, err := w.GetTemplate(ctx, "plugin:decks:starter"); err != nil {
		t.Fatalf("GetTemplate plugin: %v", err)
	}
	if _, err := w.UpdateTemplate(ctx, model.Template{Record: model.Record{ID: "plugin:decks:starter"}}, 1); err == nil {
		t.Fatal("expected error updating read-only plugin template")
	}
	if err := w.DeleteTemplate(ctx, "plugin:decks:starter", 1); err == nil {
		t.Fatal("expected error deleting read-only plugin template")
	}

	applied, err := w.ApplyTemplate(ctx, model.TemplateApplication{
		TemplateID: "plugin:decks:starter",
		ProjectID:  opened.Workspace.ID,
	})
	if err != nil {
		t.Fatalf("ApplyTemplate plugin: %v", err)
	}
	if applied.Kind != "deck" || applied.Body != "# Opening Slide" {
		t.Fatalf("ApplyTemplate result = %+v", applied)
	}

	styles, err := w.ListStyles(ctx, nil)
	if err != nil || len(styles) == 0 {
		t.Fatalf("ListStyles = %+v, %v", styles, err)
	}
	if _, err := w.GetStyle(ctx, "plugin:decks:crisp"); err != nil {
		t.Fatalf("GetStyle plugin: %v", err)
	}
	if _, err := w.UpdateStyle(ctx, model.StyleProfile{Record: model.Record{ID: "plugin:decks:crisp"}}, 1); err == nil {
		t.Fatal("expected error updating read-only plugin style")
	}
	if err := w.DeleteStyle(ctx, "plugin:decks:crisp", 1); err == nil {
		t.Fatal("expected error deleting read-only plugin style")
	}
}

func TestExportsRenderedHTMLAndSaveCustomBytes(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	s, err := store.Open(ctx, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	w := NewWorkspace(s, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Render Parity",
		Body:      "plain body",
	})
	if err != nil {
		t.Fatal(err)
	}

	exports := NewExports(w, dataDir)
	outDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(outDir, "out.html")
	res, err := exports.ExportRenderedWithDialog(ctx, model.ExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportHTML,
	}, func(_ string, _ export.FormatInfo) (string, error) {
		return outFile, nil
	}, nil, `<div class="custom-block">Rendered by plugin</div><script>alert(1)</script>`)
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != outFile {
		t.Fatalf("ExportRenderedWithDialog path = %q, want %q", res.Path, outFile)
	}
	written, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	html := string(written)
	if !strings.Contains(html, "Rendered by plugin") || strings.Contains(html, "<script>") {
		t.Fatalf("rendered HTML export unexpected: %s", html)
	}

	binOut := filepath.Join(outDir, "deck.pptx")
	payload := base64.StdEncoding.EncodeToString([]byte("PK\x03\x04binary"))
	binRes, err := exports.SaveCustomBytes("Quarterly Deck", "pptx", payload, func(_ string, _ export.FormatInfo) (string, error) {
		return binOut, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if binRes.Path != binOut {
		t.Fatalf("SaveCustomBytes path = %q, want %q", binRes.Path, binOut)
	}
	binData, err := os.ReadFile(binOut)
	if err != nil || string(binData) != "PK\x03\x04binary" {
		t.Fatalf("SaveCustomBytes content = %q, %v", string(binData), err)
	}
}
