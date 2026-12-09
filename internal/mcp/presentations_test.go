package mcp

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPresentationToolsSearchAndFullParity(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	full := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	search := overHTTP(t, loop.URL, loop.Token)

	// Search mode discovers the same eleven tools the flat catalog lists.
	var found searchToolsResult
	if err := json.Unmarshal(successful(t, search, "search_tools", `{"category":"presentations"}`), &found); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, item := range append(found.Tools, func() []discoveredTool {
		var extra []discoveredTool
		for _, name := range found.Omitted {
			extra = append(extra, discoveredTool{Name: name})
		}
		return extra
	}()...) {
		names[item.Name] = true
	}
	flat := catalog(t, full)
	for _, name := range strings.Fields("list_presentations create_presentation get_presentation get_slide set_slide add_slide delete_slide reorder_slides set_slide_notes update_presentation_theme export_presentation") {
		if !names["edzet_"+name] || flat["edzet_"+name] == "" {
			t.Errorf("%s is missing from search (%v) or flat mode", name, names["edzet_"+name])
		}
	}

	decode := func(session *sdk.ClientSession, target any, name string, args any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		if err := json.Unmarshal(successful(t, session, name, string(raw)), target); err != nil {
			t.Fatal(err)
		}
	}
	var projects page[model.Project]
	decode(full, &projects, "list_projects", map[string]any{})
	var deck presentationResult
	decode(full, &deck, "create_presentation", map[string]any{"projectId": projects.Items[0].ID, "title": "Atolls",
		"slides": []map[string]any{
			{"layout": "title", "title": "ރާއްޖޭގެ އަތޮޅުތައް", "subtitle": "A short tour"},
			{"layout": "title-content", "title": "Agenda", "body": "- North\n- South", "notes": "Pause here"},
		}})
	if len(deck.Slides) != 2 || deck.Slides[1].Title != "Agenda" || !deck.Slides[1].HasNotes || deck.Version != 1 {
		t.Fatalf("created deck: %+v", deck)
	}

	// Edits through edzet_call_tool in search mode keep revision checks.
	var added slideResult
	decode(search, &added, "call_tool", map[string]any{"name": "edzet_add_slide", "arguments": map[string]any{
		"id": deck.ID, "version": deck.Version, "layout": "section", "position": 2, "title": "Part one"}})
	if added.Number != 2 || added.Version != 2 || added.Slide.Layout != "section" || len(added.Resolved) == 0 || added.Resolved[0].W == 0 {
		t.Fatalf("add_slide: %+v", added)
	}
	stale := call(t, full, "set_slide_notes", `{"id":"`+deck.ID+`","version":1,"number":1,"notes":"lost"}`)
	if !stale.IsError || !strings.Contains(stale.Content[0].(*sdk.TextContent).Text, "version") {
		t.Fatal("a stale version overwrote the deck")
	}
	var noted slideResult
	decode(full, &noted, "set_slide_notes", map[string]any{"id": deck.ID, "version": 2, "slideId": deck.Slides[0].ID, "notes": "Greet"})
	var set slideResult
	decode(full, &set, "set_slide", map[string]any{"id": deck.ID, "version": noted.Version, "number": 3, "body": "1. ފުރަތަމަ\n2. Second"})
	if set.Slide.Elements[1].Text != "1. ފުރަތަމަ\n2. Second" {
		t.Fatalf("set_slide: %+v", set.Slide)
	}
	var detail presentationResult
	decode(full, &detail, "get_presentation", map[string]any{"id": deck.ID})
	ids := []string{detail.Slides[2].ID, detail.Slides[0].ID, detail.Slides[1].ID}
	var reordered slideResult
	decode(full, &reordered, "reorder_slides", map[string]any{"id": deck.ID, "version": detail.Version, "slideIds": ids})
	var themed presentationResult
	decode(full, &themed, "update_presentation_theme", map[string]any{"id": deck.ID, "version": reordered.Version,
		"theme": map[string]any{"background": "#101010", "text": "#fafafa", "accent": "#22c55e"}, "transition": map[string]any{"type": "fade"}})
	if themed.Settings.Theme.Background != "#101010" || themed.Settings.Transition.Type != "fade" || themed.Slides[0].Title != "Agenda" {
		t.Fatalf("theme: %+v", themed)
	}
	var slide slideResult
	decode(full, &slide, "get_slide", map[string]any{"id": deck.ID, "number": 2})
	if slide.Slide.Notes != "Greet" {
		t.Fatalf("get_slide: %+v", slide.Slide)
	}
	var deleted slideResult
	decode(full, &deleted, "delete_slide", map[string]any{"id": deck.ID, "version": themed.Version, "slideId": ids[2]})
	var listed page[presentationSummary]
	decode(full, &listed, "list_presentations", map[string]any{})
	if len(listed.Items) != 1 || listed.Items[0].SlideCount != 2 || listed.Items[0].Version != deleted.Version {
		t.Fatalf("list: %+v", listed)
	}

	for _, format := range []string{"markdown", "html", "docx", "pdf"} {
		result := call(t, full, "export_document", `{"documentId":"`+deck.ID+`","format":"`+format+`","destination":""}`)
		if text := wantError(t, result, model.ErrValidation); !strings.Contains(text, "edzet_export_presentation") {
			t.Fatalf("export_document %s on a deck: %s", format, text)
		}
	}
	var exported model.ExportResult
	decode(full, &exported, "export_presentation", map[string]any{"id": deck.ID})
	data, err := base64.StdEncoding.DecodeString(exported.Content)
	if err != nil || exported.Format != model.ExportPPTX || !strings.HasSuffix(exported.Filename, ".pptx") {
		t.Fatalf("export: %v %+v", err, exported.Filename)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var slide2 string
	for _, f := range zr.File {
		if f.Name == "ppt/slides/slide2.xml" {
			rc, _ := f.Open()
			content, _ := io.ReadAll(rc)
			rc.Close()
			slide2 = string(content)
		}
	}
	if !strings.Contains(slide2, `rtl="1"`) || !strings.Contains(slide2, `lang="dv-MV"`) || !strings.Contains(slide2, "ރާއްޖޭގެ") {
		t.Fatalf("exported Thaana slide is not right to left: %s", slide2)
	}
	note := call(t, full, "create_document", `{"projectId":"`+projects.Items[0].ID+`","kind":"note","title":"Plain"}`)
	var plain model.Document
	raw, _ := json.Marshal(note.StructuredContent)
	_ = json.Unmarshal(raw, &plain)
	if result := call(t, full, "get_presentation", `{"id":"`+plain.ID+`"}`); !result.IsError {
		t.Fatal("a note was read as a presentation")
	}
	if result := call(t, full, "export_document", `{"documentId":"`+plain.ID+`","format":"pptx"}`); !result.IsError {
		t.Fatal("a note exported as PPTX")
	}
}
