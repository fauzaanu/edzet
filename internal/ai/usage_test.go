package ai

import (
	"strings"
	"testing"
)

func TestCodexUsageProtocol(t *testing.T) {
	var input strings.Builder
	entry := HarnessUsage{Plan: "Local CLI", FiveHour: UsageWindow{Source: "local", LocalRuns: 3},
		Weekly: UsageWindow{Source: "local", LocalEstTokens: 42}}
	readCodexUsage(&input, strings.NewReader(`{"id":1,"result":{}}
{"method":"account/rateLimits/updated","params":{}}
{"id":2,"result":{"rateLimits":{"limitId":"other","planType":"untrusted"},"rateLimitsByLimitId":{}}}
`), &entry)
	if entry.Plan != "Local CLI" || entry.FiveHour.Source != "local" {
		t.Fatalf("unsupported result accepted: %+v", entry)
	}
	input.Reset()
	readCodexUsage(&input, strings.NewReader(`{"id":1,"result":{}}
{"method":"account/rateLimits/updated","params":{}}
{"id":2,"result":{"rateLimits":{"limitId":"other"},"rateLimitsByLimitId":{"codex":{"planType":"plus","primary":{"windowDurationMins":10080,"usedPercent":40},"secondary":{"windowDurationMins":300,"usedPercent":0,"resetsAt":1730947200}}}}}
`), &entry)
	if entry.Plan != "Plus" || entry.FiveHour.UsedPercent == nil || *entry.FiveHour.UsedPercent != 0 ||
		entry.FiveHour.Source != "cli" || entry.FiveHour.ResetAt != "2024-11-07T02:40:00Z" || entry.FiveHour.LocalRuns != 3 ||
		entry.Weekly.UsedPercent == nil || *entry.Weekly.UsedPercent != 40 || entry.Weekly.LocalEstTokens != 42 {
		t.Fatalf("unexpected usage: %+v", entry)
	}
	if !strings.Contains(input.String(), `"method":"account/rateLimits/read"`) {
		t.Fatal("missing rate limits request")
	}
}

func TestCodexUnknownWindowsFallBack(t *testing.T) {
	entry := HarnessUsage{Plan: "Local CLI", FiveHour: UsageWindow{Source: "local"}, Weekly: UsageWindow{Source: "local"}}
	parseCodexLimits([]byte(`{"rateLimits":{"planType":"unknown","primary":{"windowDurationMins":300,"usedPercent":101},"secondary":{"windowDurationMins":15,"usedPercent":30}}}`), &entry)
	if entry.Plan != "Local CLI" || entry.FiveHour.Source != "local" || entry.Weekly.Source != "local" {
		t.Fatalf("unexpected usage: %+v", entry)
	}
}

func TestClaudePlanAllowlist(t *testing.T) {
	for _, tc := range []struct{ payload, want string }{
		{`{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"max","email":"ignored@example.com"}`, "Max"},
		{`{"loggedIn":false,"authMethod":"claude.ai","subscriptionType":"pro"}`, "Local CLI"},
		{`{"loggedIn":true,"authMethod":"api_key","subscriptionType":"enterprise"}`, "Local CLI"},
		{`{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"unrecognized"}`, "Local CLI"},
	} {
		entry := HarnessUsage{Plan: "Local CLI", Weekly: UsageWindow{Source: "local"}}
		readClaudePlan(strings.NewReader(tc.payload), &entry)
		if entry.Plan != tc.want || entry.Weekly.Source != "local" {
			t.Errorf("usage = %+v, want plan %s and local usage", entry, tc.want)
		}
	}
}
