package ai

import (
	"os"
	"path/filepath"
	"strings"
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
	if err != nil || info.Mode().Perm() != 0600 {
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
