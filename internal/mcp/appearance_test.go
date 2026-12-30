package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"testing"

	"edzet/internal/plugins"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAppearanceToolsDesktop(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if err := w.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	if buildCatalog(w, exports, pm, sm, nil, false).byName["edzet_get_appearance"] != nil {
		t.Fatal("headless catalog advertises appearance")
	}
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	screenshot, err := json.Marshal(map[string]any{"mimeType": "image/png", "data": buf.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan map[string]any, 16)
	nextRequest := func() map[string]any {
		t.Helper()
		select {
		case r := <-requests:
			return r
		default:
			t.Fatal("request did not reach desktop")
			return nil
		}
	}
	var bridge *AppearanceBridge
	bridge = NewAppearanceBridge(func(notice AppearanceNotice) {
		raw, err := bridge.Take(notice.CallID)
		if err != nil {
			t.Error(err)
			return
		}
		var request map[string]any
		if err := json.Unmarshal([]byte(raw), &request); err != nil {
			t.Error(err)
		}
		requests <- request
		answer := `{"ok":true}`
		if request["action"] == "screenshot" {
			answer = string(screenshot)
		}
		if err := bridge.Resolve(notice.CallID, answer, ""); err != nil {
			t.Error(err)
		}
	})
	loop.SetAppearance(bridge)
	// Subsequent startup hooks rebuild the catalog.
	loop.SetBrowser(nil)
	full := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	search := overHTTP(t, loop.URL, loop.Token)
	var hits searchToolsResult
	if err := json.Unmarshal(successful(t, search, "search_tools", `{"query":"appearance"}`), &hits); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"edzet_get_appearance", "edzet_update_appearance", "edzet_reset_appearance", "edzet_screenshot_ui"} {
		found := false
		for _, hit := range hits.Tools {
			if hit.Name == name {
				found = true
			}
		}
		if !found {
			t.Errorf("missing search result %s", name)
		}
	}
	successful(t, search, "call_tool", `{"name":"edzet_get_appearance","arguments":{"query":"toolbar","offset":5}}`)
	if r := nextRequest(); r["action"] != "get" || r["limit"] != float64(40) || r["query"] != "toolbar" || r["offset"] != float64(5) {
		t.Fatalf("unexpected get: %v", r)
	}
	successful(t, full, "update_appearance", `{"values":{"button-size":14,"theme":"dark"},"background":true}`)
	if r := nextRequest(); r["action"] != "update" || r["background"] != true || r["values"].(map[string]any)["button-size"] != float64(14) {
		t.Fatalf("unexpected update: %v", r)
	}
	successful(t, full, "reset_appearance", `{"keys":["theme"]}`)
	if r := nextRequest(); r["action"] != "reset" || r["keys"].([]any)[0] != "theme" {
		t.Fatalf("unexpected reset: %v", r)
	}
	for i, result := range []*sdk.CallToolResult{
		call(t, full, "screenshot_ui", "{}"),
		call(t, search, "call_tool", `{"name":"edzet_screenshot_ui","arguments":{"workspace":true}}`),
	} {
		if r := nextRequest(); r["action"] != "screenshot" || r["workspace"] != (i == 1) {
			t.Fatalf("unexpected capture: %v", r)
		}
		shot, ok := result.Content[0].(*sdk.ImageContent)
		if result.IsError || !ok || shot.MIMEType != "image/png" || !bytes.Equal(shot.Data, buf.Bytes()) {
			t.Fatalf("missing image: %v", result)
		}
	}
	for _, test := range []struct{ name, args string }{
		{"get_appearance", `{"limit":101}`},
		{"update_appearance", `{"values":{"theme":{}}}`},
		{"update_appearance", `{"values":{"body *":4}}`},
		{"reset_appearance", `{}`},
		{"reset_appearance", `{"keys":["theme"],"all":true}`},
	} {
		if !call(t, full, test.name, test.args).IsError {
			t.Errorf("allowed invalid %s", test.name)
		}
	}
	ro, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	roSession := overHTTP(t, ro.URL, ro.Token)
	roTools := catalog(t, overHTTP(t, ro.URL+"?mode=full", ro.Token))
	if roTools["edzet_get_appearance"] == "" {
		t.Fatal("read grant cannot inspect controls")
	}
	for _, name := range []string{"edzet_update_appearance", "edzet_reset_appearance"} {
		if roTools[name] != "" || !call(t, roSession, "call_tool", `{"name":"`+name+`"}`).IsError {
			t.Errorf("read-only grant allows %s", name)
		}
	}
	if roTools["edzet_screenshot_ui"] == "" || call(t, roSession, "call_tool", `{"name":"edzet_screenshot_ui"}`).IsError || nextRequest()["action"] != "screenshot" {
		t.Fatal("read grant cannot capture the workspace")
	}
	if len(requests) != 0 {
		t.Fatal("unauthorized request reached the desktop")
	}
}

func TestAppearanceBridgeLifecycle(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var bridge *AppearanceBridge
	var id string
	bridge = NewAppearanceBridge(func(n AppearanceNotice) {
		id = n.CallID
		if bridge.Resolve(id, "{}", "") == nil {
			t.Error("accepted an unclaimed request")
		}
		if _, err := bridge.Take(id); err != nil {
			t.Error(err)
		}
		if _, err := bridge.Take(id); err == nil {
			t.Error("claimed a request twice")
		}
		if _, err := bridge.request(ctx, nil); err == nil {
			t.Error("accepted concurrent requests")
		}
		cancel()
	})
	if _, err := bridge.request(ctx, nil); err == nil {
		t.Fatal("ignored cancellation")
	}
	if id == "" || bridge.Resolve(id, "{}", "") == nil {
		t.Fatal("expired response accepted")
	}
}

func TestAppearanceScreenshotRejectsInvalidResult(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ response, failure string }{
		{`{"data":"iVBORw0KGgo=","mimeType":"image/png"}`, "Capture failed"},
		{`{"data":"ZXpldA==","mimeType":"image/png"}`, ""},
		{`{"data":"iVBORw0KGgo=","mimeType":"image/jpeg"}`, ""},
		{`{}`, ""},
	} {
		var b *AppearanceBridge
		b = NewAppearanceBridge(func(n AppearanceNotice) {
			if _, err := b.Take(n.CallID); err != nil {
				t.Fatal(err)
			}
			if err := b.Resolve(n.CallID, test.response, test.failure); err != nil {
				t.Fatal(err)
			}
		})
		if result, err := appearanceScreenshot(t.Context(), b, appearanceCapture{}); err == nil || result != nil {
			t.Fatal("returned a failed or invalid image")
		}
	}
}
