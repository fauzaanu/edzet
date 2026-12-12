package dhivehi

import (
	"strings"
	"testing"
)

func TestUTF16OffsetWithEmojiAndThaana(t *testing.T) {
	// 😀 is U+1F600 (4 UTF-8 bytes, 2 UTF-16 code units).
	// ދިވެހި has 6 BMP runes (12 UTF-8 bytes, 6 UTF-16 code units).
	text := "😀 ދިވެހި"
	idx := strings.Index(text, "ދިވެހި")
	if idx < 0 {
		t.Fatal("missing substring")
	}
	got := utf16Offset(text, idx)
	want := 3 // 2 (emoji) + 1 (space)
	if got != want {
		t.Fatalf("utf16Offset = %d, want %d", got, want)
	}

	// Verify orthography issue after an emoji uses exact UTF-16 offsets.
	badText := "😀 ދވެހި" // missing ި on ދ
	issues := ScanOrthography(badText, false)
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1: %+v", len(issues), issues)
	}
	iss := issues[0]
	if iss.Kind != IssueMissingFili {
		t.Fatalf("kind = %s, want %s", iss.Kind, IssueMissingFili)
	}
	if iss.Start != 3 || iss.End != 8 {
		t.Fatalf("range = [%d, %d), want [3, 8)", iss.Start, iss.End)
	}
}

func TestOrthographyRules(t *testing.T) {
	t.Run("valid prenasalization not flagged", func(t *testing.T) {
		for _, w := range []string{"އަނބު", "ހަނދު", "ކަނޑު", "އަނގަ", "ތަޱބު"} {
			if issues := ScanOrthography(w, false); len(issues) != 0 {
				t.Fatalf("unexpected issues for %q: %+v", w, issues)
			}
		}
	})

	t.Run("modern journalism words and -ing loanwords not flagged", func(t *testing.T) {
		for _, w := range []string{
			"ބްލެކް",
			"މާކެޓް",
			"އިކޮނޮމިސްޓުން",
			"ރިޕޯޓުގައި",
			"ހުރި",
			"ބޭންކް",
			"ބޭންކިންގ",
			"ޕްލޭނިންގ",
			"ޕްލޭނިންގް",
			"ޕްލޭނިނގ",
			"މާކެޓިންގ",
		} {
			if issues := ScanOrthography(w, false); len(issues) != 0 {
				t.Fatalf("unexpected issues for %q: %+v", w, issues)
			}
		}
	})

	t.Run("bare noon before unvoweled consonant flags the unvoweled consonant not noon", func(t *testing.T) {
		issues := ScanOrthography("ކަނދ", false)
		if len(issues) != 1 || issues[0].Kind != IssueMissingFili {
			t.Fatalf("got %+v, want single missing_fili", issues)
		}
		if !strings.Contains(issues[0].Message, `"ދ"`) {
			t.Fatalf("expected missing fili on ދ, got %q", issues[0].Message)
		}
	})

	t.Run("word-final bare noon still flagged", func(t *testing.T) {
		issues := ScanOrthography("ދިވެހިނ", false)
		if len(issues) != 1 || issues[0].Kind != IssueMissingFili {
			t.Fatalf("got %+v, want single missing_fili", issues)
		}
		if !strings.Contains(issues[0].Message, `"ނ"`) {
			t.Fatalf("expected missing fili on word-final ނ, got %q", issues[0].Message)
		}
	})

	t.Run("missing fili flagged", func(t *testing.T) {
		for _, w := range []string{"ދވެހި", "ދިވހި"} {
			issues := ScanOrthography(w, false)
			if len(issues) != 1 || issues[0].Kind != IssueMissingFili {
				t.Fatalf("for %q got %+v, want single missing_fili", w, issues)
			}
		}
	})

	t.Run("stacked and orphan fili with fix", func(t *testing.T) {
		issues := ScanOrthography("ދިިވެހި", false)
		if len(issues) != 1 || issues[0].Kind != IssueStackedFili {
			t.Fatalf("got %+v, want stacked_fili", issues)
		}
		if len(issues[0].Fixes) != 1 || issues[0].Fixes[0].Text != "" {
			t.Fatalf("expected removal fix, got %+v", issues[0].Fixes)
		}

		orphan := ScanOrthography(" ިދިވެހި", false)
		if len(orphan) != 1 || orphan[0].Kind != IssueOrphanFili {
			t.Fatalf("got %+v, want orphan_fili", orphan)
		}
	})

	t.Run("foreign Arabic leak vs allowed Thaana punctuation", func(t *testing.T) {
		// Arabic comma، semicolon؛ question؟ and Arabic-Indic digits ٠١٢ are allowed.
		okText := "ދިވެހި، ކޮބާ؟ ٠١٢؛"
		if issues := ScanOrthography(okText, true); len(issues) != 0 {
			t.Fatalf("unexpected issues for valid punctuation/digits: %+v", issues)
		}

		// Arabic letter ك (U+0643) inside Thaana prose is flagged.
		leak := ScanOrthography("ދިވެހި ك", false)
		if len(leak) != 1 || leak[0].Kind != IssueForeignLeak {
			t.Fatalf("got %+v, want foreign_leak", leak)
		}
	})

	t.Run("ascii punctuation and invisible bidi when enabled", func(t *testing.T) {
		text := "ދިވެހި, ކޮބާ?\u200E"
		if issues := ScanOrthography(text, false); len(issues) != 0 {
			t.Fatalf("punctuation/bidi should be ignored when checkPunctuation=false: %+v", issues)
		}
		issues := ScanOrthography(text, true)
		if len(issues) != 3 {
			t.Fatalf("got %d issues, want 3: %+v", len(issues), issues)
		}
		if issues[0].Kind != IssueASCIIPunctuation || issues[0].Fixes[0].Text != "،" {
			t.Fatalf("unexpected first issue: %+v", issues[0])
		}
		if issues[1].Kind != IssueASCIIPunctuation || issues[1].Fixes[0].Text != "؟" {
			t.Fatalf("unexpected second issue: %+v", issues[1])
		}
		if issues[2].Kind != IssueInvisibleBidi || issues[2].Fixes[0].Text != "" {
			t.Fatalf("unexpected third issue: %+v", issues[2])
		}
	})

	t.Run("markdown skips frontmatter code urls html and braces", func(t *testing.T) {
		md := `---
title: ދވެހި
---

` + "```" + `
ދވެހި
` + "```" + `

Inline ` + "`ދވެހި`" + ` and [link](https://example.com/ދވެހި) and https://example.com/ދވެހި and <span data-x="ދވެހި">ދިވެހި</span> {align=start}.`

		issues := ScanOrthography(md, true)
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues in skipped spans, got %+v", issues)
		}
	})
}
