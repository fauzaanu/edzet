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
	"edzet/internal/presentations"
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

func TestPresentationDesignSystemV2AndReadOnlyGrant(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	loop, err := StartLoopback(w, exports, pm, skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	search := overHTTP(t, loop.URL, loop.Token)
	decode := func(session *sdk.ClientSession, target any, name string, args any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		if err := json.Unmarshal(successful(t, session, name, string(raw)), target); err != nil {
			t.Fatal(err)
		}
	}

	// 1. edzet_list_deck_designs is core, stays < 10 KB, and supports search.
	rawDesigns := successful(t, search, "list_deck_designs", `{}`)
	if len(rawDesigns) > 10<<10+512 {
		t.Fatalf("list_deck_designs exceeded budget: %d bytes", len(rawDesigns))
	}
	var designs deckDesignListResult
	if err := json.Unmarshal(rawDesigns, &designs); err != nil {
		t.Fatal(err)
	}
	if len(designs.Themes) == 0 || len(designs.Layouts) == 0 {
		t.Fatalf("expected themes and layouts, got %+v", designs)
	}

	// 2. edzet_save_deck_design saves a user pack surfaced in edzet_list_deck_designs.
	var saved struct{ ID string }
	decode(search, &saved, "call_tool", map[string]any{
		"name": "edzet_save_deck_design",
		"arguments": map[string]any{
			"kind": "themes",
			"stem": "reef-night",
			"pack": map[string]any{
				"name":       "Reef Night",
				"background": "#0f172a",
				"text":       "#f8fafc",
				"accent":     "#38bdf8",
			},
		},
	})
	if saved.ID != "user:reef-night" {
		t.Fatalf("save_deck_design: %+v", saved)
	}
	var filtered deckDesignListResult
	decode(search, &filtered, "list_deck_designs", map[string]any{"search": "reef-night"})
	if len(filtered.Themes) != 1 || filtered.Themes[0].ID != "user:reef-night" {
		t.Fatalf("expected user:reef-night in search, got %+v", filtered.Themes)
	}

	// 3. Unsteered create_presentation picks a non-default theme deterministically.
	var deck1, deck2 presentationResult
	decode(search, &deck1, "create_presentation", map[string]any{"title": "Island Energy 2026"})
	decode(search, &deck2, "create_presentation", map[string]any{"title": "Island Energy 2026"})
	if deck1.Settings.Design != 2 || deck1.Settings.Theme.Name == "" || strings.EqualFold(deck1.Settings.Theme.Name, "Edzet") {
		t.Fatalf("expected non-default v2 theme, got %+v", deck1.Settings)
	}
	if deck1.Settings.Theme.Name != deck2.Settings.Theme.Name {
		t.Fatalf("theme pick not deterministic: %q vs %q", deck1.Settings.Theme.Name, deck2.Settings.Theme.Name)
	}
	if deck1.Design == nil {
		t.Fatalf("expected design summary on create_presentation")
	}

	// 4. add_slide / set_slide validate slots and return design summary.
	badSlot := call(t, search, "add_slide", `{"id":"`+deck1.ID+`","version":1,"layout":"cover","slots":{"title":"Hi","bogus":"nope"}}`)
	if !badSlot.IsError || !strings.Contains(badSlot.Content[0].(*sdk.TextContent).Text, "unknown slot") {
		t.Fatalf("expected unknown slot validation error, got %+v", badSlot)
	}
	var added slideResult
	decode(search, &added, "add_slide", map[string]any{
		"id": deck1.ID, "version": deck1.Version,
		"layout": "stat", "variant": "dark",
		"slots": map[string]any{"value": "94%", "label": "Renewable Share"},
	})
	if added.Design == nil || added.Slide.Variant != "dark" {
		t.Fatalf("add_slide v2: %+v", added)
	}

	// 5. update_presentation_theme is core and supports themeId + sections.
	var themed presentationResult
	decode(search, &themed, "update_presentation_theme", map[string]any{
		"id": deck1.ID, "version": added.Version,
		"themeId":  "user:reef-night",
		"sections": []map[string]any{{"id": "sec-1", "title": "Overview", "variant": "dark"}},
	})
	if themed.Settings.Theme.Name != "Reef Night" || len(themed.Settings.Sections) != 1 || themed.Design == nil {
		t.Fatalf("update_presentation_theme: %+v", themed)
	}

	// 6. check_presentation is core and read-only.
	var report struct {
		Score      int `json:"score"`
		SlideCount int `json:"slideCount"`
	}
	decode(search, &report, "check_presentation", map[string]any{"id": deck1.ID})
	if report.SlideCount != 2 {
		t.Fatalf("check_presentation: %+v", report)
	}

	// A custom cover can clip on a later slide, outside the create summary.
	box := presentations.Element{ID: "headline", Type: "text", W: 620, H: 168, Text: "Edhuru\nPortal", Style: &presentations.Style{FontSize: 78, Bold: true}}
	var cover presentationResult
	decode(search, &cover, "create_presentation", map[string]any{
		"title": "Cover fit", "slides": []map[string]any{{"layout": "title", "title": "Overview"}, {"layout": "blank", "elements": []presentations.Element{box}}},
	})
	checkCover := func(wantClip bool) {
		t.Helper()
		var result presentations.CheckReport
		decode(search, &result, "check_presentation", map[string]any{"id": cover.ID})
		for _, f := range result.Findings {
			if f.Code == "text_overflow" && f.SlideIndex == 1 && f.ElementID == box.ID {
				if !wantClip || f.SlideID == "" || !strings.Contains(f.Message, "2 lines") || !strings.Contains(f.Suggestion, "px") {
					t.Fatalf("unexpected fit result: %+v", f)
				}
				return
			}
		}
		if wantClip {
			t.Fatalf("missed clipping: %+v", result)
		}
	}
	checkCover(true)
	box.H = 320
	var repaired slideResult
	decode(search, &repaired, "set_slide", map[string]any{"id": cover.ID, "version": cover.Version, "number": 2, "elements": []presentations.Element{box}})
	checkCover(false)

	// 7. Read-only grant allows list_deck_designs, check_presentation, render_slide and blocks writes.
	access, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	ro := overHTTP(t, access.URL, access.Token)
	roCatalog := catalog(t, ro)
	for _, want := range []string{"edzet_list_deck_designs", "edzet_check_presentation"} {
		if roCatalog[want] == "" {
			t.Errorf("read-only grant missing core read tool %s", want)
		}
	}
	for _, blocked := range []string{"edzet_create_presentation", "edzet_add_slide", "edzet_set_slide", "edzet_update_presentation_theme"} {
		if roCatalog[blocked] != "" {
			t.Errorf("read-only grant exposed write tool %s", blocked)
		}
	}
	// check_presentation works under read-only grant.
	decode(ro, &report, "check_presentation", map[string]any{"id": deck1.ID})
	// save_deck_design and set_presentation_sections are refused under read-only grant.
	for _, writeTool := range []string{"edzet_save_deck_design", "edzet_set_presentation_sections"} {
		res := call(t, ro, "call_tool", `{"name":"`+writeTool+`","arguments":{}}`)
		if !res.IsError {
			t.Errorf("read-only grant allowed write tool %s", writeTool)
		}
	}
}
