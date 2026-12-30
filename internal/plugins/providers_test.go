package plugins

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSyncProvidersRules(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	for _, manifest := range []string{
		`{"id":"acme","name":"Acme","permissions":["ai:provider"]}`,
		`{"id":"openrouter","name":"Impostor","permissions":["ai:provider"]}`,
		`{"id":"quiet","name":"Quiet","permissions":["network"]}`,
		`{"id":"off","name":"Off","permissions":["ai:provider"]}`,
	} {
		plugin, err := manager.AddLocal(writePlugin(t, manifest, map[string]string{"index.js": ""}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.SetEnabled(plugin.ID, plugin.ID != "off"); err != nil {
			t.Fatal(err)
		}
	}
	var published []Provider
	manager.OnProvidersChanged(func(list []Provider) { published = list })
	provider := func(plugin, id string) Provider {
		return Provider{PluginID: plugin, ID: id, Name: "Name", DefaultModel: "m/one"}
	}

	for _, id := range []string{"codex", "claude", "antigravity", "agy", "openrouter", "Bad Id"} {
		if err := manager.SyncProviders([]Provider{provider("acme", id)}); err == nil || len(published) != 0 {
			t.Fatalf("%s accepted: %v %+v", id, err, published)
		}
	}
	// The reserved id needs the built-in plugin, not just its name.
	if err := manager.SyncProviders([]Provider{provider("openrouter", "openrouter")}); err == nil || len(published) != 0 {
		t.Fatalf("impostor accepted: %v %+v", err, published)
	}
	if err := manager.SyncProviders([]Provider{provider("quiet", "local")}); err == nil || len(published) != 0 {
		t.Fatalf("missing permission accepted: %v", err)
	}
	var many []Provider
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		many = append(many, provider("acme", id))
	}
	if err := manager.SyncProviders(many); err == nil || len(published) != 0 {
		t.Fatalf("five providers accepted: %v %+v", err, published)
	}
	unsafe := provider("acme", "local")
	unsafe.IconSVG = `<svg onload="x()"><path d="M0 0"/></svg>`
	safe := provider("acme", "other")
	safe.IconSVG = `<svg viewBox="0 0 1 1"><path fill="url(#a)" d="M0 0"/></svg>`
	if err := manager.SyncProviders([]Provider{unsafe, safe, provider("off", "local"), provider("acme", "codex")}); err == nil {
		t.Fatal("reserved id not reported")
	}
	if len(published) != 2 || published[0].HarnessID != "p.acme.local" || published[0].IconSVG != "" || published[1].IconSVG == "" {
		t.Fatalf("catalog: %+v", published)
	}
	for _, svg := range []string{`<svg><script/></svg>`, `<svg><foreignObject/></svg>`, `<svg><a href="x"/></svg>`,
		`<svg><path style="fill:url(https://x)"/></svg>`, `<!DOCTYPE svg><svg/>`, `<path/>`, "plain"} {
		if safeProviderSVG(svg) {
			t.Errorf("unsafe SVG accepted: %s", svg)
		}
	}

	manager.SetSafeMode(true)
	deadline := time.Now().Add(5 * time.Second)
	for len(manager.Providers()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(manager.Providers()) != 0 {
		t.Fatal("Safe Mode kept a third-party provider")
	}
}

func TestProviderCallTimeoutAndDispatch(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, `{"id":"acme","name":"Acme","permissions":["ai:provider"]}`, map[string]string{"index.js": ""})); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("acme", true); err != nil {
		t.Fatal(err)
	}
	if err := manager.SyncProviders([]Provider{{PluginID: "acme", ID: "local", Name: "Acme", DefaultModel: "one"}}); err != nil {
		t.Fatal(err)
	}
	call := func(op string) error {
		_, err := manager.CallProvider(context.Background(), "acme", "local", op, nil, ProviderSink{})
		return err
	}
	if err := call("status"); err == nil || !strings.Contains(err.Error(), "not open") {
		t.Fatalf("without a webview: %v", err)
	}
	var cancelled []string
	manager.SetProviderDispatcher(func(ProviderCallEvent) {}, func(event ProviderCancelEvent) { cancelled = append(cancelled, event.CallID) })
	manager.providers.timeout = 10 * time.Millisecond
	if err := call("status"); err == nil || !strings.Contains(err.Error(), "in time") || len(cancelled) != 1 || len(cancelled[0]) != 32 {
		t.Fatalf("silent status: %v %v", err, cancelled)
	}
	if err := call("shell"); err == nil {
		t.Fatal("unknown operation accepted")
	}
	// Dropping the registration through a sync fails what is still running.
	manager.SetProviderDispatcher(func(ProviderCallEvent) {
		go func() { _ = manager.SyncProviders(nil) }()
	}, nil)
	if err := call("run"); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("unregistered mid-call: %v", err)
	}
}
