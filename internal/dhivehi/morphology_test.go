package dhivehi

import (
	"slices"
	"testing"
)

func TestNormalizeDotted(t *testing.T) {
	if got := NormalizeDotted("ޙަޤީޤަތް"); got != "ހަގީގަތް" {
		t.Fatalf("NormalizeDotted = %q, want %q", got, "ހަގީގަތް")
	}
	if got := NormalizeDotted("ޝުކުރު"); got != "ސުކުރު" {
		t.Fatalf("NormalizeDotted = %q, want %q", got, "ސުކުރު")
	}
}

func TestCandidateLemmas(t *testing.T) {
	cases := []struct {
		word string
		want string
	}{
		{word: "ރަށަށް", want: "ރަށް"},
		{word: "ފޮތެއް", want: "ފޮތް"},
		{word: "ފޮތުގައި", want: "ފޮތް"},
		{word: "މީހުން", want: "މީހާ"},
		{word: "ފޮތްތައް", want: "ފޮތް"},
		{word: "ރަށެއްގައިވެސް", want: "ރަށް"},
		{word: "މާލޭގައި", want: "މާލެ"},
	}
	for _, tc := range cases {
		cands := CandidateLemmas(tc.word)
		if !slices.Contains(cands, tc.want) {
			t.Errorf("CandidateLemmas(%q) = %v, expected to contain %q", tc.word, cands, tc.want)
		}
	}

	// Short 2-consonant words must not be stripped below 2 consonants.
	cands := CandidateLemmas("ގެ")
	if len(cands) != 1 || cands[0] != "ގެ" {
		t.Errorf("CandidateLemmas(\"ގެ\") = %v, want [\"ގެ\"]", cands)
	}
}
