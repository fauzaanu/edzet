package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/app"
	"edzet/internal/plugins"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDynamicValidationHeadlessFullModeAndRevisionRefresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	w := app.NewWorkspace(s, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	w.SetPluginDocumentKinds(pm.ListDocumentKinds)
	exports := app.NewExports(w, dir)

	loop, err := StartLoopback(w, exports, pm, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	// Install a local plugin with a headless tool that has a strict inputSchema.
	pluginDir := filepath.Join(t.TempDir(), "headless-wc")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"apiVersion": 1,
		"id": "headless-wc",
		"name": "Headless Word Counter",
		"version": "1.0.0",
		"description": "Counts words headlessly",
		"permissions": ["ai:tools"],
		"headlessTools": [{
			"name": "count_words",
			"description": "Count words in text",
			"handler": "word_count",
			"inputSchema": {
				"type": "object",
				"required": ["text"],
				"properties": {
					"text": {"type": "string", "minLength": 1}
				},
				"additionalProperties": false
			}
		}]
	}`
	if err := os.WriteFile(filepath.Join(pluginDir, "edzet-plugin.json"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte("export function activate() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := pm.AddLocal(pluginDir); err != nil {
		t.Fatal(err)
	}

	// Full-mode catalog refreshes automatically via ToolsRevision() and exposes edzet_plugin_headless-wc__count_words.
	fullSession := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	tools := catalog(t, fullSession)
	if _, ok := tools["edzet_plugin_headless-wc__count_words"]; !ok {
		t.Fatalf("full mode missing headless plugin tool; have %d tools", len(tools))
	}

	// Calling with valid input executes headlessly without any webview dispatcher!
	res, err := fullSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_plugin_headless-wc__count_words",
		Arguments: map[string]any{"text": "hello edzet plugins"},
	})
	if err != nil || res.IsError {
		t.Fatalf("headless full-mode call failed: res=%+v err=%v", res, err)
	}
	var out pluginToolResult
	if err := json.Unmarshal([]byte(res.Content[0].(*sdk.TextContent).Text), &out); err != nil {
		t.Fatal(err)
	}
	m, _ := out.Result.(map[string]any)
	if m["words"] != float64(3) {
		t.Fatalf("headless word_count result = %+v", out.Result)
	}

	// Invalid input is rejected by ValidateToolInput in both full mode and edzet_call_plugin_tool.
	badRes, err := fullSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_plugin_headless-wc__count_words",
		Arguments: map[string]any{},
	})
	if err != nil || !badRes.IsError {
		t.Fatalf("expected validation error for missing required text, got res=%+v err=%v", badRes, err)
	}
	badCallPlugin, err := fullSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_call_plugin_tool",
		Arguments: map[string]any{"pluginId": "headless-wc", "name": "count_words", "arguments": map[string]any{"text": ""}},
	})
	if err != nil || !badCallPlugin.IsError {
		t.Fatalf("expected validation error via edzet_call_plugin_tool, got res=%+v err=%v", badCallPlugin, err)
	}

	// Disabling the plugin bumps ToolsRevision() and removes the tool from full mode immediately.
	if _, err := pm.SetEnabled("headless-wc", false); err != nil {
		t.Fatal(err)
	}
	fullAfterDisable := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	if _, ok := catalog(t, fullAfterDisable)["edzet_plugin_headless-wc__count_words"]; ok {
		t.Fatal("disabled plugin tool still advertised in full mode")
	}

	// Document meta & kinds round-trip over MCP.
	docRaw := successful(t, fullAfterDisable, "create_document", `{"projectId":"`+opened.Workspace.ID+`","kind":"deck","title":"MCP Deck"}`)
	var created struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(docRaw, &created); err != nil || created.Kind != "deck" {
		t.Fatalf("create_document custom kind = %s, %v", docRaw, err)
	}
	successful(t, fullAfterDisable, "set_document_meta", `{"documentId":"`+created.ID+`","namespace":"deck","data":{"aspect":"16:9"}}`)
	metaRaw := successful(t, fullAfterDisable, "get_document_meta", `{"documentId":"`+created.ID+`","namespace":"deck"}`)
	var gotMeta map[string]any
	if err := json.Unmarshal(metaRaw, &gotMeta); err != nil || gotMeta["aspect"] != "16:9" {
		t.Fatalf("get_document_meta = %s, %v", metaRaw, err)
	}
}
