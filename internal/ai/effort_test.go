package ai

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestEffortValidation(t *testing.T) {
	t.Parallel()
	for _, effort := range []string{"", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if !ValidEffort(effort) {
			t.Errorf("effort %q rejected", effort)
		}
	}
	for _, effort := range []string{"extra", "ultra", "HIGH", " high", "none"} {
		if ValidEffort(effort) {
			t.Errorf("effort %q accepted", effort)
		}
	}
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	if _, err := runner.Start(Request{Harness: "claude", Prompt: "x", Effort: "ultra"}); err == nil {
		t.Fatal("an unknown effort started a run")
	}
	// Codex's delegating ultra level is dropped; known levels keep their order.
	if got := knownEfforts([]string{"max", "ultra", "low", "xhigh"}); !reflect.DeepEqual(got, []string{"low", "xhigh", "max"}) {
		t.Fatalf("known efforts = %v", got)
	}
}

func TestAntigravityEffortSelection(t *testing.T) {
	t.Parallel()
	var session acpSession
	raw := `{"sessionId":"s1","configOptions":[{"id":"thought_level","category":"thought_level","type":"select",
		"options":[{"value":"low","name":"Low"},{"value":"high","name":"High"},{"value":"xhigh","name":"Extra"}]}]}`
	if err := json.Unmarshal([]byte(raw), &session); err != nil {
		t.Fatal(err)
	}
	if got := session.effortSelection("xhigh"); !reflect.DeepEqual(got, map[string]string{"sessionId": "s1", "configId": "thought_level", "value": "xhigh"}) {
		t.Fatalf("selection = %v", got)
	}
	if session.effortSelection("max") != nil || session.effortSelection("") != nil {
		t.Fatal("an unsupported or empty effort was sent")
	}
}

func TestClaudeEffortFlag(t *testing.T) {
	t.Parallel()
	if claudeEffort("") != nil {
		t.Fatal("default effort passed a flag")
	}
	if got := claudeEffort("xhigh"); !reflect.DeepEqual(got, []string{"--effort", "xhigh"}) {
		t.Fatalf("flag = %v", got)
	}
	if got := claudeEffort("minimal"); !reflect.DeepEqual(got, []string{"--effort", "low"}) {
		t.Fatalf("minimal flag = %v", got)
	}
}

func TestParseClaudeEfforts(t *testing.T) {
	t.Parallel()
	help := []byte("  --effort <level>                      Effort level for the current session\n                                        (low, medium, high, xhigh, max)\n")
	if got := parseClaudeEfforts(help); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("efforts = %v", got)
	}
	if got := parseClaudeEfforts([]byte("  --effort <level>  Effort (low, high, turbo)")); !slices.Equal(got, []string{"low", "high"}) {
		t.Fatalf("unknown levels kept: %v", got)
	}
	if got := parseClaudeEfforts([]byte("no effort flag")); !slices.Equal(got, claudeEfforts) {
		t.Fatalf("fallback = %v", got)
	}
}
