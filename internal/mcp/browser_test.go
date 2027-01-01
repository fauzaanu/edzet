package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpStubBrowserBackend struct {
	mu            sync.Mutex
	cfg           browser.BackendConfig
	tabs          map[string]browser.TabState
	lastActReq    browser.ActionRequest
	lastActTabID  string
	lastSnapTabID string
	lastEvalTabID string
	lastWaitTabID string
	onAct         func(tabID string, req browser.ActionRequest)
	onEval        func(tabID string, req browser.EvalRequest)
	extensions    []browser.ExtensionSummary
	openExtTab    func(ctx context.Context, extURL string) (string, error)
	popup         browser.ExtensionPopupInfo
	popupClosed   bool
}

func newMCPStubBrowserBackend() *mcpStubBrowserBackend {
	return &mcpStubBrowserBackend{
		tabs: make(map[string]browser.TabState),
		extensions: []browser.ExtensionSummary{
			{
				ID:          "cjpalhdlnbpafiamejdnhcphjbkeiagm",
				Name:        "Blocked By Default",
				Version:     "1.0.0",
				Description: "Opt-in required for AI Chat",
				Enabled:     true,
				AllowAIChat: false,
				HasPopup:    true,
			},
			{
				ID:          "abcdefghijklmnopabcdefghijklmnop",
				Name:        "Allowed Helper",
				Version:     "2.1.0",
				Description: "Enabled for AI Chat",
				Enabled:     true,
				AllowAIChat: true,
				HasPopup:    true,
				HasOptions:  true,
			},
		},
	}
}

func (b *mcpStubBrowserBackend) SetExtensionTabOpener(fn func(ctx context.Context, extURL string) (string, error)) {
	b.openExtTab = fn
}

func (b *mcpStubBrowserBackend) ListExtensions(_ context.Context) ([]browser.ExtensionSummary, error) {
	out := make([]browser.ExtensionSummary, len(b.extensions))
	copy(out, b.extensions)
	return out, nil
}

func (b *mcpStubBrowserBackend) GetAIExtensionPopup(_ context.Context) (browser.ExtensionPopupInfo, error) {
	if !b.popup.Open || !b.popup.AllowAIChat {
		return browser.ExtensionPopupInfo{Open: false}, nil
	}
	return b.popup, nil
}

func (b *mcpStubBrowserBackend) TriggerExtension(ctx context.Context, extensionID string) (browser.ExtensionTriggerResult, error) {
	for _, ext := range b.extensions {
		if ext.ID != extensionID {
			continue
		}
		if !ext.Enabled {
			return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrValidation, fmt.Sprintf("Extension %q is disabled.", ext.Name))
		}
		if !ext.AllowAIChat {
			return browser.ExtensionTriggerResult{}, browser.NewError(browser.ErrAIDisabled, fmt.Sprintf(`Extension %q is not enabled for AI Chat. Enable "Allow AI Chat" in Browser Extensions first.`, ext.Name))
		}
		popupURL := "chrome-extension://" + ext.ID + "/popup.html"
		popupTabID := browser.BuildExtensionPopupTabID(ext.ID)
		b.popup = browser.ExtensionPopupInfo{
			Open:        true,
			TabID:       popupTabID,
			ExtensionID: ext.ID,
			Name:        ext.Name,
			Title:       ext.Name + " Popup",
			URL:         popupURL,
			AllowAIChat: true,
		}
		b.popupClosed = false
		return browser.ExtensionTriggerResult{
			OK:        true,
			ID:        ext.ID,
			Name:      ext.Name,
			Action:    "opened_popup",
			URL:       popupURL,
			Title:     ext.Name + " Popup",
			TabID:     popupTabID,
			PopupOpen: true,
		}, nil
	}
	return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrNotFound, "Chrome extension not found: "+extensionID)
}

func (b *mcpStubBrowserBackend) Init(_ context.Context, cfg browser.BackendConfig) error {
	b.mu.Lock()
	b.cfg = cfg
	b.mu.Unlock()
	return nil
}
func (b *mcpStubBrowserBackend) Shutdown(context.Context) error                    { return nil }
func (b *mcpStubBrowserBackend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	st := browser.TabState{
		ID:         req.TabID,
		URL:        req.URL,
		Title:      "Page " + req.URL,
		Status:     browser.NavStatusLoaded,
		Zoom:       req.Zoom,
		Appearance: req.Appearance,
		Viewport:   req.Viewport,
		Visible:    req.Visible,
	}
	b.tabs[req.TabID] = st
	return st, nil
}
func (b *mcpStubBrowserBackend) CloseTab(_ context.Context, tabID string) error {
	if browser.IsExtensionPopupTabID(tabID) {
		b.popup = browser.ExtensionPopupInfo{Open: false}
		b.popupClosed = true
		return nil
	}
	delete(b.tabs, tabID)
	return nil
}
func (b *mcpStubBrowserBackend) Navigate(_ context.Context, tabID, rawURL string) error {
	st := b.tabs[tabID]
	st.URL = rawURL
	st.Title = "Navigated " + rawURL
	b.tabs[tabID] = st
	return nil
}
func (b *mcpStubBrowserBackend) Reload(context.Context, string, bool) error     { return nil }
func (b *mcpStubBrowserBackend) Stop(context.Context, string) error             { return nil }
func (b *mcpStubBrowserBackend) GoBack(context.Context, string) error           { return nil }
func (b *mcpStubBrowserBackend) GoForward(context.Context, string) error        { return nil }
func (b *mcpStubBrowserBackend) SetZoom(context.Context, string, float64) error { return nil }
func (b *mcpStubBrowserBackend) SetMuted(context.Context, string, bool) error   { return nil }
func (b *mcpStubBrowserBackend) SetAppearance(context.Context, string, browser.Appearance) error {
	return nil
}
func (b *mcpStubBrowserBackend) SetViewport(context.Context, string, browser.ViewportSetting) error {
	return nil
}
func (b *mcpStubBrowserBackend) SetBounds(context.Context, string, browser.ViewportRect) error {
	return nil
}
func (b *mcpStubBrowserBackend) SetVisible(context.Context, string, bool) error { return nil }
func (b *mcpStubBrowserBackend) FindInPage(context.Context, string, string, bool, bool) (browser.FindResult, error) {
	return browser.FindResult{Final: true}, nil
}
func (b *mcpStubBrowserBackend) DevToolsEndpoint(context.Context, string) (string, error) {
	return "", nil
}
func (b *mcpStubBrowserBackend) Snapshot(_ context.Context, tabID string, opts browser.SnapshotOptions) (browser.SnapshotResult, error) {
	st := b.tabs[tabID]
	res := browser.SnapshotResult{
		TabID: tabID,
		URL:   st.URL,
		Title: st.Title,
		Nodes: []browser.SnapshotNode{
			{Ref: "aria-ref=t1-1-1", Role: "button", Name: "Continue"},
		},
	}
	if opts.IncludeText {
		res.Text = "Visible body for " + st.URL
	}
	return res, nil
}
func (b *mcpStubBrowserBackend) Act(_ context.Context, tabID string, req browser.ActionRequest) (browser.ActionResult, error) {
	b.mu.Lock()
	b.lastActReq = req
	onAct := b.onAct
	url := b.tabs[tabID].URL
	b.mu.Unlock()
	if onAct != nil {
		onAct(tabID, req)
	}
	return browser.ActionResult{OK: true, URL: url, Message: "acted:" + req.Action}, nil
}
func (b *mcpStubBrowserBackend) WaitFor(context.Context, string, browser.WaitRequest) error {
	return nil
}
func (b *mcpStubBrowserBackend) Evaluate(_ context.Context, tabID string, req browser.EvalRequest) (browser.EvalResult, error) {
	b.mu.Lock()
	onEval := b.onEval
	b.mu.Unlock()
	if onEval != nil {
		onEval(tabID, req)
	}
	return browser.EvalResult{Value: "eval:" + req.Expression, Type: "string"}, nil
}
func (b *mcpStubBrowserBackend) HandleDialog(context.Context, string, bool, string) error { return nil }
func (b *mcpStubBrowserBackend) ClearBrowsingData(context.Context) error                  { return nil }

func setupBrowserMCPTest(t *testing.T, backend browser.Backend) (*Loopback, *plugins.Manager, *browser.Manager) {
	t.Helper()
	return setupBrowserMCPWithEvents(t, backend, nil)
}

func setupBrowserMCPWithEvents(t *testing.T, backend browser.Backend, changed func(browser.ChangedEvent)) (*Loopback, *plugins.Manager, *browser.Manager) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	seedMCPStore(t, dir)

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(w, dir)
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)

	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: w.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     backend,
		OnChanged:   changed,
		DownloadDirProvider: func() string {
			d, err := w.BrowserAssetsDir()
			if err != nil {
				return ""
			}
			return d
		},
		DownloadDirForProjectProvider: func(projectID string) string {
			d, err := w.BrowserAssetsDirForProject(context.Background(), projectID)
			if err != nil {
				return ""
			}
			return d
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	if err := mgr.BlockLoopbackURL(loop.URL); err != nil {
		t.Fatal(err)
	}
	loop.SetBrowser(mgr)
	return loop, pm, mgr
}

var allBrowserToolNames = []string{
	"edzet_browser_status",
	"edzet_browser_diagnostics",
	"edzet_browser_snapshot",
	"edzet_browser_screenshot",
	"edzet_browser_inspect_elements",
	"edzet_browser_history",
	"edzet_browser_clip_to_canvas",
	"edzet_browser_open",
	"edzet_browser_navigate",
	"edzet_browser_act",
	"edzet_browser_wait_for",
	"edzet_browser_evaluate",
	"edzet_browser_resize",
	"edzet_browser_set_appearance",
	"edzet_browser_dialog",
	"edzet_browser_close",
	"edzet_browser_download",
	"edzet_browser_list_annotations",
	"edzet_browser_add_annotation",
	"edzet_browser_extensions_list",
	"edzet_browser_extension_trigger",
}

func browserErrorCode(t *testing.T, res *sdk.CallToolResult) model.ErrorCode {
	t.Helper()
	if !res.IsError || len(res.Content) == 0 {
		t.Fatalf("expected error tool result, got %+v", res)
	}
	txt := res.Content[0].(*sdk.TextContent).Text
	var errObj model.Error
	if err := json.Unmarshal([]byte(txt), &errObj); err != nil {
		t.Fatalf("expected JSON model.Error, got %q", txt)
	}
	return errObj.Code
}

func TestBrowserMCPToolsDiscoveryExecutionAndGating(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loop, pm, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())

	searchSess := overHTTP(t, loop.URL, loop.Token)
	fullSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// 1. Search Mode discovers all 19 browser tools in the "browser" category.
	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"browser"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != len(allBrowserToolNames) {
		t.Fatalf("expected %d browser tools, got %+v", len(allBrowserToolNames), catRes)
	}
	fullCat := catalog(t, fullSess)
	for _, name := range allBrowserToolNames {
		if _, ok := fullCat[name]; !ok {
			t.Fatalf("full mode missing %s", name)
		}
	}

	// 2. Execute browser tools via edzet_call_tool (including deprecated profile_id tolerance).
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_status", `{"profile_id":"legacy"}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.AllowAIAccess {
		t.Fatalf("unexpected browser_status: %+v", statusOut)
	}

	var opened browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Historical sources","url":"https://example.com","profile_id":"incognito"}`)), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.ID == "" || opened.URL != "https://example.com" {
		t.Fatalf("unexpected browser_open: %+v", opened)
	}

	var navTab browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+opened.ID+`","url":"https://example.org/docs"}`)), &navTab); err != nil {
		t.Fatal(err)
	}
	if navTab.URL != "https://example.org/docs" {
		t.Fatalf("unexpected browser_navigate: %+v", navTab)
	}

	var snap browser.SnapshotResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_snapshot", `{"tabId":"`+opened.ID+`"}`)), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.TabID != opened.ID || len(snap.Nodes) != 1 || !strings.Contains(snap.Text, "example.org") {
		t.Fatalf("unexpected browser_snapshot: %+v", snap)
	}

	var actOut browser.ActionResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_act", `{"tabId":"`+opened.ID+`","action":"click","ref":"aria-ref=t1-1-1"}`)), &actOut); err != nil {
		t.Fatal(err)
	}
	if !actOut.OK {
		t.Fatalf("unexpected browser_act: %+v", actOut)
	}

	successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_wait_for", `{"tabId":"`+opened.ID+`","selector":"#ready"}`))

	var evalOut browser.EvalResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_evaluate", `{"tabId":"`+opened.ID+`","expression":"document.title"}`)), &evalOut); err != nil {
		t.Fatal(err)
	}
	if evalOut.Value != "eval:document.title" {
		t.Fatalf("unexpected browser_evaluate: %+v", evalOut)
	}

	var resized browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_resize", `{"tabId":"`+opened.ID+`","preset":"mobile","width":390,"height":844,"mobile":true}`)), &resized); err != nil {
		t.Fatal(err)
	}
	if resized.Viewport.Preset != "mobile" || !resized.Viewport.Mobile {
		t.Fatalf("unexpected browser_resize: %+v", resized)
	}

	var darkTab browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_set_appearance", `{"tabId":"`+opened.ID+`","appearance":"dark"}`)), &darkTab); err != nil {
		t.Fatal(err)
	}
	if darkTab.Appearance != browser.AppearanceDark {
		t.Fatalf("unexpected browser_set_appearance: %+v", darkTab)
	}

	successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_dialog", `{"tabId":"`+opened.ID+`","accept":true}`))
	successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_close", `{"tabId":"`+opened.ID+`"}`))
	if len(mgr.ListTabs()) != 0 {
		t.Fatalf("expected 0 tabs after browser_close, got %d", len(mgr.ListTabs()))
	}

	// 3. Disabling the browser plugin hides all 11 tools in both Search and Full Mode.
	if _, err := pm.SetEnabled(plugins.Browser, false); err != nil {
		t.Fatal(err)
	}
	var disabledSearch searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"browser"}`), &disabledSearch); err != nil {
		t.Fatal(err)
	}
	if disabledSearch.TotalTools != 0 {
		t.Fatalf("expected 0 browser tools when plugin disabled, got %+v", disabledSearch)
	}
	fullAfterDisable := catalog(t, overHTTP(t, loop.URL+"?mode=full", loop.Token))
	for _, name := range allBrowserToolNames {
		if _, ok := fullAfterDisable[name]; ok {
			t.Fatalf("disabled browser plugin still exposed %s in full mode", name)
		}
	}
	if res := call(t, searchSess, "call_tool", viaCallTool("edzet_browser_status", `{}`)); !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "turned off") {
		t.Fatalf("expected turned-off refusal for edzet_browser_status, got %+v", res)
	}

	// Re-enabling restores all 11 tools.
	if _, err := pm.SetEnabled(plugins.Browser, true); err != nil {
		t.Fatal(err)
	}
	fullAfterEnable := catalog(t, overHTTP(t, loop.URL+"?mode=full", loop.Token))
	for _, name := range allBrowserToolNames {
		if _, ok := fullAfterEnable[name]; !ok {
			t.Fatalf("re-enabled browser plugin missing %s", name)
		}
	}

	// 4. Read-only run grant exposes ONLY read-only browser tools (status, diagnostics, snapshot, screenshot, inspect_elements, list_annotations).
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roFull := catalog(t, overHTTP(t, loop.URL+"?mode=full", roAccess.Token))
	for _, roName := range []string{"edzet_browser_status", "edzet_browser_diagnostics", "edzet_browser_snapshot", "edzet_browser_list_annotations", "edzet_browser_extensions_list"} {
		if _, ok := roFull[roName]; !ok {
			t.Fatalf("read-only grant missing %s", roName)
		}
	}
	for _, mutating := range []string{
		"edzet_browser_open", "edzet_browser_navigate", "edzet_browser_act",
		"edzet_browser_wait_for", "edzet_browser_evaluate", "edzet_browser_resize",
		"edzet_browser_set_appearance", "edzet_browser_dialog", "edzet_browser_close",
		"edzet_browser_download", "edzet_browser_add_annotation",
		"edzet_browser_extension_trigger",
	} {
		if _, ok := roFull[mutating]; ok {
			t.Fatalf("read-only grant unexpectedly exposed mutating tool %s", mutating)
		}
	}
	roSearch := overHTTP(t, loop.URL, roAccess.Token)
	var roCat searchToolsResult
	if err := json.Unmarshal(successful(t, roSearch, "search_tools", `{"category":"browser"}`), &roCat); err != nil {
		t.Fatal(err)
	}
	if roCat.TotalTools != 7 {
		t.Fatalf("read-only browser category expected 7 tools, got %+v", roCat)
	}
	if res := call(t, roSearch, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`)); !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "read-only") {
		t.Fatalf("expected read-only rejection for edzet_browser_open, got %+v", res)
	}
	if res := call(t, roSearch, "call_tool", viaCallTool("edzet_browser_add_annotation", `{"body":"nope"}`)); !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "read-only") {
		t.Fatalf("expected read-only rejection for edzet_browser_add_annotation, got %+v", res)
	}
}

func TestBrowserMCPEngineNotConfiguredReturnsNotInstalled(t *testing.T) {
	t.Parallel()
	// With no backend configured, status reports not_installed and open returns engine_not_installed.
	loop, _, mgr := setupBrowserMCPTest(t, nil)
	sess := overHTTP(t, loop.URL, loop.Token)

	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if statusOut.Engine.Installed || statusOut.Engine.State != browser.EngineStateNotInstalled {
		t.Fatalf("expected not_installed engine status, got %+v", statusOut.Engine)
	}

	res := call(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Historical sources","url":"https://example.com"}`))
	if code := browserErrorCode(t, res); code != browser.ErrEngineNotInstalled {
		t.Fatalf("expected %q, got %q", browser.ErrEngineNotInstalled, code)
	}
	if st := mgr.EngineStatus(); st.State != browser.EngineStateNotInstalled || st.Installed {
		t.Fatalf("engine state mutated after failed open: %+v", st)
	}
}

func TestBrowserMCPAIDisabledAndURLBlocking(t *testing.T) {
	t.Parallel()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())
	sess := overHTTP(t, loop.URL, loop.Token)

	// 1. Loopback MCP origin and file:// URLs are blocked on open and navigate.
	for _, blocked := range []string{loop.URL, "file:///etc/passwd", "chrome://settings", "javascript:alert(1)"} {
		res := call(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"url":`+jsonQuote(blocked)+`}`))
		if code := browserErrorCode(t, res); code != browser.ErrURLBlocked {
			t.Fatalf("expected %q for open(%q), got %q", browser.ErrURLBlocked, blocked, code)
		}
	}

	var tab browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Historical sources","url":"https://example.com"}`)), &tab); err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []string{loop.URL, "file:///etc/hosts"} {
		res := call(t, sess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":`+jsonQuote(blocked)+`}`))
		if code := browserErrorCode(t, res); code != browser.ErrURLBlocked {
			t.Fatalf("expected %q for navigate(%q), got %q", browser.ErrURLBlocked, blocked, code)
		}
	}

	// 2. Human and AI share tabs seamlessly with no turn-taking locks when AI access is enabled.
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_snapshot", `{"tabId":"`+tab.ID+`"}`))
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":"https://example.org/shared"}`))

	// 3. Disabling global AI access rejects snapshot and all mutating actions with ai_disabled.
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args string
	}{
		{"edzet_browser_diagnostics", `{"tabId":"` + tab.ID + `"}`},
		{"edzet_browser_snapshot", `{"tabId":"` + tab.ID + `"}`},
		{"edzet_browser_open", `{"url":"https://example.com"}`},
		{"edzet_browser_navigate", `{"tabId":"` + tab.ID + `","url":"https://example.com"}`},
		{"edzet_browser_act", `{"tabId":"` + tab.ID + `","action":"click","ref":"aria-ref=t1-1-1"}`},
		{"edzet_browser_evaluate", `{"tabId":"` + tab.ID + `","expression":"1+1"}`},
		{"edzet_browser_resize", `{"tabId":"` + tab.ID + `","preset":"tablet"}`},
		{"edzet_browser_set_appearance", `{"tabId":"` + tab.ID + `","appearance":"light"}`},
		{"edzet_browser_dialog", `{"tabId":"` + tab.ID + `","accept":true}`},
		{"edzet_browser_close", `{"tabId":"` + tab.ID + `"}`},
		{"edzet_browser_download", `{"url":"https://example.com/file.pdf"}`},
	} {
		res := call(t, sess, "call_tool", viaCallTool(tc.name, tc.args))
		if code := browserErrorCode(t, res); code != browser.ErrAIDisabled {
			t.Fatalf("expected %q for %s with ai_disabled, got %q", browser.ErrAIDisabled, tc.name, code)
		}
	}
}

func TestBrowserMCPRejectsUploadAndVerifiesHonestSchemas(t *testing.T) {
	t.Parallel()
	backend := newMCPStubBrowserBackend()
	loop, _, _ := setupBrowserMCPTest(t, backend)
	searchSess := overHTTP(t, loop.URL, loop.Token)
	fullSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	listed, err := fullSess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolsByName := make(map[string]*sdk.Tool, len(listed.Tools))
	for _, tl := range listed.Tools {
		toolsByName[tl.Name] = tl
	}

	// 1. edzet_browser_act schema/description must NOT advertise "upload" and MUST include drag destination fields.
	actTool := toolsByName["edzet_browser_act"]
	if actTool == nil {
		t.Fatal("missing edzet_browser_act in catalog")
	}
	actJSON, _ := json.Marshal(actTool)
	if strings.Contains(strings.ToLower(string(actJSON)), "upload") {
		t.Fatalf("edzet_browser_act schema/description must not expose upload: %s", actJSON)
	}
	for _, dragField := range []string{"toRef", "toSelector", "toX", "toY"} {
		if !strings.Contains(string(actJSON), `"`+dragField+`"`) {
			t.Fatalf("edzet_browser_act schema missing drag field %q: %s", dragField, actJSON)
		}
	}

	// 2. edzet_browser_snapshot schema must NOT expose unimplemented selector/includeBounds fields.
	snapTool := toolsByName["edzet_browser_snapshot"]
	if snapTool == nil {
		t.Fatal("missing edzet_browser_snapshot in catalog")
	}
	snapJSON, _ := json.Marshal(snapTool)
	for _, removed := range []string{`"selector"`, `"includeBounds"`} {
		if strings.Contains(string(snapJSON), removed) {
			t.Fatalf("edzet_browser_snapshot schema must not expose unimplemented %s: %s", removed, snapJSON)
		}
	}

	// 3. Calling edzet_browser_act with action: "upload" is rejected with ErrUnauthorized.
	var opened browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Historical sources","url":"https://example.com"}`)), &opened); err != nil {
		t.Fatal(err)
	}
	res := call(t, searchSess, "call_tool", viaCallTool("edzet_browser_act", `{"tabId":"`+opened.ID+`","action":"upload","selector":"input[type=file]","values":["/etc/passwd"]}`))
	if code := browserErrorCode(t, res); code != model.ErrUnauthorized {
		t.Fatalf("expected %q for upload action, got %q", model.ErrUnauthorized, code)
	}
	if !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "file uploads must be performed directly by the user in the browser") {
		t.Fatalf("unexpected upload rejection message: %s", res.Content[0].(*sdk.TextContent).Text)
	}

	// 4. Calling edzet_browser_act with drag forwards toRef/toSelector/toX/toY.
	successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_act", `{"tabId":"`+opened.ID+`","action":"drag","ref":"aria-ref=t1-1-1","toRef":"aria-ref=t1-1-2","toSelector":"#drop","toX":250,"toY":180}`))
	if backend.lastActReq.ToRef != "aria-ref=t1-1-2" || backend.lastActReq.ToSelector != "#drop" ||
		backend.lastActReq.ToX == nil || *backend.lastActReq.ToX != 250 ||
		backend.lastActReq.ToY == nil || *backend.lastActReq.ToY != 180 {
		t.Fatalf("drag destination fields not forwarded: %+v", backend.lastActReq)
	}
}

func TestBrowserMCPStatusPrivacyRedactionAndActivityLogs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())

	// Open a human tab with secret URL credentials/query.
	secretURL := "https://alice:hunter2@example.com/oauth?code=oauth_secret_999&api_key=key_secret_888&page=2#access_token=frag_secret_777"
	_, file, err := loop.workspace.NewBrowserTarget(ctx, "", "Privacy audit")
	if err != nil {
		t.Fatal(err)
	}
	tab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{URL: secretURL, DocumentID: file})
	if err != nil {
		t.Fatal(err)
	}

	var evMu sync.Mutex
	var events []ai.Event
	grant, revoke := loop.Grant(ctx, false, nil, func(ev ai.Event) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
	})
	defer revoke()

	sess := overHTTP(t, grant.URL, grant.Token)

	// 1. With AllowAIAccess == true, status and snapshot redact URL secrets.
	var statusOn browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOn); err != nil {
		t.Fatal(err)
	}
	if !statusOn.AllowAIAccess || len(statusOn.Tabs) != 1 {
		t.Fatalf("unexpected status with AI on: %+v", statusOn)
	}
	for _, leak := range []string{"hunter2", "oauth_secret_999", "key_secret_888", "frag_secret_777"} {
		if strings.Contains(statusOn.Tabs[0].URL, leak) {
			t.Fatalf("edzet_browser_status leaked %q in URL %q", leak, statusOn.Tabs[0].URL)
		}
	}
	if !strings.Contains(statusOn.Tabs[0].URL, "page=2") {
		t.Fatalf("expected non-sensitive query param preserved, got %q", statusOn.Tabs[0].URL)
	}

	var snap browserSnapshotOutput
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_snapshot", `{"tabId":"`+tab.ID+`"}`)), &snap); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"hunter2", "oauth_secret_999", "key_secret_888", "frag_secret_777"} {
		if strings.Contains(snap.URL, leak) {
			t.Fatalf("edzet_browser_snapshot leaked %q in URL %q", leak, snap.URL)
		}
	}

	// 2. Activity log redacts browser MCP tool arguments (URL query secrets, cookies, bearer tokens).
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":`+jsonQuote(secretURL)+`}`))
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_evaluate", `{"tabId":"`+tab.ID+`","expression":"document.cookie = 'sid=cookie_secret_555'; fetch('https://example.com/?code=eval_code_444', {headers:{Authorization:'Bearer bearer_secret_333'}});"}`))

	evMu.Lock()
	captured := append([]ai.Event(nil), events...)
	evMu.Unlock()
	if len(captured) == 0 {
		t.Fatal("expected observed MCP activity events")
	}
	for _, ev := range captured {
		for _, leak := range []string{"hunter2", "oauth_secret_999", "key_secret_888", "frag_secret_777", "cookie_secret_555", "eval_code_444", "bearer_secret_333"} {
			if strings.Contains(ev.Arguments, leak) {
				t.Fatalf("MCP activity event for %s leaked %q in arguments: %s", ev.ToolName, leak, ev.Arguments)
			}
		}
	}

	// 3. With AllowAIAccess == false, edzet_browser_status hides open tabs and activeTabId.
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	var statusOff browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOff); err != nil {
		t.Fatal(err)
	}
	if statusOff.AllowAIAccess {
		t.Fatalf("expected AllowAIAccess == false")
	}
	if len(statusOff.Tabs) != 0 || statusOff.ActiveTabID != "" {
		t.Fatalf("edzet_browser_status leaked open tabs when AI access is disabled: tabs=%+v active=%q", statusOff.Tabs, statusOff.ActiveTabID)
	}
}

func TestBrowserMCPAnnotationsToolsAndLayoutRejection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())
	sess := overHTTP(t, loop.URL, loop.Token)
	fullSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// Confirm browser tool descriptions do not advertise removed profiles/incognito.
	listed, err := fullSess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range listed.Tools {
		if tl.Name == "edzet_browser_status" || tl.Name == "edzet_browser_open" {
			lower := strings.ToLower(tl.Description)
			if strings.Contains(lower, "profiles") || strings.Contains(lower, "incognito") {
				t.Fatalf("%s description still mentions profiles/incognito: %s", tl.Name, tl.Description)
			}
		}
	}

	// Create a kind: browser workspace file via Workspace and test MCP annotation tools + layout rejection.
	created, err := loop.workspace.CreateBrowserFile(ctx, app.CreateBrowserFileRequest{
		Title:      "AI Research",
		InitialURL: "https://example.com/paper",
		PageTitle:  "Paper",
	})
	if err != nil {
		t.Fatalf("CreateBrowserFile: %v", err)
	}

	// Verify rich doc layout/block tools reject DocumentBrowser cleanly.
	if res := call(t, sess, "call_tool", viaCallTool("edzet_update_document_layout", `{"id":"`+created.ID+`","version":1,"patch":{"page":{"size":"A5"}}}`)); !res.IsError {
		t.Fatalf("expected edzet_update_document_layout to reject DocumentBrowser, got %+v", res)
	}
	if res := call(t, sess, "call_tool", viaCallTool("edzet_edit_document_blocks", `{"id":"`+created.ID+`","version":1,"operations":[{"op":"delete","ref":"p1"}]}`)); !res.IsError {
		t.Fatalf("expected edzet_edit_document_blocks to reject DocumentBrowser, got %+v", res)
	}
	if res := call(t, sess, "call_tool", viaCallTool("edzet_batch", `{"commands":[{"operation":"update_document_layout","layoutPatch":{"id":"`+created.ID+`","version":1,"patch":{"page":{"size":"A5"}}}}]}`)); !res.IsError {
		t.Fatalf("expected batch update_document_layout to reject DocumentBrowser, got %+v", res)
	}

	// Add a page-level annotation and a selector-anchored annotation via MCP.
	var add1 browserAddAnnotationResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_add_annotation", `{"documentId":"`+created.ID+`","body":"Great overview of the protocol."}`)), &add1); err != nil {
		t.Fatal(err)
	}
	if add1.Annotation.ID != "c1" || !add1.Annotation.PageLevel || add1.Annotation.NodeID != "n1" {
		t.Fatalf("unexpected page-level annotation: %+v", add1)
	}

	// Omitting documentId targets the matching/most recent browser workspace file.
	var add2 browserAddAnnotationResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_add_annotation", `{"selector":"article h2:nth-of-type(1)","elementLabel":"heading 'Results'","color":"blue","body":"Check numbers in Table 2."}`)), &add2); err != nil {
		t.Fatal(err)
	}
	if add2.DocumentID != created.ID || add2.Annotation.ID != "c2" || add2.Annotation.PageLevel || add2.Annotation.Selector != "article h2:nth-of-type(1)" || add2.Annotation.Color != "blue" {
		t.Fatalf("unexpected selector-anchored annotation: %+v", add2)
	}

	// List annotations returns both Trail nodes and Annotations.
	var listRes browserListAnnotationsResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_list_annotations", `{}`)), &listRes); err != nil {
		t.Fatal(err)
	}
	if listRes.DocumentID != created.ID || len(listRes.Nodes) != 1 || len(listRes.Annotations) != 2 {
		t.Fatalf("unexpected edzet_browser_list_annotations result: %+v", listRes)
	}

	// Also confirm edzet_browser_status reports the active tab.
	tab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{URL: "https://example.com/paper"})
	if err != nil {
		t.Fatal(err)
	}
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.AllowAIAccess || statusOut.ActiveTabID != tab.ID {
		t.Fatalf("expected edzet_browser_status activeTabId=%q, got %+v", tab.ID, statusOut)
	}
}

func TestBrowserMCPDownloadEndToEnd(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var (
		wsMu     sync.Mutex
		wsEvents []app.WorkspaceChangedEvent
	)
	w := app.NewWorkspace(db, app.EventPublisher(func(ev app.WorkspaceChangedEvent) {
		wsMu.Lock()
		wsEvents = append(wsEvents, ev)
		wsMu.Unlock()
	}))
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(w, dir)
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)

	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: w.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     newMCPStubBrowserBackend(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()

	if err := mgr.BlockLoopbackURL(loop.URL); err != nil {
		t.Fatal(err)
	}
	loop.SetBrowser(mgr)

	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
	const uncappedSize = 10 * 1024 * 1024 // 10 MiB (> 8 MiB proving zero size cap)
	chunk := bytes.Repeat([]byte("A"), 32*1024)

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/hero.png":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(pngBytes)
		case "/doc":
			rw.Header().Set("Content-Type", "application/pdf")
			rw.Header().Set("Content-Disposition", `attachment; filename="annual-report.pdf"`)
			_, _ = rw.Write([]byte("%PDF-1.7\ncontent\n"))
		case "/big.bin":
			rw.Header().Set("Content-Type", "application/octet-stream")
			for rem := uncappedSize; rem > 0; {
				n := len(chunk)
				if rem < n {
					n = rem
				}
				if _, err := rw.Write(chunk[:n]); err != nil {
					return
				}
				rem -= n
			}
		case "/redir-loopback":
			http.Redirect(rw, req, loop.URL, http.StatusFound)
		case "/redir-file":
			rw.Header().Set("Location", "file:///etc/passwd")
			rw.WriteHeader(http.StatusFound)
		default:
			http.NotFound(rw, req)
		}
	}))
	defer srv.Close()

	sess := overHTTP(t, loop.URL, loop.Token)
	assetsDir := filepath.Join(w.OpenVaultPath(), ".edzet-assets")

	// 1. Normal image download into .edzet-assets/ + workspace media event notification.
	var imgOut browser.DownloadResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/hero.png?token=topsecret_dl_tok")+`}`)), &imgOut); err != nil {
		t.Fatal(err)
	}
	if imgOut.VaultPath != ".edzet-assets/hero.png" || imgOut.Filename != "hero.png" || imgOut.MimeType != "image/png" || imgOut.SizeBytes != int64(len(pngBytes)) || imgOut.Markdown != "![hero](.edzet-assets/hero.png)" {
		t.Fatalf("unexpected image download output: %+v", imgOut)
	}
	if strings.Contains(imgOut.URL, "topsecret_dl_tok") || strings.Contains(imgOut.FinalURL, "topsecret_dl_tok") {
		t.Fatalf("download result leaked URL token: %+v", imgOut)
	}
	gotPNG, err := os.ReadFile(filepath.Join(assetsDir, "hero.png"))
	if err != nil || !bytes.Equal(gotPNG, pngBytes) {
		t.Fatalf("hero.png mismatch on disk: err=%v len=%d", err, len(gotPNG))
	}
	wsMu.Lock()
	sawMediaDelta := false
	for _, ev := range wsEvents {
		if ev.Operation == "import_media" {
			sawMediaDelta = true
		}
	}
	wsMu.Unlock()
	if !sawMediaDelta {
		t.Fatalf("expected workspace:changed import_media event after edzet_browser_download")
	}

	// 2. PDF with Content-Disposition + collision suffixing.
	var pdf1 browser.DownloadResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/doc")+`}`)), &pdf1); err != nil {
		t.Fatal(err)
	}
	if pdf1.Filename != "annual-report.pdf" || pdf1.VaultPath != ".edzet-assets/annual-report.pdf" || pdf1.Markdown != "[annual-report.pdf](.edzet-assets/annual-report.pdf)" {
		t.Fatalf("unexpected pdf1 output: %+v", pdf1)
	}
	var pdf2 browser.DownloadResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/doc")+`}`)), &pdf2); err != nil {
		t.Fatal(err)
	}
	if pdf2.Filename != "annual-report-2.pdf" || pdf2.VaultPath != ".edzet-assets/annual-report-2.pdf" {
		t.Fatalf("expected collision-suffixed annual-report-2.pdf, got %+v", pdf2)
	}

	// 3. Traversal filename sanitization keeps file confined inside .edzet-assets/.
	var travOut browser.DownloadResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/doc")+`,"filename":"../../evil/escape.pdf"}`)), &travOut); err != nil {
		t.Fatal(err)
	}
	if travOut.Filename != "escape.pdf" || travOut.VaultPath != ".edzet-assets/escape.pdf" {
		t.Fatalf("expected sanitized .edzet-assets/escape.pdf, got %+v", travOut)
	}
	if _, err := os.Stat(filepath.Join(assetsDir, "escape.pdf")); err != nil {
		t.Fatalf("expected .edzet-assets/escape.pdf on disk: %v", err)
	}

	// 4. URLPolicy blocks direct and redirected loopback MCP and file:// / javascript:.
	for _, blocked := range []string{
		loop.URL,
		"file:///etc/passwd",
		"javascript:alert(1)",
		srv.URL + "/redir-loopback",
		srv.URL + "/redir-file",
	} {
		res := call(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(blocked)+`}`))
		if code := browserErrorCode(t, res); code != browser.ErrURLBlocked {
			t.Fatalf("expected %q for download(%q), got %q", browser.ErrURLBlocked, blocked, code)
		}
	}

	// 5. Large multi-MB streaming (> 8 MiB) proves NO size cap.
	var bigOut browser.DownloadResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/big.bin")+`}`)), &bigOut); err != nil {
		t.Fatal(err)
	}
	if bigOut.SizeBytes != uncappedSize {
		t.Fatalf("expected %d bytes for uncapped stream, got %+v", uncappedSize, bigOut)
	}
	info, err := os.Stat(filepath.Join(assetsDir, bigOut.Filename))
	if err != nil || info.Size() != uncappedSize {
		t.Fatalf("big.bin size on disk mismatch: err=%v info=%v", err, info)
	}

	// 6. Disabling AI access rejects edzet_browser_download with ai_disabled.
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	res := call(t, sess, "call_tool", viaCallTool("edzet_browser_download", `{"url":`+jsonQuote(srv.URL+"/hero.png")+`}`))
	if code := browserErrorCode(t, res); code != browser.ErrAIDisabled {
		t.Fatalf("expected %q when AI disabled, got %q", browser.ErrAIDisabled, code)
	}
}

func TestProjectChatListsBrowserToolsDirectly(t *testing.T) {
	t.Parallel()
	pages := make(chan browser.ChangedEvent, 8)
	loop, pm, mgr := setupBrowserMCPWithEvents(t, newMCPStubBrowserBackend(), func(ev browser.ChangedEvent) {
		if ev.AgentProjectID != "" {
			pages <- ev
		}
	})
	folder, err := loop.workspace.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	expectPage := func(id string) {
		t.Helper()
		select {
		case ev := <-pages:
			if ev.AgentProjectID != folder.Workspace.ID || ev.TabID != id {
				t.Fatalf("wrong foreground page: %+v", ev)
			}
		default:
			t.Fatal("missing foreground page")
		}
	}
	ctx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeManual, ProjectID: folder.Workspace.ID})
	session := func(readOnly bool) *sdk.ClientSession {
		access, revoke := loop.Grant(ctx, readOnly, nil, nil)
		t.Cleanup(revoke)
		return overHTTP(t, access.URL, access.Token)
	}
	writable, readOnly := session(false), session(true)
	assertListed := func(s *sdk.ClientSession, enabled, readonly bool) {
		t.Helper()
		tools := catalog(t, s)
		for _, name := range allBrowserToolNames {
			read := name == "edzet_browser_status" || name == "edzet_browser_diagnostics" || name == "edzet_browser_snapshot" || name == "edzet_browser_screenshot" || name == "edzet_browser_inspect_elements" || name == "edzet_browser_list_annotations" || name == "edzet_browser_extensions_list"
			if _, listed := tools[name]; listed != (enabled && (!readonly || read)) {
				t.Errorf("%s directly listed=%v for enabled=%v readOnly=%v", name, listed, enabled, readonly)
			}
		}
	}
	assertListed(writable, true, false)
	assertListed(readOnly, true, true)
	var tab browser.TabState
	if err := json.Unmarshal(successful(t, writable, "browser_open", `{"newFileTitle":"Historical sources","url":"https://example.org"}`), &tab); err != nil || tab.ID == "" {
		t.Fatalf("direct browser open: tab=%+v err=%v", tab, err)
	}
	expectPage(tab.ID)
	successful(t, writable, "browser_status", "{}")
	var other browser.TabState
	if err := json.Unmarshal(successful(t, writable, "browser_open", `{"url":"https://example.com","background":true}`), &other); err != nil || other.ID == "" || mgr.ActiveTabID() != tab.ID {
		t.Fatalf("background open: tab=%+v err=%v", other, err)
	}
	if len(pages) != 0 {
		t.Fatal("background open or status requested foreground")
	}
	successful(t, writable, "browser_evaluate", `{"tabId":"`+other.ID+`","expression":"document.title"}`)
	expectPage(other.ID)
	successful(t, writable, "browser_evaluate", `{"expression":"document.title"}`)
	expectPage(other.ID)
	if mgr.ActiveTabID() != other.ID {
		t.Fatal("browser did not follow evaluation")
	}
	successful(t, readOnly, "browser_snapshot", `{"tabId":"`+tab.ID+`"}`)
	if mgr.ActiveTabID() != tab.ID {
		t.Fatal("browser did not follow snapshot")
	}
	for _, enabled := range []bool{false, true} {
		if _, err := pm.SetEnabled(plugins.Browser, enabled); err != nil {
			t.Fatal(err)
		}
		assertListed(writable, enabled, false)
		assertListed(readOnly, enabled, true)
	}
}

type fileCheckingBackend struct {
	*mcpStubBrowserBackend
	beforeOpen func() error
}

func (b *fileCheckingBackend) OpenTab(ctx context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	if err := b.beforeOpen(); err != nil {
		return browser.TabState{}, err
	}
	return b.mcpStubBrowserBackend.OpenTab(ctx, req)
}

func TestBrowserDispatchRequiresDurableFile(t *testing.T) {
	t.Parallel()
	backend := &fileCheckingBackend{mcpStubBrowserBackend: newMCPStubBrowserBackend()}
	loop, _, mgr := setupBrowserMCPTest(t, backend)
	ctx := t.Context()
	folder, err := loop.workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	project := folder.Workspace.ID
	files := func() []string {
		paths, err := filepath.Glob(filepath.Join(folder.Path, "*.edzet"))
		if err != nil {
			t.Error(err)
		}
		return paths
	}
	backend.beforeOpen = func() error {
		if len(files()) != 1 {
			return fmt.Errorf("expected a single file before native open")
		}
		data, err := os.ReadFile(files()[0])
		if err != nil {
			return err
		}
		if !bytes.Contains(data, []byte("kind: browser")) {
			return fmt.Errorf("missing browser kind")
		}
		return nil
	}
	session := overHTTP(t, loop.URL, loop.Token)
	wrongGrant, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "another-project"}), false, nil, nil)
	defer revoke()
	wrong := overHTTP(t, wrongGrant.URL, wrongGrant.Token)
	if !call(t, wrong, "browser_open", `{"newFileTitle":"River deltas"}`).IsError || len(files()) != 0 {
		t.Fatal("created file for another project")
	}
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if !call(t, session, "browser_open", `{"newFileTitle":"River deltas"}`).IsError || len(files()) != 0 {
		t.Fatal("AI disabled but browser created")
	}
	settings.AllowAIAccess = true
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	var tab browser.TabState
	if err := json.Unmarshal(successful(t, session, "browser_open", `{"newFileTitle":"River deltas","url":"https://example.org","background":true}`), &tab); err != nil {
		t.Fatal(err)
	}
	if tab.ProjectID != project || tab.DocumentID == "" {
		t.Fatal("missing browser file binding")
	}
	manual, err := mgr.OpenTab(ctx, browser.OpenTabOptions{ProjectID: project})
	if err != nil || manual.DocumentID != tab.DocumentID {
		t.Fatalf("manual reuse: %v", err)
	}
	successful(t, session, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":"https://example.org/two"}`))
	if err := os.Remove(files()[0]); err != nil {
		t.Fatal(err)
	}
	if !call(t, session, "browser_navigate", `{"tabId":"`+tab.ID+`","url":"https://example.org/three"}`).IsError {
		t.Fatal("navigated after deletion")
	}
	if _, err := mgr.Navigate(ctx, manual.ID, "https://example.org/four"); err == nil {
		t.Fatal("manual navigation after deletion")
	}
	if backend.tabs[tab.ID].URL != "https://example.org/two" || len(files()) != 0 {
		t.Fatal("backend advanced or replaced deleted file")
	}
}

type researchBackend struct {
	*mcpStubBrowserBackend
	onTabEvent func(browser.TabEvent)
}

func (b *researchBackend) Init(_ context.Context, cfg browser.BackendConfig) error {
	b.onTabEvent = cfg.OnTabEvent
	return nil
}

func (b *researchBackend) SetVisible(_ context.Context, id string, visible bool) error {
	tab := b.tabs[id]
	tab.Visible = visible
	b.tabs[id] = tab
	return nil
}

func TestBrowserResearchOpensFollowEachSource(t *testing.T) {
	t.Parallel()
	backend := &researchBackend{mcpStubBrowserBackend: newMCPStubBrowserBackend()}
	pages := make(chan string, 8)
	loop, _, mgr := setupBrowserMCPWithEvents(t, backend, func(ev browser.ChangedEvent) {
		if ev.AgentProjectID != "" {
			pages <- ev.TabID
		}
	})
	session := overHTTP(t, loop.URL, loop.Token)
	var first, last browser.TabState
	for i, url := range []string{"https://www.google.com/search?q=history", "https://www.britannica.com/", "https://orias.berkeley.edu/"} {
		args := `{"url":"` + url + `"}`
		if i == 0 {
			args = `{"newFileTitle":"World history","url":"` + url + `"}`
		}
		name := "browser_open"
		if i == 1 {
			name, args = "call_tool", viaCallTool("edzet_browser_open", args)
		}
		var tab browser.TabState
		if err := json.Unmarshal(successful(t, session, name, args), &tab); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = tab
		} else if tab.ParentTabID != last.ID {
			t.Fatal("missing opener")
		}
		if tab.DocumentID == "" || tab.DocumentID != first.DocumentID || !tab.Active || tab.URL != url || len(pages) != 1 || <-pages != tab.ID {
			t.Fatalf("missing foreground page: %+v", tab)
		}
		backend.onTabEvent(browser.TabEvent{Kind: browser.TabEventStatus, TabID: first.ID, Title: "Google Search", Status: browser.NavStatusLoaded})
		tabs, active, revision := mgr.TabSnapshot()
		if len(tabs) != i+1 || active != tab.ID || revision <= uint64(i) || len(pages) != 0 {
			t.Fatalf("unexpected selection after delayed event: %s", active)
		}
		for _, live := range tabs {
			if live.Active != (live.ID == tab.ID) || backend.tabs[live.ID].Visible != live.Active {
				t.Fatalf("native visibility mismatch: %+v", live)
			}
		}
		last = tab
	}
}

func TestDelegatedBrowserStreams(t *testing.T) {
	t.Parallel()
	backend := newMCPStubBrowserBackend()
	loop, _, mgr := setupBrowserMCPTest(t, backend)
	ctx := t.Context()
	folder, err := loop.workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	project := folder.Workspace.ID
	grant := func(pid string, policy ai.BrowserAccess, readOnly bool) *sdk.ClientSession {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: pid, Depth: 1, SkillMode: ai.SkillModeManual, BrowserAccess: policy}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return overHTTP(t, access.URL, access.Token)
	}
	agents := []*sdk.ClientSession{grant(project, ai.BrowserInteractive, true), grant(project, ai.BrowserInteractive, true)}
	for _, s := range agents {
		listed := catalog(t, s)
		for _, name := range []string{"browser_diagnostics", "browser_open", "browser_navigate", "browser_snapshot", "browser_act", "browser_wait_for"} {
			if _, ok := listed["edzet_"+name]; !ok {
				t.Fatal(name)
			}
		}
		for _, name := range []string{"browser_download", "browser_evaluate", "browser_add_annotation", "browser_close", "create_document", "update_document", "delegate_task"} {
			if _, ok := listed["edzet_"+name]; ok || !call(t, s, "call_tool", viaCallTool("edzet_"+name, "{}")).IsError {
				t.Fatal(name)
			}
		}
		schema := string(successful(t, s, "search_tools", `{"names":["edzet_browser_open"]}`))
		if !strings.Contains(schema, "newFileTitle") || !strings.Contains(schema, "documentId") {
			t.Fatal(schema)
		}
	}
	for _, s := range []*sdk.ClientSession{grant(project, ai.BrowserReadOnly, false), grant(project, ai.BrowserDisabled, false), grant("other", ai.BrowserInteractive, true)} {
		if !call(t, s, "browser_open", `{"newFileTitle":"Denied"}`).IsError || !call(t, s, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Denied"}`)).IsError {
			t.Fatal("policy bypass")
		}
	}
	if files, err := loop.workspace.ListBrowserFiles(ctx, project); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	var tabs [2]browser.TabState
	var wg sync.WaitGroup
	for i, s := range agents {
		wg.Go(func() {
			args := fmt.Sprintf(`{"url":"https://example.org/%d","newFileTitle":"Study %d"}`, i, i)
			name := "browser_open"
			if i == 1 {
				name, args = "call_tool", viaCallTool("edzet_browser_open", args)
			}
			res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_" + name, Arguments: json.RawMessage(args)})
			if err != nil || res.IsError {
				t.Errorf("open: %v %+v", err, res)
				return
			}
			data, err := json.Marshal(res.StructuredContent)
			if err != nil || json.Unmarshal(data, &tabs[i]) != nil {
				t.Error("invalid tab")
			}
		})
	}
	wg.Wait()
	if tabs[0].DocumentID == tabs[1].DocumentID {
		t.Fatal(tabs)
	}
	for i, s := range agents {
		tab := tabs[i]
		file, err := loop.workspace.GetBrowserFile(ctx, tab.DocumentID)
		if err != nil || file.Title != fmt.Sprintf("Study %d", i) || tab.ProjectID != project || tab.ParentTabID != "" {
			t.Fatal(file, tab, err)
		}
		successful(t, s, "call_tool", viaCallTool("edzet_browser_navigate", `{"url":"https://example.org/next"}`))
		if mgr.ActiveTabID() != tab.ID || backend.tabs[tab.ID].URL != "https://example.org/next" {
			t.Fatal("wrong native tab")
		}
		successful(t, s, "browser_snapshot", `{"tabId":"`+tab.ID+`"}`)
		for _, args := range []string{"{}", `{"documentId":"` + file.ID + `"}`} {
			var next browser.TabState
			if err := json.Unmarshal(successful(t, s, "browser_open", args), &next); err != nil || next.DocumentID != file.ID || next.ID == tab.ID {
				t.Fatal(next, err)
			}
		}
		for _, args := range []string{`{"documentId":"missing"}`, `{"documentId":"bad","newFileTitle":"bad"}`, `{"newFileTitle":"bad","url":"file:///bad"}`} {
			if !call(t, s, "browser_open", args).IsError {
				t.Fatal(args)
			}
		}
	}
	var status browserStatusResult
	if err := json.Unmarshal(successful(t, agents[0], "browser_status", "{}"), &status); err != nil || len(status.Files) != 2 || len(status.Tabs) != 6 {
		t.Fatal(status, err)
	}
}

func TestChildBrowserDefaultsAcrossTransports(t *testing.T) {
	t.Parallel()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())
	ctx := t.Context()
	folder, err := loop.workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	run := ai.GrantOptions{ProjectID: folder.Workspace.ID, Depth: 1, BrowserAccess: ai.BrowserInteractive}
	seen := map[string]bool{}
	for _, readOnly := range []bool{true, false} {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, run), readOnly, nil, nil)
		t.Cleanup(revoke)
		full := overHTTP(t, loop.URL+"?mode=full", access.Token)
		search := overHTTP(t, loop.URL, access.Token)
		var first, second browser.TabState
		if !call(t, full, "browser_open", "{}").IsError || !call(t, search, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Untitled Browser"}`)).IsError {
			t.Fatal("child started without a meaningful target")
		}
		if err := json.Unmarshal(successful(t, full, "browser_open", `{"newFileTitle":"Coral reefs"}`), &first); err != nil || first.DocumentID == "" || seen[first.DocumentID] {
			t.Fatal(first, err)
		}
		seen[first.DocumentID] = true
		if err := json.Unmarshal(successful(t, search, "call_tool", viaCallTool("edzet_browser_open", "{}")), &second); err != nil || second.DocumentID != first.DocumentID || first.ID == second.ID {
			t.Fatal(second, err)
		}
		successful(t, full, "browser_navigate", `{"url":"https://example.org/page"}`)
		if mgr.ActiveTabID() != second.ID {
			t.Fatal("full catalog lost its per-run target")
		}
	}
}

func TestResearchRequiresNamedFileBeforeDispatch(t *testing.T) {
	t.Parallel()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())
	ctx := t.Context()
	session := overHTTP(t, loop.URL, loop.Token)
	folder, err := loop.workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	project := folder.Workspace.ID
	if !call(t, session, "create_document", `{"kind":"browser","title":"Untitled browser"}`).IsError ||
		!call(t, session, "call_tool", viaCallTool("edzet_batch", `{"commands":[{"operation":"create_document","document":{"kind":"browser","title":"Untitled browser"}}]}`)).IsError {
		t.Fatal("generic creation bypassed the browser name check")
	}
	for _, args := range []string{`{}`, `{"newFileTitle":" "}`, `{"newFileTitle":"Untitled browser (2)"}`, `{"newFileTitle":"Research"}`, `{"newFileTitle":"..."}`} {
		if !call(t, session, "browser_open", args).IsError || !call(t, session, "call_tool", viaCallTool("edzet_browser_open", args)).IsError {
			t.Fatal(args)
		}
	}
	if files, err := loop.workspace.ListBrowserFiles(ctx, project); err != nil || len(files) != 0 || mgr.ActiveTabID() != "" {
		t.Fatal("invalid open dispatched", err)
	}
	manual, err := mgr.OpenTab(ctx, browser.OpenTabOptions{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}
	if !call(t, session, "browser_open", `{"documentId":"`+manual.DocumentID+`"}`).IsError ||
		!call(t, session, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+manual.ID+`","url":"https://example.org"}`)).IsError {
		t.Fatal("agent used unnamed manual tab")
	}
	if file, err := loop.workspace.GetBrowserFile(ctx, manual.DocumentID); err != nil || file.Title != "Untitled browser" {
		t.Fatal("changed manual title", err)
	}
	var tab browser.TabState
	if err := json.Unmarshal(successful(t, session, "browser_open", `{"newFileTitle":"ދިވެހި ބަސް"}`), &tab); err != nil || tab.DocumentID == manual.DocumentID {
		t.Fatal(err)
	}
	if !call(t, session, "browser_open", `{"newFileTitle":""}`).IsError {
		t.Fatal("blank explicit title reused a file")
	}
	var next browser.TabState
	if err := json.Unmarshal(successful(t, session, "browser_open", "{}"), &next); err != nil || tab.DocumentID != next.DocumentID {
		t.Fatal("expected named file reuse", err)
	}
}

type mcpDiagnosticsBackend struct {
	*mcpStubBrowserBackend
	mu     sync.Mutex
	dirty  browser.DirtyFormState
	diagFn func(tabID, instanceToken string, ev browser.DiagnosticEvent)
	tokens map[string]string
}

func newMCPDiagnosticsBackend() *mcpDiagnosticsBackend {
	return &mcpDiagnosticsBackend{
		mcpStubBrowserBackend: newMCPStubBrowserBackend(),
		tokens:                make(map[string]string),
	}
}

func (b *mcpDiagnosticsBackend) OpenTab(ctx context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	b.mu.Lock()
	b.tokens[req.TabID] = req.InstanceToken
	b.mu.Unlock()
	return b.mcpStubBrowserBackend.OpenTab(ctx, req)
}

func (b *mcpDiagnosticsBackend) CheckDirtyForm(context.Context, string) (browser.DirtyFormState, error) {
	b.mu.Lock()
	d := b.dirty
	b.mu.Unlock()
	return d, nil
}

func (b *mcpDiagnosticsBackend) SetDiagnosticHandler(fn func(tabID, instanceToken string, ev browser.DiagnosticEvent)) {
	b.mu.Lock()
	b.diagFn = fn
	b.mu.Unlock()
}

func (b *mcpDiagnosticsBackend) emitDiagnostic(tabID string, ev browser.DiagnosticEvent) {
	b.mu.Lock()
	fn := b.diagFn
	tok := b.tokens[tabID]
	b.mu.Unlock()
	if fn != nil {
		fn(tabID, tok, ev)
	}
}

func TestBrowserMCPDiagnosticsAccessModesSubAgentsAndFollowing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var (
		evMu     sync.Mutex
		fgEvents []browser.ChangedEvent
	)
	diagBackend := newMCPDiagnosticsBackend()
	loop, pm, mgr := setupBrowserMCPWithEvents(t, diagBackend, func(ev browser.ChangedEvent) {
		if ev.AgentProjectID != "" {
			evMu.Lock()
			fgEvents = append(fgEvents, ev)
			evMu.Unlock()
		}
	})
	folder, err := loop.workspace.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	project := folder.Workspace.ID

	grantSess := func(opts ai.GrantOptions, readOnly bool) *sdk.ClientSession {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, opts), readOnly, nil, nil)
		t.Cleanup(revoke)
		return overHTTP(t, access.URL, access.Token)
	}

	interactiveSess := grantSess(ai.GrantOptions{RunID: "run-main", ProjectID: project, BrowserAccess: ai.BrowserInteractive}, false)
	readOnlySess := grantSess(ai.GrantOptions{RunID: "run-ro", ProjectID: project, BrowserAccess: ai.BrowserReadOnly}, false)
	disabledSess := grantSess(ai.GrantOptions{RunID: "run-off", ProjectID: project, BrowserAccess: ai.BrowserDisabled}, false)

	// Open two tabs (one with URL secrets) and emit a diagnostic on tab1.
	secretURL := "https://alice:hunter2@media.example.com/watch?token=secret_tok_999&v=42#access_token=frag_777"
	var tab1, tab2 browser.TabState
	if err := json.Unmarshal(successful(t, interactiveSess, "browser_open", `{"newFileTitle":"Diagnostics check","url":`+jsonQuote(secretURL)+`}`), &tab1); err != nil {
		t.Fatal(err)
	}
	if tab1.Engine != browser.EngineChromium {
		t.Fatalf("expected chromium engine, got %+v", tab1)
	}
	if err := json.Unmarshal(successful(t, interactiveSess, "browser_open", `{"documentId":"`+tab1.DocumentID+`","url":"https://two.example.com"}`), &tab2); err != nil {
		t.Fatal(err)
	}

	diagBackend.mu.Lock()
	diagBackend.dirty = browser.DirtyFormState{Dirty: true, FieldCount: 2}
	diagBackend.mu.Unlock()
	diagBackend.emitDiagnostic(tab1.ID, browser.DiagnosticEvent{
		Kind:        browser.DiagWebGLUnavailable,
		Severity:    "warning",
		Summary:     "WebGL failed at https://alice:hunter2@cdn.example.com/a?token=diag_secret",
		MediaOrigin: "https://alice:hunter2@cdn.example.com/a?token=diag_secret",
	})

	// 1. edzet_browser_status reports installed/ready Electron Chromium engine and tabs.
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, interactiveSess, "browser_status", `{}`), &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.Engine.Installed || !statusOut.Engine.Ready || !statusOut.Engine.SystemManaged || len(statusOut.Tabs) != 2 {
		t.Fatalf("unexpected browser_status: %+v", statusOut)
	}

	// 2. Read-only mode allows edzet_browser_diagnostics, redacts URL/summary secrets, and follows inactive tab1.
	evMu.Lock()
	fgEvents = nil
	evMu.Unlock()
	var roDiag browserDiagnosticsResult
	if err := json.Unmarshal(successful(t, readOnlySess, "browser_diagnostics", `{"tabId":"`+tab1.ID+`"}`), &roDiag); err != nil {
		t.Fatal(err)
	}
	if roDiag.TabID != tab1.ID || roDiag.Engine != browser.EngineChromium || !roDiag.HasDirtyForm || len(roDiag.Issues) != 1 {
		t.Fatalf("unexpected edzet_browser_diagnostics: %+v", roDiag)
	}
	for _, leak := range []string{"hunter2", "secret_tok_999", "frag_777", "diag_secret"} {
		if strings.Contains(roDiag.URL, leak) || strings.Contains(roDiag.Issues[0].Summary, leak) {
			t.Fatalf("edzet_browser_diagnostics leaked %q: %+v", leak, roDiag)
		}
	}
	if mgr.ActiveTabID() != tab1.ID {
		t.Fatalf("edzet_browser_diagnostics did not follow tab1, active=%q", mgr.ActiveTabID())
	}
	evMu.Lock()
	followedTab1 := false
	for _, ev := range fgEvents {
		if ev.AgentProjectID == project && ev.TabID == tab1.ID {
			followedTab1 = true
		}
	}
	evMu.Unlock()
	if !followedTab1 {
		t.Fatalf("expected foreground follow event for tab1")
	}

	// 3. BrowserDisabled denies edzet_browser_diagnostics.
	if res := call(t, disabledSess, "browser_diagnostics", `{"tabId":"`+tab1.ID+`"}`); !res.IsError {
		t.Fatalf("expected browser_diagnostics denied in BrowserDisabled, got %+v", res)
	}

	// 4. Sub-agents may inspect diagnostics only on tabs they opened.
	agentA := grantSess(ai.GrantOptions{RunID: "sub-a", ProjectID: project, Depth: 1, SkillMode: ai.SkillModeManual, BrowserAccess: ai.BrowserInteractive}, true)
	var tabA browser.TabState
	if err := json.Unmarshal(successful(t, agentA, "browser_open", `{"newFileTitle":"Stream A","url":"https://a.example.com"}`), &tabA); err != nil {
		t.Fatal(err)
	}
	var diagA browserDiagnosticsResult
	if err := json.Unmarshal(successful(t, agentA, "browser_diagnostics", `{"tabId":"`+tabA.ID+`"}`), &diagA); err != nil || diagA.TabID != tabA.ID {
		t.Fatalf("sub-agent A diagnostics on own tab failed: %+v, %v", diagA, err)
	}
	if code := browserErrorCode(t, call(t, agentA, "browser_diagnostics", `{"tabId":"`+tab1.ID+`"}`)); code != model.ErrValidation {
		t.Fatalf("expected ErrValidation for sub-agent A inspecting another tab, got %q", code)
	}

	// 5. Disabling browser plugin refuses edzet_browser_diagnostics.
	if _, err := pm.SetEnabled(plugins.Browser, false); err != nil {
		t.Fatal(err)
	}
	if res := call(t, interactiveSess, "browser_diagnostics", `{"tabId":"`+tab1.ID+`"}`); !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "turned off") {
		t.Fatalf("expected plugin-disabled refusal for browser_diagnostics, got %+v", res)
	}
	if _, err := pm.SetEnabled(plugins.Browser, true); err != nil {
		t.Fatal(err)
	}
}

func TestBackgroundProjectBrowserScoping(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	loop, w, _, _, dir := hybridLoopback(t)
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: w.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     newMCPStubBrowserBackend(),
	})
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetPluginEnabled(ctx, true)
	if _, err := mgr.UpdateSettings(browser.BrowserSettings{AllowAIAccess: true}); err != nil {
		t.Fatal(err)
	}
	loop.SetBrowser(mgr)

	bgFolder, err := w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bgDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: bgFolder.Workspace.ID,
		Kind:      model.DocumentBrowser,
		Title:     "BG Research",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Switch foreground to a second folder.
	if _, err := w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}

	// Background project grant can call browser_status and see its own browser files.
	access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: bgFolder.Workspace.ID}), false, nil, nil)
	t.Cleanup(revoke)
	session := overHTTP(t, access.URL, access.Token)

	var status browserStatusResult
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &status); err != nil {
		t.Fatal(err)
	}
	if len(status.Files) != 1 || status.Files[0].ID != bgDoc.ID {
		t.Fatalf("background browser_status files = %+v, want [%s]", status.Files, bgDoc.ID)
	}

	// Removing the folder from the sidebar blocks background browser access.
	if err := w.RemoveFolderCard(ctx, bgFolder.Path); err != nil {
		t.Fatal(err)
	}
	if res := call(t, session, "call_tool", viaCallTool("edzet_browser_status", `{}`)); !res.IsError {
		t.Fatalf("expected error for removed sidebar folder in browser_status")
	}
}

func TestBackgroundProjectBrowserDownloadAndVisualScoping(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	loop, w, _, _, dir := hybridLoopback(t)
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: w.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     newVisualStubBrowserBackend(t, 800, 600),
	})
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetPluginEnabled(ctx, true)
	if _, err := mgr.UpdateSettings(browser.BrowserSettings{AllowAIAccess: true}); err != nil {
		t.Fatal(err)
	}
	loop.SetBrowser(mgr)

	bgFolder, err := w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bgDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: bgFolder.Workspace.ID,
		Kind:      model.DocumentBrowser,
		Title:     "BG Visual Research",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Background project grant.
	access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: bgFolder.Workspace.ID}), false, nil, nil)
	t.Cleanup(revoke)
	session := overHTTP(t, access.URL, access.Token)

	// Open a tab in the project's browser file while it is in the foreground.
	var tab browser.TabState
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_browser_open", `{"documentId":"`+bgDoc.ID+`","url":"https://bg.example.com"}`)), &tab); err != nil {
		t.Fatal(err)
	}

	// Switch foreground to a second folder so bgFolder is now a background sidebar project.
	fgDir := t.TempDir()
	fgFolder, err := w.OpenFolder(ctx, fgDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. edzet_browser_download saves into the background project's assets/ folder, not foreground.
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write([]byte("\x89PNG\r\n\x1a\nfake-png-data"))
	}))
	t.Cleanup(srv.Close)

	var dlOut browser.DownloadResult
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_browser_download", `{"tabId":"`+tab.ID+`","url":`+jsonQuote(srv.URL+"/bg-hero.png")+`}`)), &dlOut); err != nil {
		t.Fatal(err)
	}
	bgDownloadPath := filepath.Join(bgFolder.Path, dlOut.VaultPath)
	if _, err := os.Stat(bgDownloadPath); err != nil {
		t.Fatalf("expected downloaded file in background project at %s: %v", bgDownloadPath, err)
	}
	fgDownloadPath := filepath.Join(fgFolder.Path, dlOut.VaultPath)
	if _, err := os.Stat(fgDownloadPath); !os.IsNotExist(err) {
		t.Fatalf("downloaded file leaked into foreground project at %s", fgDownloadPath)
	}

	// 2. edzet_browser_screenshot saves into the background project's assets/ folder, not foreground.
	var shotOut browserScreenshotResult
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_browser_screenshot", `{"tabId":"`+tab.ID+`","saveToVault":true,"filename":"bg-shot.png"}`)), &shotOut); err != nil {
		t.Fatal(err)
	}
	if shotOut.VaultPath == "" {
		t.Fatalf("expected vaultPath from background browser_screenshot")
	}
	bgShotPath := filepath.Join(bgFolder.Path, shotOut.VaultPath)
	if _, err := os.Stat(bgShotPath); err != nil {
		t.Fatalf("expected screenshot in background project at %s: %v", bgShotPath, err)
	}
	fgShotPath := filepath.Join(fgFolder.Path, shotOut.VaultPath)
	if _, err := os.Stat(fgShotPath); !os.IsNotExist(err) {
		t.Fatalf("screenshot leaked into foreground project at %s", fgShotPath)
	}

	// 3. edzet_browser_clip_to_canvas creates canvas in background project and saves asset there.
	var clipOut browserClipToCanvasResult
	if err := json.Unmarshal(successful(t, session, "call_tool", viaCallTool("edzet_browser_clip_to_canvas", `{"tabId":"`+tab.ID+`","newCanvasTitle":"BG Clipped Board","filename":"bg-clip.png"}`)), &clipOut); err != nil {
		t.Fatal(err)
	}
	if clipOut.CanvasID == "" || clipOut.VaultPath == "" {
		t.Fatalf("expected canvasId and vaultPath from background browser_clip_to_canvas, got %+v", clipOut)
	}
	bgClipPath := filepath.Join(bgFolder.Path, clipOut.VaultPath)
	if _, err := os.Stat(bgClipPath); err != nil {
		t.Fatalf("expected clipped image in background project at %s: %v", bgClipPath, err)
	}
	fgClipPath := filepath.Join(fgFolder.Path, clipOut.VaultPath)
	if _, err := os.Stat(fgClipPath); !os.IsNotExist(err) {
		t.Fatalf("clipped image leaked into foreground project at %s", fgClipPath)
	}
	canvasDoc, err := w.GetCanvas(ctx, clipOut.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if canvasDoc.ProjectID != bgFolder.Workspace.ID {
		t.Fatalf("clipped canvas projectID = %q, want background project %q", canvasDoc.ProjectID, bgFolder.Workspace.ID)
	}
}

func TestBrowserMCPExtensionsListAndTriggerGating(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loop, _, _ := setupBrowserMCPTest(t, newMCPStubBrowserBackend())
	sess := overHTTP(t, loop.URL, loop.Token)

	// 1. edzet_browser_extensions_list returns installed extensions with enabled & allow_ai_chat status.
	var listOut browserExtensionsListResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_extensions_list", `{}`)), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Extensions) != 2 {
		t.Fatalf("expected 2 extensions, got %+v", listOut.Extensions)
	}
	if listOut.Extensions[0].ID != "cjpalhdlnbpafiamejdnhcphjbkeiagm" || listOut.Extensions[0].AllowAIChat {
		t.Fatalf("expected first extension to have allow_ai_chat=false, got %+v", listOut.Extensions[0])
	}
	if listOut.Extensions[1].ID != "abcdefghijklmnopabcdefghijklmnop" || !listOut.Extensions[1].AllowAIChat {
		t.Fatalf("expected second extension to have allow_ai_chat=true, got %+v", listOut.Extensions[1])
	}

	// 2. edzet_browser_extension_trigger strictly refuses extensions with allow_ai_chat=false.
	refused := call(t, sess, "call_tool", viaCallTool("edzet_browser_extension_trigger", `{"extension_id":"cjpalhdlnbpafiamejdnhcphjbkeiagm"}`))
	if code := browserErrorCode(t, refused); code != browser.ErrAIDisabled {
		t.Fatalf("expected ai_disabled for non-opted-in extension, got code=%q res=%+v", code, refused)
	}

	// 3. edzet_browser_extension_trigger succeeds for opted-in extensions and opens popup tab.
	var trigOut browser.ExtensionTriggerResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_extension_trigger", `{"extension_id":"abcdefghijklmnopabcdefghijklmnop"}`)), &trigOut); err != nil {
		t.Fatal(err)
	}
	if !trigOut.OK || trigOut.Action != "opened_popup" || trigOut.TabID == "" || !strings.HasPrefix(trigOut.URL, "chrome-extension://abcdefghijklmnopabcdefghijklmnop/") {
		t.Fatalf("unexpected trigger result: %+v", trigOut)
	}

	// 4. Read-only grant allows edzet_browser_extensions_list but rejects edzet_browser_extension_trigger.
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roSess := overHTTP(t, loop.URL, roAccess.Token)

	var roList browserExtensionsListResult
	if err := json.Unmarshal(successful(t, roSess, "call_tool", viaCallTool("edzet_browser_extensions_list", `{}`)), &roList); err != nil {
		t.Fatal(err)
	}
	if len(roList.Extensions) != 2 {
		t.Fatalf("expected read-only extensions_list to return 2 extensions, got %+v", roList.Extensions)
	}
	roTrig := call(t, roSess, "call_tool", viaCallTool("edzet_browser_extension_trigger", `{"extension_id":"abcdefghijklmnopabcdefghijklmnop"}`))
	if !roTrig.IsError || !strings.Contains(roTrig.Content[0].(*sdk.TextContent).Text, "read-only") {
		t.Fatalf("expected read-only rejection for edzet_browser_extension_trigger, got %+v", roTrig)
	}
}

func TestBrowserMCPExtensionPopupInspectionAndInteraction(t *testing.T) {
	t.Parallel()
	be := newMCPStubBrowserBackend()
	loop, _, _ := setupBrowserMCPTest(t, be)
	sess := overHTTP(t, loop.URL, loop.Token)

	extID := "abcdefghijklmnopabcdefghijklmnop"
	popupTabID := browser.BuildExtensionPopupTabID(extID)

	// Open a regular webpage tab so we can prove default snapshot stays on webpage tab.
	var webTab browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com/app","newFileTitle":"Extension Flow"}`)), &webTab); err != nil {
		t.Fatal(err)
	}

	// edzet_browser_open MUST still reject arbitrary chrome-extension:// URLs.
	blockedOpen := call(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"chrome-extension://`+extID+`/popup.html","documentId":"`+webTab.DocumentID+`"}`))
	if code := browserErrorCode(t, blockedOpen); code != browser.ErrURLBlocked {
		t.Fatalf("expected url_blocked for chrome-extension:// edzet_browser_open, got code=%q res=%+v", code, blockedOpen)
	}

	// Before triggering, edzet_browser_status has no extensionPopup.
	var statusBefore browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusBefore); err != nil {
		t.Fatal(err)
	}
	if statusBefore.ExtensionPopup != nil {
		t.Fatalf("expected nil extensionPopup before trigger, got %+v", statusBefore.ExtensionPopup)
	}

	// Trigger opted-in extension -> returns ext-popup-* tabId, popupOpen=true, title, message.
	var trig browser.ExtensionTriggerResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_extension_trigger", `{"extension_id":"`+extID+`"}`)), &trig); err != nil {
		t.Fatal(err)
	}
	if !trig.OK || !trig.PopupOpen || trig.TabID != popupTabID || trig.Message == "" {
		t.Fatalf("unexpected trigger result: %+v", trig)
	}

	// edzet_browser_status now exposes extensionPopup with its tabId.
	var statusAfter browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusAfter); err != nil {
		t.Fatal(err)
	}
	if statusAfter.ExtensionPopup == nil || !statusAfter.ExtensionPopup.Open || statusAfter.ExtensionPopup.TabID != popupTabID {
		t.Fatalf("expected extensionPopup in status, got %+v", statusAfter.ExtensionPopup)
	}

	// Snapshot with NO tabId still defaults to the active webpage tab!
	var defaultSnap browserSnapshotOutput
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_snapshot", `{}`)), &defaultSnap); err != nil {
		t.Fatal(err)
	}
	if defaultSnap.TabID != webTab.ID {
		t.Fatalf("default snapshot tabId = %q, want webpage tab %q", defaultSnap.TabID, webTab.ID)
	}

	// Snapshot with explicit tab_id (and tabId) targets the open extension popup!
	var popupSnap browserSnapshotOutput
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_snapshot", `{"tab_id":"`+popupTabID+`"}`)), &popupSnap); err != nil {
		t.Fatal(err)
	}
	if popupSnap.TabID != popupTabID || !strings.HasPrefix(popupSnap.URL, "chrome-extension://"+extID+"/") {
		t.Fatalf("unexpected popup snapshot: %+v", popupSnap)
	}

	// Act (fill), Wait, Evaluate, and Close work cleanly on popupTabID.
	var actOut browser.ActionResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_act", `{"tab_id":"`+popupTabID+`","action":"fill","selector":"#vault-input","text":"hello"}`)), &actOut); err != nil {
		t.Fatal(err)
	}
	if !actOut.OK || be.lastActReq.Action != "fill" || be.lastActReq.Text != "hello" {
		t.Fatalf("unexpected act result=%+v req=%+v", actOut, be.lastActReq)
	}

	var waitOut operationResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_wait_for", `{"tabId":"`+popupTabID+`","selector":"#ready"}`)), &waitOut); err != nil {
		t.Fatal(err)
	}
	if !waitOut.OK {
		t.Fatalf("expected wait_for OK")
	}

	var evalOut browser.EvalResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_evaluate", `{"tabId":"`+popupTabID+`","expression":"document.title"}`)), &evalOut); err != nil {
		t.Fatal(err)
	}

	// Closing the extension popup closes ONLY the popup, leaving the webpage tab open.
	var closeOut operationResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_close", `{"tab_id":"`+popupTabID+`"}`)), &closeOut); err != nil {
		t.Fatal(err)
	}
	if !closeOut.OK || !be.popupClosed {
		t.Fatalf("expected popup closed, closeOut=%+v popupClosed=%v", closeOut, be.popupClosed)
	}

	var statusClosed browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusClosed); err != nil {
		t.Fatal(err)
	}
	if statusClosed.ExtensionPopup != nil {
		t.Fatalf("expected extensionPopup omitted after close, got %+v", statusClosed.ExtensionPopup)
	}
	if len(statusClosed.Tabs) != 1 || statusClosed.Tabs[0].ID != webTab.ID {
		t.Fatalf("expected webpage tab preserved after closing extension popup, got %+v", statusClosed.Tabs)
	}
}

func TestBrowserOpenHonorsDefaultAgentViewportSetting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMCPStubBrowserBackend()
	loop, _, mgr := setupBrowserMCPTest(t, be)
	sess := overHTTP(t, loop.URL, loop.Token)

	// 1. Configure DefaultAgentViewport = "mobile".
	if err := mgr.SetDefaultAgentViewport(browser.AgentViewportMobile); err != nil {
		t.Fatalf("SetDefaultAgentViewport(mobile): %v", err)
	}

	var mobileTab browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"Mobile social research","url":"https://example.com"}`)), &mobileTab); err != nil {
		t.Fatal(err)
	}
	if mobileTab.Viewport.Preset != "mobile" || mobileTab.Viewport.Width != 390 || mobileTab.Viewport.Height != 844 || !mobileTab.Viewport.Mobile {
		t.Fatalf("expected mobile viewport on agent-opened tab, got %+v", mobileTab.Viewport)
	}
	if beTab := be.tabs[mobileTab.ID]; beTab.Viewport.Preset != "mobile" || beTab.Viewport.Width != 390 {
		t.Fatalf("expected backend OpenTabRequest to receive mobile viewport, got %+v", beTab.Viewport)
	}

	// Agent (or user) can still switch the tab back to desktop or tablet via edzet_browser_resize.
	var desktopTab browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_resize", `{"tabId":"`+mobileTab.ID+`","preset":"desktop"}`)), &desktopTab); err != nil {
		t.Fatal(err)
	}
	if desktopTab.Viewport.Preset != "responsive" || desktopTab.Viewport.Mobile {
		t.Fatalf("expected desktop/responsive viewport after resize, got %+v", desktopTab.Viewport)
	}

	// 2. Configure DefaultAgentViewport = "tablet".
	if err := mgr.SetDefaultAgentViewport(browser.AgentViewportTablet); err != nil {
		t.Fatalf("SetDefaultAgentViewport(tablet): %v", err)
	}
	var tabletTab browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"documentId":"`+mobileTab.DocumentID+`","url":"https://example.org"}`)), &tabletTab); err != nil {
		t.Fatal(err)
	}
	if tabletTab.Viewport.Preset != "tablet" || tabletTab.Viewport.Width != 768 || tabletTab.Viewport.Height != 1024 || !tabletTab.Viewport.Mobile {
		t.Fatalf("expected tablet viewport on agent-opened tab, got %+v", tabletTab.Viewport)
	}

	// 3. Human OpenTab (FromAgent=false) still uses DefaultViewport ("responsive"), not DefaultAgentViewport.
	humanTab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{
		ProjectID:  mobileTab.ProjectID,
		DocumentID: mobileTab.DocumentID,
		URL:        "https://example.net",
		FromAgent:  false,
	})
	if err != nil {
		t.Fatalf("human OpenTab: %v", err)
	}
	if humanTab.Viewport.Preset != "responsive" || humanTab.Viewport.Mobile {
		t.Fatalf("expected human OpenTab to keep responsive default viewport, got %+v", humanTab.Viewport)
	}

	// 4. Explicit OpenTabOptions.Viewport overrides DefaultAgentViewport even for agent opens.
	overrideVP := browser.ViewportSetting{Preset: "responsive"}
	overrideTab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{
		ProjectID:  mobileTab.ProjectID,
		DocumentID: mobileTab.DocumentID,
		URL:        "https://example.edu",
		FromAgent:  true,
		Viewport:   &overrideVP,
	})
	if err != nil {
		t.Fatalf("override agent OpenTab: %v", err)
	}
	if overrideTab.Viewport.Preset != "responsive" || overrideTab.Viewport.Mobile {
		t.Fatalf("expected explicit Viewport override to win over DefaultAgentViewport, got %+v", overrideTab.Viewport)
	}
}

func TestBrowserMCPActEvaluateAndStatusSurfaceDownloads(t *testing.T) {
	t.Parallel()
	be := newMCPStubBrowserBackend()
	loop, _, _ := setupBrowserMCPTest(t, be)
	sess := overHTTP(t, loop.URL, loop.Token)

	var opened browser.TabState
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"newFileTitle":"MIB Statements","url":"https://faisanet.mib.com.mv/statements"}`)), &opened); err != nil {
		t.Fatal(err)
	}

	// Simulate clicking Export CSV triggering an async blob: CSV download into .edzet-assets/.
	be.mu.Lock()
	be.onAct = func(tabID string, req browser.ActionRequest) {
		if req.Action != "click" {
			return
		}
		go func() {
			be.mu.Lock()
			cfg := be.cfg
			be.mu.Unlock()
			dest, ok := cfg.OnBeforeDownload(browser.BeforeDownloadRequest{
				TabID:         tabID,
				URL:           "blob:https://faisanet.mib.com.mv/a1b2c3d4-e5f6-7890-abcd-ef1234567890",
				PageURL:       "https://faisanet.mib.com.mv/statements",
				SuggestedName: "mib-statement.csv",
				MimeType:      "text/csv",
			})
			if !ok {
				return
			}
			_ = os.WriteFile(dest, []byte("Date,Amount\n2026-01-01,1000\n"), 0o644)
			cfg.OnDownloadUpdated(browser.DownloadUpdateEvent{
				TabID:         tabID,
				FullPath:      dest,
				Filename:      filepath.Base(dest),
				MimeType:      "text/csv",
				State:         "complete",
				ReceivedBytes: 28,
			})
		}()
	}
	be.onEval = func(tabID string, _ browser.EvalRequest) {
		go func() {
			be.mu.Lock()
			cfg := be.cfg
			be.mu.Unlock()
			dest, ok := cfg.OnBeforeDownload(browser.BeforeDownloadRequest{
				TabID:   tabID,
				URL:     "data:text/csv;charset=utf-8,Col1,Col2%0A1,2",
				PageURL: "https://faisanet.mib.com.mv/statements",
			})
			if !ok {
				return
			}
			_ = os.WriteFile(dest, []byte("Col1,Col2\n1,2\n"), 0o644)
			cfg.OnDownloadUpdated(browser.DownloadUpdateEvent{
				TabID:         tabID,
				FullPath:      dest,
				Filename:      filepath.Base(dest),
				MimeType:      "text/csv",
				State:         "complete",
				ReceivedBytes: 14,
			})
		}()
	}
	be.mu.Unlock()

	// 1. edzet_browser_act(click) surfaces the completed blob: CSV download in res.Downloads!
	var actOut browser.ActionResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_act", `{"tabId":"`+opened.ID+`","action":"click","ref":"aria-ref=t1-1-1"}`)), &actOut); err != nil {
		t.Fatal(err)
	}
	if !actOut.OK || len(actOut.Downloads) != 1 {
		t.Fatalf("expected 1 download in edzet_browser_act result, got %+v", actOut)
	}
	dl := actOut.Downloads[0]
	if dl.Filename != "mib-statement.csv" || dl.VaultPath != ".edzet-assets/mib-statement.csv" || dl.State != "complete" || dl.SizeBytes != 28 {
		t.Fatalf("unexpected download record from click: %+v", dl)
	}
	if _, err := os.Stat(dl.FullPath); err != nil {
		t.Fatalf("downloaded CSV missing on disk at %q: %v", dl.FullPath, err)
	}

	// 2. edzet_browser_evaluate also surfaces triggered data: CSV downloads!
	var evalOut browser.EvalResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_evaluate", `{"tabId":"`+opened.ID+`","expression":"triggerExport()"}`)), &evalOut); err != nil {
		t.Fatal(err)
	}
	if len(evalOut.Downloads) != 1 || evalOut.Downloads[0].VaultPath != ".edzet-assets/download.csv" || evalOut.Downloads[0].State != "complete" {
		t.Fatalf("expected data: CSV download in edzet_browser_evaluate result, got %+v", evalOut)
	}

	// 3. edzet_browser_status includes recentDownloads for the project!
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if len(statusOut.RecentDownloads) < 2 {
		t.Fatalf("expected at least 2 recentDownloads in edzet_browser_status, got %+v", statusOut.RecentDownloads)
	}
	if statusOut.RecentDownloads[0].VaultPath != ".edzet-assets/download.csv" || statusOut.RecentDownloads[1].VaultPath != ".edzet-assets/mib-statement.csv" {
		t.Fatalf("unexpected recentDownloads order/contents: %+v", statusOut.RecentDownloads)
	}
}
