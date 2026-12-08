package app

import (
	"slices"
	"testing"

	"edzet/internal/ai"
)

func TestWritingContextSkillSelection(t *testing.T) {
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
