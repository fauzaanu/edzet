package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSearchModeSurfaceDiscoveryAndExecution(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	// 1. Default tools/list exposes the core tools, edzet_search_tools and
	//    edzet_call_tool with a much smaller footprint than ?mode=full.
	searchSession := overHTTP(t, loop.URL, loop.Token)
	fullSession := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	searchCat := catalog(t, searchSession)
	fullCat := catalog(t, fullSession)
	wantTools(t, searchCat, hybridWrite...)
	var searchBytes, fullBytes int
	for _, v := range searchCat {
		searchBytes += len(v)
	}
	for _, v := range fullCat {
		fullBytes += len(v)
	}
	if searchBytes >= fullBytes/2 {
		t.Fatalf("search mode footprint (%d bytes) did not shrink full catalog (%d bytes)", searchBytes, fullBytes)
	}
	// Verify search tool description lists available categories and omits attachments when none exist.
	for _, catName := range []string{"workspace", "folders", "documents", "academic", "templates", "revisions", "media", "exports", "design", "presentations", "settings", "batch", "plugins", "skills", "updates"} {
		if !strings.Contains(searchCat[searchToolName], catName) {
			t.Errorf("edzet_search_tools description missing category %q", catName)
		}
	}
	if strings.Contains(searchCat[searchToolName], "attachments") {
		t.Error("root search description unexpectedly mentions attachments")
	}

	// Invalid query parameters are rejected.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, loop.URL+"?mode=invalid", nil)
	req.Header.Set("Authorization", "Bearer "+loop.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("invalid query returned %d, want 404", res.StatusCode)
	}

	// 2. Category directory (no arguments) returns compact summaries without schemas.
	var dirRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSession, "search_tools", `{}`), &dirRes); err != nil {
		t.Fatal(err)
	}
	if dirRes.Mode != "directory" || len(dirRes.Categories) != 19 || dirRes.TotalTools != len(fullCat) {
		t.Fatalf("directory result = %+v (full=%d)", dirRes, len(fullCat))
	}

	// 3. Category filter returns full JSON input schemas on demand.
	var docTools searchToolsResult
	if err := json.Unmarshal(successful(t, searchSession, "search_tools", `{"category":"documents"}`), &docTools); err != nil {
		t.Fatal(err)
	}
	if docTools.Mode != "schemas" || len(docTools.Tools)+len(docTools.Omitted) != 20 || docTools.TotalTools != 20 || len(docTools.Tools) == 0 {
		t.Fatalf("documents category = %+v", docTools)
	}
	// Every search result stays under about 10 KB; left-out tools are named.
	for _, args := range []string{`{}`, `{"category":"documents"}`, `{"query":"document"}`} {
		if raw := successful(t, searchSession, "search_tools", args); len(raw) > searchResultBudget {
			t.Fatalf("search_tools %s returned %d bytes, over the %d byte budget", args, len(raw), searchResultBudget)
		}
	}
	for _, item := range docTools.Tools {
		if len(item.InputSchema) == 0 || item.InputSchema["type"] != "object" {
			t.Fatalf("missing valid inputSchema for %s: %+v", item.Name, item.InputSchema)
		}
	}

	// 4. Keyword search across name/description/category.
	var queryHits searchToolsResult
	if err := json.Unmarshal(successful(t, searchSession, "search_tools", `{"query":"snapshot"}`), &queryHits); err != nil {
		t.Fatal(err)
	}
	foundSnap := false
	for _, item := range queryHits.Tools {
		if item.Name == "edzet_create_snapshot" {
			foundSnap = true
		}
	}
	if !foundSnap {
		t.Fatalf("query 'snapshot' did not return edzet_create_snapshot: %+v", queryHits.Tools)
	}

	// 5. Exact-name lookup.
	var named searchToolsResult
	if err := json.Unmarshal(successful(t, searchSession, "search_tools", `{"names":["edzet_create_document","edzet_update_project"]}`), &named); err != nil {
		t.Fatal(err)
	}
	if len(named.Tools) != 2 {
		t.Fatalf("exact name lookup returned %d tools", len(named.Tools))
	}

	// 6. Execute discovered tools via edzet_call_tool (including patch with null clearing).
	var projects page[model.Project]
	if err := json.Unmarshal(successful(t, searchSession, "call_tool", `{"name":"edzet_list_projects","arguments":{}}`), &projects); err != nil || len(projects.Items) == 0 {
		t.Fatalf("call_tool list_projects = %+v, %v", projects, err)
	}
	project := projects.Items[0]
	var created model.Document
	if err := json.Unmarshal(successful(t, searchSession, "call_tool",
		`{"name":"edzet_create_document","arguments":{"projectId":"`+project.ID+`","kind":"note","title":"Progressive","body":"Hello"}}`), &created); err != nil || created.Title != "Progressive" {
		t.Fatalf("call_tool create_document = %+v, %v", created, err)
	}
	// Unknown field is rejected by schema validation.
	if bad := call(t, searchSession, "call_tool", `{"name":"edzet_create_document","arguments":{"projectId":"`+project.ID+`","kind":"note","customTypeId":"nope"}}`); !bad.IsError {
		t.Fatal("call_tool accepted unknown schema field")
	}
	// Recursive meta-tool invocation is rejected.
	if bad := call(t, searchSession, "call_tool", `{"name":"edzet_call_tool","arguments":{"name":"edzet_get_workspace"}}`); !bad.IsError {
		t.Fatal("call_tool permitted recursive dispatch")
	}
}

func TestSearchModeReadOnlyDynamicPluginsAttachmentsAndSkills(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	// Create and enable a custom plugin that exposes a dynamic tool.
	if _, err := pm.Create(plugins.CreateInput{
		ID:        "word-goal",
		Name:      "Word Goal",
		EntryCode: "export function activate() {}\n",
		Enabled:   true,
		Confirmed: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := pm.SyncTools([]plugins.Tool{{
		PluginID:    "word-goal",
		Name:        "check_goal",
		Description: "Check daily word goal progress",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "integer"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	pm.SetToolDispatcher(func(ev plugins.ToolCallEvent) {
		go func() { _ = pm.ResolveToolCall(ev.CallID, `{"ok":true,"remaining":120}`, "") }()
	})

	// 1. Dynamic plugin tool is discoverable in plugins category & executable directly via edzet_call_tool.
	rwSession := overHTTP(t, loop.URL, loop.Token)
	var pluginSearch searchToolsResult
	if err := json.Unmarshal(successful(t, rwSession, "search_tools", `{"category":"plugins","query":"word goal"}`), &pluginSearch); err != nil {
		t.Fatal(err)
	}
	if len(pluginSearch.Tools) != 1 || pluginSearch.Tools[0].Name != "edzet_plugin_word-goal__check_goal" || pluginSearch.Tools[0].PluginID != "word-goal" {
		t.Fatalf("dynamic plugin discovery = %+v", pluginSearch.Tools)
	}
	var dynRes pluginToolResult
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_plugin_word-goal__check_goal","arguments":{"target":500}}`), &dynRes); err != nil {
		t.Fatal(err)
	}
	if dynRes.PluginID != "word-goal" || dynRes.Name != "check_goal" {
		t.Fatalf("dynamic plugin call result = %+v", dynRes)
	}

	// 2. Read-only mode hides write tools AND dynamic plugin tools in search, and rejects them in call_tool.
	roAccess, revokeRO := loop.Grant(t.Context(), true, nil, func(ai.Event) {})
	defer revokeRO()
	roSession := overHTTP(t, roAccess.URL, roAccess.Token)
	roCat := catalog(t, roSession)
	if strings.Contains(roCat[searchToolName], "batch") {
		t.Fatalf("read-only search description leaked write-only category batch: %s", roCat[searchToolName])
	}
	var roExports searchToolsResult
	if err := json.Unmarshal(successful(t, roSession, "search_tools", `{"category":"exports"}`), &roExports); err != nil {
		t.Fatal(err)
	}
	if len(roExports.Tools) != 1 || roExports.Tools[0].Name != "edzet_inspect_merge_fields" || !roExports.Tools[0].ReadOnly {
		t.Fatalf("read-only exports search = %+v, want only edzet_inspect_merge_fields", roExports.Tools)
	}
	var roPlugins searchToolsResult
	if err := json.Unmarshal(successful(t, roSession, "search_tools", `{"category":"plugins"}`), &roPlugins); err != nil {
		t.Fatal(err)
	}
	for _, item := range roPlugins.Tools {
		if !item.ReadOnly || strings.HasPrefix(item.Name, "edzet_plugin_") {
			t.Fatalf("read-only search returned non-read tool: %+v", item)
		}
	}
	for _, forbidden := range []string{"edzet_create_document", "edzet_create_skill", "edzet_toggle_skill", "edzet_plugin_word-goal__check_goal"} {
		if res := call(t, roSession, "call_tool", `{"name":"`+forbidden+`","arguments":{}}`); !res.IsError {
			t.Fatalf("read-only call_tool permitted %s", forbidden)
		}
	}

	// 3. Run-scoped attachments: discoverable in attachments category and executable via edzet_call_tool (including ImageContent).
	bin := t.TempDir()
	fakeName, fakeScript := "codex", "#!/bin/sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		fakeName, fakeScript = "codex.cmd", "@exit /b 0\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, fakeName), []byte(fakeScript), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	attEvents := make(chan ai.Event, 8)
	grants := make(chan ai.Access, 1)
	release := make(chan struct{})
	defer close(release)
	runner := ai.NewRunner(dir, func(ctx context.Context, readOnly bool, files []ai.AttachedFile, _ func(ai.Event)) (ai.Access, func()) {
		access, revoke := loop.Grant(ctx, readOnly, files, func(e ai.Event) { attEvents <- e })
		grants <- access
		select {
		case <-release:
		case <-ctx.Done():
		}
		return access, revoke
	}, nil, nil)
	defer runner.Close()
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	imgPtr, err := runner.StageAttachmentBytes("sample.png", base64.StdEncoding.EncodeToString(pngBuf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	txtPtr, err := runner.StageAttachmentBytes("note.md", base64.StdEncoding.EncodeToString([]byte("# Attached Note\nHello from attachment.")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Start(ai.Request{Harness: "codex", ReadOnly: true, Prompt: "Read attachments", Attachments: []ai.ChatAttachment{imgPtr, txtPtr}}); err != nil {
		t.Fatal(err)
	}
	var attAccess ai.Access
	select {
	case attAccess = <-grants:
	case <-time.After(3 * time.Second):
		t.Fatal("attachment run did not receive grant")
	}
	attSession := overHTTP(t, attAccess.URL, attAccess.Token)
	if !strings.Contains(catalog(t, attSession)[searchToolName], "attachments") {
		t.Fatal("attachment-scoped search description missing attachments category")
	}
	var attTools searchToolsResult
	if err := json.Unmarshal(successful(t, attSession, "search_tools", `{"category":"attachments"}`), &attTools); err != nil || len(attTools.Tools) != 1 || attTools.Tools[0].Name != "edzet_read_attachment" {
		t.Fatalf("attachments search = %+v, %v", attTools, err)
	}
	// Drain search_tools Running+Done activity events.
	<-attEvents
	<-attEvents
	imgRes := call(t, attSession, "call_tool", `{"name":"edzet_read_attachment","arguments":{"path":`+jsonQuote(imgPtr.Path)+`}}`)
	if imgRes.IsError || len(imgRes.Content) == 0 {
		t.Fatalf("read_attachment image failed: %+v", imgRes)
	}
	if _, ok := imgRes.Content[0].(*sdk.ImageContent); !ok {
		t.Fatalf("expected ImageContent from call_tool(read_attachment), got %T", imgRes.Content[0])
	}
	// Verify resolved activity emitted edzet_read_attachment!
	if e := <-attEvents; e.ToolName != "edzet_read_attachment" || e.Status != "Running" {
		t.Fatalf("unexpected attachment activity: %+v", e)
	}
	if e := <-attEvents; e.ToolName != "edzet_read_attachment" || e.Status != "Done" {
		t.Fatalf("unexpected attachment activity end: %+v", e)
	}
	var mdOut attachmentText
	if err := json.Unmarshal(successful(t, attSession, "call_tool", `{"name":"edzet_read_attachment","arguments":{"path":`+jsonQuote(txtPtr.Path)+`}}`), &mdOut); err != nil || !strings.Contains(mdOut.Markdown, "Hello from attachment") {
		t.Fatalf("read_attachment markdown = %+v, %v", mdOut, err)
	}

	// 4. Skills MCP tools via Search Mode (list, create, read, read_skill_file, update, toggle, delete).
	var listedSkills page[skills.Skill]
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_list_skills","arguments":{}}`), &listedSkills); err != nil || len(listedSkills.Items) != 11 {
		t.Fatalf("list_skills = %+v, %v", listedSkills, err)
	}
	var createdSkill skills.SkillDetail
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_create_skill","arguments":{"name":"editorial-guide","description":"Editorial style checklist","body":"# Checklist\nCheck sources."}}`), &createdSkill); err != nil || createdSkill.Skill.Name != "editorial-guide" {
		t.Fatalf("create_skill = %+v, %v", createdSkill, err)
	}
	// Add a companion reference file on disk and verify Level-3 read via MCP.
	refDir := filepath.Join(dir, "skills", "editorial-guide", "references")
	if err := os.MkdirAll(refDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refDir, "tone.md"), []byte("Keep tone crisp."), 0644); err != nil {
		t.Fatal(err)
	}
	var readDetail skills.SkillDetail
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_read_skill","arguments":{"name":"editorial-guide"}}`), &readDetail); err != nil || !readDetail.Skill.HasReferences || len(readDetail.Files) != 1 {
		t.Fatalf("read_skill = %+v, %v", readDetail, err)
	}
	var readRef skillFileContent
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_read_skill_file","arguments":{"name":"editorial-guide","path":"references/tone.md"}}`), &readRef); err != nil || readRef.Content != "Keep tone crisp." {
		t.Fatalf("read_skill_file = %+v, %v", readRef, err)
	}
	if bad := call(t, rwSession, "call_tool", `{"name":"edzet_read_skill_file","arguments":{"name":"editorial-guide","path":"../SKILL.md"}}`); !bad.IsError {
		t.Fatal("read_skill_file accepted path traversal")
	}
	var toggled skills.Skill
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_toggle_skill","arguments":{"name":"plugin-builder","enabled":false}}`), &toggled); err != nil || toggled.Enabled {
		t.Fatalf("toggle_skill = %+v, %v", toggled, err)
	}
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_update_skill","arguments":{"name":"editorial-guide","description":"Updated editorial checklist","body":"# Updated"}}`), &readDetail); err != nil || readDetail.Skill.Description != "Updated editorial checklist" {
		t.Fatalf("update_skill = %+v, %v", readDetail, err)
	}
	var deleted operationResult
	if err := json.Unmarshal(successful(t, rwSession, "call_tool", `{"name":"edzet_delete_skill","arguments":{"name":"editorial-guide"}}`), &deleted); err != nil || !deleted.OK {
		t.Fatalf("delete_skill = %+v, %v", deleted, err)
	}
}

func jsonInt(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Antigravity inline runs are allowed to call edzet_call_tool, so the run's
// grant has to refuse every write that dispatcher can name.
func TestReadOnlyGrantCannotMutateThroughCallTool(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	w, exports, changes := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	loop, err := StartLoopback(w, exports, pm, skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	writes := loop.rootCatalog.writeNames
	for _, name := range []string{"edzet_update_document", "edzet_create_document", "edzet_delete_document", "edzet_update_document_design"} {
		if !writes[name] {
			t.Fatalf("%s is not classed as a write", name)
		}
	}
	for len(changes) > 0 {
		<-changes
	}
	access, revoke := loop.Grant(t.Context(), true, nil, func(ai.Event) {})
	defer revoke()
	session := overHTTP(t, access.URL, access.Token)
	for name := range writes {
		if res := call(t, session, "call_tool", `{"name":"`+name+`","arguments":{}}`); !res.IsError ||
			!strings.Contains(res.Content[0].(*sdk.TextContent).Text, "read-only") {
			t.Fatalf("read-only call_tool did not refuse %s: %+v", name, res.Content)
		}
	}
	full := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))
	for name := range writes {
		if _, ok := full[name]; ok {
			t.Fatalf("read-only grant exposes %s directly", name)
		}
	}
	if len(changes) != 0 {
		t.Fatalf("read-only run changed the workspace: %+v", <-changes)
	}
}

func TestManyPluginToolsAreDiscoverableAndListed(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	if _, err := pm.Create(plugins.CreateInput{ID: "lessonfuse", Name: "LessonFuse", EntryCode: "export function activate() {}\n", Enabled: true, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	const count = 150
	bundled := len(pm.AllTools())
	list := make([]plugins.Tool, 0, count)
	for i := range count {
		desc := "Generic bridge tool"
		if i == 7 {
			desc = "Generate a lesson plan for a class"
		}
		list = append(list, plugins.Tool{PluginID: "lessonfuse", Name: "bridge_" + strings.Repeat("x", 3) + string(rune('a'+i/26)) + string(rune('a'+i%26)), Description: desc})
	}
	if err := pm.SyncTools(list); err != nil {
		t.Fatal(err)
	}
	session := overHTTP(t, loop.URL, loop.Token)

	var listed struct {
		Items []plugins.Tool `json:"items"`
	}
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_list_plugin_tools"}`), &listed); err != nil || len(listed.Items) != bundled+count {
		t.Fatalf("list_plugin_tools: %v, %d items", err, len(listed.Items))
	}
	// A search by plugin id finds the plugin's tools and names the ones past the size budget.
	var byPlugin searchToolsResult
	if err := json.Unmarshal(successful(t, session, "search_tools", `{"query":"lessonfuse"}`), &byPlugin); err != nil {
		t.Fatal(err)
	}
	if byPlugin.TotalTools != count || len(byPlugin.Tools)+len(byPlugin.Omitted) != count || len(byPlugin.Tools) == 0 {
		t.Fatalf("search by plugin id: total %d, shown %d, omitted %d", byPlugin.TotalTools, len(byPlugin.Tools), len(byPlugin.Omitted))
	}
	var byKeyword searchToolsResult
	if err := json.Unmarshal(successful(t, session, "search_tools", `{"query":"lesson plan"}`), &byKeyword); err != nil {
		t.Fatal(err)
	}
	if len(byKeyword.Tools) == 0 || !strings.Contains(byKeyword.Tools[0].Description, "lesson plan") {
		t.Fatalf("search by keyword: %+v", byKeyword.Tools)
	}
}
