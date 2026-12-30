package store

import (
	"testing"
	"time"
)

func TestAIUsageRollingWindows(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	now := time.Date(2026, 11, 27, 12, 0, 0, 123, time.UTC)
	for _, row := range []struct {
		id, harness, status string
		age                 time.Duration
		prompt, output      int
	}{
		{"current", "codex", "done", 0, 5, 4},
		{"five-hour", "codex", "cancelled", AIUsageFiveHours, 1, 4},
		{"older", "codex", "failed", AIUsageFiveHours + 1, 3, 0},
		{"weekly", "codex", "done", AIUsageWeek, 4, 4},
		{"expired", "codex", "done", AIUsageWeek + 1, 40, 40},
		{"future", "codex", "done", -1, 40, 40},
		{"agy", "agy", "queued", time.Hour, 9, 0},
		{"claude", "claude", "done", time.Hour, 0, 0},
		{"openrouter", "openrouter", "done", 6 * time.Hour, 7, 0},
	} {
		if err := s.StartAIUsage(t.Context(), row.id, row.harness, "Default", row.prompt, now.Add(-row.age)); err != nil {
			t.Fatal(err)
		}
		if row.status != "queued" {
			if err := s.FinishAIUsage(t.Context(), row.id, row.status, row.output); err != nil {
				t.Fatal(err)
			}
		}
	}
	totals, err := s.AIUsage(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]AIUsageTotals{
		"codex":      {"codex", 2, 5, 4, 8},
		"agy":        {"agy", 1, 3, 1, 3},
		"claude":     {"claude", 1, 0, 1, 0},
		"openrouter": {"openrouter", 0, 0, 1, 2},
	}
	if len(totals) != len(want) {
		t.Fatalf("totals = %+v", totals)
	}
	for _, total := range totals {
		if total != want[total.Harness] {
			t.Errorf("%s = %+v, want %+v", total.Harness, total, want[total.Harness])
		}
	}
}
