package ai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCodexUsageProtocol(t *testing.T) {
	var input strings.Builder
	entry := HarnessUsage{Plan: "Local CLI"}
	readCodexUsage(&input, strings.NewReader(`{"id":1,"result":{}}
{"method":"account/rateLimits/updated","params":{}}
{"id":2,"result":{"rateLimits":{"limitId":"other","planType":"untrusted"},"rateLimitsByLimitId":{}}}
`), &entry)
	if entry.Plan != "Local CLI" || len(entry.Quota) != 0 {
		t.Fatalf("unsupported result accepted: %+v", entry)
	}
	input.Reset()
	readCodexUsage(&input, strings.NewReader(`{"id":1,"result":{}}
{"method":"account/rateLimits/updated","params":{}}
{"id":2,"result":{"rateLimits":{"limitId":"other"},"rateLimitsByLimitId":{"codex":{"planType":"plus","primary":{"windowDurationMins":10080,"usedPercent":40},"secondary":{"windowDurationMins":300,"usedPercent":0,"resetsAt":1730947200}}}}}
`), &entry)
	want := []QuotaWindow{{Period: "5h", LeftPercent: 100, ResetAt: "2024-11-07T02:40:00Z"}, {Period: "7d", LeftPercent: 60}}
	if entry.Plan != "Plus" || len(entry.Quota) != 2 || entry.Quota[0] != want[0] || entry.Quota[1] != want[1] {
		t.Fatalf("unexpected usage: %+v", entry)
	}
	if !strings.Contains(input.String(), `"method":"account/rateLimits/read"`) {
		t.Fatal("missing rate limits request")
	}
}

func TestCodexRejectsOutOfRangeWindows(t *testing.T) {
	entry := HarnessUsage{Plan: "Local CLI"}
	parseCodexLimits([]byte(`{"rateLimits":{"planType":"unknown","primary":{"windowDurationMins":300,"usedPercent":101},"secondary":{"windowDurationMins":0,"usedPercent":30}}}`), &entry)
	if entry.Plan != "Local CLI" || len(entry.Quota) != 0 {
		t.Fatalf("unexpected usage: %+v", entry)
	}
}

func TestAntigravityUsageCommand(t *testing.T) {
	entry := HarnessUsage{Plan: "Local CLI"}
	readAntigravityUsage(strings.NewReader(`{"status":"SUCCESS","response":"text","command":{"name":"usage","data":{"groups":[
{"name":"Gemini Models","buckets":[{"id":"g-weekly","window":"weekly","remaining_fraction":0.3673,"reset_time":"2026-12-12T22:39:10Z"},{"id":"g-5h","window":"5h","remaining_fraction":0.9157,"reset_time":"2026-12-07T22:37:09Z"}]},
{"name":"Claude and GPT models","buckets":[{"window":"weekly","remaining_fraction":0,"reset_time":"2026-12-10T23:16:07Z"},{"window":"5h","disabled":true,"remaining_fraction":1},{"window":"monthly","remaining_fraction":0.5},{"window":"5h","remaining_fraction":2}]}]}}}`), &entry)
	want := []QuotaWindow{
		{Group: "Gemini Models", Period: "5h", LeftPercent: 92, ResetAt: "2026-12-07T22:37:09Z"},
		{Group: "Gemini Models", Period: "7d", LeftPercent: 37, ResetAt: "2026-12-12T22:39:10Z"},
		{Group: "Claude and GPT models", Period: "5h", LeftPercent: 100, Paused: true},
		{Group: "Claude and GPT models", Period: "7d", LeftPercent: 0, ResetAt: "2026-12-10T23:16:07Z"},
	}
	if len(entry.Quota) != len(want) {
		t.Fatalf("quota = %+v", entry.Quota)
	}
	for i := range want {
		if entry.Quota[i] != want[i] {
			t.Errorf("window %d = %+v, want %+v", i, entry.Quota[i], want[i])
		}
	}
	failed := HarnessUsage{}
	readAntigravityUsage(strings.NewReader(`{"status":"ERROR","command":{"name":"usage","data":{"groups":[{"name":"x","buckets":[{"window":"5h","remaining_fraction":1}]}]}}}`), &failed)
	if len(failed.Quota) != 0 {
		t.Fatalf("failed command accepted: %+v", failed.Quota)
	}
}

func TestClaudeRateLimitEvent(t *testing.T) {
	var quota []QuotaWindow
	s := newStream("claude", "", func(Event) {})
	s.consume([]byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1796688000,"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":0.16,"resetsAt":1796688000,"status":"allowed"},"seven_day":{"utilization":1.2,"resetsAt":1797249600,"status":"allowed"}}},"session_id":"abc"}`))
	quota = s.quota
	want := []QuotaWindow{{Period: "5h", LeftPercent: 84, ResetAt: "2026-12-08T00:00:00Z"}, {Period: "7d", LeftPercent: 0, ResetAt: "2026-12-14T12:00:00Z"}}
	if len(quota) != 2 || quota[0] != want[0] || quota[1] != want[1] {
		t.Fatalf("quota = %+v", quota)
	}
	// The public fields alone still identify a spent window.
	rejected := parseClaudeRateLimit([]byte(`{"status":"rejected","resetsAt":1796688000,"rateLimitType":"seven_day"}`))
	if len(rejected) != 1 || rejected[0].Period != "7d" || rejected[0].LeftPercent != 0 {
		t.Fatalf("rejected = %+v", rejected)
	}
	if got := parseClaudeRateLimit([]byte(`{"status":"allowed","rateLimitType":"five_hour"}`)); len(got) != 0 {
		t.Fatalf("window without utilization reported: %+v", got)
	}
}

func TestClaudeQuotaPersistsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{dir: dir}
	observed := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	r.saveClaudeQuota([]QuotaWindow{{Period: "5h", LeftPercent: 30, ResetAt: "2026-12-07T22:00:00Z"}, {Period: "7d", LeftPercent: 70, ResetAt: "2026-12-12T00:00:00Z"}}, observed)
	info, err := os.Stat(filepath.Join(dir, claudeQuotaFile))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("quota file = %v, %v", info, err)
	}
	entry := HarnessUsage{}
	r.loadClaudeQuota(&entry, time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC))
	if entry.ObservedAt != "2026-12-07T20:00:00Z" || len(entry.Quota) != 2 ||
		entry.Quota[0] != (QuotaWindow{Period: "5h", LeftPercent: 100}) || entry.Quota[1].LeftPercent != 70 {
		t.Fatalf("loaded = %+v", entry)
	}
}

func TestClaudePlanAllowlist(t *testing.T) {
	for _, tc := range []struct{ payload, want string }{
		{`{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"max","email":"ignored@example.com"}`, "Max"},
		{`{"loggedIn":false,"authMethod":"claude.ai","subscriptionType":"pro"}`, "Local CLI"},
		{`{"loggedIn":true,"authMethod":"api_key","subscriptionType":"enterprise"}`, "Local CLI"},
		{`{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"unrecognized"}`, "Local CLI"},
	} {
		entry := HarnessUsage{Plan: "Local CLI"}
		readClaudePlan(strings.NewReader(tc.payload), &entry)
		if entry.Plan != tc.want || len(entry.Quota) != 0 {
			t.Errorf("usage = %+v, want plan %s and no quota", entry, tc.want)
		}
	}
}

// fakeQuotaCLIs installs fake codex, claude and agy that log each invocation.
func fakeQuotaCLIs(t *testing.T) (log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	scripts := map[string]string{
		"codex": `case "$1" in
# Answer each request only after reading it, as the app-server does. Exiting
# early would break the pipe while Edzet is still writing.
app-server)
	read -r _ # initialize
	printf '%s\n' '{"id":1,"result":{}}'
	read -r _ # initialized
	read -r _ # account/rateLimits/read
	printf '%s\n' '{"id":2,"result":{"rateLimits":{"planType":"plus","primary":{"windowDurationMins":300,"usedPercent":25}}}}' ;;
esac`,
		"claude": `printf '%s\n' '{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"max"}'`,
		"agy":    `printf '%s\n' '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","remaining_fraction":0.5}]}]}}}'`,
		"grok":   `printf '%s\n' "Error: grok usage unavailable"`,
	}
	for name, body := range scripts {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> \"" + log + "\"\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	return log
}

func loggedCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "\n")
	slices.Sort(calls)
	return calls
}

func usageOf(t *testing.T, usage []HarnessUsage, harness string) HarnessUsage {
	t.Helper()
	for _, entry := range usage {
		if entry.Harness == harness {
			return entry
		}
	}
	t.Fatalf("no %s entry in %+v", harness, usage)
	return HarnessUsage{}
}

func TestUsageSkipsLoginProbeAndReusesReading(t *testing.T) {
	log := fakeQuotaCLIs(t)
	r := NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(r.stop)

	// Callers that overlap share one set of probes.
	const callers = 8
	results := make([][]HarnessUsage, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			usage, err := r.Usage(t.Context())
			if err != nil {
				t.Error(err)
			}
			results[i] = usage
		})
	}
	wg.Wait()
	want := []string{"agy usage --json", "claude auth status", "codex app-server", "grok usage --json"}
	if calls := loggedCalls(t, log); !slices.Equal(calls, want) {
		t.Fatalf("CLI calls = %q, want %q (and never `codex login status`)", calls, want)
	}
	for _, usage := range results {
		codex, claude, agy, grok := usageOf(t, usage, "codex"), usageOf(t, usage, "claude"), usageOf(t, usage, "agy"), usageOf(t, usage, "grok")
		if codex.Plan != "Plus" || len(codex.Quota) != 1 || codex.Quota[0].LeftPercent != 75 {
			t.Fatalf("codex = %+v", codex)
		}
		if claude.Plan != "Max" || len(claude.Quota) != 0 || claude.Unavailable != quotaUnavailableClaude {
			t.Fatalf("claude = %+v", claude)
		}
		if len(agy.Quota) != 1 || agy.Quota[0].LeftPercent != 50 {
			t.Fatalf("agy = %+v", agy)
		}
		if len(grok.Quota) != 0 || grok.Unavailable != quotaUnavailableGrok {
			t.Fatalf("grok = %+v", grok)
		}
		if len(usage) != 4 {
			t.Fatalf("usage without plugin providers = %+v", usage)
		}
	}

	// A later call within the TTL starts no CLI, and callers cannot change
	// the reused reading.
	results[0][0].Quota[0].LeftPercent = 1
	again, err := r.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if calls := loggedCalls(t, log); len(calls) != 4 {
		t.Fatalf("a call within the TTL probed again: %q", calls)
	}
	if usageOf(t, again, "codex").Quota[0].LeftPercent != 75 {
		t.Fatal("a caller changed the reused reading")
	}

	// Quota from a Claude run shows at once, without a new probe.
	r.saveClaudeQuota([]QuotaWindow{{Period: "5h", LeftPercent: 42, ResetAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}}, time.Now())
	fresh, err := r.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	claude := usageOf(t, fresh, "claude")
	if len(claude.Quota) != 1 || claude.Quota[0].LeftPercent != 42 || claude.Unavailable != "" || claude.ObservedAt == "" || claude.Plan != "Max" {
		t.Fatalf("claude after a run = %+v", claude)
	}
	if calls := loggedCalls(t, log); len(calls) != 4 {
		t.Fatalf("saving Claude quota probed again: %q", calls)
	}

	// An expired reading is read again.
	r.usageMu.Lock()
	r.usageAt = time.Now().Add(-usageTTL)
	r.usageMu.Unlock()
	if _, err := r.Usage(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := loggedCalls(t, log); len(calls) != 8 {
		t.Fatalf("an expired reading was reused: %q", calls)
	}

	// Explicit RefreshUsage bypasses usageTTL and updates the cache.
	if _, err := r.RefreshUsage(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := loggedCalls(t, log); len(calls) != 12 {
		t.Fatalf("RefreshUsage did not bypass TTL: %q", calls)
	}
	// A non-forced call right after RefreshUsage reuses the fresh reading.
	if _, err := r.Usage(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := loggedCalls(t, log); len(calls) != 12 {
		t.Fatalf("Usage after RefreshUsage did not reuse fresh cache: %q", calls)
	}
}

func TestSyncProvidersInvalidatesCachesOnReregister(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	dir := t.TempDir()
	for _, name := range []string{"agy", "codex", "claude"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())

	var quotaCalls, modelCalls int
	host := funcHost(func(_ context.Context, pluginID, providerID, op string, _ any, _ ProviderSink) (json.RawMessage, error) {
		switch op {
		case "quota":
			quotaCalls++
			return json.RawMessage(`{"balance":{"amount":` + strconv.Itoa(quotaCalls*5) + `,"currency":"USD"}}`), nil
		case "models":
			modelCalls++
			return json.RawMessage(`[{"id":"m-` + strconv.Itoa(modelCalls) + `","label":"Model"}]`), nil
		case "status":
			return json.RawMessage(`{"configured":true}`), nil
		default:
			return json.RawMessage(`{}`), nil
		}
	})
	r := NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(r.stop)
	r.SetProviderHost(host, nil)
	info := ProviderInfo{HarnessID: "openrouter", PluginID: "openrouter", ID: "openrouter", Name: "OpenRouter", Quota: true}
	r.SyncPluginProviders([]ProviderInfo{info})

	u1, err := r.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := usageOf(t, u1, "openrouter").Balance; got == nil || got.Amount != 5 {
		t.Fatalf("initial balance = %+v, want 5", got)
	}
	m1 := r.ListModels(t.Context(), "openrouter")
	if len(m1) == 0 || m1[len(m1)-1].ID != "m-1" {
		t.Fatalf("initial models = %+v", m1)
	}

	// Re-registering the exact same ProviderInfo (e.g. after saving an API key)
	// must invalidate both usage and model caches.
	r.SyncPluginProviders([]ProviderInfo{info})

	u2, err := r.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := usageOf(t, u2, "openrouter").Balance; got == nil || got.Amount != 10 {
		t.Fatalf("balance after re-sync = %+v, want 10", got)
	}
	m2 := r.ListModels(t.Context(), "openrouter")
	if len(m2) == 0 || m2[len(m2)-1].ID != "m-2" {
		t.Fatalf("models after re-sync = %+v", m2)
	}
}

type funcHost func(ctx context.Context, pluginID, providerID, op string, payload any, sink ProviderSink) (json.RawMessage, error)

func (f funcHost) Call(ctx context.Context, pluginID, providerID, op string, payload any, sink ProviderSink) (json.RawMessage, error) {
	return f(ctx, pluginID, providerID, op, payload, sink)
}

func TestUsageHonoursCallerCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	dir := t.TempDir()
	// Every CLI is faked so the lookup never falls back to an installed one.
	for name, body := range map[string]string{"agy": "sleep 2\n", "codex": "exit 0\n", "claude": "exit 0\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	r := NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(r.stop)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Usage(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Usage did not return when its caller gave up: %v", err)
	}
}

func TestProviderSyncDetachesPendingUsage(t *testing.T) {
	r := NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(r.stop)
	// The sidebar may already be checking CLIs when plugins finish loading.
	r.usageFlight = &usageFlight{done: make(chan struct{})}
	r.SyncPluginProviders([]ProviderInfo{{HarnessID: "wallet", Name: "Wallet"}})
	if r.usageFlight != nil {
		t.Fatal("a refresh after plugin registration would join the old reading")
	}
}
