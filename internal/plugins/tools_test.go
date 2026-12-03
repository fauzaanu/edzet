package plugins

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"fusedocs/internal/model"
)

func TestPluginToolsBridgeToTheWebview(t *testing.T) {
	manager, _ := newManager(t)
	for _, manifest := range []string{`{"id":"alpha","name":"Alpha"}`, `{"id":"beta","name":"Beta"}`} {
		if _, err := manager.AddLocal(writePlugin(t, manifest, nil)); err != nil {
			t.Fatal(err)
		}
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	if err := manager.SyncTools([]Tool{
		{PluginID: "beta", Name: "shout", Description: " Uppercases text ", InputSchema: schema},
		{PluginID: "alpha", Name: "count_words", Description: "Counts words"},
	}); err != nil {
		t.Fatal(err)
	}
	tools := manager.Tools()
	if len(tools) != 2 || tools[0].PluginID != "alpha" || tools[1].Description != "Uppercases text" ||
		!reflect.DeepEqual(tools[0].InputSchema, map[string]any{"type": "object"}) {
		t.Fatalf("catalog: %+v", tools)
	}

	// Invalid catalogs are refused whole and leave the previous one in place.
	for name, catalog := range map[string][]Tool{
		"bad plugin id":   {{PluginID: "../x", Name: "a", Description: "x"}},
		"camel case name": {{PluginID: "alpha", Name: "countWords", Description: "x"}},
		"no description":  {{PluginID: "alpha", Name: "a", Description: "  "}},
		"duplicate":       {{PluginID: "alpha", Name: "a", Description: "x"}, {PluginID: "alpha", Name: "a", Description: "y"}},
		"huge schema":     {{PluginID: "alpha", Name: "a", Description: "x", InputSchema: map[string]any{"pad": strings.Repeat("p", maxSchemaBytes)}}},
		"too many":        make([]Tool, maxTools+1),
	} {
		if err := manager.SyncTools(catalog); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(manager.Tools()) != 2 {
		t.Fatalf("a refused catalog replaced the tools: %+v", manager.Tools())
	}

	// Without the desktop app no call can run.
	_, err := manager.CallTool(context.Background(), "alpha", "count_words", nil)
	wantCode(t, err, model.ErrUnavailable)

	var dispatched []ToolCallEvent
	manager.SetToolDispatcher(func(call ToolCallEvent) {
		dispatched = append(dispatched, call)
		switch call.Name {
		case "count_words":
			go func() { _ = manager.ResolveToolCall(call.CallID, `{"words":2}`, "") }()
		case "shout":
			go func() { _ = manager.ResolveToolCall(call.CallID, "", " exploded ") }()
		}
	})
	result, err := manager.CallTool(context.Background(), "alpha", "count_words", map[string]any{"text": "two words"})
	if err != nil || !reflect.DeepEqual(result, map[string]any{"words": float64(2)}) {
		t.Fatalf("call: %v, %v", result, err)
	}
	if len(dispatched) != 1 || len(dispatched[0].CallID) != 32 || dispatched[0].Arguments["text"] != "two words" {
		t.Fatalf("dispatched: %+v", dispatched)
	}
	if _, err := manager.CallTool(context.Background(), "beta", "shout", nil); !errors.Is(err, model.ErrUnavailable) ||
		!strings.Contains(err.Error(), "exploded") {
		t.Fatalf("failed tool: %v", err)
	}
	wantCode(t, ignore(manager.CallTool(context.Background(), "alpha", "shout", nil)), model.ErrNotFound)
	wantCode(t, manager.ResolveToolCall("unknown", "{}", ""), model.ErrNotFound)

	// A tool that never answers times out, and a cancelled request stops waiting.
	manager.toolTimeout = 20 * time.Millisecond
	if err := manager.SyncTools(append(tools, Tool{PluginID: "alpha", Name: "hang", Description: "Never answers"})); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.CallTool(context.Background(), "alpha", "hang", nil); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatalf("timeout: %v", err)
	}
	manager.toolTimeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := manager.CallTool(ctx, "alpha", "hang", nil); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("cancelled: %v", err)
	}
	manager.toolMu.Lock()
	pending := len(manager.pendingCalls)
	manager.toolMu.Unlock()
	if pending != 0 {
		t.Fatalf("%d calls still pending", pending)
	}
	// A late answer for a finished call is refused.
	wantCode(t, manager.ResolveToolCall(dispatched[len(dispatched)-1].CallID, "{}", ""), model.ErrNotFound)

	// Disabling a plugin hides its tools at once, before the webview resyncs.
	if _, err := manager.SetEnabled("alpha", false); err != nil {
		t.Fatal(err)
	}
	if tools := manager.Tools(); len(tools) != 1 || tools[0].PluginID != "beta" {
		t.Fatalf("tools of a disabled plugin: %+v", tools)
	}
	wantCode(t, ignore(manager.CallTool(context.Background(), "alpha", "count_words", nil)), model.ErrNotFound)
	if err := manager.Remove("beta"); err != nil {
		t.Fatal(err)
	}
	if tools := manager.Tools(); len(tools) != 0 {
		t.Fatalf("tools of a removed plugin: %+v", tools)
	}
}

func TestToolResultsAreBoundedJSON(t *testing.T) {
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, validManifest, nil)); err != nil {
		t.Fatal(err)
	}
	if err := manager.SyncTools([]Tool{{PluginID: "hello-world", Name: "echo", Description: "Echoes"}}); err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{}
	manager.SetToolDispatcher(func(call ToolCallEvent) {
		answer := answers[call.Arguments["case"].(string)]
		go func() { _ = manager.ResolveToolCall(call.CallID, answer, "") }()
	})
	answers["invalid"] = "{not json"
	answers["huge"] = `"` + strings.Repeat("x", maxResultBytes) + `"`
	answers["empty"] = ""
	for name, want := range map[string]string{"invalid": "not valid JSON", "huge": "512 KiB"} {
		if _, err := manager.CallTool(context.Background(), "hello-world", "echo", map[string]any{"case": name}); err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if result, err := manager.CallTool(context.Background(), "hello-world", "echo", map[string]any{"case": "empty"}); err != nil || result != nil {
		t.Fatalf("empty result: %v, %v", result, err)
	}
}
