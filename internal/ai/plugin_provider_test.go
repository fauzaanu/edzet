package ai_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/design"
	"edzet/internal/mcp"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	"edzet/internal/testutil"
	"runtime"
)

var plugDBTemplate testutil.WorkspaceDBTemplate

// stubBuiltinCLIs installs fast no-op built-in CLI shims ahead of PATH so
// Runner.Usage and ListHarnesses never fall back to real host binaries in
// /opt/homebrew/bin or ~/.local/bin during plugin provider tests.
func stubBuiltinCLIs(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	names := []string{"agy", "antigravity-acp", "codex", "claude"}
	body := "#!/bin/sh\nexit 1\n"
	ext := ""
	if runtime.GOOS == "windows" {
		body = "@exit /b 1\r\n"
		ext = ".cmd"
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(bin, name+ext), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
}

const providerSecret = "sk-plugin-0123456789abcdef"

type plugHost struct{ manager *plugins.Manager }

func (h plugHost) Call(ctx context.Context, pluginID, providerID, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	return h.manager.CallProvider(ctx, pluginID, providerID, op, payload, plugins.ProviderSink(sink))
}

// plugRig is the real manager, loopback MCP server and runner, with a fake
// webview answering the provider calls.
type plugRig struct {
	workspace *app.Workspace
	t         *testing.T
	manager   *plugins.Manager
	runner    *ai.Runner
	loop      *mcp.Loopback

	mu       sync.Mutex
	events   []ai.Event
	cancels  []string
	calls    []string
	request  map[string]any
	run      func(callID string)
	status   string
	models   string
	quota    string
	image    string
	finished chan ai.Event
}

func newPlugRig(t *testing.T) *plugRig {
	t.Helper()
	stubBuiltinCLIs(t)
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	plugDBTemplate.Seed(t, dir, func(ctx context.Context, d string) error {
		s, err := store.Open(ctx, d)
		if err != nil {
			return err
		}
		return s.Close()
	})
	st, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	workspace := app.NewWorkspace(st, app.EventPublisher(func(app.WorkspaceChangedEvent) {}))
	if err := workspace.InitVault(t.Context()); err != nil {
		t.Fatal(err)
	}
	manager := plugins.NewManager(dir, nil)
	manager.SetSecretBackend(plugins.NewMemorySecretBackend())
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"edzet-plugin.json": `{"id":"acme","name":"Acme","permissions":["ai:provider","storage"]}`,
		"index.js":          "export default {}",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := manager.AddLocal(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("acme", true); err != nil {
		t.Fatal(err)
	}
	if err := manager.Secrets().Set("acme", "apiKey", providerSecret); err != nil {
		t.Fatal(err)
	}
	sm := skills.NewManager(dir, workspace.OpenVaultPath, nil)
	mcp.WirePlugins(workspace, manager, sm)
	loop, err := mcp.StartLoopback(workspace, app.NewExports(workspace, dir), manager, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	manager.Net().BlockLoopbackURL(loop.URL)

	rig := &plugRig{workspace: workspace, t: t, manager: manager, loop: loop, finished: make(chan ai.Event, 16),
		status: `{"configured":true}`,
		models: `[{"id":"acme/large","label":"Large","efforts":["low","nope"]},{"id":"acme/plain","label":"Plain","tools":false},{"id":"acme/paint","label":"Paint","image":true}]`,
		quota:  `{"plan":"Pro","windows":[{"label":"Credit","percentLeft":41.6}]}`}
	rig.runner = ai.NewRunner(dir, loop.Grant, func(event ai.Event) {
		rig.mu.Lock()
		rig.events = append(rig.events, event)
		rig.mu.Unlock()
		if event.Kind == "status" && event.Status != "running" {
			rig.finished <- event
		}
	}, st)
	t.Cleanup(rig.runner.Close)
	manager.SetProviderDispatcher(func(call plugins.ProviderCallEvent) { go rig.answer(call) }, func(cancel plugins.ProviderCancelEvent) {
		rig.mu.Lock()
		rig.cancels = append(rig.cancels, cancel.CallID)
		rig.mu.Unlock()
	})
	rig.runner.SetProviderHost(plugHost{manager}, manager.ProviderSecrets)
	manager.OnProvidersChanged(func(list []plugins.Provider) {
		infos := make([]ai.ProviderInfo, len(list))
		for i, p := range list {
			infos[i] = ai.ProviderInfo(p)
		}
		rig.runner.SyncPluginProviders(infos)
	})
	if err := manager.SyncProviders([]plugins.Provider{{PluginID: "acme", ID: "local", Name: "Acme AI", DefaultModel: "acme/large", Image: true, Quota: true, SettingsTab: "acme-settings"}}); err != nil {
		t.Fatal(err)
	}
	return rig
}

const plugID = "p.acme.local"

func (r *plugRig) answer(call plugins.ProviderCallEvent) {
	r.mu.Lock()
	r.calls = append(r.calls, call.CallID)
	status, models, quota, image, run := r.status, r.models, r.quota, r.image, r.run
	if call.Request != nil {
		data, _ := json.Marshal(call.Request)
		r.request = nil
		_ = json.Unmarshal(data, &r.request)
	}
	r.mu.Unlock()
	switch call.Op {
	case "status":
		_ = r.manager.ResolveProviderCall(call.CallID, status, "")
	case "models":
		_ = r.manager.ResolveProviderCall(call.CallID, models, "")
	case "quota":
		_ = r.manager.ResolveProviderCall(call.CallID, quota, "")
	case "image":
		_ = r.manager.ResolveProviderCall(call.CallID, image, "")
	case "run":
		run(call.CallID)
	}
}

func (r *plugRig) start(request ai.Request) string {
	r.t.Helper()
	request.Harness = plugID
	if request.Prompt == "" {
		request.Prompt = "You are the Edzet writing assistant.\nrules\n\nUser message:\nhello"
	}
	id, err := r.runner.Start(request)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *plugRig) wait() ai.Event {
	r.t.Helper()
	select {
	case event := <-r.finished:
		return event
	case <-time.After(10 * time.Second):
		r.t.Fatal("run did not finish")
		return ai.Event{}
	}
}

func (r *plugRig) snapshot() (events []ai.Event, calls, cancels []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events), slices.Clone(r.calls), slices.Clone(r.cancels)
}

func (r *plugRig) activity() []string {
	events, _, _ := r.snapshot()
	var rows []string
	for _, event := range events {
		if event.Kind == "mcp" {
			rows = append(rows, event.ToolName+" "+event.Status)
		}
	}
	return rows
}

func (r *plugRig) tool(callID, name, args string) (bool, string) {
	result, err := r.manager.ProviderCallTool(context.Background(), callID, name, json.RawMessage(args))
	if err != nil {
		r.t.Error(err)
	}
	return result.OK, result.Text
}

func (r *plugRig) toolNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	tools, _ := r.request["tools"].([]any)
	for _, tool := range tools {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	return names
}

func TestPluginProviderRunStreamsToolsAndRedacts(t *testing.T) {
	r := newPlugRig(t)
	var lateCall string
	r.run = func(callID string) {
		lateCall = callID
		_ = r.manager.ProviderStream(callID, "thinking", "using "+providerSecret)
		_ = r.manager.ProviderStream(callID, "text", "Let me look. ")
		if ok, text := r.tool(callID, "edzet_search_tools", `{"query":"documents"}`); !ok {
			t.Errorf("list: %s", text)
		}
		_ = r.manager.ProviderStream(callID, "heartbeat", "")
		_ = r.manager.ProviderStream(callID, "text", "Key "+providerSecret[:12])
		_ = r.manager.ProviderStream(callID, "text", providerSecret[12:]+" done.")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	const message = "What changed this week?"
	prompt := ai.ChatPrompt(ai.WritingContext{BrowserAccess: ai.BrowserInteractive}, ai.Scope{}, message)
	id := r.start(ai.Request{Prompt: prompt, History: []ai.ChatMessage{{Role: "user", Text: "earlier"}}})
	if end := r.wait(); end.Status != "done" {
		t.Fatalf("terminal: %+v", end)
	}
	run, err := r.runner.Get(id)
	if err != nil || run.Text != "Key [redacted] done." {
		t.Fatalf("reply: %q %v", run.Text, err)
	}
	events, _, cancels := r.snapshot()
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), providerSecret[:12]) {
		t.Fatalf("secret leaked: %s", data)
	}
	if !strings.Contains(string(data), "Let me look.") || !strings.Contains(string(data), `"kind":"thinking"`) {
		t.Fatalf("narration or thinking missing: %s", data)
	}
	if got := r.activity(); !slices.Equal(got, []string{"edzet_search_tools Running", "edzet_search_tools Done"}) {
		t.Fatalf("activity: %v", got)
	}
	if len(cancels) != 0 {
		t.Fatalf("a finished call was cancelled: %v", cancels)
	}
	request, _ := json.Marshal(r.request)
	system, _ := r.request["system"].(string)
	if !strings.Contains(system, "edzet_browser_status first") || !strings.Contains(system, "built-in web search immediately") ||
		system+"\n\nUser message:\n"+message != prompt || r.request["prompt"] != message ||
		r.request["mode"] != "chat" || r.request["model"] != "acme/large" || strings.Contains(string(request), r.loop.URL) {
		t.Fatalf("request: %s", request)
	}
	if !slices.Contains(r.toolNames(), "edzet_update_document") {
		t.Fatalf("tools: %v", r.toolNames())
	}
	// Late answers change nothing.
	if r.manager.ResolveProviderCall(lateCall, "", "boom") == nil || r.manager.ProviderStream(lateCall, "text", "late") == nil {
		t.Fatal("late answer accepted")
	}
	if _, err := r.manager.ProviderCallTool(t.Context(), lateCall, "edzet_list_projects", nil); err == nil {
		t.Fatal("late tool call accepted")
	}
	if after, _ := r.runner.Get(id); after.Text != run.Text || after.Status != "done" {
		t.Fatalf("late answer changed the run: %+v", after)
	}
}

func TestPluginProviderRespectsTheRunGrant(t *testing.T) {
	r := newPlugRig(t)
	r.run = func(callID string) {
		if ok, text := r.tool(callID, "edzet_create_document", `{"title":"x"}`); ok {
			t.Errorf("read-only write allowed: %s", text)
		}
		if ok, text := r.tool(callID, "edzet_call_tool", `{"name":"edzet_create_document","arguments":{"title":"x"}}`); ok {
			t.Errorf("read-only dispatched write allowed: %s", text)
		}
		_ = r.manager.ProviderStream(callID, "text", "done")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	r.start(ai.Request{ReadOnly: true, Prompt: "You are the Edzet writing assistant.\nWriting action: polish"})
	if end := r.wait(); end.Status != "done" {
		t.Fatalf("terminal: %+v", end)
	}
	if r.request["mode"] != "inline" || r.request["readOnly"] != true || r.request["prompt"] != "Writing action: polish" ||
		slices.Contains(r.toolNames(), "edzet_create_document") {
		t.Fatalf("inline request: %v %v", r.request["mode"], r.toolNames())
	}

	r.start(ai.Request{ReadOnly: true, Depth: 1, BrowserAccess: ai.BrowserInteractive, Prompt: "Research with Edzet Browser"})
	if end := r.wait(); end.Status != "done" || r.request["mode"] != "chat" || r.request["readOnly"] != true || slices.Contains(r.toolNames(), "edzet_create_document") {
		t.Fatalf("research child: %+v %v", end, r.request["mode"])
	}

	r.run = func(callID string) {
		if ok, text := r.tool(callID, "edzet_read_skill", `{"name":"writing-styles"}`); ok {
			t.Errorf("manual mode skill read allowed: %s", text)
		}
		if ok, text := r.tool(callID, "edzet_call_tool", `{"name":"edzet_read_skill","arguments":{"name":"writing-styles"}}`); ok {
			t.Errorf("manual mode dispatched skill read allowed: %s", text)
		}
		_ = r.manager.ProviderStream(callID, "text", "done")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	r.start(ai.Request{SkillMode: ai.SkillModeManual})
	if end := r.wait(); end.Status != "done" || slices.Contains(r.toolNames(), "edzet_read_skill") {
		t.Fatalf("manual: %+v %v", end, r.toolNames())
	}
	if !slices.Contains(r.activity(), "edzet_read_skill Failed") {
		t.Fatalf("activity: %v", r.activity())
	}

	// A model without tools cannot chat, but can run an inline action.
	r.run = func(callID string) {
		_ = r.manager.ProviderStream(callID, "text", "done")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	r.start(ai.Request{Model: "acme/plain"})
	if end := r.wait(); end.Status != "failed" || !strings.Contains(end.Text, "cannot use Edzet's tools") {
		t.Fatalf("no tools chat: %+v", end)
	}
	r.start(ai.Request{Model: "acme/plain", ReadOnly: true})
	if end := r.wait(); end.Status != "done" || len(r.toolNames()) != 0 {
		t.Fatalf("no tools inline: %+v %v", end, r.toolNames())
	}
}

func TestPluginProviderStopSilenceDisableAndErrors(t *testing.T) {
	r := newPlugRig(t)
	started := make(chan string, 4)
	r.run = func(callID string) {
		_ = r.manager.ProviderStream(callID, "text", "partial")
		started <- callID
	}
	cancelled := func(callID string) {
		t.Helper()
		_, _, cancels := r.snapshot()
		if !slices.Contains(cancels, callID) {
			t.Fatalf("no ProviderCancel for %s: %v", callID, cancels)
		}
		if r.manager.ResolveProviderCall(callID, "", "") == nil {
			t.Fatal("late resolve accepted")
		}
	}

	id := r.start(ai.Request{})
	callID := <-started
	if err := r.runner.Cancel(id); err != nil {
		t.Fatal(err)
	}
	if end := r.wait(); end.Status != "cancelled" {
		t.Fatalf("stop: %+v", end)
	}
	cancelled(callID)

	restore := ai.SetIdleTimeout(100 * time.Millisecond)
	r.start(ai.Request{})
	callID = <-started
	end := r.wait()
	restore()
	if end.Status != "failed" || !strings.Contains(end.Text, "sent nothing") {
		t.Fatalf("silence: %+v", end)
	}
	cancelled(callID)

	r.run = func(callID string) {
		_ = r.manager.ResolveProviderCall(callID, "", "rejected the key "+providerSecret+"\n please check")
	}
	r.start(ai.Request{})
	if end := r.wait(); end.Status != "failed" || end.Text != "rejected the key [redacted] please check" {
		t.Fatalf("error: %+v", end)
	}

	r.run = func(callID string) { started <- callID }
	r.start(ai.Request{})
	callID = <-started
	if _, err := r.manager.SetEnabled("acme", false); err != nil {
		t.Fatal(err)
	}
	if end := r.wait(); end.Status != "failed" || end.Text != "Acme AI was turned off" {
		t.Fatalf("disable: %+v", end)
	}
	cancelled(callID)
	if _, ok := r.runner.Registry().Get(plugID); ok || len(r.manager.Providers()) != 0 {
		t.Fatal("provider still registered")
	}
	if _, err := r.runner.Start(ai.Request{Harness: plugID, Prompt: "x"}); err == nil {
		t.Fatal("started a removed provider")
	}
}

func TestPluginProviderCreditBalance(t *testing.T) {
	for _, tc := range []struct {
		name, quota         string
		balance             *ai.CreditBalance
		denied, unavailable bool
	}{
		{"zero", `{"balance":{"amount":0,"currency":"usd"}}`, &ai.CreditBalance{Amount: 0, Currency: "USD"}, false, false},
		{"debt", `{"balance":{"amount":-3.42,"currency":"EUR"},"permissionsUnavailable":true}`, &ai.CreditBalance{Amount: -3.42, Currency: "EUR"}, false, false},
		{"credits", `{"balance":{"amount":1250.5,"unit":" credits "}}`, &ai.CreditBalance{Amount: 1250.5, Unit: "credits"}, false, false},
		{"permission", `{"permissionsUnavailable":true}`, nil, true, false},
		{"missing amount", `{"balance":{"currency":"USD"}}`, nil, false, true},
		{"invalid currency", `{"balance":{"amount":42,"currency":"???!!"}}`, nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlugRig(t)
			r.quota = tc.quota
			read := func() ai.HarnessUsage {
				rows, err := r.runner.Usage(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				return rows[len(rows)-1]
			}
			row := read()
			if row.Harness != plugID || row.PermissionsUnavailable != tc.denied || (row.Unavailable != "") != tc.unavailable ||
				(row.ObservedAt != "") != (tc.balance != nil) || (row.Balance == nil) != (tc.balance == nil) {
				t.Fatalf("usage: %+v", row)
			}
			if tc.balance != nil {
				if *row.Balance != *tc.balance {
					t.Fatalf("balance: %+v", row.Balance)
				}
				row.Balance.Amount++
				if *read().Balance != *tc.balance {
					t.Fatal("caller modified cached balance")
				}
			}
		})
	}
}

func TestPluginProviderListingUsageAndImage(t *testing.T) {
	r := newPlugRig(t)
	var found ai.Harness
	for _, harness := range r.runner.ListHarnesses() {
		if harness.ID == plugID {
			found = harness
		} else if harness.Source != "builtin" {
			t.Fatalf("builtin without source: %+v", harness)
		}
	}
	if !found.Available || !found.Image || !found.History || found.Source != "plugin" || found.PluginID != "acme" ||
		found.SettingsTab != "acme-settings" || found.Name != "Acme AI" {
		t.Fatalf("harness: %+v", found)
	}
	models := r.runner.ListModels(t.Context(), plugID)
	if len(models) != 4 || models[0].Label != "Default" || !slices.Equal(models[1].Efforts, []string{"low"}) || !models[3].Image {
		t.Fatalf("models: %+v", models)
	}
	usage, err := r.runner.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	row := usage[len(usage)-1]
	if row.Harness != plugID || row.Plan != "Pro" || len(row.Quota) != 1 || row.Quota[0].LeftPercent != 42 {
		t.Fatalf("usage: %+v", row)
	}

	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	if _, err := base64.StdEncoding.DecodeString(png); err != nil {
		t.Fatal(err)
	}
	r.image = `{"mime":"image/png","data":"` + png + `"}`
	saved := ""
	r.start(ai.Request{Prompt: "a boat", SaveImage: func(_ context.Context, name, encoded string) (string, error) {
		if encoded != png {
			return "", errors.New("wrong data")
		}
		saved = "assets/" + name
		return saved, nil
	}})
	if end := r.wait(); end.Status != "done" || saved == "" || r.request["model"] != "acme/paint" || r.request["mode"] != "image" {
		t.Fatalf("image: %+v %q %v", end, saved, r.request["model"])
	}

	r.status = `{"configured":false,"message":"Add a key"}`
	if _, err := r.runner.Start(ai.Request{Harness: plugID, Prompt: "x"}); err == nil || !strings.Contains(err.Error(), "Add a key") {
		t.Fatalf("unconfigured: %v", err)
	}
}

func TestPluginNetworkCannotReachTheLoopbackServer(t *testing.T) {
	r := newPlugRig(t)
	for _, target := range []string{r.loop.URL, strings.Replace(r.loop.URL, "127.0.0.1", "localhost", 1)} {
		response, err := r.manager.Net().HTTPClient().Get(target)
		if err == nil {
			response.Body.Close()
			t.Fatalf("reached %s", target)
		}
		if !strings.Contains(err.Error(), "not allowed") && !strings.Contains(err.Error(), "cannot reach") {
			t.Fatalf("refused for another reason: %v", err)
		}
	}
}

// Turning the openrouter plugin off removes its harness and quota row;
// turning it on again finds the stored key.
func TestTurningOpenRouterOffAndOn(t *testing.T) {
	rig := newPlugRig(t)
	if err := rig.manager.Secrets().Set("openrouter", "apiKey", "sk-or-v1-edzet-test-only"); err != nil {
		t.Fatal(err)
	}
	register := func() {
		t.Helper()
		if err := rig.manager.SyncProviders([]plugins.Provider{{PluginID: "openrouter", ID: "openrouter", Name: "OpenRouter",
			DefaultModel: "openrouter/auto", Image: true, Quota: true}}); err != nil {
			t.Fatal(err)
		}
	}
	listed := func() (harness, row bool) {
		t.Helper()
		harness = slices.ContainsFunc(rig.runner.ListHarnesses(), func(h ai.Harness) bool { return h.ID == "openrouter" })
		usage, err := rig.runner.Usage(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return harness, slices.ContainsFunc(usage, func(u ai.HarnessUsage) bool { return u.Harness == "openrouter" })
	}
	register()
	if harness, row := listed(); !harness || !row {
		t.Fatalf("enabled openrouter: harness %v, usage %v", harness, row)
	}
	if _, err := rig.manager.SetEnabled("openrouter", false); err != nil {
		t.Fatal(err)
	}
	if harness, row := listed(); harness || row {
		t.Fatalf("disabled openrouter: harness %v, usage %v", harness, row)
	}
	if _, err := rig.runner.Start(ai.Request{Harness: "openrouter", Prompt: "Hi"}); err == nil {
		t.Fatal("ran a provider that is turned off")
	}
	if _, err := rig.manager.SetEnabled("openrouter", true); err != nil {
		t.Fatal(err)
	}
	register()
	if harness, row := listed(); !harness || !row {
		t.Fatalf("enabled again: harness %v, usage %v", harness, row)
	}
	if value, found, err := rig.manager.Secrets().Get("openrouter", "apiKey"); err != nil || !found || value != "sk-or-v1-edzet-test-only" {
		t.Fatal("the stored key did not survive")
	}
}

func TestPluginProviderScreenshotIsImageOnly(t *testing.T) {
	r := newPlugRig(t)
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	var bridge *mcp.AppearanceBridge
	bridge = mcp.NewAppearanceBridge(func(n mcp.AppearanceNotice) {
		if _, err := bridge.Take(n.CallID); err != nil {
			t.Error(err)
			return
		}
		if err := bridge.Resolve(n.CallID, `{"mimeType":"image/png","data":"`+pixel+`"}`, ""); err != nil {
			t.Error(err)
		}
	})
	r.loop.SetAppearance(bridge)
	r.run = func(callID string) {
		result, err := r.manager.ProviderCallTool(t.Context(), callID, "edzet_call_tool", json.RawMessage(`{"name":"edzet_screenshot_ui","arguments":{}}`))
		if err != nil || !result.OK || !slices.Equal(result.Images, []string{"data:image/png;base64," + pixel}) {
			t.Errorf("missing provider screenshot, error %v", err)
		}
		if strings.Contains(result.Text, pixel) || strings.Contains(result.Text, "omitted") {
			t.Error("provider received image bytes or placeholder as text")
		}
		_ = r.manager.ProviderStream(callID, "text", "Checked the workspace.")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	r.start(ai.Request{})
	if end := r.wait(); end.Status != "done" {
		t.Fatalf("terminal: %v", end.Status)
	}
	events, _, _ := r.snapshot()
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), pixel) {
		t.Fatal("image sent to chat activity")
	}
}

func TestPluginProviderDesignPreviewSeparatesImageAndSummary(t *testing.T) {
	r := newPlugRig(t)
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	d, err := r.workspace.CreateDesign(t.Context(), "", nil, "Preview", design.NewScene("ig-square", 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	var bridge *app.DesignRenderBridge
	bridge = app.NewDesignRenderBridge(func(n app.DesignRenderNotice) {
		if _, err := bridge.Take(n.CallID); err != nil {
			t.Error(err)
		}
		if err := bridge.Resolve(n.CallID, pixel, "image/png", ""); err != nil {
			t.Error(err)
		}
	})
	r.workspace.SetDesignRenderer(bridge)
	r.run = func(callID string) {
		result, err := r.manager.ProviderCallTool(t.Context(), callID, "edzet_preview_design", json.RawMessage(`{"documentId":"`+d.ID+`"}`))
		if err != nil || !result.OK || !slices.Equal(result.Images, []string{"data:image/png;base64," + pixel}) || !strings.Contains(result.Text, d.ID) || strings.Contains(result.Text, pixel) {
			t.Errorf("missing preview image or summary: %v", err)
		}
		_ = r.manager.ProviderStream(callID, "text", "Checked the preview.")
		_ = r.manager.ResolveProviderCall(callID, "", "")
	}
	r.start(ai.Request{})
	if end := r.wait(); end.Status != "done" {
		t.Fatal(end.Status)
	}
	events, _, _ := r.snapshot()
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), pixel) {
		t.Fatal("image sent to chat activity")
	}
}
