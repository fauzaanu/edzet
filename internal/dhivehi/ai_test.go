package dhivehi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeCompleter struct {
	fn func(ctx context.Context, target AITarget, system, prompt string) (string, error)
}

func (f fakeCompleter) Complete(ctx context.Context, target AITarget, system, prompt string) (string, error) {
	return f.fn(ctx, target, system, prompt)
}

func TestExplainWordAI_GroundingValidationAndCache(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	// Seed a local dictionary entry so grounding includes Radheef context.
	if err := mgr.replaceSourceEntries(context.Background(), PackRadheef, []Entry{
		{
			Word:     "މާކެޓް",
			NormWord: NormalizeDotted("މާކެޓް"),
			POS:      "ނަން",
			DefDV:    "ވިޔަފާރި ކުރާ ތަން",
			DefEN:    "market",
			Source:   PackRadheef,
		},
	}); err != nil {
		t.Fatalf("seed entries: %v", err)
	}
	if err := mgr.reloadLexicon(); err != nil {
		t.Fatalf("reloadLexicon: %v", err)
	}

	calls := 0
	var capturedSystem, capturedPrompt string
	mgr.SetCompleter(fakeCompleter{
		fn: func(_ context.Context, target AITarget, system, prompt string) (string, error) {
			calls++
			capturedSystem = system
			capturedPrompt = prompt
			// Return fenced JSON with 1 valid verbatim phrase alternative,
			// 1 hallucinated non-verbatim alternative, and 1 no-op alternative.
			return "```json\n" + `{
  "phrase": "ބްލެކް މާކެޓް",
  "root": "މާކެޓް",
  "category": "loanword",
  "meaningDv": "ޤާނޫނާ ޚިލާފަށް ހިންގާ ވަގު ވިޔަފާރި",
  "meaningEn": "black market",
  "register": "journalism",
  "verdict": "optional_alternative",
  "note": "Common English loanphrase in Dhivehi journalism.",
  "example": "މި މައްސަލަ ކަޅު ބާޒާރުގައި އިތުރުވަމުންދެއެވެ.",
  "alternatives": [
    {
      "original": "ބްލެކް މާކެޓް",
      "replacement": "ކަޅު ބާޒާރު",
      "register": "standard",
      "reason": "Natural full-phrase Dhivehi equivalent"
    },
    {
      "original": "ނުހިމެނޭ ލަފުޒު",
      "replacement": "ބަދަލު",
      "register": "standard",
      "reason": "Should be dropped because not verbatim in sentence"
    },
    {
      "original": "ބްލެކް މާކެޓް",
      "replacement": "ބްލެކް މާކެޓް",
      "register": "standard",
      "reason": "Should be dropped because original == replacement"
    }
  ]
}` + "\n```", nil
		},
	})

	sentence := "ރިޕޯޓުގައި ބްލެކް މާކެޓް އިތުރުވާކަން ފާހަގަކުރެއެވެ."
	// Pure local cache check before any AI run must return nil without calling completer.
	if got := mgr.GetCachedWordAI("މާކެޓް", sentence, "gpt-5"); got != nil {
		t.Fatalf("expected cache miss before first run, got %+v", got)
	}
	if calls != 0 {
		t.Fatalf("GetCachedWordAI invoked completer %d times", calls)
	}

	res, err := mgr.ExplainWordAI(context.Background(), ExplainWordRequest{
		Word:     "މާކެޓް",
		Sentence: sentence,
		Harness:  "codex",
		Model:    "gpt-5",
	})
	if err != nil {
		t.Fatalf("ExplainWordAI: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if !strings.Contains(capturedSystem, "ބްލެކް މާކެޓް") {
		t.Fatalf("expected phrase guardrail example in system prompt")
	}
	if !strings.Contains(capturedPrompt, "ވިޔަފާރި ކުރާ ތަން") {
		t.Fatalf("expected Radheef grounding in user prompt, got:\n%s", capturedPrompt)
	}
	if res.Cached {
		t.Fatalf("first call should not be marked cached")
	}
	if res.Category != "loanword" || res.Verdict != "optional_alternative" {
		t.Fatalf("unexpected category/verdict: %+v", res)
	}
	if len(res.Alternatives) != 1 || res.Alternatives[0].Original != "ބްލެކް މާކެޓް" || res.Alternatives[0].Replacement != "ކަޅު ބާޒާރު" {
		t.Fatalf("expected only verbatim valid alternative, got %+v", res.Alternatives)
	}

	// Second call with extra whitespace in sentence should still hit cache.
	res2, err := mgr.ExplainWordAI(context.Background(), ExplainWordRequest{
		Word:     "މާކެޓް",
		Sentence: "  " + sentence + "  ",
		Harness:  "codex",
		Model:    "gpt-5",
	})
	if err != nil {
		t.Fatalf("ExplainWordAI cached: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected cache hit without calling completer, calls = %d", calls)
	}
	if !res2.Cached {
		t.Fatalf("expected Cached=true on second call")
	}

	// GetCachedWordAI returns cached value with zero AI calls (both exact model and empty model fallback).
	if cached := mgr.GetCachedWordAI("މާކެޓް", sentence, "gpt-5"); cached == nil || !cached.Cached {
		t.Fatalf("expected GetCachedWordAI hit for exact model, got %+v", cached)
	}
	if cached := mgr.GetCachedWordAI("މާކެޓް", sentence, ""); cached == nil || !cached.Cached {
		t.Fatalf("expected GetCachedWordAI fallback hit for empty model, got %+v", cached)
	}

	// SkipCache forces a fresh call.
	res3, err := mgr.ExplainWordAI(context.Background(), ExplainWordRequest{
		Word:      "މާކެޓް",
		Sentence:  sentence,
		Harness:   "codex",
		Model:     "gpt-5",
		SkipCache: true,
	})
	if err != nil {
		t.Fatalf("ExplainWordAI skipCache: %v", err)
	}
	if calls != 2 || res3.Cached {
		t.Fatalf("expected SkipCache to bypass cache, calls=%d cached=%v", calls, res3.Cached)
	}

	// Verify cache file exists with 0600 perms and survives Manager reload.
	cachePath := filepath.Join(dir, "dhivehi", "ai-cache.json")
	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("stat ai-cache.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("ai-cache.json perms = %o, want 0600", perm)
		}
	}

	mgr2, err := NewManager(dir, nil)
	if err != nil {
		t.Fatalf("NewManager reload: %v", err)
	}
	defer mgr2.Close()
	if cached := mgr2.GetCachedWordAI("މާކެޓް", sentence, "gpt-5"); cached == nil || cached.MeaningEN != "black market" {
		t.Fatalf("expected persisted cache after reload, got %+v", cached)
	}
}

func TestReviewTextAI_UTF16GroundingSkipsAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	text := "---\ntitle: ބްލެކް މާކެޓް\n---\n\n`ބްލެކް މާކެޓް`\n\n😀 ބްލެކް މާކެޓް އަދި ބްލެކް މާކެޓް"

	mgr.SetCompleter(fakeCompleter{
		fn: func(_ context.Context, _ AITarget, _ string, _ string) (string, error) {
			return `{
  "detectedRegister": "journalism",
  "summary": "Clear prose with a repeated English loanphrase.",
  "suggestions": [
    {
      "category": "phrasing",
      "severity": "suggestion",
      "original": "ބްލެކް މާކެޓް",
      "replacement": "ކަޅު ބާޒާރު",
      "reason": "Natural Dhivehi phrase"
    },
    {
      "category": "phrasing",
      "severity": "suggestion",
      "original": "ބްލެކް މާކެޓް",
      "replacement": "ވަގު ވިޔަފާރި",
      "reason": "Second occurrence mapped sequentially"
    },
    {
      "category": "spelling",
      "severity": "error",
      "original": "ނުހިމެނޭ",
      "replacement": "ބަދަލު",
      "reason": "Not present in text, must be dropped"
    },
    {
      "category": "spelling",
      "severity": "error",
      "original": "އަދި",
      "replacement": "އަދި",
      "reason": "Identical replacement, must be dropped"
    }
  ]
}`, nil
		},
	})

	res, err := mgr.ReviewTextAI(context.Background(), ReviewTextRequest{
		Text:    text,
		Focus:   "phrasing",
		Harness: "codex",
		Model:   "gpt-5",
	})
	if err != nil {
		t.Fatalf("ReviewTextAI: %v", err)
	}
	if res.DetectedRegister != "journalism" {
		t.Fatalf("detectedRegister = %q, want journalism", res.DetectedRegister)
	}
	if len(res.Suggestions) != 2 {
		t.Fatalf("got %d suggestions, want 2: %+v", len(res.Suggestions), res.Suggestions)
	}

	// Verify both occurrences skipped frontmatter and inline code, and landed on
	// the two prose occurrences after the 😀 emoji with exact UTF-16 offsets.
	firstByte := strings.Index(text, "😀 ") + len("😀 ")
	secondByte := strings.LastIndex(text, "ބްލެކް މާކެޓް")
	wantStart1 := utf16Offset(text, firstByte)
	wantEnd1 := utf16Offset(text, firstByte+len("ބްލެކް މާކެޓް"))
	wantStart2 := utf16Offset(text, secondByte)
	wantEnd2 := utf16Offset(text, secondByte+len("ބްލެކް މާކެޓް"))

	s0, s1 := res.Suggestions[0], res.Suggestions[1]
	if s0.Start != wantStart1 || s0.End != wantEnd1 {
		t.Fatalf("first suggestion range = [%d,%d), want [%d,%d)", s0.Start, s0.End, wantStart1, wantEnd1)
	}
	if s1.Start != wantStart2 || s1.End != wantEnd2 {
		t.Fatalf("second suggestion range = [%d,%d), want [%d,%d)", s1.Start, s1.End, wantStart2, wantEnd2)
	}
	if s0.ID == "" || s1.ID == "" || s0.ID == s1.ID {
		t.Fatalf("expected distinct non-empty deterministic IDs, got %q and %q", s0.ID, s1.ID)
	}
}

func TestReviewTextAI_RuneLimit(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	mgr.SetCompleter(fakeCompleter{
		fn: func(_ context.Context, _ AITarget, _ string, _ string) (string, error) {
			t.Fatal("completer should not be called when text exceeds rune limit")
			return "", nil
		},
	})

	tooLong := strings.Repeat("ދ", maxReviewRunes+1)
	_, err = mgr.ReviewTextAI(context.Background(), ReviewTextRequest{Text: tooLong})
	if err == nil || !strings.Contains(err.Error(), "24000") {
		t.Fatalf("expected rune-limit error, got %v", err)
	}
}

func TestCancelAIRun(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	started := make(chan struct{})
	mgr.SetCompleter(fakeCompleter{
		fn: func(ctx context.Context, _ AITarget, _ string, _ string) (string, error) {
			close(started)
			<-ctx.Done()
			return "", ctx.Err()
		},
	})

	errCh := make(chan error, 1)
	go func() {
		_, err := mgr.ReviewTextAI(context.Background(), ReviewTextRequest{
			Text:  "ދިވެހި",
			RunID: "review-42",
		})
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AI run to start")
	}

	mgr.CancelAIRun("review-42")

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cancelled AI run to return")
	}
}
