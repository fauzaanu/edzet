package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	"fusedocs/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestHTMLDesignToolsFollowPlugin covers the MCP surface of the html-design
// plugin: present while it is on, gone while it is off, and restored with the
// saved design when it is turned on again.
func TestHTMLDesignToolsFollowPlugin(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("FUSEDOCS_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	w.SetHTMLDesign(pm.HTMLDesignEnabled)
	sm.SetHidden(func(name string) bool { return name == plugins.HTMLDesignSkill && !pm.HTMLDesignEnabled() })
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	search := overHTTP(t, loop.URL, loop.Token)
	full := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	var projects page[model.Project]
	if err := json.Unmarshal(successful(t, search, "call_tool", `{"name":"fusedocs_list_projects","arguments":{}}`), &projects); err != nil || len(projects.Items) == 0 {
		t.Fatalf("projects: %+v, %v", projects, err)
	}
	var doc model.Document
	if err := json.Unmarshal(successful(t, search, "call_tool", `{"name":"fusedocs_create_document","arguments":{"projectId":"`+
		projects.Items[0].ID+`","kind":"note","title":"Gazette","body":"Hello"}}`), &doc); err != nil {
		t.Fatal(err)
	}
	// Document tools no longer take publication CSS.
	if result := call(t, search, "call_tool", `{"name":"fusedocs_create_document","arguments":{"projectId":"`+
		projects.Items[0].ID+`","kind":"note","htmlCss":"main{}"}}`); !result.IsError {
		t.Fatal("create_document accepted htmlCss")
	}

	const css = "main { color: teal; }"
	invoke := func(name string, args map[string]any) *sdk.CallToolResult {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
		return call(t, search, "call_tool", string(raw))
	}
	text := func(result *sdk.CallToolResult) string { return result.Content[0].(*sdk.TextContent).Text }
	var design documentDesign
	if result := invoke("fusedocs_update_document_design", map[string]any{"id": doc.ID, "version": doc.Version, "css": css}); result.IsError {
		t.Fatalf("update design: %s", text(result))
	} else if err := json.Unmarshal([]byte(text(result)), &design); err != nil || design.CSS != css || design.Version != doc.Version+1 {
		t.Fatalf("design: %+v, %v", design, err)
	}
	exportHTML := func() string {
		t.Helper()
		result := invoke("fusedocs_export_document", map[string]any{"documentId": doc.ID, "format": "html", "destination": ""})
		if result.IsError {
			t.Fatalf("html export: %s", text(result))
		}
		var exported model.ExportResult
		if err := json.Unmarshal([]byte(text(result)), &exported); err != nil {
			t.Fatal(err)
		}
		return exported.Content
	}
	hasTool := func(name string) bool {
		_, ok := catalog(t, full)[name]
		return ok
	}
	discoverable := func() bool {
		var found searchToolsResult
		if err := json.Unmarshal(successful(t, search, "search_tools", `{"query":"design"}`), &found); err != nil {
			t.Fatal(err)
		}
		for _, item := range found.Tools {
			if strings.HasSuffix(item.Name, "_document_design") {
				return true
			}
		}
		return false
	}
	skillListed := func() bool {
		var listed page[skills.Skill]
		if err := json.Unmarshal(successful(t, search, "call_tool", `{"name":"fusedocs_list_skills","arguments":{}}`), &listed); err != nil {
			t.Fatal(err)
		}
		for _, item := range listed.Items {
			if item.Name == plugins.HTMLDesignSkill {
				return true
			}
		}
		return false
	}

	// On by default.
	if !hasTool("fusedocs_get_document_design") || !discoverable() || !skillListed() || !strings.Contains(exportHTML(), "teal") {
		t.Fatal("HTML Design surface missing while the plugin is on")
	}

	// Off: tools, skill, designed PDF and the design in HTML exports are gone.
	if _, err := pm.SetEnabled(plugins.HTMLDesign, false); err != nil {
		t.Fatal(err)
	}
	if hasTool("fusedocs_get_document_design") || hasTool("fusedocs_update_document_design") || discoverable() || skillListed() {
		t.Fatal("HTML Design surface remains while the plugin is off")
	}
	if result := invoke("fusedocs_get_document_design", map[string]any{"id": doc.ID}); !result.IsError || !strings.Contains(text(result), "turned off") {
		t.Fatalf("design tool ran while off: %+v", result.Content)
	}
	if result := invoke("fusedocs_export_document", map[string]any{"documentId": doc.ID, "format": "html_pdf", "destination": ""}); !result.IsError || !strings.Contains(text(result), "HTML Design is turned off") {
		t.Fatalf("designed PDF exported while off: %+v", result.Content)
	}
	if html := exportHTML(); strings.Contains(html, "teal") || !strings.Contains(html, "Hello") {
		t.Fatalf("plain HTML export while off: %s", html)
	}
	if _, err := exports.PreviewHTML(t.Context(), doc.ID, nil); err == nil {
		t.Fatal("HTML Design preview rendered while off")
	}
	// Editing the document keeps its saved design.
	current, err := w.GetDocument(t.Context(), doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result := invoke("fusedocs_update_document", map[string]any{"id": doc.ID, "version": current.Version, "body": "Hello again"}); result.IsError {
		t.Fatalf("update while off: %s", text(result))
	}

	// A batch cannot change the design while the plugin is off.
	current, _ = w.GetDocument(t.Context(), doc.ID)
	current.HTMLCSS = new(string)
	*current.HTMLCSS = "main { color: red; }"
	current.Title = "Gazette II"
	if result := invoke("fusedocs_batch", map[string]any{"commands": []map[string]any{{"operation": "update_document", "version": current.Version, "document": current}}}); result.IsError {
		t.Fatalf("batch while off: %s", text(result))
	}
	if after, err := w.GetDocument(t.Context(), doc.ID); err != nil || after.Title != "Gazette II" || after.HTMLCSS == nil || *after.HTMLCSS != css {
		t.Fatalf("batch while off changed the design: %+v, %v", after, err)
	}
	if saved, err := os.ReadFile(filepath.Join(vaultDir, "Gazette II.fuse")); err != nil || !strings.Contains(string(saved), "teal") {
		t.Fatalf("the .fuse file lost its design: %s, %v", saved, err)
	}

	// On again: everything returns with the saved design.
	if _, err := pm.SetEnabled(plugins.HTMLDesign, true); err != nil {
		t.Fatal(err)
	}
	if !hasTool("fusedocs_update_document_design") || !discoverable() || !skillListed() {
		t.Fatal("HTML Design surface did not return")
	}
	if result := invoke("fusedocs_get_document_design", map[string]any{"id": doc.ID}); result.IsError {
		t.Fatalf("get design: %s", text(result))
	} else if err := json.Unmarshal([]byte(text(result)), &design); err != nil || design.CSS != css {
		t.Fatalf("design lost: %+v, %v", design, err)
	}
	if html := exportHTML(); !strings.Contains(html, "teal") || !strings.Contains(html, "Hello again") {
		t.Fatalf("design missing after re-enable: %s", html)
	}
}
