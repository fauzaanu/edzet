package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/testutil"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var mcpDBTemplate testutil.WorkspaceDBTemplate

func seedMCPStore(t testing.TB, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "workspace.sqlite")); os.IsNotExist(err) {
		mcpDBTemplate.Seed(t, dir, func(ctx context.Context, d string) error {
			s, err := store.Open(ctx, d)
			if err != nil {
				return err
			}
			return s.Close()
		})
	}
}

func testWorkspace(t testing.TB, dir string) (*app.Workspace, *app.Exports, <-chan app.WorkspaceChangedEvent) {
	t.Helper()
	seedMCPStore(t, dir)
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	changes := make(chan app.WorkspaceChangedEvent, 16)
	w := app.NewWorkspace(db, app.EventPublisher(func(event app.WorkspaceChangedEvent) { changes <- event }))
	return w, app.NewExports(w, dir), changes
}

func connect(t *testing.T, transport sdk.Transport) *sdk.ClientSession {
	t.Helper()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func stdio(t *testing.T, dir string) *sdk.ClientSession {
	return stdioMode(t, dir, ModeSearch)
}

func stdioFull(t *testing.T, dir string) *sdk.ClientSession {
	return stdioMode(t, dir, ModeFull)
}

func stdioMode(t *testing.T, dir string, mode CatalogMode) *sdk.ClientSession {
	t.Helper()
	seedMCPStore(t, dir)
	clientInput, serverOutput := io.Pipe()
	serverInput, clientOutput := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- RunStdioWithMode(ctx, dir, mode, &sdk.IOTransport{Reader: serverInput, Writer: serverOutput})
		_ = serverOutput.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("stdio did not stop")
		}
	})
	return connect(t, &sdk.IOTransport{Reader: clientInput, Writer: clientOutput})
}

func overHTTP(t *testing.T, url, token string) *sdk.ClientSession {
	t.Helper()
	return connect(t, &sdk.StreamableClientTransport{Endpoint: url, DisableStandaloneSSE: true, MaxRetries: -1,
		// The server's own budget: the first call that lists the system fonts
		// reads every font file, which takes seconds on a Windows runner.
		HTTPClient: &http.Client{Timeout: requestTimeout, Transport: bearerTransport{token, &http.Transport{}}}})
}

func catalog(t *testing.T, s *sdk.ClientSession) map[string]string {
	t.Helper()
	result := map[string]string{}
	cursor := ""
	for {
		tools, err := s.ListTools(t.Context(), &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools.Tools {
			data, err := json.Marshal(tool)
			if err != nil {
				t.Fatal(err)
			}
			result[tool.Name] = string(data)
		}
		cursor = tools.NextCursor
		if cursor == "" {
			return result
		}
	}
}

func call(t *testing.T, s *sdk.ClientSession, name, args string) *sdk.CallToolResult {
	t.Helper()
	result, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: "edzet_" + name, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func successful(t *testing.T, s *sdk.ClientSession, name, args string) []byte {
	t.Helper()
	result := call(t, s, name, args)
	if result.IsError {
		t.Fatalf("%s returned %v", name, result.Content[0].(*sdk.TextContent).Text)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCatalogAuthAndOwnerProxy(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	w, exports, changes := testWorkspace(t, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	if err := lease.Publish(loop.URL, loop.Token); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(filepath.Join(dir, "workspace-owner.json"))
	if err != nil || (runtime.GOOS != "windows" && stat.Mode().Perm() != 0600) {
		t.Fatalf("unsafe descriptor permissions: %v", err)
	}
	if _, err := app.AcquireOwner(dir); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("second owner: %v", err)
	}

	// Default Search Mode exposes the core tools and the two meta-tools across HTTP and stdio.
	searchHTTP := overHTTP(t, loop.URL, loop.Token)
	searchProxy := stdio(t, dir)
	searchCatalog := catalog(t, searchHTTP)
	wantTools(t, searchCatalog, hybridWrite...)
	if got := catalog(t, searchProxy); !reflect.DeepEqual(searchCatalog, got) {
		t.Fatal("default stdio search catalog differs from HTTP")
	}

	// Full Mode opt-out (?mode=full and --full) exposes the flat catalog across HTTP, proxied stdio, and standalone stdio.
	httpSession := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	proxySession := stdioFull(t, dir)
	standaloneDir := t.TempDir()
	standaloneSession := stdioFull(t, standaloneDir)
	if _, err := app.AcquireOwner(standaloneDir); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("desktop could acquire standalone workspace: %v", err)
	}
	actual := catalog(t, httpSession)
	const expected = `get_mcp_context get_workspace list_projects list_open_folders get_project update_project
 list_folders get_folder create_folder update_folder move_folder reorder_folders delete_folder
 list_documents search_documents get_document create_document duplicate_document import_document update_document move_document reorder_documents delete_document get_document_meta set_document_meta list_document_kinds convert_to_merge_fields
 list_templates get_template create_template update_template delete_template apply_template
 list_revisions get_revision create_snapshot restore_revision export_document inspect_merge_fields configure_merge export_mail_merge
 get_document_design update_document_design
 update_document_layout edit_document_blocks get_document_blocks get_document_report get_document_syntax list_fonts
 list_chat_threads read_chat_thread
 list_presentations create_presentation get_presentation get_slide set_slide add_slide delete_slide reorder_slides set_slide_notes update_presentation_theme export_presentation list_deck_designs check_presentation set_presentation_sections save_deck_design render_slide
 list_spreadsheets create_spreadsheet list_sheets read_range write_range add_sheet rename_sheet delete_sheet set_sheet_rtl export_spreadsheet import_spreadsheet
 list_charts get_chart run_analysis get_analysis profile_range preview_chart apply_chart_changes export_chart
 list_dashboards evaluate_dashboard preview_dashboard apply_dashboard_changes export_story
 list_designs create_design get_design edit_design resize_design lint_design preview_design export_design design_catalog detect_mask_targets mask_layer refine_mask_edge design_edit_image_layer inspect_media
 list_canvases create_canvas get_canvas edit_canvas
 list_media read_asset import_media delete_media get_settings update_settings batch
 list_plugins enable_plugin disable_plugin get_plugin read_plugin_file create_plugin update_plugin_file reload_plugins
 list_plugin_tools call_plugin_tool
 list_skills read_skill read_skill_file create_skill update_skill delete_skill toggle_skill discover_skills preview_discoverable_skill install_discoverable_skill
 get_update_status check_updates
 list_references audit_citations check_phrase_overlap extract_exact_phrases add_reference update_reference remove_reference import_bibtex format_citations`
	for _, removed := range []string{"create_project", "delete_project", "get_letter", "update_outline", "list_sections",
		"create_glossary_entry", "list_styles", "get_style", "create_style", "update_style", "delete_style", "create_content_type", "reorder_sections"} {
		if _, ok := actual["edzet_"+removed]; ok {
			t.Errorf("obsolete tool %s is still advertised", removed)
		}
	}
	if len(actual) != len(strings.Fields(expected)) {
		t.Fatalf("got %d tools", len(actual))
	}
	for _, name := range strings.Fields(expected) {
		if _, ok := actual["edzet_"+name]; !ok {
			t.Errorf("missing tool %s", name)
		}
	}
	for _, session := range []*sdk.ClientSession{proxySession, standaloneSession} {
		if got := catalog(t, session); !reflect.DeepEqual(actual, got) {
			t.Fatal("stdio catalog or schema differs from HTTP")
		}
		if got := successful(t, session, "get_workspace", "{}"); !reflect.DeepEqual(got, successful(t, httpSession, "get_workspace", "{}")) {
			t.Fatal("workspace result differs")
		}
	}
	successful(t, standaloneSession, "enable_plugin", `{"id":"data-notebook"}`)
	var summary struct {
		Result struct{ Count int }
	}
	args := `{"pluginId":"data-notebook","name":"notebook_analyze_go","arguments":{"mode":"summarize_notebook","notebook":{"cells":[{"kind":"sql","source":"SELECT 1"}]}}}`
	if err := json.Unmarshal(successful(t, standaloneSession, "call_plugin_tool", args), &summary); err != nil || summary.Result.Count != 1 {
		t.Fatalf("standalone notebook analysis: %+v, %v", summary, err)
	}
	successful(t, standaloneSession, "disable_plugin", `{"id":"data-notebook"}`)
	var standaloneWorkspaces page[model.Project]
	if err := json.Unmarshal(successful(t, standaloneSession, "list_projects", "{}"), &standaloneWorkspaces); err != nil {
		t.Fatal(err)
	}
	if len(standaloneWorkspaces.Items) != 1 {
		t.Fatalf("expected one open workspace, got %d", len(standaloneWorkspaces.Items))
	}
	id := standaloneWorkspaces.Items[0].ID
	successful(t, standaloneSession, "create_document", `{"projectId":"`+id+`","kind":"note","title":"From MCP","body":"# Standalone"}`)
	raw, err := os.ReadFile(filepath.Join(vaultDir, "From MCP.edzet"))
	if err != nil || !strings.Contains(string(raw), "# Standalone") {
		t.Fatalf("standalone write did not reach the vault: %v", err)
	}

	opened, err := w.OpenFolder(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(15 * time.Second):
		t.Fatal("opening a folder did not publish a workspace change")
	}
	project := opened.Workspace
	var folder model.Folder
	if err := json.Unmarshal(successful(t, proxySession, "create_folder", `{"projectId":"`+project.ID+`","name":"MCP folder"}`), &folder); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-changes:
		if event.Operation != "create_folder" || event.Versions[folder.ID] != folder.Version {
			t.Fatalf("unexpected workspace event %+v", event)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("proxied mutation did not publish workspace change")
	}
	nested := call(t, proxySession, "create_folder", `{"projectId":"`+project.ID+`","name":"Nested","parentId":"`+folder.ID+`"}`)
	if !nested.IsError || !strings.Contains(nested.Content[0].(*sdk.TextContent).Text, "cannot be nested") {
		t.Fatal("MCP accepted a nested folder")
	}
	successful(t, httpSession, "get_project", `{"id":"`+project.ID+`"}`)
	successful(t, proxySession, "update_project", `{"id":"`+project.ID+`","version":1,"name":"`+project.Name+`"}`)
	successful(t, httpSession, "list_folders", `{"projectId":"`+project.ID+`","limit":1}`)
	if got := call(t, proxySession, "update_project", `{"id":"`+project.ID+`","version":1,"name":"Stale"}`); !got.IsError {
		t.Fatal("stale update succeeded")
	}

	if _, err := w.OpenFolder(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	oversized := `{"filename":"too-large.txt","dataBase64":"` + base64.StdEncoding.EncodeToString(make([]byte, 2<<20+1)) + `"}`
	for i, session := range []*sdk.ClientSession{httpSession, proxySession, standaloneSession} {
		filename := fmt.Sprintf("MCP import %d.txt", i)
		args := fmt.Sprintf(`{"filename":%q,"dataBase64":"Qm9keSBmcm9tIE1DUA=="}`, filename)
		var imported model.Document
		if err := json.Unmarshal(successful(t, session, "import_document", args), &imported); err != nil {
			t.Fatal(err)
		}
		if imported.Body != "Body from MCP" || imported.ID == "" {
			t.Fatalf("unexpected import result: %#v", imported)
		}
		bad := call(t, session, "import_document", `{"filename":"../restricted.txt","dataBase64":"YQ=="}`)
		if !bad.IsError {
			t.Fatal("MCP import accepted a traversal path")
		}
		if got := call(t, session, "import_document", oversized); !got.IsError {
			t.Fatal("MCP import accepted more than 2 MiB")
		}
	}

	for _, tt := range []struct {
		name, host, origin, token string
		status                    int
	}{
		{"missing", "", "", "", http.StatusUnauthorized},
		{"invalid", "", "", strings.Repeat("a", 64), http.StatusUnauthorized},
		{"host", "external.example", "", loop.Token, http.StatusForbidden},
		{"origin", "", "https://external.example", loop.Token, http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, loop.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.status || res.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("unexpected status %d", res.StatusCode)
			}
		})
	}
}

func TestScopedActivityAndStaleOwner(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "workspace-owner.json"), []byte(`{"pid":2147483647,"url":"stale"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ReadOwner(dir); err == nil {
		t.Fatal("dead PID accepted")
	}
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	d, err := app.ReadOwner(dir)
	if err != nil || d.PID != os.Getpid() || d.URL != "" {
		t.Fatalf("stale descriptor was not replaced: %v", err)
	}
	if err := RunStdio(t.Context(), dir, nil); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("standalone busy: %v", err)
	}
	w, exports, _ := testWorkspace(t, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	events := make(chan ai.Event, 8)
	access, revoke := loop.Grant(t.Context(), true, nil, func(e ai.Event) { events <- e })
	defer revoke()

	// Default Search Mode on a read-only grant resolves inner tool names and redacts secrets in chat activity.
	searchSession := overHTTP(t, access.URL, access.Token)
	searchCat := catalog(t, searchSession)
	wantTools(t, searchCat, hybridRead...)
	successful(t, searchSession, "call_tool", `{"name":"edzet_get_workspace","arguments":{}}`)
	for _, status := range []string{"Running", "Done"} {
		e := <-events
		if e.ToolName != "edzet_get_workspace" || e.Status != status || e.CallID == "" {
			t.Fatalf("unexpected resolved activity %#v", e)
		}
	}
	if res := call(t, searchSession, "call_tool", `{"name":"edzet_get_project","arguments":{"id":"`+access.Token+`"}}`); !res.IsError {
		t.Fatal("expected failed lookup via call_tool")
	}
	first, last := <-events, <-events
	if first.ToolName != "edzet_get_project" || first.CallID != last.CallID || last.Status != "Failed" || strings.Contains(first.Arguments, access.Token) {
		t.Fatalf("failed search-mode activity did not resolve, correlate or redact: %#v -> %#v", first, last)
	}

	// ?mode=full read-only catalog still excludes write tools.
	session := overHTTP(t, access.URL+"?mode=full", access.Token)
	readOnly := catalog(t, session)
	for _, write := range []string{"create_document", "duplicate_document", "import_media", "delete_media", "batch", "create_skill", "toggle_skill"} {
		if _, ok := readOnly["edzet_"+write]; ok {
			t.Fatalf("inline catalog advertises %s", write)
		}
	}
	for _, read := range []string{"search_documents", "list_media", "get_document", "list_revisions", "list_skills", "read_skill", "read_skill_file"} {
		if _, ok := readOnly["edzet_"+read]; !ok {
			t.Fatalf("inline catalog lacks %s", read)
		}
	}
	successful(t, session, "get_workspace", "{}")
	for _, status := range []string{"Running", "Done"} {
		e := <-events
		if e.ToolName != "edzet_get_workspace" || e.Status != status || e.CallID == "" {
			t.Fatalf("unexpected activity %#v", e)
		}
	}
	result := call(t, session, "get_project", `{"id":"`+access.Token+`"}`)
	if !result.IsError {
		t.Fatal("expected failed lookup")
	}
	first, last = <-events, <-events
	if first.CallID != last.CallID || last.Status != "Failed" || strings.Contains(first.Arguments, access.Token) {
		t.Fatal("failed activity did not correlate or redact")
	}
	revoke()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, access.URL, nil)
	req.Header.Set("Authorization", "Bearer "+access.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatal("revoked capability accepted")
	}
}

func TestSearchDuplicateAndMediaTools(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	session := stdioFull(t, t.TempDir())
	decode := func(target any, name string, args map[string]any) {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(successful(t, session, name, string(raw)), target); err != nil {
			t.Fatal(err)
		}
	}
	failed := func(name string, args map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		result := call(t, session, name, string(raw))
		if !result.IsError {
			t.Fatalf("%s %s should fail", name, raw)
		}
		return result.Content[0].(*sdk.TextContent).Text
	}
	var projects page[model.Project]
	decode(&projects, "list_projects", map[string]any{})
	project := projects.Items[0].ID
	var doc model.Document
	decode(&doc, "create_document", map[string]any{"projectId": project, "kind": "note", "title": "Harbour",
		"body": "Boats in the Lagoon.\n\n![Cover](assets/cover%20art.png)"})
	if !strings.Contains(failed("create_document", map[string]any{"projectId": project, "kind": "note", "customTypeId": "x"}), "customTypeId") {
		t.Fatal("create_document still accepts customTypeId")
	}

	var hits page[model.DocumentMatch]
	decode(&hits, "search_documents", map[string]any{"query": "lagoon", "limit": 5})
	if len(hits.Items) != 1 || hits.Items[0].ID != doc.ID || !hits.Items[0].BodyMatch || !strings.Contains(hits.Items[0].Snippet, "Lagoon") {
		t.Fatalf("search = %+v", hits)
	}
	failed("search_documents", map[string]any{"query": ""})

	var copied model.Document
	decode(&copied, "duplicate_document", map[string]any{"id": doc.ID})
	if copied.Title != "Harbour (Copy)" || copied.Body != doc.Body {
		t.Fatalf("duplicate = %+v", copied)
	}
	if raw, err := os.ReadFile(filepath.Join(vaultDir, "Harbour (Copy).edzet")); err != nil || !strings.Contains(string(raw), copied.ID) {
		t.Fatalf("duplicate file: %v", err)
	}

	var imported mediaImport
	decode(&imported, "import_media", map[string]any{"filename": "cover art.png", "dataBase64": base64.StdEncoding.EncodeToString([]byte("png bytes"))})
	if imported.Path != "assets/cover art.png" || imported.Markdown != "![cover art](assets/cover%20art.png)" {
		t.Fatalf("import = %+v", imported)
	}
	decode(&imported, "import_media", map[string]any{"filename": "unused.mp3", "dataBase64": base64.StdEncoding.EncodeToString([]byte("audio"))})
	failed("import_media", map[string]any{"filename": "../escape.png", "dataBase64": "YQ=="})
	failed("import_media", map[string]any{"filename": "script.sh", "dataBase64": "YQ=="})
	failed("import_media", map[string]any{"filename": "big.png", "dataBase64": base64.StdEncoding.EncodeToString(make([]byte, 8<<20+3))})

	var media page[model.MediaItem]
	decode(&media, "list_media", map[string]any{})
	if len(media.Items) != 2 || media.Items[0].Name != "cover art.png" || media.Items[0].Orphan || len(media.Items[0].DocumentIDs) != 2 ||
		media.Items[0].Size != 9 || media.Items[0].Kind != "image" || !media.Items[1].Orphan || media.Items[1].MIME != "audio/mpeg" {
		t.Fatalf("media = %+v", media)
	}
	if !strings.Contains(failed("delete_media", map[string]any{"path": "assets/cover art.png"}), "used by 2") {
		t.Fatal("referenced media was deleted without force")
	}
	for _, path := range []string{"../escape.png", "assets/../Harbour.edzet", "Harbour.edzet", "assets/missing.png", "assets/sub/x.png"} {
		failed("delete_media", map[string]any{"path": path, "force": true})
	}
	decode(&operationResult{}, "delete_media", map[string]any{"path": "assets/unused.mp3"})
	decode(&operationResult{}, "delete_media", map[string]any{"path": "assets/cover art.png", "force": true})
	decode(&media, "list_media", map[string]any{})
	if len(media.Items) != 0 {
		t.Fatalf("deleted media still listed: %+v", media)
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "Harbour.edzet")); err != nil {
		t.Fatalf("media deletion touched a document: %v", err)
	}
	failed("batch", map[string]any{"commands": []map[string]any{{"operation": "create_glossary_entry", "target": map[string]any{"id": "x", "version": 1}}}})
	var event app.WorkspaceChangedEvent
	decode(&event, "batch", map[string]any{"commands": []map[string]any{{"operation": "duplicate_document", "target": map[string]any{"id": doc.ID, "version": doc.Version}}}})
	if len(event.DocumentIDs) != 1 {
		t.Fatalf("batch duplicate = %+v", event)
	}
}

func TestPluginTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	var changes []plugins.ChangedEvent
	manager := plugins.NewManager(dir, func(event plugins.ChangedEvent) { changes = append(changes, event) })
	loop, err := StartLoopback(w, exports, manager, skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	var listed page[plugins.Plugin]
	// A new registry holds only the built-in plugins: Browser, HTML Design,
	// OpenRouter, OpenRouter Voice, Whisper Voice and the default-on skill plugins start enabled, the opt-in starters disabled.
	if err := json.Unmarshal(successful(t, session, "list_plugins", "{}"), &listed); err != nil || len(listed.Items) != 21 {
		t.Fatalf("new registry: %+v, %v", listed, err)
	}
	for _, item := range listed.Items {
		wantEnabled := item.ID == plugins.Browser || item.ID == plugins.HTMLDesign || item.ID == "openrouter" || item.ID == "openrouter-voice" || item.ID == "slide-design" || item.ID == "whisper-voice" || (plugins.SkillOwner(item.ID) == item.ID && item.ID != "data-notebook" && item.ID != plugins.Dhivehi && item.ID != "writing-styles")
		if item.Source != plugins.SourceBundled || item.Enabled != wantEnabled {
			t.Fatalf("built-in plugin: %+v", item)
		}
	}
	source := t.TempDir()
	for name, content := range map[string]string{
		plugins.ManifestName: `{"id":"word-count","name":"Word Count","version":"1.2.0"}`, "index.js": "export function activate() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := manager.AddLocal(source); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(successful(t, session, "list_plugins", "{}"), &listed); err != nil || len(listed.Items) != 22 ||
		listed.Items[21].ID != "word-count" || listed.Items[21].Source != plugins.SourceLocal || !listed.Items[21].Enabled {
		t.Fatalf("listed plugin: %+v, %v", listed, err)
	}
	var plugin plugins.Plugin
	if err := json.Unmarshal(successful(t, session, "disable_plugin", `{"id":"word-count"}`), &plugin); err != nil || plugin.Enabled {
		t.Fatalf("disable: %+v, %v", plugin, err)
	}
	if current, err := manager.Get("word-count"); err != nil || current.Enabled {
		t.Fatalf("disable did not reach the registry: %+v, %v", current, err)
	}
	if err := json.Unmarshal(successful(t, session, "enable_plugin", `{"id":"word-count"}`), &plugin); err != nil || !plugin.Enabled {
		t.Fatalf("enable: %+v, %v", plugin, err)
	}
	if result := call(t, session, "enable_plugin", `{"id":"missing"}`); !result.IsError ||
		!strings.Contains(result.Content[0].(*sdk.TextContent).Text, `"not_found"`) {
		t.Fatalf("unknown plugin: %+v", result.Content)
	}
	if len(changes) != 3 || changes[1].Operation != "disable" || changes[2].Operation != "enable" || changes[2].PluginID != "word-count" {
		t.Fatalf("change events: %+v", changes)
	}

	// Read-only inline runs can list plugins but cannot switch them.
	access, revoke := loop.Grant(t.Context(), true, nil, func(ai.Event) {})
	defer revoke()
	readOnly := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))
	if _, ok := readOnly["edzet_list_plugins"]; !ok {
		t.Fatal("read-only catalog lacks list_plugins")
	}
	for _, name := range []string{"edzet_list_plugins", "edzet_get_plugin", "edzet_read_plugin_file", "edzet_list_plugin_tools"} {
		if _, ok := readOnly[name]; !ok {
			t.Fatalf("read-only catalog lacks %s", name)
		}
	}
	for _, name := range []string{"edzet_enable_plugin", "edzet_disable_plugin", "edzet_create_plugin",
		"edzet_update_plugin_file", "edzet_reload_plugins", "edzet_call_plugin_tool"} {
		if _, ok := readOnly[name]; ok {
			t.Fatalf("read-only catalog advertises %s", name)
		}
	}
}

// TestPluginAuthoringTools covers the tools AI chat uses to build plugins and
// to run the tools that loaded plugins expose.
func TestPluginAuthoringTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	var changes []string
	manager := plugins.NewManager(dir, func(event plugins.ChangedEvent) { changes = append(changes, event.Operation+":"+event.PluginID) })
	loop, err := StartLoopback(w, exports, manager, skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	failed := func(name, arguments, code string) {
		t.Helper()
		result := call(t, session, name, arguments)
		if !result.IsError || !strings.Contains(result.Content[0].(*sdk.TextContent).Text, `"`+code+`"`) {
			t.Fatalf("%s %s: %+v", name, arguments, result.Content)
		}
	}

	// The built-in plugins are readable examples.
	var file struct{ ID, Path, Content string }
	if err := json.Unmarshal(successful(t, session, "read_plugin_file", `{"id":"reading-stats","path":"index.js"}`), &file); err != nil ||
		!strings.Contains(file.Content, "registerTool") {
		t.Fatalf("read built-in file: %+v, %v", file, err)
	}
	failed("read_plugin_file", `{"id":"reading-stats","path":"../toc-generator/index.js"}`, "validation")
	failed("update_plugin_file", `{"id":"reading-stats","path":"index.js","content":"x"}`, "validation")

	var plugin plugins.Plugin
	created := `{"id":"word-goal","name":"Word Goal","entryCode":"export function activate(api) { api.ai.registerTool({ name: 'goal', description: 'Daily goal', execute: () => 500 }) }"}`
	if err := json.Unmarshal(successful(t, session, "create_plugin", created), &plugin); err != nil ||
		plugin.Source != plugins.SourceCustom || plugin.Enabled || !plugin.PendingReview || plugin.Author != "AI chat" {
		t.Fatalf("create: %+v, %v", plugin, err)
	}
	// An MCP client cannot turn on code the user has not reviewed.
	failed("enable_plugin", `{"id":"word-goal"}`, "unauthorized")
	if plugin, err := manager.Get("word-goal"); err != nil || plugin.Enabled || !plugin.PendingReview {
		t.Fatalf("refused enable changed the plugin: %+v, %v", plugin, err)
	}
	// The user reviews and enables it in Plugins Studio.
	if plugin, err := manager.SetEnabled("word-goal", true); err != nil || !plugin.Enabled || plugin.PendingReview {
		t.Fatalf("enable after review: %+v, %v", plugin, err)
	}
	failed("create_plugin", created, "conflict")
	failed("create_plugin", `{"id":"../escape","name":"x","entryCode":"export function activate() {}"}`, "validation")
	if _, err := os.Lstat(filepath.Join(dir, "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("create_plugin wrote outside the plugins folder: %v", err)
	}
	var detail plugins.PluginDetail
	if err := json.Unmarshal(successful(t, session, "get_plugin", `{"id":"word-goal"}`), &detail); err != nil ||
		!detail.Editable || len(detail.Files) != 2 {
		t.Fatalf("get_plugin: %+v, %v", detail, err)
	}
	if err := json.Unmarshal(successful(t, session, "update_plugin_file", `{"id":"word-goal","path":"styles.css","content":".goal { color: var(--accent) }"}`), &plugin); err != nil ||
		plugin.Revision != 3 || plugin.Enabled || !plugin.PendingReview {
		t.Fatalf("update file must pause the plugin for review: %+v, %v", plugin, err)
	}
	failed("enable_plugin", `{"id":"word-goal"}`, "unauthorized")
	failed("update_plugin_file", `{"id":"word-goal","path":"../../escape.js","content":"x"}`, "validation")
	failed("update_plugin_file", `{"id":"word-goal","path":"run.sh","content":"x"}`, "validation")
	if err := json.Unmarshal(successful(t, session, "read_plugin_file", `{"id":"word-goal","path":"styles.css"}`), &file); err != nil ||
		file.Content != ".goal { color: var(--accent) }" {
		t.Fatalf("read back: %+v, %v", file, err)
	}
	successful(t, session, "reload_plugins", `{"id":"word-goal"}`)
	successful(t, session, "reload_plugins", `{}`)
	if got := strings.Join(changes, " "); got != "create:word-goal enable:word-goal pending_review:word-goal reload:word-goal reload:" {
		t.Fatalf("change events: %s", got)
	}
	// The user approves the changed file, which turns the plugin back on.
	if plugin, err := manager.SetEnabled("word-goal", true); err != nil || !plugin.Enabled || plugin.PendingReview {
		t.Fatalf("enable after file review: %+v, %v", plugin, err)
	}

	// The bundled analyzer runs without a webview. The added goal tool needs one.
	if err := manager.SyncTools([]plugins.Tool{{PluginID: "word-goal", Name: "goal", Description: "Daily goal"}}); err != nil {
		t.Fatal(err)
	}
	var tools page[plugins.Tool]
	if err := json.Unmarshal(successful(t, session, "list_plugin_tools", "{}"), &tools); err != nil ||
		len(tools.Items) != 1 || tools.Items[0].Name != "goal" {
		t.Fatalf("list tools: %+v, %v", tools, err)
	}
	failed("call_plugin_tool", `{"pluginId":"word-goal","name":"goal"}`, "unavailable")
	manager.SetToolDispatcher(func(call plugins.ToolCallEvent) {
		go func() { _ = manager.ResolveToolCall(call.CallID, `{"goal":500}`, "") }()
	})
	var result struct {
		PluginID string         `json:"pluginId"`
		Result   map[string]any `json:"result"`
	}
	if err := json.Unmarshal(successful(t, session, "call_plugin_tool", `{"pluginId":"word-goal","name":"goal","arguments":{}}`), &result); err != nil ||
		result.PluginID != "word-goal" || result.Result["goal"] != float64(500) {
		t.Fatalf("call tool: %+v, %v", result, err)
	}
	failed("call_plugin_tool", `{"pluginId":"word-goal","name":"missing"}`, "not_found")
	successful(t, session, "disable_plugin", `{"id":"word-goal"}`)
	if err := json.Unmarshal(successful(t, session, "list_plugin_tools", "{}"), &tools); err != nil || len(tools.Items) != 0 {
		t.Fatalf("tools of a disabled plugin: %+v, %v", tools, err)
	}
	failed("call_plugin_tool", `{"pluginId":"word-goal","name":"goal"}`, "not_found")
}

// A grant is made for every chat turn and inline action, so it must not
// rebuild tool schemas or the unused Full Mode server.
func BenchmarkLoopbackGrant(b *testing.B) {
	b.Setenv("EDZET_VAULT_DIR", b.TempDir())
	dir := b.TempDir()
	w, exports, _ := testWorkspace(b, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = loop.Close() })
	emit := func(ai.Event) {}
	for _, readOnly := range []bool{false, true} {
		b.Run(fmt.Sprintf("readOnly=%v", readOnly), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, revoke := loop.Grant(b.Context(), readOnly, nil, emit)
				revoke()
			}
		})
	}
}

func TestGrantSharesCatalogAndBuildsFullModeLazily(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	handlers := func(token string) *modeHandlers {
		loop.mu.Lock()
		defer loop.mu.Unlock()
		return loop.runs[token].handlers
	}

	write, revokeWrite := loop.Grant(t.Context(), false, nil, nil)
	defer revokeWrite()
	read, revokeRead := loop.Grant(t.Context(), true, nil, nil)
	defer revokeRead()
	again, revokeAgain := loop.Grant(t.Context(), true, nil, nil)
	defer revokeAgain()
	if handlers(write.Token).cat != loop.rootCatalog || handlers(read.Token).cat != handlers(again.Token).cat {
		t.Fatal("runs without attachments must share the base catalogs")
	}
	if handlers(read.Token).cat == loop.rootCatalog || !handlers(read.Token).cat.readOnly {
		t.Fatal("a read-only run must use the read-only catalog")
	}
	attached, revokeAttached := loop.Grant(t.Context(), true, []ai.AttachedFile{{ChatAttachment: ai.ChatAttachment{Path: "note.txt"}}}, nil)
	defer revokeAttached()
	if cat := handlers(attached.Token).cat; cat == handlers(read.Token).cat || cat.byName["edzet_read_attachment"] == nil {
		t.Fatal("a run with attachments needs its own catalog")
	}
	if handlers(read.Token).cat.byName["edzet_read_attachment"] != nil {
		t.Fatal("attachment tool leaked into the shared catalog")
	}

	// Search Mode never builds the flat server; ?mode=full builds it once.
	wantTools(t, catalog(t, overHTTP(t, read.URL, read.Token)), hybridRead...)
	if handlers(read.Token).full != nil {
		t.Fatal("Full Mode server was built without a ?mode=full request")
	}
	full := catalog(t, overHTTP(t, read.URL+"?mode=full", read.Token))
	if full["edzet_get_workspace"] == "" || full["edzet_create_document"] != "" {
		t.Fatalf("read-only full catalog is wrong: %d tools", len(full))
	}
	built := handlers(read.Token).full
	if built == nil {
		t.Fatal("Full Mode server was not built on demand")
	}
	catalog(t, overHTTP(t, read.URL+"?mode=full", read.Token))
	if handlers(read.Token).full != built {
		t.Fatal("Full Mode server was rebuilt")
	}

	// Schemas are derived once per input type and shared.
	a := buildCatalog(w, exports, loop.plugins, loop.skills, nil, false).byName["edzet_get_document"]
	if reflect.ValueOf(a.inputSchema).Pointer() != reflect.ValueOf(loop.rootCatalog.byName["edzet_get_document"].inputSchema).Pointer() {
		t.Fatal("input schema was rebuilt for a second catalog")
	}
}
