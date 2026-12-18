package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

// Exercise the desktop plugin driver, runner and persisted chat. Only the
// webview's provider callbacks, CLI discovery targets and usage are synthetic.
type parityHost struct {
	configured bool
	models     []ai.Model
	listings   int
	runs       chan parityRun
}

type parityRun struct{ Model, Effort, Mode, Prompt string }

func (h *parityHost) Call(_ context.Context, plugin, provider, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	if plugin != "openrouter" || provider != "openrouter" {
		return nil, fmt.Errorf("unexpected provider %s/%s", plugin, provider)
	}
	switch op {
	case "status":
		return json.Marshal(map[string]bool{"configured": h.configured})
	case "models":
		h.listings++
		return json.Marshal(h.models)
	case "run":
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		var run parityRun
		if err := json.Unmarshal(data, &run); err != nil {
			return nil, err
		}
		h.runs <- run
		sink.Text("Synthetic reply")
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected operation %s", op)
}

type parityAI struct{ *app.AI }

func (parityAI) GetUsage(context.Context) ([]ai.HarnessUsage, error) {
	return []ai.HarnessUsage{
		{Harness: "codex", Available: true, Quota: []ai.QuotaWindow{{Period: "5h", LeftPercent: 5}}},
		{Harness: "claude", Available: true, Quota: []ai.QuotaWindow{{Period: "5h", LeftPercent: 82}}},
	}, nil
}

var parityProvider = ai.ProviderInfo{PluginID: "openrouter", ID: "openrouter", HarnessID: "openrouter", Name: "OpenRouter", DefaultModel: "openrouter/auto", Image: true}

func paritySession(t *testing.T) (*Session, *ai.Runner, *parityHost, <-chan ai.Terminal) {
	t.Helper()
	// ListHarnesses invokes codex login status. Prevent any lookup of installed CLIs.
	bin := t.TempDir()
	for _, name := range []string{"codex", "claude", "agy"} {
		script := "#!/bin/sh\nexit 0\n"
		if runtime.GOOS == "windows" {
			name += ".cmd"
			script = "@exit /b 0\r\n"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	w := workspace(t)
	f := openFolder(t, w)
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	host := &parityHost{runs: make(chan parityRun, 1)}
	runner.SetProviderHost(host, nil)
	service := parityAI{app.NewAI(w, runner)}
	s, _ := phoneSession(t, w, f, service)
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })
	return s, runner, host, ended
}

type parityPage struct {
	OK              bool
	Harness, Cursor string
	Providers       []struct {
		ID, Label, Source, Reason string
		Available                 *bool
		QuotaLeft                 *int
	}
	Models []struct {
		ID, Label, BaseID, Variant, Rank string
		Dhivehi                          bool
		Efforts                          []string
	}
}

func parityRead(t *testing.T, s *Session, q command) parityPage {
	t.Helper()
	q.ProjectID = s.testProjectID()
	var page parityPage
	if err := json.Unmarshal(s.Handle(t.Context(), encode(q)), &page); err != nil || !page.OK {
		t.Fatalf("%s failed: %v", q.Op, err)
	}
	return page
}

func TestModelParityActivation(t *testing.T) {
	s, runner, host, _ := paritySession(t)
	check := func() {
		t.Helper()
		desktop := runner.ListHarnesses()
		phone := parityRead(t, s, command{request: request{Op: "threads"}}).Providers
		if len(phone) != len(desktop) {
			t.Fatalf("phone lists %d providers, desktop lists %d", len(phone), len(desktop))
		}
		for i, h := range desktop {
			p := phone[i]
			if p.ID != h.ID || p.Label != h.Label || p.Source != h.Source || p.Available == nil || *p.Available != h.Available {
				t.Fatalf("provider %d: phone %+v, desktop %+v", i, p, h)
			}
			if !h.Available && p.Reason == "" {
				t.Errorf("missing setup guidance for %s", h.ID)
			}
			left, known := map[string]int{"codex": 5, "claude": 82}[p.ID]
			if known != (p.QuotaLeft != nil) || known && *p.QuotaLeft != left {
				t.Errorf("wrong quota for %s", p.ID)
			}
		}
	}
	q := command{request: request{Op: "chatSettings"}, Harness: "openrouter"}
	check()
	phoneCall(t, s, q, false)
	runner.SyncPluginProviders([]ai.ProviderInfo{parityProvider})
	check()
	phoneCall(t, s, q, false)
	q.Op = "newChat"
	phoneCall(t, s, q, false)
	if host.listings != 0 {
		t.Fatal("unconfigured plugin was queried for models")
	}
	host.configured = true
	check()
	if len(runner.ListHarnesses()) != 4 {
		t.Fatal("expected three CLIs plus OpenRouter")
	}
	q.Op = "chatSettings"
	phoneCall(t, s, q, true)
	runner.SyncPluginProviders(nil)
	check()
	phoneCall(t, s, q, false)
}

func TestModelParityCatalogPages(t *testing.T) {
	s, runner, host, _ := paritySession(t)
	host.configured = true
	runner.SyncPluginProviders([]ai.ProviderInfo{parityProvider})
	for _, count := range []int{chatModelPageSize - 1, chatModelPageSize, chatModelPageSize + 1, 2*chatModelPageSize + 1, 2001} {
		// count includes Default. Compare against the desktop driver's own cap.
		host.models = nil
		for i := 1; i < count; i++ {
			host.models = append(host.models, ai.Model{ID: fmt.Sprintf("vendor/model-%04d", i)})
		}
		want := runner.RefreshModels(t.Context(), "openrouter")
		before := host.listings
		q := command{request: request{Op: "chatSettings"}, Harness: "openrouter"}
		for offset := 0; offset < len(want); {
			page := parityRead(t, s, q)
			if page.Harness != q.Harness || len(page.Models) != min(chatModelPageSize, len(want)-offset) {
				t.Fatalf("count %d offset %d: wrong page length %d or harness %q", count, offset, len(page.Models), page.Harness)
			}
			for _, m := range page.Models {
				if m.ID != want[offset].ID || m.Label != want[offset].Label {
					t.Fatalf("row %d: got %q want %q", offset, m.ID, want[offset].ID)
				}
				offset++
			}
			if (page.Cursor != "") != (offset < len(want)) {
				t.Fatalf("wrong continuation at %d of %d", offset, len(want))
			}
			q.Cursor = page.Cursor
			host.models = []ai.Model{{ID: "vendor/replacement"}}
		}
		if host.listings != before+1 {
			t.Fatal("continuation re-ran discovery")
		}
	}
	q := command{request: request{Op: "chatSettings"}, Harness: "openrouter"}
	page := parityRead(t, s, q)
	if len(page.Models) != 2 || page.Models[1].ID != "vendor/replacement" {
		t.Fatal("fresh listing did not refresh")
	}
}

func TestModelParityPluginSend(t *testing.T) {
	s, runner, host, ended := paritySession(t)
	host.configured = true
	runner.SyncPluginProviders([]ai.ProviderInfo{parityProvider})
	const prefix = "Vendor/Model@2026+rev:free"
	exact := prefix + strings.Repeat("a", 200-len(prefix))
	low, extra := "google/gemini-hydrogen-low", "google/gemini-hydrogen_XHIGH"
	host.models = []ai.Model{
		{ID: exact, Efforts: []string{"max", "xhigh", "minimal", "high", "low", "unknown", "medium"}},
		{ID: low, Label: "Gemini Hydrogen (Low)", Efforts: []string{"low"}},
		{ID: extra, Label: "Gemini Hydrogen (Extra High)", Efforts: []string{"high"}},
		{ID: "anthropic/claude-haiku:free"},
		{ID: "vendor/image", ImageOnly: true}, {ID: exact}, {ID: "bad model"},
	}
	q := command{request: request{Op: "chatSettings"}, Harness: "openrouter"}
	rows := parityRead(t, s, q).Models
	if len(rows) != 5 || rows[0].ID != "" || rows[1].ID != exact || !slices.Equal(rows[1].Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected model list: %+v", rows)
	}
	for i, level := range []string{"low", "extra"} {
		m := rows[i+2]
		if m.ID != host.models[i+1].ID || m.BaseID != "google/gemini-hydrogen" || m.Variant != level || len(m.Efforts) != 0 || !m.Dhivehi || m.Rank != "best" {
			t.Errorf("variant: %+v", m)
		}
	}
	if !rows[4].Dhivehi || rows[4].Rank != "cheapest" {
		t.Errorf("Haiku pick: %+v", rows[4])
	}
	q.Op = "newChat"
	thread := phoneCall(t, s, q, true).Thread
	q.Op, q.Thread, q.Message = "send", thread, "Hello"
	high := "high"
	q.Model, q.Effort = &extra, &high
	phoneCall(t, s, q, false)
	for _, pick := range []struct{ model, effort, want string }{{exact, "xhigh", exact}, {extra, "", extra}, {low, "", low}, {"", "", "openrouter/auto"}} {
		q.Model, q.Effort = &pick.model, &pick.effort
		phoneCall(t, s, q, true)
		terminal := phoneReceive(t, ended)
		if terminal.Error != "" || terminal.Run.Status != "done" || terminal.Run.Text != "Synthetic reply" || terminal.Run.Harness != "openrouter" {
			t.Fatalf("terminal status %s: %s", terminal.Run.Status, terminal.Error)
		}
		if got := phoneReceive(t, host.runs); got != (parityRun{pick.want, pick.effort, "chat", "Hello"}) {
			t.Fatalf("provider received %+v", got)
		}
		saved, err := s.access.chats.GetThread(t.Context(), thread)
		if err != nil || saved.Harness != "openrouter" || saved.Model != pick.model || saved.Effort != pick.effort {
			t.Fatalf("saved %q %q: %v", saved.Model, saved.Effort, err)
		}
	}

	// Keep an existing thread open while the user changes the plugin setup.
	host.configured = false
	phoneCall(t, s, q, false)
	host.configured = true
	host.models = []ai.Model{{ID: exact, Efforts: []string{"medium"}}}
	stale := "xhigh"
	q.Model, q.Effort = &exact, &stale
	phoneCall(t, s, q, false)
	q.Op = "chatSettings"
	q.Model, q.Effort = nil, nil
	refreshed := parityRead(t, s, q).Models
	if len(refreshed) != 2 || refreshed[1].ID != exact || !slices.Equal(refreshed[1].Efforts, []string{"medium"}) {
		t.Fatal("effort options did not refresh")
	}
}
