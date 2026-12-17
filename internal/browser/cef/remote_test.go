package cef

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/cdp"
)

// The optional integration test launches a clean headless shell with a
// synthetic page. It never connects to an existing browser or profile.
type headlessPage struct {
	*fakeLoader
	client *cdp.Client
}

func (p *headlessPage) callPage(ctx context.Context, id, method string, params, out any) error {
	if id != "fixture" {
		return errPageUnavailable
	}
	return p.client.Call(ctx, "", method, params, out)
}

func TestRemoteHeadlessPage(t *testing.T) {
	shell := os.Getenv("EDZET_TEST_HEADLESS_SHELL")
	if shell == "" {
		t.Skip("set EDZET_TEST_HEADLESS_SHELL to chrome-headless-shell")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	fixture := `<style>*{margin:0}div{height:100vh;background:red}section{height:100vh;background:blue}</style><div onclick="this.style.background='lime'"></div><section></section>`
	cmd := exec.CommandContext(ctx, shell, "--headless", "--disable-background-networking", "--user-data-dir="+dir, "--remote-debugging-port=0", "--window-size=640,480", "data:text/html,"+url.PathEscape(fixture))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	var ws string
	for ws == "" {
		if ctx.Err() != nil {
			t.Fatal("headless page did not start")
		}
		time.Sleep(40 * time.Millisecond)
		data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		if err != nil {
			continue
		}
		port, _, ok := strings.Cut(string(data), "\n")
		if !ok {
			continue
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+"/json/list", nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		var targets []devToolsTarget
		err = json.NewDecoder(res.Body).Decode(&targets)
		res.Body.Close()
		if err == nil && len(targets) == 1 && strings.HasPrefix(targets[0].URL, "data:text/html,") {
			ws = targets[0].WebSocketDebuggerURL
		}
	}
	transport, err := cdp.DialWebSocket(ctx, ws)
	if err != nil {
		t.Fatal("headless transport unavailable")
	}
	client := cdp.NewClient(transport)
	defer client.Close()
	b := &Backend{loader: &headlessPage{newFakeLoader(), client}, loaded: true, tabs: map[string]*cefTab{"fixture": {state: browser.TabState{Visible: true}}}}
	color := func(channel int) {
		t.Helper()
		for attempt := 1; ctx.Err() == nil; attempt++ {
			data, err := b.CapturePage(ctx, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			img, err := jpeg.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			r, g, blue, _ := img.At(80, 80).RGBA()
			channels := []uint32{r, g, blue}
			if channels[channel] > 60000 && channels[(channel+1)%3] < 1000 && channels[(channel+2)%3] < 1000 {
				t.Logf("channel %d ready after %d capture(s)", channel, attempt)
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("missing color channel %d", channel)
	}
	color(0)
	if err := b.PagePointer(ctx, "fixture", "click", .5, .5, 0, 0, func() bool { return false }); err == nil {
		t.Fatal("stale input accepted")
	}
	color(0)
	start := time.Now()
	if err := b.PagePointer(ctx, "fixture", "click", .5, .5, 0, 0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	color(1)
	t.Logf("click to changed JPEG pixel %v", time.Since(start))
	start = time.Now()
	if err := b.PagePointer(ctx, "fixture", "scroll", .5, .5, 0, 750, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	color(2)
	t.Logf("scroll to changed JPEG pixel %v", time.Since(start))
}
