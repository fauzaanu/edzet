package ai

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChatPromptSkillModes(t *testing.T) {
	skills := []SkillSummary{{Name: "writing-assistant", Description: "Helps", Body: "# Rules\nBe brief."}}
	manual := ChatPrompt(WritingContext{SkillMode: SkillModeManual, Skills: skills}, Scope{ProjectID: "p"}, "Hi")
	for _, want := range []string{"Active skills (user-selected):", "--- BEGIN SKILL writing-assistant ---\n# Rules\nBe brief.\n--- END SKILL writing-assistant ---", "directly, without searching"} {
		if !strings.Contains(manual, want) {
			t.Errorf("manual prompt lacks %q:\n%s", want, manual)
		}
	}
	if strings.Contains(manual, "edzet_read_skill") || strings.Contains(manual, "Available skills") {
		t.Errorf("manual prompt points at skill reading:\n%s", manual)
	}
	auto := ChatPrompt(WritingContext{SkillMode: SkillModeAuto, Skills: skills}, Scope{ProjectID: "p"}, "Hi")
	if !strings.Contains(auto, "load via edzet_read_skill") || !strings.Contains(auto, "- writing-assistant: Helps") || strings.Contains(auto, "Be brief.") {
		t.Errorf("auto prompt:\n%s", auto)
	}
	if none := ChatPrompt(WritingContext{SkillMode: SkillModeManual}, Scope{ProjectID: "p"}, "Hi"); strings.Contains(none, "skills (") {
		t.Errorf("prompt without skills:\n%s", none)
	}
}

// OpenRouter lists its tools from the grant, so the grant must carry the mode.
func TestOpenRouterGrantCarriesSkillMode(t *testing.T) {
	var got GrantOptions
	var present bool
	runner := NewRunner(t.TempDir(), func(ctx context.Context, _ bool, _ []AttachedFile, _ func(Event)) (Access, func()) {
		got, present = GrantOptionsFromContext(ctx)
		return Access{}, func() {}
	}, nil, nil)
	defer runner.Close()
	idle := newIdleWatchdog(time.Hour, func() {})
	defer idle.stop()
	runner.runs["run"] = &runState{idle: idle}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	runner.executeOpenRouter(ctx, "run", Request{SkillMode: SkillModeAuto, AllowedSkills: []string{"a"}}, "key")
	if !present || got.SkillMode != SkillModeAuto || !got.FilterSkills || !slices.Equal(got.AllowedSkills, []string{"a"}) {
		t.Fatalf("grant options = %+v, %v", got, present)
	}
	runner.executeOpenRouter(ctx, "run", Request{}, "key")
	if present {
		t.Fatal("a run without a skills mode was restricted")
	}
}
