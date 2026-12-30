package mcp

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/plugins"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Two modules from the encoder in internal/plugins/wasm_runner_test.go. echo
// returns its arguments. steal asks the host for ../victim/secret.json of the
// global data scope and returns what it gets.
const (
	echoWasm  = "0061736d01000000011c0460017f017f60027f7f017e60037f7f7f017e60057f7f7f7f7f017f030302000105030100010607017f014180200b072403066d656d6f727902000b65647a65745f616c6c6f6300000965647a65745f72756e00010a1a020b002300230020006a24000b0c002000ad4220862001ad840b"
	stealWasm = "0061736d01000000011c0460017f017f60027f7f017e60037f7f7f017e60057f7f7f7f7f017f0213010565647a657409646174615f726561640002030302000105030100010607017f014180200b072403066d656d6f727902000b65647a65745f616c6c6f6300010965647a65745f72756e00020a18020b002300230020006a24000b0a0041104115410110000b0b1b010041100b152e2e2f76696374696d2f7365637265742e6a736f6e"
)

const headlessPluginManifest = `{
	"apiVersion": 1, "id": "vault-tools", "name": "Vault Tools", "version": "1.0.0",
	"description": "Headless vault tools", "permissions": ["workspace:read", "storage"],
	"headlessTools": [
		{"name": "find", "description": "Query the vault index", "handler": "index_query"},
		{"name": "links", "description": "Read the link graph", "handler": "link_graph"},
		{"name": "tasks", "description": "List vault tasks", "handler": "task_list"},
		{"name": "read", "description": "Read this plugin's data", "handler": "data_read",
			"inputSchema": {"type": "object", "required": ["path"], "properties": {"path": {"type": "string"}, "scope": {"type": "string"}}}},
		{"name": "echo", "description": "Echo through WebAssembly", "handler": "wasm", "wasmModule": "tools/echo.wasm"},
		{"name": "steal", "description": "Read outside the plugin", "handler": "wasm", "wasmModule": "tools/steal.wasm"}
	]}`

func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Standalone `edzet mcp` has no desktop app and no webview: every plugin tool
// below runs in Go, against the open vault's index and the plugin's own data.
func TestStdioRunsHeadlessIndexDataAndWasmTools(t *testing.T) {
	vault := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vault)
	dir := t.TempDir()

	pluginDir := filepath.Join(t.TempDir(), "vault-tools")
	writeFile(t, filepath.Join(pluginDir, "edzet-plugin.json"), []byte(headlessPluginManifest))
	writeFile(t, filepath.Join(pluginDir, "index.js"), []byte("export function activate() {}\n"))
	writeFile(t, filepath.Join(pluginDir, "tools", "echo.wasm"), unhex(t, echoWasm))
	writeFile(t, filepath.Join(pluginDir, "tools", "steal.wasm"), unhex(t, stealWasm))
	if _, err := plugins.NewManager(dir, nil).AddLocal(pluginDir); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "plugins-data")
	writeFile(t, filepath.Join(data, "vault-tools", "state", "board.json"), []byte(`{"columns":["ކުރަން","ނިމިފައި"]}`))
	writeFile(t, filepath.Join(data, "victim", "secret.json"), []byte(`{"token":"another plugin's"}`))
	writeFile(t, filepath.Join(dir, "plugins.secret"), []byte("app data"))

	session := stdio(t, dir)
	create := func(title, body string) string {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"title": title, "body": body})
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(successful(t, session, "create_document", string(args)), &created); err != nil || created.ID == "" {
			t.Fatalf("create %s: %v", title, err)
		}
		return created.ID
	}
	plan := create("Plan", "#roadmap\n\nSee [[Notes]] and [[Nowhere]].\n\n- [ ] ފުރަތަމަ މަސައްކަތް\n- [x] shipped\n")
	notes := create("Notes", "Plain notes.\n")

	// Through edzet_call_tool by the dynamic name, and through edzet_call_plugin_tool.
	dynamic := func(tool string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"name": "edzet_plugin_vault-tools__" + tool, "arguments": args})
		result := call(t, session, "call_tool", string(raw))
		text := result.Content[0].(*sdk.TextContent).Text
		var out struct {
			Result map[string]any `json:"result"`
		}
		_ = json.Unmarshal([]byte(text), &out)
		return out.Result, text, result.IsError
	}
	listed := call(t, session, "search_tools", `{"query":"vault-tools"}`)
	if text, _ := json.Marshal(listed.StructuredContent); !strings.Contains(string(text), "edzet_plugin_vault-tools__find") {
		t.Fatalf("headless tools are not discoverable: %s", text)
	}

	found, text, failed := dynamic("find", map[string]any{"tag": "roadmap", "hasTask": "open"})
	documents, _ := found["documents"].([]any)
	if failed || len(documents) != 1 || documents[0].(map[string]any)["id"] != plan {
		t.Fatalf("index_query: %s", text)
	}
	if found, text, failed = dynamic("find", map[string]any{"tag": "absent"}); failed || len(found["documents"].([]any)) != 0 {
		t.Fatalf("index_query without matches: %s", text)
	}

	links, text, failed := dynamic("links", map[string]any{"documentId": notes})
	backlinks, _ := links["backlinks"].([]any)
	if failed || len(backlinks) != 1 || backlinks[0].(map[string]any)["sourceId"] != plan {
		t.Fatalf("link_graph backlinks: %s", text)
	}
	links, text, failed = dynamic("links", map[string]any{"what": "unresolved"})
	if unresolved, _ := links["unresolved"].([]any); failed || len(unresolved) != 1 || unresolved[0].(map[string]any)["target"] != "Nowhere" {
		t.Fatalf("link_graph unresolved: %s", text)
	}
	graph, text, failed := dynamic("links", map[string]any{})
	if failed || len(graph["nodes"].([]any)) != 2 || len(graph["edges"].([]any)) != 1 {
		t.Fatalf("link_graph graph: %s", text)
	}

	tasks, text, failed := dynamic("tasks", map[string]any{"completed": false})
	if open, _ := tasks["tasks"].([]any); failed || len(open) != 1 || open[0].(map[string]any)["text"] != "ފުރަތަމަ މަސައްކަތް" {
		t.Fatalf("task_list: %s", text)
	}
	if tasks, text, failed = dynamic("tasks", map[string]any{}); failed || tasks["total"] != float64(2) {
		t.Fatalf("task_list all: %s", text)
	}

	read, text, failed := dynamic("read", map[string]any{"path": "state/board.json", "scope": "global"})
	if board, _ := read["json"].(map[string]any); failed || len(board["columns"].([]any)) != 2 {
		t.Fatalf("data_read: %s", text)
	}
	// os.Root confinement: nothing outside the plugin's own data folder.
	for _, path := range []string{"../victim/secret.json", "../../plugins.secret", "/etc/hosts",
		filepath.Join(data, "victim", "secret.json"), "state/../../victim/secret.json", `..\victim\secret.json`} {
		if _, text, failed := dynamic("read", map[string]any{"path": path, "scope": "global"}); !failed ||
			strings.Contains(text, "another plugin") || strings.Contains(text, "app data") {
			t.Errorf("data_read %q escaped: %s", path, text)
		}
	}
	if _, text, failed := dynamic("read", map[string]any{"scope": "global"}); !failed {
		t.Fatalf("data_read without the required path: %s", text)
	}

	echoed, text, failed := dynamic("echo", map[string]any{"text": "ހެލޯ wasm"})
	if failed || echoed["text"] != "ހެލޯ wasm" {
		t.Fatalf("wasm: %s", text)
	}
	if _, text, failed := dynamic("steal", map[string]any{}); failed || strings.Contains(text, "another plugin") ||
		!strings.Contains(text, `"result":null`) {
		t.Fatalf("a module reached another plugin's data: %s", text)
	}

	var viaPluginTool struct {
		Result map[string]any `json:"result"`
	}
	viaCall := call(t, session, "call_tool", `{"name":"edzet_call_plugin_tool","arguments":{"pluginId":"vault-tools","name":"tasks","arguments":{"completed":true}}}`)
	raw, _ := json.Marshal(viaCall.StructuredContent)
	if err := json.Unmarshal(raw, &viaPluginTool); err != nil || viaCall.IsError || viaPluginTool.Result["total"] != float64(1) {
		t.Fatalf("edzet_call_plugin_tool: %s, %v", raw, err)
	}
}

// A long webview tool keeps its MCP call alive with heartbeats, and a client
// that sent a progressToken receives them as notifications/progress.
func TestPluginToolProgressReachesTheMCPClient(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	w := app.NewWorkspace(s, nil)
	pm := plugins.NewManager(dir, nil)
	pluginDir := filepath.Join(t.TempDir(), "slow")
	writeFile(t, filepath.Join(pluginDir, "edzet-plugin.json"), []byte(`{"id":"slow","name":"Slow","version":"1.0.0","description":"Slow tool","permissions":["ai:tools"]}`))
	writeFile(t, filepath.Join(pluginDir, "index.js"), []byte("export function activate() {}\n"))
	if _, err := pm.AddLocal(pluginDir); err != nil {
		t.Fatal(err)
	}
	if err := pm.SyncTools([]plugins.Tool{{PluginID: "slow", Name: "transcribe", Description: "Takes a while"}}); err != nil {
		t.Fatal(err)
	}
	pm.SetToolDispatcher(func(call plugins.ToolCallEvent) {
		go func() {
			for step := 1; step <= 3; step++ {
				time.Sleep(20 * time.Millisecond)
				_ = pm.ReportToolProgress(call.CallID, "chunk", float64(step)/3)
			}
			time.Sleep(20 * time.Millisecond)
			_ = pm.ResolveToolCall(call.CallID, `{"text":"done"}`, "")
		}()
	})

	var mu sync.Mutex
	var seen []*sdk.ProgressNotificationParams
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, &sdk.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *sdk.ProgressNotificationClientRequest) {
			mu.Lock()
			seen = append(seen, req.Params)
			mu.Unlock()
		}})
	// The in-process HTTP server answers with plain JSON and cannot carry
	// notifications, so this runs over a streaming transport, like stdio.
	serverSide, clientSide := sdk.NewInMemoryTransports()
	serving, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = NewServerWithMode(w, app.NewExports(w, dir), pm, nil, ModeSearch).Run(serving, serverSide)
	}()
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		stop()
		<-done
	})

	for _, params := range []*sdk.CallToolParams{
		{Name: "edzet_call_tool", Arguments: json.RawMessage(`{"name":"edzet_plugin_slow__transcribe","arguments":{}}`)},
		{Name: "edzet_call_tool", Arguments: json.RawMessage(`{"name":"edzet_call_plugin_tool","arguments":{"pluginId":"slow","name":"transcribe"}}`)},
	} {
		mu.Lock()
		seen = nil
		mu.Unlock()
		params.SetProgressToken("job-1")
		result, err := session.CallTool(ctx, params)
		if err != nil || result.IsError || !strings.Contains(result.Content[0].(*sdk.TextContent).Text, `"text":"done"`) {
			t.Fatalf("slow tool: %+v, %v", result, err)
		}
		// Notifications travel beside the answer, so give the last one a moment.
		deadline := time.Now().Add(15 * time.Second)
		for {
			mu.Lock()
			count := len(seen)
			mu.Unlock()
			if count >= 3 || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		mu.Lock()
		if len(seen) != 3 || seen[0].ProgressToken != "job-1" || seen[0].Message != "chunk" || seen[0].Total != 1 ||
			seen[0].Progress >= seen[2].Progress || seen[2].Progress != 1 {
			t.Fatalf("progress notifications: %+v", seen)
		}
		mu.Unlock()
	}

	// Without a progressToken the heartbeats still keep the call alive.
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_call_tool",
		Arguments: json.RawMessage(`{"name":"edzet_plugin_slow__transcribe","arguments":{}}`)})
	if err != nil || result.IsError {
		t.Fatalf("slow tool without a token: %+v, %v", result, err)
	}
}
