package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeGrokToken = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

func fakeGrokScenarioBinary(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	path := filepath.Join(t.TempDir(), "grok")
	script := "#!/bin/sh\n" +
		"if [ -f .scenario ]; then read -r scenario < .scenario; elif [ -f ../.scenario ]; then read -r scenario < ../.scenario; else scenario=discover; fi\n" +
		"exec " + quote(self) + " -test.run='^TestGrokACPProcess$' -- \"$scenario\" \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGrokAgentArgsAndEffort(t *testing.T) {
	t.Parallel()
	if got := grokAgentArgs("", ""); !slices.Equal(got, []string{"agent", "--always-approve", "--no-leader", "stdio"}) {
		t.Fatalf("default args = %v", got)
	}
	if got := grokAgentArgs("Default", ""); !slices.Equal(got, []string{"agent", "--always-approve", "--no-leader", "stdio"}) {
		t.Fatalf("Default model args = %v", got)
	}
	if got := grokAgentArgs("grok-4.6", "xhigh"); !slices.Equal(got, []string{"agent", "--always-approve", "--no-leader", "--model", "grok-4.6", "--reasoning-effort", "xhigh", "stdio"}) {
		t.Fatalf("model+effort args = %v", got)
	}
	if got := grokAgentArgs("grok-4.5", "minimal"); !slices.Equal(got, []string{"agent", "--always-approve", "--no-leader", "--model", "grok-4.5", "--reasoning-effort", "low", "stdio"}) {
		t.Fatalf("minimal effort args = %v", got)
	}
}

func TestGrokBinaryDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	t.Run("finds grok in ~/.grok/bin", func(t *testing.T) {
		home := tempHome(t)
		t.Setenv("HOME", home)
		t.Setenv("PATH", t.TempDir())
		grokBin := filepath.Join(home, ".grok", "bin", "grok")
		if err := os.MkdirAll(filepath.Dir(grokBin), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(grokBin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		got, err := executable("grok")
		if err != nil || got != grokBin {
			t.Fatalf("executable(grok) = %q, %v; want %q", got, err, grokBin)
		}
	})
	t.Run("does not confuse Cursor agent binary with grok", func(t *testing.T) {
		home := tempHome(t)
		t.Setenv("HOME", home)
		binDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(binDir, "agent"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir)
		if _, err := executable("grok"); err == nil {
			t.Fatal("executable(grok) unexpectedly matched bare agent binary")
		}
	})
}

func TestParseGrokModelsOutput(t *testing.T) {
	t.Parallel()
	raw := []byte("Default model: grok-4.6\n\nAvailable models:\n  * grok-4.6 (default)\n  - grok-4.5\n  - bad model!\n  - grok-4.6\n")
	got := parseGrokModelsOutput(raw)
	want := []Model{
		{ID: "grok-4.6", Label: "Grok 4.6"},
		{ID: "grok-4.5", Label: "Grok 4.5"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseGrokModelsOutput = %+v, want %+v", got, want)
	}
	unauth := []byte("You are not authenticated.\n\nDefault model: grok-4.6\n\nAvailable models:\n  * grok-4.6 (default)\n  - grok-4.5\n")
	if got := parseGrokModelsOutput(unauth); len(got) != 0 {
		t.Fatalf("parseGrokModelsOutput(unauthenticated) = %+v, want empty", got)
	}
}

func TestGrokInitAuthenticated(t *testing.T) {
	t.Parallel()
	decode := func(raw string) acpInitialization {
		t.Helper()
		var init acpInitialization
		if err := json.Unmarshal([]byte(raw), &init); err != nil {
			t.Fatal(err)
		}
		return init
	}
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{
			name: "unauthenticated interactive only",
			raw:  `{"protocolVersion":1,"authMethods":[{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":null}}`,
			want: false,
		},
		{
			name: "interactive defaultAuthMethodId rejected",
			raw:  `{"protocolVersion":1,"authMethods":[{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":"grok.com"}}`,
			want: false,
		},
		{
			name: "cached_token default",
			raw:  `{"protocolVersion":1,"authMethods":[{"id":"cached_token"},{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":"cached_token"}}`,
			want: true,
		},
		{
			name: "xai.api_key default",
			raw:  `{"protocolVersion":1,"authMethods":[{"id":"xai.api_key"},{"id":"grok.com"}],"_meta":{"defaultAuthMethodId":"xai.api_key"}}`,
			want: true,
		},
		{
			name: "cached_token advertised without defaultAuthMethodId",
			raw:  `{"protocolVersion":1,"authMethods":[{"id":"cached_token"},{"id":"grok.com"}]}`,
			want: true,
		},
		{
			name: "no authMethods required",
			raw:  `{"protocolVersion":1}`,
			want: true,
		},
	}
	for _, tc := range cases {
		if got := grokInitAuthenticated(decode(tc.raw)); got != tc.want {
			t.Errorf("%s: grokInitAuthenticated = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func grokHarnessEntry(t *testing.T, harnesses []Harness) Harness {
	t.Helper()
	for _, h := range harnesses {
		if h.ID == "grok" {
			return h
		}
	}
	t.Fatalf("ListHarnesses() missing grok entry: %+v", harnesses)
	return Harness{}
}

func TestGrokAvailability(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}

	t.Run("missing binary", func(t *testing.T) {
		InvalidateHarnessCache()
		t.Setenv("PATH", t.TempDir())
		t.Setenv("HOME", tempHome(t))
		runner := NewRunner(t.TempDir(), nil, nil, nil)
		defer runner.Close()

		if h := grokHarnessEntry(t, runner.ListHarnesses()); h.Available {
			t.Fatalf("missing grok reported Available=true: %+v", h)
		}
		driver, ok := runner.Registry().Get("grok")
		if !ok || driver.Available(context.Background()) {
			t.Fatalf("grok driver Available = %v (found=%v), want false", ok && driver.Available(context.Background()), ok)
		}
		wantModels := []Model{{Label: "Default"}}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, wantModels) {
			t.Fatalf("ListModels(missing grok) = %+v, want %+v", got, wantModels)
		}
	})

	path := fakeGrokScenarioBinary(t)

	t.Run("installed but unauthenticated", func(t *testing.T) {
		InvalidateHarnessCache()
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		dir := runnerDirWithScenario(t, "discover-unauthenticated")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()

		if h := grokHarnessEntry(t, runner.ListHarnesses()); h.Available {
			t.Fatalf("unauthenticated grok reported Available=true: %+v", h)
		}
		driver, ok := runner.Registry().Get("grok")
		if !ok || driver.Available(context.Background()) {
			t.Fatalf("unauthenticated grok driver Available = true, want false")
		}
		wantModels := []Model{{Label: "Default"}}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, wantModels) {
			t.Fatalf("ListModels(unauthenticated grok) = %+v, want %+v", got, wantModels)
		}
		if _, err := os.Stat(filepath.Join(dir, "interactive-login-triggered")); err == nil {
			t.Fatal("unauthenticated availability probe triggered interactive login")
		}
	})

	t.Run("installed and authenticated via cached_token", func(t *testing.T) {
		InvalidateHarnessCache()
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		dir := runnerDirWithScenario(t, "discover")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()

		if h := grokHarnessEntry(t, runner.ListHarnesses()); !h.Available {
			t.Fatalf("authenticated grok reported Available=false: %+v", h)
		}
		driver, ok := runner.Registry().Get("grok")
		if !ok || !driver.Available(context.Background()) {
			t.Fatalf("authenticated grok driver Available = false, want true")
		}
		wantModels := []Model{
			{Label: "Default"},
			{ID: "grok-4.6", Label: "Grok 4.6", Efforts: []string{"low", "medium", "high", "xhigh"}},
			{ID: "grok-4.5", Label: "Grok 4.5", Efforts: []string{"low", "medium", "high"}},
		}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, wantModels) {
			t.Fatalf("ListModels(authenticated grok) = %+v, want %+v", got, wantModels)
		}
	})

	t.Run("installed and authenticated via xai.api_key", func(t *testing.T) {
		InvalidateHarnessCache()
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		dir := runnerDirWithScenario(t, "discover-api-key")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()

		if h := grokHarnessEntry(t, runner.ListHarnesses()); !h.Available {
			t.Fatalf("API-key authenticated grok reported Available=false: %+v", h)
		}
		models := runner.ListModels(context.Background(), "grok")
		if len(models) != 3 || models[1].ID != "grok-4.6" || models[2].ID != "grok-4.5" {
			t.Fatalf("ListModels(api-key grok) = %+v", models)
		}
	})

	t.Run("caches probe result and refreshes on InvalidateHarnessCache", func(t *testing.T) {
		InvalidateHarnessCache()
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		dir := runnerDirWithScenario(t, "discover-unauthenticated")
		if err := os.WriteFile(filepath.Join(dir, ".count-probes"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()

		probeCount := func() int {
			data, err := os.ReadFile(filepath.Join(dir, "probe-count"))
			if err != nil {
				return 0
			}
			return len(strings.Split(strings.TrimSpace(string(data)), "\n"))
		}

		if h := grokHarnessEntry(t, runner.ListHarnesses()); h.Available {
			t.Fatalf("initial unauthenticated Available = true, want false")
		}
		if got := probeCount(); got != 1 {
			t.Fatalf("probe count after first ListHarnesses = %d, want 1", got)
		}
		// Flip scenario to authenticated; cached result must still be returned without re-probing.
		if err := os.WriteFile(filepath.Join(dir, ".scenario"), []byte("discover\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if h := grokHarnessEntry(t, runner.ListHarnesses()); h.Available {
			t.Fatalf("cached ListHarnesses unexpectedly re-probed before invalidation")
		}
		if got := probeCount(); got != 1 {
			t.Fatalf("probe count after cached ListHarnesses = %d, want 1", got)
		}
		// Refresh clears the cache and re-probes fresh auth state.
		InvalidateHarnessCache()
		if h := grokHarnessEntry(t, runner.ListHarnesses()); !h.Available {
			t.Fatalf("ListHarnesses after InvalidateHarnessCache Available = false, want true")
		}
		if got := probeCount(); got != 2 {
			t.Fatalf("probe count after refresh = %d, want 2", got)
		}
	})
}

func TestGrokModelDiscovery(t *testing.T) {
	path := fakeGrokScenarioBinary(t)
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))

	t.Run("ACP initialize modelState", func(t *testing.T) {
		dir := runnerDirWithScenario(t, "discover")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()
		want := []Model{
			{Label: "Default"},
			{ID: "grok-4.6", Label: "Grok 4.6", Efforts: []string{"low", "medium", "high", "xhigh"}},
			{ID: "grok-4.5", Label: "Grok 4.5", Efforts: []string{"low", "medium", "high"}},
		}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, want) {
			t.Fatalf("ListModels(grok) = %+v, want %+v", got, want)
		}
	})

	t.Run("fallback to grok models CLI when initialize omits modelState", func(t *testing.T) {
		dir := runnerDirWithScenario(t, "discover-cli-fallback")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()
		want := []Model{
			{Label: "Default"},
			{ID: "grok-4.6", Label: "Grok 4.6"},
			{ID: "grok-4.5", Label: "Grok 4.5"},
		}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, want) {
			t.Fatalf("ListModels(grok) CLI fallback = %+v, want %+v", got, want)
		}
	})

	t.Run("unauthenticated install never fabricates fallback models", func(t *testing.T) {
		dir := runnerDirWithScenario(t, "discover-unauthenticated")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()
		want := []Model{{Label: "Default"}}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, want) {
			t.Fatalf("ListModels(unauthenticated grok) = %+v, want %+v", got, want)
		}
	})

	t.Run("probe failure returns only Default without fallback models", func(t *testing.T) {
		dir := runnerDirWithScenario(t, "discover-empty")
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()
		want := []Model{{Label: "Default"}}
		if got := runner.ListModels(context.Background(), "grok"); !reflect.DeepEqual(got, want) {
			t.Fatalf("ListModels(grok) probe failure = %+v, want %+v", got, want)
		}
	})
}

func TestGrokACPExecution(t *testing.T) {
	path := fakeGrokScenarioBinary(t)
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))

	cases := []struct {
		scenario, session, model, effort string
	}{
		{"new", "", "grok-4.6", "high"},
		{"resume-native", "01a2ce24-ba1a-7640-a1dd-175a9a535e06", "grok-4.5", "medium"},
		{"resume-load", "01a2ce24-ba1a-7640-a1dd-175a9a535e06", "Default", ""},
	}
	var wg sync.WaitGroup
	for _, tc := range cases {
		dir := runnerDirWithScenario(t, tc.scenario)
		wg.Go(func() {
			var mu sync.Mutex
			var events []Event
			runner := NewRunner(dir, func(_ context.Context, readOnly bool, _ []AttachedFile, emit func(Event)) (Access, func()) {
				if !readOnly {
					t.Errorf("%s: run did not preserve read-only grant", tc.scenario)
				}
				mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/mcp" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+fakeGrokToken {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					emit(Event{Kind: "mcp", ToolName: "edzet_get_document", CallID: "server-call", Status: "Running"})
					emit(Event{Kind: "mcp", ToolName: "edzet_get_document", CallID: "server-call", Status: "Done"})
					w.WriteHeader(http.StatusOK)
				}))
				return Access{mcp.URL + "/mcp", fakeGrokToken}, mcp.Close
			}, func(event Event) {
				mu.Lock()
				events = append(events, event)
				mu.Unlock()
			}, nil)
			defer runner.Close()
			id, err := runner.Start(Request{
				Harness:   "grok",
				SessionID: tc.session,
				Model:     tc.model,
				Effort:    tc.effort,
				Prompt:    "Write a summary.",
				ReadOnly:  true,
			})
			if err != nil {
				t.Errorf("%s: Start: %v", tc.scenario, err)
				return
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Errorf("%s: Grok ACP run timed out", tc.scenario)
				return
			}
			run, err := runner.Get(id)
			if err != nil || run.Status != "done" || run.Text != "Summary [redacted]" {
				t.Errorf("%s: run = %+v (err=%v)", tc.scenario, run, err)
				return
			}
			wantSession := tc.session
			if wantSession == "" {
				wantSession = "01a2ce24-ba1a-7640-a1dd-175a9a535e06"
			}
			if run.SessionID != wantSession {
				t.Errorf("%s: sessionId = %q, want %q", tc.scenario, run.SessionID, wantSession)
			}
			mu.Lock()
			snap := slices.Clone(events)
			mu.Unlock()
			var gotThinking, gotNativeTool bool
			var mcpStatuses []string
			for _, ev := range snap {
				raw, _ := json.Marshal(ev)
				if strings.Contains(string(raw), fakeGrokToken[:32]) || strings.Contains(string(raw), "replayed old") {
					t.Errorf("%s: leaked token or replayed transcript in event: %s", tc.scenario, raw)
				}
				if ev.Kind == "thinking" && strings.Contains(ev.Text, "Planning steps") {
					gotThinking = true
				}
				if ev.Kind == "tool" && ev.ToolName == "mcp__github__list_issues" {
					gotNativeTool = true
				}
				if ev.Kind == "tool" && (strings.Contains(ev.ToolName, "edzet") || ev.ToolName == "use_tool") {
					t.Errorf("%s: Grok use_tool Edzet MCP call was duplicated as native tool: %+v", tc.scenario, ev)
				}
				if ev.Kind == "mcp" {
					if ev.CallID != "server-call" || ev.ToolName != "edzet_get_document" {
						t.Errorf("%s: unexpected MCP event %+v", tc.scenario, ev)
					}
					mcpStatuses = append(mcpStatuses, ev.Status)
				}
			}
			if !gotThinking || !gotNativeTool || !slices.Equal(mcpStatuses, []string{"Running", "Done"}) {
				t.Errorf("%s: thinking=%v nativeTool=%v mcpStatuses=%v", tc.scenario, gotThinking, gotNativeTool, mcpStatuses)
			}
		})
	}
	wg.Wait()
}

func TestGrokFailureMessages(t *testing.T) {
	path := fakeGrokScenarioBinary(t)
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))

	cases := map[string]string{
		"fail-auth":       "Grok Build is not signed in. Run `grok login` in a terminal to sign in.",
		"fail-no-mcp":     "Grok Build ACP could not initialize with HTTP MCP support. Check its installation.",
		"fail-rpc":        "Grok Build reported error -32603: rate limited for Bearer [redacted]",
		"fail-disconnect": "Grok Build disconnected before finishing its reply",
		"fail-refusal":    "Grok Build refused this request",
		"fail-tokens":     "Grok Build reached its token limit before replying",
		"fail-rate-limit": "Grok Build usage limit reached. Try again later.",
		"fail-empty":      "Grok Build finished with an empty reply",
	}
	var wg sync.WaitGroup
	for scenario, want := range cases {
		dir := runnerDirWithScenario(t, scenario)
		wg.Go(func() {
			runner := NewRunner(dir, func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
				return Access{"http://127.0.0.1:1/mcp", fakeGrokToken}, func() {}
			}, nil, nil)
			defer runner.Close()
			id, err := runner.Start(Request{Harness: "grok", Prompt: "Hello", ReadOnly: true})
			if err != nil {
				t.Errorf("%s: Start: %v", scenario, err)
				return
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Errorf("%s: timed out", scenario)
				return
			}
			run, err := runner.Get(id)
			if err != nil {
				t.Errorf("%s: Get: %v", scenario, err)
				return
			}
			last := run.Events[len(run.Events)-1]
			if run.Status != "failed" || last.Text != want {
				t.Errorf("%s: status=%s text=%q, want failed %q", scenario, run.Status, last.Text, want)
			}
		})
	}
	wg.Wait()
}

func TestGrokCancelRun(t *testing.T) {
	path := fakeGrokScenarioBinary(t)
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))
	dir := t.TempDir()
	vaultDir := runnerDirWithScenario(t, "cancel")
	started := make(chan struct{}, 1)
	runner := NewRunner(dir, func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{"http://127.0.0.1:1/mcp", fakeGrokToken}, func() {}
	}, func(e Event) {
		if e.Kind == "thinking" {
			select {
			case started <- struct{}{}:
			default:
			}
		}
	}, nil)
	defer runner.Close()
	id, err := runner.Start(Request{Harness: "grok", Prompt: "Cancel me", Dir: vaultDir})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt did not start")
	}
	if err := runner.Cancel(id); err != nil {
		t.Fatal(err)
	}
	runner.Close()
	run, err := runner.Get(id)
	if err != nil || run.Status != "cancelled" {
		t.Fatalf("status = %q, err = %v", run.Status, err)
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "cancel-received")); err != nil {
		t.Fatal("Grok ACP subprocess did not receive session/cancel")
	}
}

func TestReadGrokUsage(t *testing.T) {
	t.Parallel()
	entry := HarnessUsage{Plan: "Local CLI"}
	readGrokUsage(strings.NewReader(`{"plan":"SuperGrok","windows":[{"period":"5h","usedPercent":30,"resetAt":"2027-01-01T10:00:00Z"},{"period":"7d","remainingPercent":80}]}`), &entry)
	want := []QuotaWindow{
		{Period: "5h", LeftPercent: 70, ResetAt: "2027-01-01T10:00:00Z"},
		{Period: "7d", LeftPercent: 80},
	}
	if entry.Plan != "SuperGrok" || !reflect.DeepEqual(entry.Quota, want) {
		t.Fatalf("entry = %+v, want plan SuperGrok windows %+v", entry, want)
	}
	plain := HarnessUsage{Plan: "Local CLI"}
	readGrokUsage(strings.NewReader("Error: `grok usage` can't show your plan's usage here yet."), &plain)
	if plain.Plan != "Local CLI" || len(plain.Quota) != 0 {
		t.Fatalf("plain error produced usage: %+v", plain)
	}
}

func TestGrokLiveDiscovery(t *testing.T) {
	if os.Getenv("EDZET_LIVE_GROK") == "" {
		t.Skip("set EDZET_LIVE_GROK=1 to probe the locally installed grok CLI")
	}
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	var grokHarness *Harness
	for _, h := range runner.ListHarnesses() {
		if h.ID == "grok" {
			h := h
			grokHarness = &h
			break
		}
	}
	if grokHarness == nil || !grokHarness.Available {
		t.Fatalf("grok harness not available on this host: %+v", grokHarness)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	models := runner.ListModels(ctx, "grok")
	if len(models) < 2 {
		t.Fatalf("expected Default + live Grok models, got %+v", models)
	}
	t.Logf("live harness: %+v", *grokHarness)
	t.Logf("live models: %+v", models)
}

// TestGrokACPProcess runs in a fresh subprocess to simulate `grok` CLI.
func TestGrokACPProcess(t *testing.T) {
	i := slices.Index(os.Args, "--")
	if i < 0 {
		return
	}
	scenario, args := os.Args[i+1], os.Args[i+2:]
	require := func(ok bool, msg string) {
		t.Helper()
		if !ok {
			t.Fatal(msg)
		}
	}
	work, err := os.Getwd()
	require(err == nil, "missing cwd")
	if len(args) > 0 && (args[0] == "login" || args[0] == "auth") {
		_ = os.WriteFile(filepath.Join(work, "interactive-login-triggered"), []byte(strings.Join(args, " ")), 0600)
		t.Fatalf("unexpected interactive grok command: %v", args)
	}
	if len(args) > 0 && args[0] == "models" {
		require(os.Getenv("GROK_DISABLE_AUTOUPDATER") == "1", "models probe did not set GROK_DISABLE_AUTOUPDATER=1")
		switch scenario {
		case "discover-cli-fallback":
			_, _ = io.WriteString(os.Stdout, "Default model: grok-4.6\n\nAvailable models:\n  * grok-4.6 (default)\n  - grok-4.5\n")
		case "discover-unauthenticated":
			_, _ = io.WriteString(os.Stdout, "You are not authenticated.\n\nDefault model: grok-4.6\n\nAvailable models:\n  * grok-4.6 (default)\n  - grok-4.5\n")
		}
		return
	}
	if strings.HasPrefix(scenario, "discover") {
		require(os.Getenv("GROK_DISABLE_AUTOUPDATER") == "1", "ACP discovery probe did not set GROK_DISABLE_AUTOUPDATER=1")
	}
	require(len(args) >= 3 && args[0] == "agent" && args[len(args)-1] == "stdio", "unexpected grok args: "+strings.Join(args, " "))
	require(slices.Contains(args, "--no-leader"), "missing --no-leader flag")
	require(!strings.Contains(strings.Join(os.Args, " "), fakeGrokToken) && !strings.Contains(strings.Join(os.Environ(), " "), fakeGrokToken), "bearer token leaked to args/env")

	if _, err := os.Stat(filepath.Join(work, ".count-probes")); err == nil {
		f, err := os.OpenFile(filepath.Join(work, "probe-count"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		require(err == nil, "open probe-count failed")
		_, _ = io.WriteString(f, "1\n")
		_ = f.Close()
	}

	if scenario == "new" {
		require(slices.Contains(args, "--always-approve"), "missing --always-approve")
		require(slices.Contains(args, "--model") && slices.Contains(args, "grok-4.6"), "missing --model grok-4.6")
		require(slices.Contains(args, "--reasoning-effort") && slices.Contains(args, "high"), "missing --reasoning-effort high")
	}

	input := bufio.NewScanner(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	read := func(method string) acpIncoming {
		t.Helper()
		require(input.Scan(), "missing request "+method)
		var message acpIncoming
		require(json.Unmarshal(input.Bytes(), &message) == nil && message.Version == "2.0" && message.Method == method, "unexpected request "+method)
		return message
	}
	send := func(m acpMessage) {
		t.Helper()
		m.Version = "2.0"
		require(output.Encode(m) == nil, "encode failed")
	}
	reply := func(req acpIncoming, result any) { send(acpMessage{ID: req.ID, Result: result}) }

	init := read("initialize")
	if scenario == "discover-empty" {
		return
	}
	capabilities := map[string]any{
		"loadSession":        true,
		"promptCapabilities": map[string]any{"image": true},
		"mcpCapabilities":    map[string]any{"http": scenario != "fail-no-mcp", "sse": true},
	}
	if scenario != "resume-load" {
		capabilities["sessionCapabilities"] = map[string]any{"resume": map[string]any{}, "list": map[string]any{}}
	}
	var authMethods []map[string]string
	var defaultAuthMethod any
	switch scenario {
	case "discover-unauthenticated", "fail-auth":
		authMethods = []map[string]string{{"id": "grok.com", "name": "Grok"}}
		defaultAuthMethod = nil
	case "discover-api-key":
		authMethods = []map[string]string{
			{"id": "xai.api_key", "name": "xai.api_key"},
			{"id": "grok.com", "name": "Grok"},
		}
		defaultAuthMethod = "xai.api_key"
	default:
		authMethods = []map[string]string{
			{"id": "cached_token", "name": "Cached Token"},
			{"id": "grok.com", "name": "Grok"},
		}
		defaultAuthMethod = "cached_token"
	}
	meta := map[string]any{
		"defaultAuthMethodId": defaultAuthMethod,
	}
	if scenario != "discover-cli-fallback" {
		meta["modelState"] = map[string]any{
			"currentModelId": "grok-4.6",
			"availableModels": []map[string]any{
				{
					"modelId": "grok-4.6",
					"name":    "Grok 4.6",
					"_meta": map[string]any{
						"supportsReasoningEffort": true,
						"reasoningEfforts": []map[string]any{
							{"id": "xhigh", "value": "xhigh"},
							{"id": "high", "value": "high"},
							{"id": "medium", "value": "medium"},
							{"id": "low", "value": "low"},
							{"id": "bogus", "value": "bogus"},
						},
					},
				},
				{
					"modelId": "grok-4.5",
					"name":    "Grok 4.5",
					"_meta": map[string]any{
						"supportsReasoningEffort": true,
						"reasoningEfforts": []map[string]any{
							{"id": "high", "value": "high"},
							{"id": "medium", "value": "medium"},
							{"id": "low", "value": "low"},
						},
					},
				},
			},
		}
	}
	initResult := map[string]any{
		"protocolVersion":   1,
		"agentCapabilities": capabilities,
		"authMethods":       authMethods,
		"_meta":             meta,
	}
	reply(init, initResult)
	if scenario == "discover-unauthenticated" {
		if input.Scan() {
			_ = os.WriteFile(filepath.Join(work, "interactive-login-triggered"), input.Bytes(), 0600)
			t.Fatalf("unexpected follow-up ACP message on unauthenticated probe: %s", input.Text())
		}
		return
	}
	if strings.HasPrefix(scenario, "discover") || scenario == "fail-no-mcp" {
		return
	}

	// Grok emits custom _x.ai/* notifications that must be safely ignored.
	send(acpMessage{Method: "_x.ai/mcp/servers_updated", Params: map[string]any{"mcpServers": []any{}}})

	method, sid := "session/new", "01a2ce24-ba1a-7640-a1dd-175a9a535e06"
	switch scenario {
	case "resume-native":
		method = "session/resume"
	case "resume-load":
		method = "session/load"
	}
	setup := read(method)
	if scenario == "fail-auth" {
		send(acpMessage{ID: setup.ID, Error: &acpRPCError{Code: -32000, Message: "Authentication required"}})
		return
	}
	var setupReq struct {
		CWD     string         `json:"cwd"`
		Session string         `json:"sessionId"`
		Servers []acpMCPServer `json:"mcpServers"`
	}
	require(json.Unmarshal(setup.Params, &setupReq) == nil && setupReq.CWD == work, "wrong setup cwd")
	require(len(setupReq.Servers) == 1 && setupReq.Servers[0].Type == "http" && setupReq.Servers[0].Name == "edzet", "missing edzet HTTP MCP server")
	server := setupReq.Servers[0]
	require(slices.Equal(server.Headers, []acpHeader{{Name: "Authorization", Value: "Bearer " + fakeGrokToken}}), "wrong MCP auth header")

	update := func(session, kind, text string) {
		send(acpMessage{Method: "session/update", Params: map[string]any{
			"sessionId": session,
			"update":    map[string]any{"sessionUpdate": kind, "content": map[string]string{"type": "text", "text": text}},
		}})
	}
	if scenario == "resume-load" {
		update(sid, "agent_message_chunk", "replayed old")
		reply(setup, struct{}{})
	} else if scenario == "resume-native" {
		reply(setup, map[string]any{
			"sessionId": sid,
			"models": map[string]any{
				"currentModelId":  "grok-4.6",
				"availableModels": []map[string]string{{"modelId": "grok-4.6", "name": "Grok 4.6"}, {"modelId": "grok-4.5", "name": "Grok 4.5"}},
			},
		})
		setModel := read("session/set_model")
		require(strings.Contains(string(setModel.Params), `"modelId":"grok-4.5"`) &&
			strings.Contains(string(setModel.Params), `"reasoningEffort":"medium"`), "resumed session did not pass modelId + _meta.reasoningEffort: "+string(setModel.Params))
		reply(setModel, struct{}{})
	} else {
		reply(setup, map[string]string{"sessionId": sid})
	}

	prompt := read("session/prompt")
	update(sid, "agent_thought_chunk", "Planning steps")
	if scenario == "cancel" {
		cancelMsg := read("session/cancel")
		require(len(cancelMsg.ID) == 0 && strings.Contains(string(cancelMsg.Params), sid) &&
			strings.Contains(string(cancelMsg.Params), `"cancelTrigger":"ctrl_c"`), "wrong session/cancel: "+string(cancelMsg.Params))
		require(os.WriteFile(filepath.Join(work, "cancel-received"), nil, 0600) == nil, "failed writing cancel marker")
		reply(prompt, map[string]string{"stopReason": "cancelled"})
		return
	}
	if strings.HasPrefix(scenario, "fail-") {
		switch scenario {
		case "fail-rpc":
			send(acpMessage{ID: prompt.ID, Error: &acpRPCError{Code: -32603, Message: "rate limited for Bearer " + fakeGrokToken}})
		case "fail-disconnect":
		case "fail-refusal":
			reply(prompt, map[string]string{"stopReason": "refusal"})
		case "fail-tokens":
			reply(prompt, map[string]string{"stopReason": "max_tokens"})
		case "fail-rate-limit":
			reply(prompt, map[string]string{"stopReason": "rate_limit"})
		case "fail-empty":
			reply(prompt, map[string]string{"stopReason": "end_turn"})
		}
		return
	}

	// Emit Grok use_tool MCP proxy calls for BOTH an external MCP server
	// (unwrapped to mcp__github__list_issues) and Edzet's MCP server (suppressed
	// so Edzet's run-scoped server remains the authoritative source).
	send(acpMessage{Method: "session/update", Params: map[string]any{
		"sessionId": sid,
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "native-mcp-1",
			"title":         "use_tool",
			"status":        "in_progress",
			"rawInput":      map[string]any{"tool_name": "github__list_issues", "tool_input": map[string]string{"repo": "edzet"}},
			"_meta":         map[string]any{"x.ai/tool": map[string]any{"name": "use_tool"}},
		},
	}})
	send(acpMessage{Method: "session/update", Params: map[string]any{
		"sessionId": sid,
		"update": map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    "native-mcp-1",
			"status":        "completed",
			"rawInput":      map[string]any{"tool_name": "github__list_issues", "tool_input": map[string]string{"repo": "edzet"}},
			"_meta":         map[string]any{"x.ai/tool": map[string]any{"name": "use_tool"}},
		},
	}})
	send(acpMessage{Method: "session/update", Params: map[string]any{
		"sessionId": sid,
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "edzet-proxy-1",
			"title":         "use_tool",
			"status":        "in_progress",
			"rawInput":      map[string]any{"tool_name": "edzet__edzet_get_document", "tool_input": map[string]string{"id": "d1"}},
			"_meta":         map[string]any{"x.ai/tool": map[string]any{"name": "use_tool"}},
		},
	}})
	// Call Edzet HTTP MCP endpoint directly to verify connectivity and auth header.
	mcpReq, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	require(err == nil, "bad MCP URL")
	mcpReq.Header.Set(server.Headers[0].Name, server.Headers[0].Value)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(mcpReq)
	require(err == nil && resp.StatusCode == http.StatusOK, "Edzet HTTP MCP call failed")
	resp.Body.Close()

	// Stream reply containing token split across chunks to verify redaction.
	update(sid, "agent_message_chunk", "Summary "+fakeGrokToken[:32])
	update(sid, "agent_message_chunk", fakeGrokToken[32:])
	reply(prompt, map[string]string{"stopReason": "end_turn"})
}
