package academic

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"edzet/internal/citations"
)

// PhraseOptions controls exact-phrase query extraction for external verification.
type PhraseOptions struct {
	MaxQueries int `json:"maxQueries,omitempty"` // default 8
	MinWords   int `json:"minWords,omitempty"`   // default 7 (clamped [7, 11])
	MaxWords   int `json:"maxWords,omitempty"`   // default 10 (clamped [MinWords, 11])
}

// ExactPhraseQuery is a ready-to-run quoted search query extracted from uncited prose.
type ExactPhraseQuery struct {
	Query     string  `json:"query"`
	Phrase    string  `json:"phrase"`
	BlockRef  string  `json:"blockRef"`
	Line      int     `json:"line"`
	WordCount int     `json:"wordCount"`
	Score     float64 `json:"score"`
}

var (
	inlineMathPattern = regexp.MustCompile(`\$\$[^$]+\$\$|\$[^$\n]+\$`)
	inlineCodePattern = regexp.MustCompile("`[^`]+`")
)

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"in": true, "on": true, "at": true, "to": true, "for": true, "of": true,
	"with": true, "by": true, "from": true, "as": true, "is": true, "are": true,
	"was": true, "were": true, "be": true, "been": true, "being": true,
	"have": true, "has": true, "had": true, "do": true, "does": true, "did": true,
	"will": true, "would": true, "could": true, "should": true, "may": true, "might": true,
	"that": true, "this": true, "these": true, "those": true, "it": true, "its": true,
	"they": true, "them": true, "their": true, "we": true, "our": true, "you": true, "your": true,
	"he": true, "she": true, "his": true, "her": true, "which": true, "who": true, "whom": true,
	"not": true, "no": true, "nor": true, "so": true, "than": true, "too": true, "very": true,
	"can": true, "also": true, "into": true, "out": true, "up": true, "about": true,
	"over": true, "after": true, "before": true, "between": true, "under": true, "more": true,
	"most": true, "some": true, "such": true, "only": true, "other": true, "each": true,
	"there": true, "here": true, "when": true, "where": true, "while": true, "if": true,
	"then": true, "however": true, "therefore": true, "thus": true, "because": true,
	// Common Dhivehi function words
	"އަދި": true, "ނަމަވެސް": true, "މި": true, "އެ": true, "އަށް": true, "ގައި": true, "އިން": true, "އެވެ": true,
}

var boilerplatePhrases = []string{
	"in this paper we",
	"in this study we",
	"the purpose of this study",
	"the results of this study",
	"as shown in figure",
	"as shown in table",
	"it is important to note",
	"in order to understand",
	"on the other hand",
	"at the same time",
	"in addition to this",
	"the remainder of this paper",
}

// ExtractExactPhrases selects up to maxQueries (default 8) high-specificity
// 7–11 word verbatim phrases from uncited, unquoted prose paragraphs for transparent
// exact-phrase web verification via Edzet Browser.
func ExtractExactPhrases(blocks []BlockInput, opts PhraseOptions) []ExactPhraseQuery {
	maxQ := opts.MaxQueries
	if maxQ <= 0 {
		maxQ = 8
	}
	minW := opts.MinWords
	if minW == 0 {
		minW = 7
	}
	if minW < 7 {
		minW = 7
	} else if minW > 11 {
		minW = 11
	}
	maxW := opts.MaxWords
	if maxW == 0 {
		maxW = 10
	}
	if maxW < minW {
		maxW = minW
	} else if maxW > 11 {
		maxW = 11
	}

	// Pass 1: collect term document frequencies across prose blocks for IDF weighting.
	docFreq := make(map[string]int)
	totalProseBlocks := 0
	for _, b := range blocks {
		if isSkippedForPhrases(b) {
			continue
		}
		totalProseBlocks++
		seen := make(map[string]bool)
		for _, tok := range tokenizeWithOffsets(b.Text) {
			if !seen[tok.norm] {
				seen[tok.norm] = true
				docFreq[tok.norm]++
			}
		}
	}
	if totalProseBlocks == 0 {
		return nil
	}

	type candidate struct {
		query     ExactPhraseQuery
		blockIdx  int
		startByte int
		endByte   int
		normKey   string
	}
	var allCandidates []candidate

	for bIdx, b := range blocks {
		if isSkippedForPhrases(b) {
			continue
		}
		// Skip paragraphs that already have explicit citations attached.
		if len(b.Citations) > 0 {
			continue
		}
		citeGroups := citations.ParseCitations(b.Text)
		quoteSpans := findQuotedSpans(b.Text)
		sentences := splitSentenceRanges(b.Text, citeGroups)

		for sIdx, sent := range sentences {
			// Skip sentences containing a citation.
			if sentenceHasCitation(sIdx, sentences, citeGroups) {
				continue
			}
			sentText := b.Text[sent.start:sent.end]
			// Build exclusion ranges within sentence for quotes, math, and inline code.
			var excl []byteRange
			for _, q := range quoteSpans {
				if q.end > sent.start && q.start < sent.end {
					excl = append(excl, byteRange{
						start: maxInt(0, q.start-sent.start),
						end:   minInt(len(sentText), q.end-sent.start),
					})
				}
			}
			for _, loc := range inlineMathPattern.FindAllStringIndex(sentText, -1) {
				excl = append(excl, byteRange{start: loc[0], end: loc[1]})
			}
			for _, loc := range inlineCodePattern.FindAllStringIndex(sentText, -1) {
				excl = append(excl, byteRange{start: loc[0], end: loc[1]})
			}
			sort.Slice(excl, func(i, j int) bool { return excl[i].start < excl[j].start })

			// Split sentence into contiguous unexcluded segments so windows never jump over a quote/math span.
			segments := unexcludedSegments(sentText, excl)
			for _, seg := range segments {
				segText := sentText[seg.start:seg.end]
				toks := tokenizeWithOffsets(segText)
				if len(toks) < minW {
					continue
				}
				// Evaluate sliding windows of size minW..maxW; prefer windows near 8-9 words.
				for win := minW; win <= maxW && win <= len(toks); win++ {
					for i := 0; i+win <= len(toks); i++ {
						sub := toks[i : i+win]
						score, ok := scorePhraseWindow(sub, i == 0, docFreq, totalProseBlocks)
						if !ok {
							continue
						}
						phraseRaw := strings.Join(strings.Fields(segText[sub[0].start:sub[win-1].end]), " ")
						// Reject phrases containing embedded double quotes.
						if strings.ContainsAny(phraseRaw, `"“”`) {
							continue
						}
						normParts := make([]string, win)
						for k, t := range sub {
							normParts[k] = t.norm
						}
						allCandidates = append(allCandidates, candidate{
							query: ExactPhraseQuery{
								Query:     `"` + phraseRaw + `"`,
								Phrase:    phraseRaw,
								BlockRef:  b.Ref,
								Line:      b.Line,
								WordCount: win,
								Score:     math.Round(score*1000) / 1000,
							},
							blockIdx:  bIdx,
							startByte: sent.start + seg.start + sub[0].start,
							endByte:   sent.start + seg.start + sub[win-1].end,
							normKey:   strings.Join(normParts, " "),
						})
					}
				}
			}
		}
	}

	if len(allCandidates) == 0 {
		return nil
	}

	// Sort deterministically by score desc, then line asc, then startByte asc, then phrase asc.
	sort.Slice(allCandidates, func(i, j int) bool {
		if allCandidates[i].query.Score != allCandidates[j].query.Score {
			return allCandidates[i].query.Score > allCandidates[j].query.Score
		}
		if allCandidates[i].query.Line != allCandidates[j].query.Line {
			return allCandidates[i].query.Line < allCandidates[j].query.Line
		}
		if allCandidates[i].startByte != allCandidates[j].startByte {
			return allCandidates[i].startByte < allCandidates[j].startByte
		}
		return allCandidates[i].query.Phrase < allCandidates[j].query.Phrase
	})

	// Greedy non-overlapping selection with block diversity.
	type chosenSpan struct {
		blockIdx  int
		startByte int
		endByte   int
	}
	var chosen []chosenSpan
	seenNorm := make(map[string]bool)
	perBlock := make(map[int]int)
	var out []ExactPhraseQuery

	// First pass: at most 2 queries per block for broad document coverage.
	// Second pass: relax block cap if we still have room up to maxQ.
	for _, blockCap := range []int{2, maxQ} {
		for _, c := range allCandidates {
			if len(out) >= maxQ {
				break
			}
			if seenNorm[c.normKey] || perBlock[c.blockIdx] >= blockCap {
				continue
			}
			overlaps := false
			for _, ch := range chosen {
				if ch.blockIdx == c.blockIdx && c.startByte < ch.endByte && c.endByte > ch.startByte {
					overlaps = true
					break
				}
			}
			if overlaps {
				continue
			}
			seenNorm[c.normKey] = true
			perBlock[c.blockIdx]++
			chosen = append(chosen, chosenSpan{blockIdx: c.blockIdx, startByte: c.startByte, endByte: c.endByte})
			out = append(out, c.query)
		}
	}

	return out
}

func isSkippedForPhrases(b BlockInput) bool {
	if b.IsHeading || b.IsCode || b.IsBibliography || b.IsQuote {
		return true
	}
	t := strings.TrimSpace(b.Text)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") || strings.HasPrefix(t, "$$") {
		return true
	}
	return false
}

func sentenceHasCitation(sentIdx int, sentences []byteRange, groups []citations.CiteGroup) bool {
	for _, g := range groups {
		if sentenceIndexForOffset(g.Start, sentences) == sentIdx {
			return true
		}
	}
	return false
}

func unexcludedSegments(text string, excl []byteRange) []byteRange {
	if len(excl) == 0 {
		return []byteRange{{start: 0, end: len(text)}}
	}
	var segs []byteRange
	cur := 0
	for _, ex := range excl {
		if ex.start > cur {
			segs = append(segs, byteRange{start: cur, end: ex.start})
		}
		if ex.end > cur {
			cur = ex.end
		}
	}
	if cur < len(text) {
		segs = append(segs, byteRange{start: cur, end: len(text)})
	}
	return segs
}

func scorePhraseWindow(toks []wordToken, atSentenceStart bool, docFreq map[string]int, totalBlocks int) (float64, bool) {
	n := len(toks)
	if n == 0 {
		return 0, false
	}
	// Don't start or end a query on a stopword if possible (reject windows starting & ending with stopwords).
	if stopWords[toks[0].norm] && stopWords[toks[n-1].norm] {
		return 0, false
	}

	// Reject known academic boilerplate phrases.
	joined := make([]string, n)
	for i, t := range toks {
		joined[i] = t.norm
	}
	normPhrase := strings.Join(joined, " ")
	for _, bp := range boilerplatePhrases {
		if strings.Contains(normPhrase, bp) {
			return 0, false
		}
	}

	contentCount := 0
	totalContentLen := 0
	specificityBonus := 0.0
	idfSum := 0.0
	uniqueWords := make(map[string]bool, n)

	for i, t := range toks {
		uniqueWords[t.norm] = true
		if stopWords[t.norm] {
			continue
		}
		contentCount++
		rLen := len([]rune(t.norm))
		totalContentLen += rLen

		// Bonus for rare/distinctive tokens: numbers, mid-sentence capitals/acronyms, long technical terms, Thaana terms.
		hasDigit := false
		hasUpper := false
		for _, r := range t.raw {
			if unicode.IsDigit(r) {
				hasDigit = true
			}
			if unicode.IsUpper(r) {
				hasUpper = true
			}
		}
		if hasDigit {
			specificityBonus += 0.45
		}
		if hasUpper && !(i == 0 && atSentenceStart) {
			specificityBonus += 0.35
		}
		if rLen >= 8 {
			specificityBonus += 0.30
		}
		df := docFreq[t.norm]
		if df < 1 {
			df = 1
		}
		idfSum += math.Log(1.0 + float64(totalBlocks)/float64(df))
	}

	contentRatio := float64(contentCount) / float64(n)
	if contentRatio < 0.45 {
		return 0, false
	}
	// Penalize repetitive windows.
	uniqueRatio := float64(len(uniqueWords)) / float64(n)
	if uniqueRatio < 0.75 {
		return 0, false
	}

	avgContentLen := float64(totalContentLen) / float64(maxInt(1, contentCount))
	avgIDF := idfSum / float64(maxInt(1, contentCount))

	// Slight preference for 8-9 word sweet spot.
	lenSweetSpot := 1.0 - 0.05*math.Abs(float64(n)-8.5)
	boundaryBonus := 0.0
	if !stopWords[toks[0].norm] {
		boundaryBonus += 0.25
	}
	if !stopWords[toks[n-1].norm] {
		boundaryBonus += 0.25
	}

	score := (contentRatio*3.0 + avgContentLen*0.35 + avgIDF*1.5 + specificityBonus + boundaryBonus) * lenSweetSpot
	return score, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
