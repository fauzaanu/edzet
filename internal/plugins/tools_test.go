package plugins

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/model"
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
	good := []Tool{{PluginID: "beta", Name: "shout", Description: " Uppercases text ", InputSchema: schema}, {PluginID: "alpha", Name: "count_words", Description: "Counts words"}}
	if len(tools) != 2 || tools[0].PluginID != "alpha" || tools[1].Description != "Uppercases text" ||
		!reflect.DeepEqual(tools[0].InputSchema, map[string]any{"type": "object"}) {
		t.Fatalf("catalog: %+v", tools)
	}

	// Invalid tools are rejected with an error and named; the valid ones still register.
	for name, catalog := range map[string][]Tool{
		"bad plugin id":   {{PluginID: "../x", Name: "a", Description: "x"}},
		"camel case name": {{PluginID: "alpha", Name: "countWords", Description: "x"}},
		"no description":  {{PluginID: "alpha", Name: "a", Description: "  "}},
		"duplicate":       {{PluginID: "alpha", Name: "a", Description: "x"}, {PluginID: "alpha", Name: "a", Description: "y"}},
		"huge schema":     {{PluginID: "alpha", Name: "a", Description: "x", InputSchema: map[string]any{"pad": strings.Repeat("p", maxSchemaBytes)}}},
	} {
		if err := manager.SyncTools(catalog); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := manager.SyncTools(good); err != nil {
		t.Fatal(err)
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

func TestToolHeartbeatsKeepALongCallAlive(t *testing.T) {
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, validManifest, nil)); err != nil {
		t.Fatal(err)
	}
	if err := manager.SyncTools([]Tool{{PluginID: "hello-world", Name: "work", Description: "Works for a while"}}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Secrets().Set("hello-world", "token", "hunter2-secret"); err != nil {
		t.Fatal(err)
	}
	// Wide enough that a busy two-core CI runner cannot stall a heartbeat
	// past the window: each one has three quarters of it to spare.
	const inactivity = 120 * time.Millisecond
	manager.toolTimeout = inactivity

	// The tool answers after two and a half inactivity windows, with a
	// heartbeat well inside each one.
	var calls sync.Map
	manager.SetToolDispatcher(func(call ToolCallEvent) {
		calls.Store(call.Arguments["mode"], call.CallID)
		switch call.Arguments["mode"] {
		case "heartbeats":
			go func() {
				for step := 1; step <= 10; step++ {
					time.Sleep(inactivity / 4)
					if err := manager.ReportToolProgress(call.CallID, " step with hunter2-secret ", float64(step)/10); err != nil {
						t.Errorf("heartbeat %d: %v", step, err)
					}
				}
				_ = manager.ResolveToolCall(call.CallID, `{"done":true}`, "")
			}()
		case "forever":
			go func() {
				for manager.ReportToolProgress(call.CallID, "still going", -1) == nil {
					time.Sleep(inactivity / 4)
				}
			}()
		}
	})

	var beats []ToolProgress
	ctx := WithToolProgress(context.Background(), func(beat ToolProgress) { beats = append(beats, beat) })
	started := time.Now()
	result, err := manager.CallTool(ctx, "hello-world", "work", map[string]any{"mode": "heartbeats"})
	if err != nil || !reflect.DeepEqual(result, map[string]any{"done": true}) {
		t.Fatalf("long call: %v, %v", result, err)
	}
	if elapsed := time.Since(started); elapsed < 2*inactivity {
		t.Fatalf("the call took %s, which does not outlast the %s inactivity window", elapsed, inactivity)
	}
	if len(beats) == 0 || beats[0].PluginID != "hello-world" || beats[0].Name != "work" ||
		beats[0].Message != "step with [REDACTED]" || beats[0].Fraction <= 0 || beats[len(beats)-1].Fraction > 1 {
		t.Fatalf("heartbeats: %+v", beats)
	}

	// A silent call still times out, after one inactivity window.
	started = time.Now()
	_, err = manager.CallTool(ctx, "hello-world", "work", map[string]any{"mode": "silent"})
	if err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatalf("silent call: %v", err)
	}
	if elapsed := time.Since(started); elapsed < inactivity || elapsed > 20*inactivity {
		t.Fatalf("silent call ended after %s", elapsed)
	}
	// Its heartbeats are refused from then on, as are those of unknown calls.
	silent, _ := calls.Load("silent")
	wantCode(t, manager.ReportToolProgress(silent.(string), "late", 0.5), model.ErrNotFound)
	wantCode(t, manager.ReportToolProgress("unknown", "x", 0), model.ErrNotFound)

	// Heartbeats cannot keep a call alive forever.
	previous := toolCallMaxDuration
	toolCallMaxDuration = 2 * inactivity
	t.Cleanup(func() { toolCallMaxDuration = previous })
	_, err = manager.CallTool(context.Background(), "hello-world", "work", map[string]any{"mode": "forever"})
	if err == nil || !strings.Contains(err.Error(), "ran longer than") {
		t.Fatalf("endless call: %v", err)
	}
	toolCallMaxDuration = previous

	// Odd fractions and long messages are tamed, not passed on.
	beats = nil
	manager.SetToolDispatcher(func(call ToolCallEvent) {
		go func() {
			for _, fraction := range []float64{math.NaN(), -3, 7, 0.25} {
				_ = manager.ReportToolProgress(call.CallID, strings.Repeat("ހ", 2*maxProgressMessage), fraction)
			}
			time.Sleep(inactivity / 4)
			_ = manager.ResolveToolCall(call.CallID, "1", "")
		}()
	})
	if _, err := manager.CallTool(ctx, "hello-world", "work", nil); err != nil {
		t.Fatal(err)
	}
	if len(beats) != 4 || beats[0].Fraction != -1 || beats[1].Fraction != -1 || beats[2].Fraction != -1 || beats[3].Fraction != 0.25 ||
		len([]rune(beats[0].Message)) != maxProgressMessage {
		t.Fatalf("tamed heartbeats: %+v", beats)
	}
	manager.toolMu.Lock()
	pending := len(manager.pendingCalls)
	manager.toolMu.Unlock()
	left := 0
	heartbeats.Range(func(_, _ any) bool { left++; return true })
	if pending != 0 || left != 0 {
		t.Fatalf("%d calls pending, %d heartbeat channels left", pending, left)
	}
}

func TestSyncToolsKeepsValidToolsOnRejection(t *testing.T) {
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, `{"id":"lessonfuse","name":"LessonFuse"}`, nil)); err != nil {
		t.Fatal(err)
	}
	many := make([]Tool, 0, 150)
	for i := range 150 {
		many = append(many, Tool{PluginID: "lessonfuse", Name: fmt.Sprintf("tool_%03d", i), Description: "Lesson plan tool"})
	}
	if err := manager.SyncTools(many); err != nil || len(manager.Tools()) != 150 {
		t.Fatalf("150 tools: %v, %d registered", err, len(manager.Tools()))
	}

	mixed := append([]Tool{{PluginID: "lessonfuse", Name: "BadName", Description: "x"}}, many[:3]...)
	err := manager.SyncTools(mixed)
	if !errors.Is(err, model.ErrValidation) || !strings.Contains(err.Error(), "lessonfuse/BadName") || len(manager.Tools()) != 3 {
		t.Fatalf("mixed: %v, %d registered", err, len(manager.Tools()))
	}

	over := make([]Tool, 0, maxTools+5)
	for i := range maxTools + 5 {
		over = append(over, Tool{PluginID: "lessonfuse", Name: fmt.Sprintf("tool_%04d", i), Description: "x"})
	}
	err = manager.SyncTools(over)
	if !errors.Is(err, model.ErrValidation) || !strings.Contains(err.Error(), "tool_1024") || len(manager.Tools()) != maxTools {
		t.Fatalf("over the cap: %v, %d registered", err, len(manager.Tools()))
	}
}
