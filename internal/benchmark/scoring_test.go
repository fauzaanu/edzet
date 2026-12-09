package benchmark

import (
	"math"
	"slices"
	"testing"
)

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.01 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestScoreThaana(t *testing.T) {
	clean := ScoreThaana("މިއީ ރީތި ދުވަހެކެވެ، އަނބު؟")
	near(t, "clean hygiene", clean.HygieneScore, 100)
	if clean.ForeignLeakCount != 0 || clean.ThaanaLetters == 0 || clean.ThaanaFili == 0 {
		t.Errorf("clean = %+v", clean)
	}
	for name, text := range map[string]string{"empty": "", "english": "This is English only."} {
		if got := ScoreThaana(text).HygieneScore; got != 0 {
			t.Errorf("%s hygiene = %v", name, got)
		}
	}
	stacked := ScoreThaana("މިިއީ")
	orphan := ScoreThaana("ި މިއީ")
	bare := ScoreThaana("މއ ރތ")
	for name, m := range map[string]ThaanaMetrics{"stacked": stacked, "orphan": orphan, "bare": bare} {
		if m.ValidFiliRatio >= 1 || m.HygieneScore >= 100 {
			t.Errorf("%s not penalised: %+v", name, m)
		}
	}
	leak := ScoreThaana("މިއީ ރީތި ދުވަހެކެވެ مرحبا 中")
	if leak.ForeignLeakCount != 6 || leak.HygieneScore >= 50 {
		t.Errorf("leak = %+v", leak)
	}
	code := ScoreThaana("މިއީ ރީތި `some long inline code` ދުވަހެކެވެ\n```\nmore code here\n```")
	near(t, "code ignored", code.HygieneScore, 100)
}

func TestChrfPP(t *testing.T) {
	ref := "އަހަރެން ސްކޫލަށް ދަނީ."
	near(t, "identical", chrfPP(ref, ref), 100)
	near(t, "empty", chrfPP("", ref), 0)
	near(t, "disjoint", chrfPP("abc", "xyz"), 0)
	// "ab" vs "ac": char 1-grams P=R=.5, char 2-gram 0, word 1-gram 0.
	near(t, "partial", chrfPP("ab", "ac"), 100.0/6)
	if got := chrfPP("އަހަރެން ދަނީ.", ref); got <= 0 || got >= 100 {
		t.Errorf("partial overlap = %v", got)
	}
}

func TestDottedNormalization(t *testing.T) {
	if got := normalizeDotted("ޙޚޢޣޞޠޡޘޛޝޥޤ"); got != "ހހއއސތތތދސވގ" {
		t.Fatalf("got %q", got)
	}
	result := ItemResult{Output: "ހަބަރު"}
	scoreItem(Item{Task: TaskMT, Reference: "ޚަބަރު"}, &result)
	if result.NormalizedChrfPP < 99.9 || result.ChrfPP >= 99 || result.Score != result.ChrfPP || result.Thaana == nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestExtractLabel(t *testing.T) {
	for reply, want := range map[string]string{
		"sports": "sports", " Sports.\n": "sports", `"law"`: "law", "**health**": "health",
		"Label: politics": "politics", "sports or politics": "sports or politics", "weather": "weather",
	} {
		if got := extractLabel(reply); got != want {
			t.Errorf("extractLabel(%q) = %q, want %q", reply, got, want)
		}
	}
}

func TestWeightedF1(t *testing.T) {
	// a: support 2, predicted 1, correct 1 -> 2/3. b: support 1, predicted 2, correct 1 -> 2/3.
	near(t, "mixed", weightedF1([]string{"a", "a", "b"}, []string{"a", "b", "b"}), 200.0/3)
	near(t, "perfect", weightedF1([]string{"a", "b"}, []string{"a", "b"}), 100)
	near(t, "empty", weightedF1(nil, nil), 0)
}

func TestNER(t *testing.T) {
	item := Item{Task: TaskNER, Tokens: []NERToken{{"a", "S-PER"}, {"b", "O"}, {"c", "O"}, {"d", "O"}}}
	score := func(output string) ItemResult {
		r := ItemResult{Output: output}
		scoreItem(item, &r)
		return r
	}
	perfect := score("```json\n[{\"token\":\"a\",\"label\":\"S-PER\"},{\"token\":\"b\",\"label\":\"O\"},{\"token\":\"c\",\"label\":\"O\"},{\"token\":\"d\",\"label\":\"O\"}]\n```")
	if !perfect.JSONValid || perfect.Score != 100 || perfect.WeightedF1 != 100 {
		t.Errorf("perfect = %+v", perfect)
	}
	allO := score(`[{"token":"a","label":"O"}]`)
	if !allO.JSONValid || allO.Score != 0 || allO.WeightedF1 <= 50 || len(allO.PredictedTags) != 4 {
		t.Errorf("all O = %+v", allO)
	}
	long := score(`[{"label":"S-PER"},{"label":"O"},{"label":"O"},{"label":"O"},{"label":"S-LOC"}]`)
	if long.Score != 100 || len(long.PredictedTags) != 4 {
		t.Errorf("truncated = %+v", long)
	}
	bad := score("I cannot do that")
	if bad.JSONValid || bad.Score != 0 || bad.WeightedF1 != 0 {
		t.Errorf("invalid = %+v", bad)
	}
	noEntities := ItemResult{Output: `[{"label":"O"}]`}
	scoreItem(Item{Task: TaskNER, Tokens: []NERToken{{"a", "O"}}}, &noEntities)
	if noEntities.Score != 100 {
		t.Errorf("no gold entities = %+v", noEntities)
	}
}

func TestParseNER(t *testing.T) {
	for name, c := range map[string]struct {
		reply string
		want  []NERToken
	}{
		"word": {
			`[{"word":"މާލެ", "label":"B-ORG"}, {"word":"ސިޓީ", "label":"E-ORG"}]`,
			[]NERToken{{"މާލެ", "B-ORG"}, {"ސިޓީ", "E-ORG"}},
		},
		"token": {
			`[{"token":"މާލެ", "label":"S-LOC"}]`,
			[]NERToken{{"މާލެ", "S-LOC"}},
		},
		"redacted": {
			`[{"token":[redacted], "label":"B-PER"}, {"token": [redacted], "label":"E-PER"}]`,
			[]NERToken{{"[redacted]", "B-PER"}, {"[redacted]", "E-PER"}},
		},
		"fenced redacted": {
			"```json\n[{\"token\":[redacted],\"label\":\"O\"}]\n```",
			[]NERToken{{"[redacted]", "O"}},
		},
	} {
		got, ok := parseNER(c.reply)
		if !ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: parseNER = %v %v, want %v", name, got, ok, c.want)
		}
	}
}

func TestQA(t *testing.T) {
	exact, f1 := scoreQA(`"ޚަބަރު."`, "ހަބަރު")
	if exact != 100 || f1 != 100 {
		t.Errorf("normalised = %v %v", exact, f1)
	}
	// Multiset overlap: one "a" matches once. 2*1/(2+3).
	exact, f1 = scoreQA("a a", "a b c")
	if exact != 0 {
		t.Errorf("exact = %v", exact)
	}
	near(t, "multiset", f1, 40)
	if _, f1 := scoreQA("", "a"); f1 != 0 {
		t.Errorf("empty = %v", f1)
	}
}

func TestScorecards(t *testing.T) {
	target := Target{Harness: "h", Model: "m"}
	run := &storedRun{ID: "r", Config: RunConfig{Targets: []Target{target}, Tasks: []TaskKind{TaskClassification, TaskQA, TaskWriting}},
		Items: []Item{{ID: "c1"}, {ID: "c2"}, {ID: "q1"}, {ID: "w1"}, {ID: "w2"}},
		Results: []ItemResult{
			{TargetKey: target.Key(), ItemID: "c1", Task: TaskClassification, GoldLabel: "law", PredictedLabel: "law", LatencyMs: 1000, Chars: 10},
			{TargetKey: target.Key(), ItemID: "c2", Task: TaskClassification, GoldLabel: "law", PredictedLabel: "law", LatencyMs: 1000, Chars: 10},
			{TargetKey: target.Key(), ItemID: "q1", Task: TaskQA, TokenF1: 50, LatencyMs: 1000, Chars: 10},
			{TargetKey: target.Key(), ItemID: "w1", Task: TaskWriting, Score: 80, LatencyMs: 1000, Chars: 10},
			{TargetKey: target.Key(), ItemID: "w2", Task: TaskWriting, Error: "boom"},
		}}
	card := scorecards(run)[0]
	near(t, "overall", *card.OverallScore, 75)
	near(t, "accuracy", *card.ClassificationAccuracy, 100)
	near(t, "writing", *card.WritingHygiene, 80)
	near(t, "speed", card.AvgCharsPerSec, 10)
	if card.CompletedItems != 4 || card.FailedItems != 1 || card.TotalItems != 5 || card.MTScore != nil || card.ArenaElo != 1000 {
		t.Errorf("card = %+v", card)
	}
	run.Config.Tasks = []TaskKind{TaskWriting}
	run.Results = run.Results[3:]
	near(t, "writing only", *scorecards(run)[0].OverallScore, 80)
}
