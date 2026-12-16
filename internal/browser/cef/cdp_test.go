package cef

import (
	"context"
	"testing"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/cdp"
)

type testSystemWebView struct {
	*fakeLiveLoader
	connected, released []string
}

func (f *testSystemWebView) dialCDP(_ context.Context, tabID string) (cdp.Transport, error) {
	f.connected = append(f.connected, tabID)
	return cdp.NewNativeTransport(func(_ context.Context, _, method, _ string, reply func(string, error)) error {
		if method == "Runtime.evaluate" {
			reply(`{"result":{"type":"string","value":"`+tabID+`"}}`, nil)
		} else {
			reply("{}", nil)
		}
		return nil
	}, func() error {
		f.released = append(f.released, tabID)
		return nil
	}), nil
}

func TestSystemWebViewCDPUsesTabIdentityWithoutDebugPort(t *testing.T) {
	loader := &testSystemWebView{fakeLiveLoader: newFakeLiveLoader()}
	be := NewBackend(BackendOptions{Loader: loader, GOOS: "windows", SkipAppProtocolHook: true})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := be.Init(ctx, browser.BackendConfig{}); err == nil {
		t.Fatal("accepted missing runtime")
	}
	if err := be.Init(ctx, browser.BackendConfig{FrameworkPath: "WebView2", URLPolicy: browser.NewURLPolicy("")}); err != nil {
		t.Fatal(err)
	}
	defer be.Shutdown(ctx)
	if loader.initCfg.RemoteDebugPort != 0 {
		t.Fatal("system engine requested a remote debug port")
	}
	provider := be.CDPProvider()
	defer provider.Close()
	for _, id := range []string{"first", "second"} {
		if _, err := be.OpenTab(ctx, browser.OpenTabRequest{TabID: id, URL: "https://example.com/"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"first", "second", "first"} {
		endpoint, err := be.DevToolsEndpoint(ctx, id)
		if err != nil || endpoint != id {
			t.Fatalf("endpoint %q, %v", endpoint, err)
		}
		result, err := provider.Evaluate(ctx, endpoint, id, browser.EvalRequest{Expression: "document.title"})
		if err != nil || result.Value != id {
			t.Fatalf("tab %q returned %+v, %v", id, result, err)
		}
	}
	if len(loader.connected) != 2 {
		t.Fatalf("sessions %v", loader.connected)
	}
	if err := provider.CloseTab("first"); err != nil {
		t.Fatal(err)
	}
	if len(loader.released) != 1 || loader.released[0] != "first" {
		t.Fatalf("released %v", loader.released)
	}
	if err := be.CloseTab(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := be.DevToolsEndpoint(ctx, "first"); err == nil {
		t.Fatal("closed tab retained an endpoint")
	}
}
