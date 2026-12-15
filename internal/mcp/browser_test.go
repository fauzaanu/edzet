package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/browser/cef"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpStubBrowserBackend struct {
	tabs        map[string]browser.TabState
	lastActReq  browser.ActionRequest
}

func newMCPStubBrowserBackend() *mcpStubBrowserBackend {
	return &mcpStubBrowserBackend{tabs: make(map[string]browser.TabState)}
}

func (b *mcpStubBrowserBackend) Init(context.Context, browser.BackendConfig) error { return nil }
func (b *mcpStubBrowserBackend) Shutdown(context.Context) error                    { return nil }
func (b *mcpStubBrowserBackend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	st := browser.TabState{
		ID:         req.TabID,
		ProfileID:  req.ProfileID,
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
func (b *mcpStubBrowserBackend) Reload(context.Context, string, bool) error               { return nil }
func (b *mcpStubBrowserBackend) Stop(context.Context, string) error                       { return nil }
func (b *mcpStubBrowserBackend) GoBack(context.Context, string) error                     { return nil }
func (b *mcpStubBrowserBackend) GoForward(context.Context, string) error                  { return nil }
func (b *mcpStubBrowserBackend) SetZoom(context.Context, string, float64) error           { return nil }
func (b *mcpStubBrowserBackend) SetMuted(context.Context, string, bool) error             { return nil }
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
	b.lastActReq = req
	return browser.ActionResult{OK: true, URL: b.tabs[tabID].URL, Message: "acted:" + req.Action}, nil
}
func (b *mcpStubBrowserBackend) WaitFor(context.Context, string, browser.WaitRequest) error { return nil }
func (b *mcpStubBrowserBackend) Evaluate(_ context.Context, _ string, req browser.EvalRequest) (browser.EvalResult, error) {
	return browser.EvalResult{Value: "eval:" + req.Expression, Type: "string"}, nil
}
func (b *mcpStubBrowserBackend) HandleDialog(context.Context, string, bool, string) error { return nil }
func (b *mcpStubBrowserBackend) ClearProfileData(context.Context, string) error           { return nil }

func setupBrowserMCPTest(t *testing.T, backend browser.Backend) (*Loopback, *plugins.Manager, *browser.Manager) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := app.NewWorkspace(db, nil)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(w, dir)
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)

	mgr, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: dir,
		Backend:    backend,
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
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
	"edzet_browser_snapshot",
	"edzet_browser_open",
	"edzet_browser_navigate",
	"edzet_browser_act",
	"edzet_browser_wait_for",
	"edzet_browser_evaluate",
	"edzet_browser_resize",
	"edzet_browser_set_appearance",
	"edzet_browser_dialog",
	"edzet_browser_close",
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
	ctx := context.Background()
	loop, pm, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())

	searchSess := overHTTP(t, loop.URL, loop.Token)
	fullSess := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// 1. Search Mode discovers all 11 browser tools in the "browser" category.
	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSess, "search_tools", `{"category":"browser"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != 11 {
		t.Fatalf("expected 11 browser tools, got %+v", catRes)
	}
	fullCat := catalog(t, fullSess)
	for _, name := range allBrowserToolNames {
		if _, ok := fullCat[name]; !ok {
			t.Fatalf("full mode missing %s", name)
		}
	}

	// 2. Execute all 11 tools via edzet_call_tool.
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.AllowAIAccess || len(statusOut.Profiles) < 2 {
		t.Fatalf("unexpected browser_status: %+v", statusOut)
	}

	var opened browser.TabState
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`)), &opened); err != nil {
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

	// 4. Read-only run grant exposes ONLY edzet_browser_status and edzet_browser_snapshot.
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roFull := catalog(t, overHTTP(t, loop.URL+"?mode=full", roAccess.Token))
	if _, ok := roFull["edzet_browser_status"]; !ok {
		t.Fatal("read-only grant missing edzet_browser_status")
	}
	if _, ok := roFull["edzet_browser_snapshot"]; !ok {
		t.Fatal("read-only grant missing edzet_browser_snapshot")
	}
	for _, mutating := range []string{
		"edzet_browser_open", "edzet_browser_navigate", "edzet_browser_act",
		"edzet_browser_wait_for", "edzet_browser_evaluate", "edzet_browser_resize",
		"edzet_browser_set_appearance", "edzet_browser_dialog", "edzet_browser_close",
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
	if roCat.TotalTools != 2 {
		t.Fatalf("read-only browser category expected 2 tools, got %+v", roCat)
	}
	if res := call(t, roSearch, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`)); !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "read-only") {
		t.Fatalf("expected read-only rejection for edzet_browser_open, got %+v", res)
	}
}

func TestBrowserMCPEngineNotInstalledNeverDownloads(t *testing.T) {
	// Use real cef.Backend with no installed runtime; never downloads silently.
	cefBackend := cef.NewBackend(cef.BackendOptions{
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})
	loop, _, mgr := setupBrowserMCPTest(t, cefBackend)
	sess := overHTTP(t, loop.URL, loop.Token)

	// Status reports not installed without triggering download.
	var statusOut browserStatusResult
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_status", `{}`)), &statusOut); err != nil {
		t.Fatal(err)
	}
	if statusOut.Engine.Installed || statusOut.Engine.State != browser.EngineStateNotInstalled {
		t.Fatalf("expected not_installed engine status, got %+v", statusOut.Engine)
	}

	// Opening a tab returns engine_not_installed and never starts a download.
	res := call(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`))
	if code := browserErrorCode(t, res); code != browser.ErrEngineNotInstalled {
		t.Fatalf("expected %q, got %q", browser.ErrEngineNotInstalled, code)
	}
	if st := mgr.EngineStatus(); st.State != browser.EngineStateNotInstalled || st.Installed {
		t.Fatalf("engine state mutated after failed open: %+v", st)
	}
}

func TestBrowserMCPHumanControlAIDisabledAndURLBlocking(t *testing.T) {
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
	if err := json.Unmarshal(successful(t, sess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`)), &tab); err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []string{loop.URL, "file:///etc/hosts"} {
		res := call(t, sess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":`+jsonQuote(blocked)+`}`))
		if code := browserErrorCode(t, res); code != browser.ErrURLBlocked {
			t.Fatalf("expected %q for navigate(%q), got %q", browser.ErrURLBlocked, blocked, code)
		}
	}

	// 2. Human TakeControl rejects writes while still allowing snapshot.
	if _, err := mgr.TakeControl(tab.ID); err != nil {
		t.Fatal(err)
	}
	// Snapshot still works (read-only).
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_snapshot", `{"tabId":"`+tab.ID+`"}`))

	// Mutating operations are rejected with human_control.
	writeCalls := []struct {
		name string
		args string
	}{
		{"edzet_browser_navigate", `{"tabId":"` + tab.ID + `","url":"https://example.org"}`},
		{"edzet_browser_act", `{"tabId":"` + tab.ID + `","action":"click","ref":"aria-ref=t1-1-1"}`},
		{"edzet_browser_evaluate", `{"tabId":"` + tab.ID + `","expression":"1+1"}`},
		{"edzet_browser_resize", `{"tabId":"` + tab.ID + `","preset":"tablet"}`},
		{"edzet_browser_set_appearance", `{"tabId":"` + tab.ID + `","appearance":"light"}`},
		{"edzet_browser_dialog", `{"tabId":"` + tab.ID + `","accept":true}`},
		{"edzet_browser_close", `{"tabId":"` + tab.ID + `"}`},
	}
	for _, wc := range writeCalls {
		res := call(t, sess, "call_tool", viaCallTool(wc.name, wc.args))
		if code := browserErrorCode(t, res); code != browser.ErrHumanControl {
			t.Fatalf("expected %q for %s under human control, got %q", browser.ErrHumanControl, wc.name, code)
		}
	}

	// HandBack lets AI write again.
	if _, err := mgr.HandBack(tab.ID); err != nil {
		t.Fatal(err)
	}
	successful(t, sess, "call_tool", viaCallTool("edzet_browser_navigate", `{"tabId":"`+tab.ID+`","url":"https://example.org/resumed"}`))

	// 3. Disabling global AI access rejects both snapshot and writes with ai_disabled.
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args string
	}{
		{"edzet_browser_snapshot", `{"tabId":"` + tab.ID + `"}`},
		{"edzet_browser_open", `{"url":"https://example.com"}`},
		{"edzet_browser_navigate", `{"tabId":"` + tab.ID + `","url":"https://example.com"}`},
	} {
		res := call(t, sess, "call_tool", viaCallTool(tc.name, tc.args))
		if code := browserErrorCode(t, res); code != browser.ErrAIDisabled {
			t.Fatalf("expected %q for %s with ai_disabled, got %q", browser.ErrAIDisabled, tc.name, code)
		}
	}
}

func TestBrowserMCPRejectsUploadAndVerifiesHonestSchemas(t *testing.T) {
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
	if err := json.Unmarshal(successful(t, searchSess, "call_tool", viaCallTool("edzet_browser_open", `{"url":"https://example.com"}`)), &opened); err != nil {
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
	ctx := context.Background()
	loop, _, mgr := setupBrowserMCPTest(t, newMCPStubBrowserBackend())

	// Create a user custom profile and open a human tab with secret URL credentials/query.
	if _, err := mgr.CreateProfile("Private Banking"); err != nil {
		t.Fatal(err)
	}
	secretURL := "https://alice:hunter2@example.com/oauth?code=oauth_secret_999&api_key=key_secret_888&page=2#access_token=frag_secret_777"
	tab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{URL: secretURL})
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

	// 3. With AllowAIAccess == false, edzet_browser_status hides open tabs, activeTabId, and custom profiles.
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
	for _, p := range statusOff.Profiles {
		if !p.BuiltIn || p.Name == "Private Banking" {
			t.Fatalf("edzet_browser_status leaked user profile when AI access is disabled: %+v", p)
		}
	}
}
