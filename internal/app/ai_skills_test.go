package app

import (
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
)

func TestWritingContextSkillSelection(t *testing.T) {
	t.Parallel()
	a := &AI{}
	a.SetSkills(func() []ai.SkillSummary { return []ai.SkillSummary{{Name: "a"}, {Name: "b"}, {Name: "c"}} })
	for _, test := range []struct {
		selection *[]string
		want      []string
	}{
		{nil, []string{"a", "b", "c"}},
		{&[]string{}, nil},
		{&[]string{"c", "missing", "a", "a"}, []string{"a", "c"}},
	} {
		context, err := a.writingContext(t.Context(), ai.Scope{}, test.selection)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, skill := range context.Skills {
			names = append(names, skill.Name)
		}
		if !slices.Equal(names, test.want) {
			t.Errorf("selection %v = %v, want %v", test.selection, names, test.want)
		}
	}
}

// Manual, the default, injects only the selected skills' instructions. Auto
// lists the allowed skills for the model to read.
func TestChatRunSkillModes(t *testing.T) {
	t.Parallel()
	w, _, _ := spreadsheetWorkspace(t)
	a := &AI{workspace: w}
	a.SetSkills(func() []ai.SkillSummary {
		return []ai.SkillSummary{{Name: "a", Description: "First"}, {Name: "b", Description: "Second"}}
	})
	a.SetSkillReader(func(name string) (string, error) { return "body of " + name, nil })
	run := func(mode string, names *[]string) ai.Request {
		t.Helper()
		request, err := a.chatRun(t.Context(), ChatRequest{Harness: "claude", Message: "Hi", SkillMode: mode, SkillNames: names})
		if err != nil {
			t.Fatal(err)
		}
		return request
	}
	for _, request := range []ai.Request{run("", nil), run("manual", &[]string{})} {
		if request.SkillMode != ai.SkillModeManual || strings.Contains(request.Prompt, "body of") ||
			strings.Contains(request.Prompt, "skills (") || strings.Contains(request.Prompt, "edzet_read_skill") {
			t.Fatalf("manual run without a selection: %q\n%s", request.SkillMode, request.Prompt)
		}
	}
	chosen := run(" manual ", &[]string{"b", "turned-off"})
	if !strings.Contains(chosen.Prompt, "body of b") || strings.Contains(chosen.Prompt, "body of a") ||
		strings.Contains(chosen.Prompt, "turned-off") || strings.Contains(chosen.Prompt, "edzet_read_skill") || chosen.AllowedSkills != nil {
		t.Fatalf("manual selection:\n%s", chosen.Prompt)
	}
	all := run("auto", nil)
	if all.SkillMode != ai.SkillModeAuto || !slices.Equal(all.AllowedSkills, []string{"a", "b"}) ||
		!strings.Contains(all.Prompt, "- a: First") || strings.Contains(all.Prompt, "body of") {
		t.Fatalf("auto run: %v\n%s", all.AllowedSkills, all.Prompt)
	}
	some := run("auto", &[]string{"b", "turned-off"})
	if !slices.Equal(some.AllowedSkills, []string{"b"}) || strings.Contains(some.Prompt, "- a: ") {
		t.Fatalf("filtered auto run: %v\n%s", some.AllowedSkills, some.Prompt)
	}
	if _, err := a.chatRun(t.Context(), ChatRequest{Harness: "claude", Message: "Hi", SkillMode: "always"}); err == nil {
		t.Fatal("unknown skill mode accepted")
	}
}
