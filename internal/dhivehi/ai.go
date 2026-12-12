package dhivehi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const (
	maxReviewRunes       = 24000
	maxReviewSuggestions = 25
)

// TextCompleter executes a single read-only, no-tools AI prompt and returns
// the model's raw text reply. Implemented on top of internal/ai.Runner in the
// desktop layer so internal/dhivehi stays decoupled and 100% unit-testable.
type TextCompleter interface {
	Complete(ctx context.Context, target AITarget, system, prompt string) (string, error)
}

type aiRunEntry struct {
	seq    uint64
	cancel context.CancelFunc
}

var aiRunSeq atomic.Uint64

// SetCompleter configures the AI text completer used by explicit on-demand
// ExplainWordAI and ReviewTextAI calls.
func (m *Manager) SetCompleter(c TextCompleter) {
	m.aiMu.Lock()
	m.completer = c
	m.aiMu.Unlock()
}

func (m *Manager) getCompleter() TextCompleter {
	m.aiMu.Lock()
	c := m.completer
	m.aiMu.Unlock()
	return c
}

func (m *Manager) registerAIRun(ctx context.Context, runID string) (context.Context, func()) {
	seq := aiRunSeq.Add(1)
	key := strings.TrimSpace(runID)
	if key == "" {
		key = fmt.Sprintf("_anon_%d", seq)
	}
	runCtx, cancel := context.WithCancel(ctx)

	m.aiMu.Lock()
	if m.aiRuns == nil {
		m.aiRuns = map[string]aiRunEntry{}
	}
	if prev, ok := m.aiRuns[key]; ok {
		prev.cancel()
	}
	m.aiRuns[key] = aiRunEntry{seq: seq, cancel: cancel}
	m.aiMu.Unlock()

	cleanup := func() {
		cancel()
		m.aiMu.Lock()
		if cur, ok := m.aiRuns[key]; ok && cur.seq == seq {
			delete(m.aiRuns, key)
		}
		m.aiMu.Unlock()
	}
	return runCtx, cleanup
}

// CancelAIRun cancels an in-flight ExplainWordAI or ReviewTextAI call by runID.
// When runID is empty, all active Dhivehi AI runs are cancelled.
func (m *Manager) CancelAIRun(runID string) {
	key := strings.TrimSpace(runID)
	m.aiMu.Lock()
	if key == "" {
		for k, entry := range m.aiRuns {
			entry.cancel()
			delete(m.aiRuns, k)
		}
		m.aiMu.Unlock()
		return
	}
	if entry, ok := m.aiRuns[key]; ok {
		entry.cancel()
		delete(m.aiRuns, key)
	}
	m.aiMu.Unlock()
}

const explainWordSystemPrompt = `You are a senior Maldivian Dhivehi linguist and editor.
Your job is to explain a single Dhivehi word in the context of its sentence and document, grounded in any provided Radheef/dictionary reference.

CRITICAL RULES:
1. Return STRICT JSON ONLY — no markdown code fences, no prose before or after the JSON object.
2. Respect authoritative Radheef definitions when provided in the prompt, while accurately explaining modern Dhivehi usage, inflections, and loanwords.
3. PHRASE-LEVEL GUARDRAIL (MANDATORY):
   - NEVER suggest replacing a single word inside a multi-word loanphrase, set expression, or idiom if doing so creates unnatural or broken Dhivehi.
   - Example: inside "ބްލެކް މާކެޓް", NEVER suggest replacing "ބްލެކް" with "ކަޅު". If offering a natural Dhivehi alternative, set "original" to the FULL verbatim phrase "ބްލެކް މާކެޓް" and "replacement" to "ކަޅު ބާޒާރު" or "ވަގު ވިޔަފާރި".
4. Every item in "alternatives" MUST have:
   - "original": an EXACT verbatim substring of the provided sentence (when a sentence is provided).
   - "replacement": a natural Dhivehi replacement different from "original".
   - If the word is already natural and correct with no better alternative needed, return "alternatives": [].
5. Use "verdict":
   - "keep": valid Dhivehi word, proper noun, or standard established loanword in context.
   - "optional_alternative": acceptable as written, with an optional purer/clearer Dhivehi phrase alternative.
   - "fix_error": genuine spelling, orthography, or grammar error.

JSON schema:
{
  "phrase": "the word or multi-word phrase it belongs to in context",
  "root": "dictionary root/lemma if inflected, otherwise empty string",
  "category": "dhivehi | inflected | loanword | proper_noun | typo",
  "meaningDv": "concise Dhivehi explanation in Thaana",
  "meaningEn": "concise English meaning in context",
  "register": "formal | literary | standard | journalism | colloquial | archaic | technical",
  "verdict": "keep | optional_alternative | fix_error",
  "note": "brief editorial or usage note if helpful",
  "example": "short natural Dhivehi example sentence if helpful",
  "alternatives": [
    {
      "original": "exact verbatim substring from sentence",
      "replacement": "natural Dhivehi replacement",
      "register": "formal | standard | journalism | literary",
      "reason": "brief reason"
    }
  ]
}`

// ExplainWordAI runs an explicit on-demand AI contextual explanation for a
// Dhivehi word. It never runs automatically; callers invoke it on user action.
func (m *Manager) ExplainWordAI(ctx context.Context, req ExplainWordRequest) (ExplainWordResult, error) {
	cleaned := CleanWord(req.Word)
	if cleaned == "" {
		return ExplainWordResult{}, errors.New("word is required")
	}

	modelKey := strings.TrimSpace(req.Model)
	if !req.SkipCache {
		if cached := m.GetCachedWordAI(cleaned, req.Sentence, modelKey); cached != nil {
			return *cached, nil
		}
	}

	completer := m.getCompleter()
	if completer == nil {
		return ExplainWordResult{}, errors.New("AI provider is not configured")
	}

	runCtx, cleanup := m.registerAIRun(ctx, req.RunID)
	defer cleanup()

	grounding := m.lookupGroundingContext(runCtx, cleaned, req.ProjectID)

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "Target word: %s\n", cleaned)
	if s := strings.TrimSpace(req.Sentence); s != "" {
		fmt.Fprintf(&userPrompt, "Sentence context: %s\n", truncateRunes(s, 1200))
	}
	if t := strings.TrimSpace(req.DocumentTitle); t != "" {
		fmt.Fprintf(&userPrompt, "Document title: %s\n", truncateRunes(t, 200))
	}
	if reg := strings.TrimSpace(req.Register); reg != "" {
		fmt.Fprintf(&userPrompt, "Desired register: %s\n", reg)
	}
	if grounding != "" {
		userPrompt.WriteString("\n")
		userPrompt.WriteString(grounding)
		userPrompt.WriteString("\n")
	}
	userPrompt.WriteString("\nReturn ONLY the JSON object.")

	target := AITarget{
		Harness: strings.TrimSpace(req.Harness),
		Model:   modelKey,
		Effort:  strings.TrimSpace(req.Effort),
	}
	raw, err := completer.Complete(runCtx, target, explainWordSystemPrompt, userPrompt.String())
	if err != nil {
		return ExplainWordResult{}, err
	}

	parsed, err := parseExplainWordJSON(raw, cleaned, req.Sentence, modelKey)
	if err != nil {
		return ExplainWordResult{}, err
	}

	m.putCachedWordAI(cleaned, req.Sentence, modelKey, parsed)
	return parsed, nil
}

type rawExplainWordPayload struct {
	Phrase       string              `json:"phrase"`
	Root         string              `json:"root"`
	Category     string              `json:"category"`
	MeaningDV    string              `json:"meaningDv"`
	MeaningEN    string              `json:"meaningEn"`
	Register     string              `json:"register"`
	Verdict      string              `json:"verdict"`
	Note         string              `json:"note"`
	Example      string              `json:"example"`
	Alternatives []PhraseAlternative `json:"alternatives"`
}

func parseExplainWordJSON(raw, word, sentence, model string) (ExplainWordResult, error) {
	jsonText, err := extractJSONObject(raw)
	if err != nil {
		return ExplainWordResult{}, fmt.Errorf("AI returned invalid JSON for word explanation: %w", err)
	}
	var p rawExplainWordPayload
	if err := json.Unmarshal([]byte(jsonText), &p); err != nil {
		return ExplainWordResult{}, fmt.Errorf("AI returned malformed word explanation JSON: %w", err)
	}

	phrase := strings.TrimSpace(p.Phrase)
	if phrase == "" {
		phrase = word
	}

	res := ExplainWordResult{
		Word:         word,
		Phrase:       phrase,
		Root:         strings.TrimSpace(p.Root),
		Category:     normalizeWordCategory(p.Category),
		MeaningDV:    strings.TrimSpace(p.MeaningDV),
		MeaningEN:    strings.TrimSpace(p.MeaningEN),
		Register:     strings.TrimSpace(p.Register),
		Verdict:      normalizeWordVerdict(p.Verdict),
		Note:         strings.TrimSpace(p.Note),
		Example:      strings.TrimSpace(p.Example),
		Alternatives: validatePhraseAlternatives(p.Alternatives, sentence),
		Cached:       false,
		Model:        model,
	}
	return res, nil
}

func normalizeWordCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "dhivehi", "inflected", "loanword", "proper_noun", "typo":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "dhivehi"
	}
}

func normalizeWordVerdict(verdict string) string {
	switch strings.ToLower(strings.TrimSpace(verdict)) {
	case "keep", "optional_alternative", "fix_error":
		return strings.ToLower(strings.TrimSpace(verdict))
	default:
		return "keep"
	}
}

func validatePhraseAlternatives(alts []PhraseAlternative, sentence string) []PhraseAlternative {
	out := make([]PhraseAlternative, 0, len(alts))
	seen := make(map[string]struct{}, len(alts))
	hasSentence := strings.TrimSpace(sentence) != ""

	for _, alt := range alts {
		orig := strings.TrimSpace(alt.Original)
		repl := strings.TrimSpace(alt.Replacement)
		if orig == "" || repl == "" || orig == repl {
			continue
		}
		if hasSentence && !strings.Contains(sentence, orig) {
			continue
		}
		dedupKey := orig + "\x00" + repl
		if _, dup := seen[dedupKey]; dup {
			continue
		}
		seen[dedupKey] = struct{}{}
		out = append(out, PhraseAlternative{
			Original:    orig,
			Replacement: repl,
			Register:    strings.TrimSpace(alt.Register),
			Reason:      strings.TrimSpace(alt.Reason),
		})
	}
	return out
}

const reviewTextSystemPrompt = `You are a senior Maldivian Dhivehi editor reviewing a Dhivehi Markdown document or selection.
Flag concrete, high-value issues only; do NOT rewrite the entire document.

CRITICAL RULES:
1. Return STRICT JSON ONLY — no markdown code fences, no prose outside the JSON object.
2. NEVER flag valid conjugated Dhivehi words (e.g., "ހުރި", "ކުރި", "ދިޔަ"), valid compound words, or proper nouns as errors.
3. PHRASE-LEVEL GUARDRAIL (MANDATORY):
   - NEVER break multi-word loanphrases or idioms by swapping a single word.
   - Example: NEVER suggest replacing "ބްލެކް" -> "ކަޅު" inside "ބްލެކް މާކެޓް". If suggesting purer Dhivehi, replace the FULL verbatim phrase "ބްލެކް މާކެޓް" -> "ވަގު ވިޔަފާރި" or "ކަޅު ބާޒާރު" with "category": "phrasing", "severity": "suggestion".
4. Every suggestion's "original" MUST be an EXACT verbatim substring of the input prose (never inside YAML frontmatter, code blocks, inline code, URLs, or HTML tags), in reading order, and MUST differ from "replacement".
5. Return at most 25 highest-value findings. If the text is already clean, return "suggestions": [].

JSON schema:
{
  "detectedRegister": "formal | literary | standard | journalism | colloquial | mixed",
  "summary": "1-2 sentence overall editorial summary",
  "suggestions": [
    {
      "category": "spelling | grammar | phrasing | register | clarity",
      "severity": "error | suggestion",
      "original": "exact verbatim substring from the input text",
      "replacement": "suggested replacement",
      "reason": "concise explanation"
    }
  ]
}`

// ReviewTextAI runs an explicit on-demand AI language review of a Dhivehi
// document or selection and returns UTF-16 anchored suggestions grounded
// verbatim in req.Text.
func (m *Manager) ReviewTextAI(ctx context.Context, req ReviewTextRequest) (ReviewTextResult, error) {
	if strings.TrimSpace(req.Text) == "" {
		return ReviewTextResult{}, errors.New("text is required")
	}
	if utf8.RuneCountInString(req.Text) > maxReviewRunes {
		return ReviewTextResult{}, fmt.Errorf("text exceeds %d-character review limit; please select a smaller section to review", maxReviewRunes)
	}

	completer := m.getCompleter()
	if completer == nil {
		return ReviewTextResult{}, errors.New("AI provider is not configured")
	}

	focus := normalizeReviewFocus(req.Focus)
	modelKey := strings.TrimSpace(req.Model)

	runCtx, cleanup := m.registerAIRun(ctx, req.RunID)
	defer cleanup()

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "Review focus: %s\n", focus)
	if reg := strings.TrimSpace(req.Register); reg != "" {
		fmt.Fprintf(&userPrompt, "Target register: %s\n", reg)
	}
	userPrompt.WriteString("\nText to review:\n<<<TEXT\n")
	userPrompt.WriteString(req.Text)
	userPrompt.WriteString("\nTEXT>>>\n\nReturn ONLY the JSON object.")

	target := AITarget{
		Harness: strings.TrimSpace(req.Harness),
		Model:   modelKey,
		Effort:  strings.TrimSpace(req.Effort),
	}
	raw, err := completer.Complete(runCtx, target, reviewTextSystemPrompt, userPrompt.String())
	if err != nil {
		return ReviewTextResult{}, err
	}

	return parseAndGroundReviewJSON(raw, req.Text, modelKey)
}

func normalizeReviewFocus(focus string) string {
	switch strings.ToLower(strings.TrimSpace(focus)) {
	case "spelling", "phrasing", "register", "all":
		return strings.ToLower(strings.TrimSpace(focus))
	default:
		return "all"
	}
}

type rawReviewSuggestion struct {
	Category    string `json:"category"`
	Severity    string `json:"severity"`
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Reason      string `json:"reason"`
}

type rawReviewPayload struct {
	DetectedRegister string                `json:"detectedRegister"`
	Summary          string                `json:"summary"`
	Suggestions      []rawReviewSuggestion `json:"suggestions"`
}

type byteSpan struct {
	start int
	end   int
}

func parseAndGroundReviewJSON(raw, text, model string) (ReviewTextResult, error) {
	jsonText, err := extractJSONObject(raw)
	if err != nil {
		return ReviewTextResult{}, fmt.Errorf("AI returned invalid JSON for text review: %w", err)
	}
	var p rawReviewPayload
	if err := json.Unmarshal([]byte(jsonText), &p); err != nil {
		return ReviewTextResult{}, fmt.Errorf("AI returned malformed text review JSON: %w", err)
	}

	tokens := tokenizeWithSkips(text)
	occupied := make([]byteSpan, 0, len(p.Suggestions))
	suggestions := make([]ReviewSuggestion, 0, min(len(p.Suggestions), maxReviewSuggestions))

	for _, item := range p.Suggestions {
		if len(suggestions) >= maxReviewSuggestions {
			break
		}
		orig := item.Original
		repl := item.Replacement
		if strings.TrimSpace(orig) == "" || strings.TrimSpace(repl) == "" || orig == repl {
			continue
		}
		startU16, endU16, span, ok := findProseSpan(text, tokens, orig, occupied)
		if !ok {
			continue
		}
		occupied = append(occupied, span)

		cat := normalizeReviewCategory(item.Category)
		sev := normalizeReviewSeverity(item.Severity)
		sum := crc32.ChecksumIEEE([]byte(cat + "\x00" + orig + "\x00" + repl))
		id := fmt.Sprintf("ai-rev-%d-%d-%08x", startU16, endU16, sum)

		suggestions = append(suggestions, ReviewSuggestion{
			ID:          id,
			Category:    cat,
			Severity:    sev,
			Start:       startU16,
			End:         endU16,
			Original:    orig,
			Replacement: repl,
			Reason:      strings.TrimSpace(item.Reason),
		})
	}

	return ReviewTextResult{
		DetectedRegister: strings.TrimSpace(p.DetectedRegister),
		Summary:          strings.TrimSpace(p.Summary),
		Suggestions:      suggestions,
		Model:            model,
	}, nil
}

func normalizeReviewCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "spelling", "grammar", "phrasing", "register", "clarity":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "phrasing"
	}
}

func normalizeReviewSeverity(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "error", "suggestion":
		return strings.ToLower(strings.TrimSpace(sev))
	default:
		return "suggestion"
	}
}

// findProseSpan locates needle verbatim in unskipped prose of text, avoiding
// overlaps with occupied byte spans, and returns its exact UTF-16 [start, end).
func findProseSpan(text string, tokens []runeToken, needle string, occupied []byteSpan) (int, int, byteSpan, bool) {
	if needle == "" || len(tokens) == 0 {
		return 0, 0, byteSpan{}, false
	}
	searchFrom := 0
	for searchFrom <= len(text)-len(needle) {
		rel := strings.Index(text[searchFrom:], needle)
		if rel < 0 {
			return 0, 0, byteSpan{}, false
		}
		bStart := searchFrom + rel
		bEnd := bStart + len(needle)

		if !overlapsByteSpan(bStart, bEnd, occupied) {
			if uStart, uEnd, ok := proseUTF16Range(tokens, bStart, bEnd); ok {
				return uStart, uEnd, byteSpan{start: bStart, end: bEnd}, true
			}
		}

		// Advance past the first rune of this match so subsequent occurrences are checked.
		_, size := utf8.DecodeRuneInString(text[bStart:])
		if size <= 0 {
			size = 1
		}
		searchFrom = bStart + size
	}
	return 0, 0, byteSpan{}, false
}

func overlapsByteSpan(start, end int, occupied []byteSpan) bool {
	for _, occ := range occupied {
		if start < occ.end && occ.start < end {
			return true
		}
	}
	return false
}

func proseUTF16Range(tokens []runeToken, bStart, bEnd int) (int, int, bool) {
	idx := sort.Search(len(tokens), func(i int) bool {
		return tokens[i].byteStart >= bStart
	})
	if idx >= len(tokens) || tokens[idx].byteStart != bStart {
		return 0, 0, false
	}
	first := idx
	last := idx
	for j := idx; j < len(tokens) && tokens[j].byteStart < bEnd; j++ {
		if tokens[j].skip {
			return 0, 0, false
		}
		last = j
	}
	if tokens[last].byteEnd != bEnd {
		return 0, 0, false
	}
	return tokens[first].utf16Start, tokens[last].utf16End, true
}

// extractJSONObject strips accidental markdown code fences and extracts the
// outermost JSON object from an AI response.
func extractJSONObject(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty response")
	}
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return "", errors.New("no JSON object found")
	}
	return s[start : end+1], nil
}
