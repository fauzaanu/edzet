package academic

import (
	"sort"
	"strings"
	"unicode/utf8"

	"edzet/internal/citations"
)

// ScopeDisclaimer is always attached to OverlapReport for honest scope transparency.
const ScopeDisclaimer = "Checked against local vault documents, Browser Trails, and imported assets only — not an external plagiarism database."

// SourceKind identifies the origin of a local comparison corpus item.
type SourceKind string

const (
	SourceVaultDoc     SourceKind = "vault_doc"
	SourceBrowserTrail SourceKind = "browser_trail"
	SourceVaultPDF     SourceKind = "vault_pdf"
)

// SourceCorpus represents a single local reference source scanned for exact-phrase overlap.
type SourceCorpus struct {
	ID      string     `json:"id"`
	Kind    SourceKind `json:"kind"`
	Title   string     `json:"title"`
	URL     string     `json:"url,omitempty"`
	CiteKey string     `json:"citeKey,omitempty"`
	Text    string     `json:"text"`
}

// OverlapStatus classifies a matched exact-phrase span.
type OverlapStatus string

const (
	OverlapVerbatimUncited OverlapStatus = "VERBATIM_UNCITED"
	OverlapUnquotedCited   OverlapStatus = "UNQUOTED_CITED"
	OverlapQuotedVerified  OverlapStatus = "QUOTED_VERIFIED"
)

// OverlapOptions tunes k-shingle Winnowing exact-phrase overlap detection.
type OverlapOptions struct {
	ShingleSize  int `json:"shingleSize,omitempty"`  // default 6, clamped [5, 15]
	MinWords     int `json:"minWords,omitempty"`     // default 6, clamped [5, 15]
	WinnowWindow int `json:"winnowWindow,omitempty"` // default 4, clamped [1, 10]
}

// OverlapMatch describes one merged exact-phrase overlap span between a document block and a source.
type OverlapMatch struct {
	Status        OverlapStatus `json:"status"`
	Severity      string        `json:"severity"` // "high", "medium", "pass"
	BlockRef      string        `json:"blockRef"`
	Line          int           `json:"line"`
	StartOffset   int           `json:"startOffset"`
	EndOffset     int           `json:"endOffset"`
	MatchedText   string        `json:"matchedText"`
	WordCount     int           `json:"wordCount"`
	SourceID      string        `json:"sourceId"`
	SourceKind    SourceKind    `json:"sourceKind"`
	SourceTitle   string        `json:"sourceTitle"`
	SourceURL     string        `json:"sourceUrl,omitempty"`
	SourceCiteKey string        `json:"sourceCiteKey,omitempty"`
	Quoted        bool          `json:"quoted"`
	Cited         bool          `json:"cited"`
	CiteKeys      []string      `json:"citeKeys,omitempty"`
}

// OverlapReport summarizes all exact-phrase overlaps detected across local sources.
type OverlapReport struct {
	Matches         []OverlapMatch `json:"matches"`
	HighCount       int            `json:"highCount"`
	MediumCount     int            `json:"mediumCount"`
	VerifiedCount   int            `json:"verifiedCount"`
	SourcesScanned  int            `json:"sourcesScanned"`
	BlocksScanned   int            `json:"blocksScanned"`
	ScopeDisclaimer string         `json:"scopeDisclaimer"`
}

type wordToken struct {
	norm  string
	raw   string
	start int // byte offset in original text
	end   int // byte offset in original text
}

type fingerprint struct {
	hash uint64
	pos  int
}

type corpusPosting struct {
	sourceIdx int
	tokenPos  int
}

type indexedSource struct {
	corpus SourceCorpus
	tokens []wordToken
}

// CheckPhraseOverlap runs offline FNV-1a 64-bit k-shingle Winnowing exact-phrase
// overlap detection comparing document prose blocks against local sources.
func CheckPhraseOverlap(blocks []BlockInput, sources []SourceCorpus, opts OverlapOptions) OverlapReport {
	k := opts.ShingleSize
	if k == 0 {
		k = 6
	}
	if k < 5 {
		k = 5
	} else if k > 15 {
		k = 15
	}

	minWords := opts.MinWords
	if minWords == 0 {
		minWords = 6
	}
	if minWords < 5 {
		minWords = 5
	} else if minWords > 15 {
		minWords = 15
	}
	if k > minWords {
		k = minWords
	}

	winnowW := opts.WinnowWindow
	if winnowW == 0 {
		winnowW = 4
	}
	if winnowW < 1 {
		winnowW = 1
	} else if winnowW > 10 {
		winnowW = 10
	}
	// Guarantee 100% recall for any exact match >= minWords words (t = k + w - 1 <= minWords).
	effectiveW := minWords - k + 1
	if effectiveW > winnowW {
		effectiveW = winnowW
	}
	if effectiveW < 1 {
		effectiveW = 1
	}

	// Index all sources.
	indexed := make([]indexedSource, len(sources))
	index := make(map[uint64][]corpusPosting)

	for sIdx, src := range sources {
		toks := tokenizeWithOffsets(src.Text)
		indexed[sIdx] = indexedSource{corpus: src, tokens: toks}
		if len(toks) < k {
			continue
		}
		hashes := computeShingleHashes(toks, k)
		fps := winnow(hashes, effectiveW)
		for _, fp := range fps {
			index[fp.hash] = append(index[fp.hash], corpusPosting{
				sourceIdx: sIdx,
				tokenPos:  fp.pos,
			})
		}
	}

	report := OverlapReport{
		SourcesScanned:  len(sources),
		ScopeDisclaimer: ScopeDisclaimer,
	}

	for _, b := range blocks {
		if b.IsCode || b.IsBibliography || b.IsHeading || isMarkdownHeadingLine(b.Text) {
			continue
		}
		report.BlocksScanned++

		citeGroups := citations.ParseCitations(b.Text)
		// Tokenize prose skipping citation bracket spans so [@key] doesn't fragment prose.
		docTokens := tokenizeExcludingRanges(b.Text, citeGroupRanges(citeGroups))
		if len(docTokens) < minWords {
			continue
		}

		docHashes := computeShingleHashes(docTokens, k)
		if len(docHashes) == 0 {
			continue
		}

		// Collect candidate maximal spans per sourceIdx.
		type spanKey struct {
			srcIdx   int
			docStart int
			docEnd   int
		}
		type rawSpan struct {
			srcIdx   int
			docStart int // inclusive token idx in docTokens
			docEnd   int // exclusive token idx in docTokens
		}
		seenSpans := make(map[spanKey]bool)
		perSource := make(map[int][]rawSpan)

		for dPos, h := range docHashes {
			postings, ok := index[h]
			if !ok {
				continue
			}
			for _, post := range postings {
				srcToks := indexed[post.sourceIdx].tokens
				if !shingleEquals(docTokens, dPos, srcToks, post.tokenPos, k) {
					continue
				}
				// Expand bidirectionally to recover the maximal exact contiguous span.
				ds, ss := dPos, post.tokenPos
				for ds > 0 && ss > 0 && docTokens[ds-1].norm == srcToks[ss-1].norm {
					ds--
					ss--
				}
				de, se := dPos+k, post.tokenPos+k
				for de < len(docTokens) && se < len(srcToks) && docTokens[de].norm == srcToks[se].norm {
					de++
					se++
				}
				if de-ds < minWords {
					continue
				}
				sk := spanKey{srcIdx: post.sourceIdx, docStart: ds, docEnd: de}
				if seenSpans[sk] {
					continue
				}
				seenSpans[sk] = true
				perSource[post.sourceIdx] = append(perSource[post.sourceIdx], rawSpan{
					srcIdx:   post.sourceIdx,
					docStart: ds,
					docEnd:   de,
				})
			}
		}

		if len(perSource) == 0 {
			continue
		}

		quoteSpans := findQuotedSpans(b.Text)
		sentences := splitSentenceRanges(b.Text, citeGroups)

		// Process sources in deterministic order.
		srcIndices := make([]int, 0, len(perSource))
		for sIdx := range perSource {
			srcIndices = append(srcIndices, sIdx)
		}
		sort.Ints(srcIndices)

		for _, sIdx := range srcIndices {
			spans := perSource[sIdx]
			// Sort and merge overlapping/contiguous spans in this block for the same source.
			sort.Slice(spans, func(i, j int) bool {
				if spans[i].docStart != spans[j].docStart {
					return spans[i].docStart < spans[j].docStart
				}
				return spans[i].docEnd > spans[j].docEnd
			})
			merged := spans[:0]
			for _, sp := range spans {
				if len(merged) == 0 {
					merged = append(merged, sp)
					continue
				}
				last := &merged[len(merged)-1]
				if sp.docStart <= last.docEnd {
					if sp.docEnd > last.docEnd {
						last.docEnd = sp.docEnd
					}
				} else {
					merged = append(merged, sp)
				}
			}

			src := indexed[sIdx].corpus
			for _, sp := range merged {
				startByte := docTokens[sp.docStart].start
				endByte := docTokens[sp.docEnd-1].end
				wordCount := sp.docEnd - sp.docStart

				quoted := b.IsQuote || isSpanInsideQuotes(startByte, endByte, quoteSpans)
				cited, citeKeys := isSpanCited(startByte, endByte, sentences, citeGroups, b.Citations)

				status, severity := classifyOverlap(quoted, cited)
				switch status {
				case OverlapVerbatimUncited:
					report.HighCount++
				case OverlapUnquotedCited:
					report.MediumCount++
				case OverlapQuotedVerified:
					report.VerifiedCount++
				}

				report.Matches = append(report.Matches, OverlapMatch{
					Status:        status,
					Severity:      severity,
					BlockRef:      b.Ref,
					Line:          b.Line,
					StartOffset:   startByte,
					EndOffset:     endByte,
					MatchedText:   b.Text[startByte:endByte],
					WordCount:     wordCount,
					SourceID:      src.ID,
					SourceKind:    src.Kind,
					SourceTitle:   src.Title,
					SourceURL:     src.URL,
					SourceCiteKey: src.CiteKey,
					Quoted:        quoted,
					Cited:         cited,
					CiteKeys:      citeKeys,
				})
			}
		}
	}

	return report
}

func classifyOverlap(quoted, cited bool) (OverlapStatus, string) {
	if quoted && cited {
		return OverlapQuotedVerified, "pass"
	}
	if !quoted && cited {
		return OverlapUnquotedCited, "medium"
	}
	return OverlapVerbatimUncited, "high"
}

const (
	fnvOffset64 uint64 = 14695981039346656037
	fnvPrime64  uint64 = 1099511628211
)

// computeShingleHashes computes FNV-1a 64-bit hashes for every contiguous k-word shingle.
func computeShingleHashes(tokens []wordToken, k int) []uint64 {
	if len(tokens) < k || k <= 0 {
		return nil
	}
	count := len(tokens) - k + 1
	hashes := make([]uint64, count)
	for i := 0; i < count; i++ {
		h := fnvOffset64
		for j := 0; j < k; j++ {
			if j > 0 {
				h ^= 0
				h *= fnvPrime64
			}
			w := tokens[i+j].norm
			for b := 0; b < len(w); b++ {
				h ^= uint64(w[b])
				h *= fnvPrime64
			}
		}
		hashes[i] = h
	}
	return hashes
}

// winnow implements Schleimer et al.'s Winnowing fingerprint selection algorithm:
// in every sliding window of size w, select the minimum hash (breaking ties by rightmost position).
func winnow(hashes []uint64, window int) []fingerprint {
	n := len(hashes)
	if n == 0 {
		return nil
	}
	if window <= 1 || n <= window {
		if window <= 1 {
			fps := make([]fingerprint, n)
			for i, h := range hashes {
				fps[i] = fingerprint{hash: h, pos: i}
			}
			return fps
		}
		minIdx := 0
		for i := 1; i < n; i++ {
			if hashes[i] <= hashes[minIdx] {
				minIdx = i
			}
		}
		return []fingerprint{{hash: hashes[minIdx], pos: minIdx}}
	}

	fps := make([]fingerprint, 0, n/window+2)
	lastPos := -1
	for start := 0; start+window <= n; start++ {
		minIdx := start
		minVal := hashes[start]
		for j := start + 1; j < start+window; j++ {
			if hashes[j] <= minVal {
				minVal = hashes[j]
				minIdx = j
			}
		}
		if minIdx != lastPos {
			fps = append(fps, fingerprint{hash: minVal, pos: minIdx})
			lastPos = minIdx
		}
	}
	return fps
}

func shingleEquals(a []wordToken, aPos int, b []wordToken, bPos int, k int) bool {
	if aPos+k > len(a) || bPos+k > len(b) {
		return false
	}
	for i := 0; i < k; i++ {
		if a[aPos+i].norm != b[bPos+i].norm {
			return false
		}
	}
	return true
}

type byteRange struct {
	start int
	end   int
}

func citeGroupRanges(groups []citations.CiteGroup) []byteRange {
	if len(groups) == 0 {
		return nil
	}
	out := make([]byteRange, len(groups))
	for i, g := range groups {
		out[i] = byteRange{start: g.Start, end: g.End}
	}
	return out
}

func tokenizeWithOffsets(text string) []wordToken {
	return tokenizeExcludingRanges(text, nil)
}

// tokenizeExcludingRanges tokenizes Unicode + Thaana words preserving exact byte offsets
// while skipping any excluded byte ranges (such as inline citation groups [@...]).
func tokenizeExcludingRanges(text string, exclude []byteRange) []wordToken {
	var tokens []wordToken
	exIdx := 0
	i := 0
	n := len(text)

	for i < n {
		// Advance past excluded ranges.
		for exIdx < len(exclude) && exclude[exIdx].end <= i {
			exIdx++
		}
		if exIdx < len(exclude) && i >= exclude[exIdx].start && i < exclude[exIdx].end {
			i = exclude[exIdx].end
			continue
		}

		r, size := utf8.DecodeRuneInString(text[i:])
		if !isWordRune(r) {
			i += size
			continue
		}
		start := i
		i += size
		for i < n {
			if exIdx < len(exclude) && i >= exclude[exIdx].start {
				break
			}
			nr, nsize := utf8.DecodeRuneInString(text[i:])
			if isWordRune(nr) {
				i += nsize
				continue
			}
			// Allow internal apostrophe inside English contractions/possessives (e.g. "don't").
			if (nr == '\'' || nr == '’') && i+nsize < n {
				afterR, _ := utf8.DecodeRuneInString(text[i+nsize:])
				if isWordRune(afterR) {
					i += nsize
					continue
				}
			}
			break
		}
		raw := text[start:i]
		norm := strings.ToLower(strings.ReplaceAll(raw, "’", "'"))
		tokens = append(tokens, wordToken{
			norm:  norm,
			raw:   raw,
			start: start,
			end:   i,
		})
	}
	return tokens
}

func isSpanInsideQuotes(startByte, endByte int, quotes []quoteSpan) bool {
	for _, q := range quotes {
		if startByte >= q.start && endByte <= q.end {
			return true
		}
	}
	return false
}

// splitSentenceRanges partitions text into sentence byte ranges, keeping citation groups intact.
func splitSentenceRanges(text string, groups []citations.CiteGroup) []byteRange {
	if len(text) == 0 {
		return nil
	}
	var ranges []byteRange
	sentStart := 0
	n := len(text)
	inGroup := func(pos int) bool {
		for _, g := range groups {
			if pos >= g.Start && pos < g.End {
				return true
			}
		}
		return false
	}

	for i := 0; i < n; {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !inGroup(i) && (r == '.' || r == '!' || r == '?' || r == '؟') {
			// Skip abbreviations like "p.", "pp.", "et al.", "e.g.", "i.e.", decimals like "3.5".
			nextPos := i + size
			if r == '.' && nextPos < n {
				nextR, _ := utf8.DecodeRuneInString(text[nextPos:])
				if nextR >= '0' && nextR <= '9' {
					i += size
					continue
				}
				if isCommonAbbreviationBefore(text, i) {
					i += size
					continue
				}
			}
			// Include trailing closing quote/bracket if immediately attached.
			end := nextPos
			for end < n {
				tr, tsz := utf8.DecodeRuneInString(text[end:])
				if tr == '"' || tr == '”' || tr == ')' || tr == ']' || tr == '»' {
					end += tsz
				} else {
					break
				}
			}
			if end == n || text[end] == ' ' || text[end] == '\n' || text[end] == '\t' {
				ranges = append(ranges, byteRange{start: sentStart, end: end})
				sentStart = end
				for sentStart < n && (text[sentStart] == ' ' || text[sentStart] == '\t' || text[sentStart] == '\n') {
					sentStart++
				}
				i = sentStart
				continue
			}
		}
		i += size
	}
	if sentStart < n {
		ranges = append(ranges, byteRange{start: sentStart, end: n})
	}
	if len(ranges) == 0 {
		ranges = append(ranges, byteRange{start: 0, end: n})
	}
	return ranges
}

func isCommonAbbreviationBefore(text string, dotIdx int) bool {
	start := dotIdx
	for start > 0 && ((text[start-1] >= 'a' && text[start-1] <= 'z') || (text[start-1] >= 'A' && text[start-1] <= 'Z')) {
		start--
	}
	word := strings.ToLower(text[start:dotIdx])
	switch word {
	case "p", "pp", "ch", "sec", "fig", "vol", "no", "al", "dr", "mr", "mrs", "ms", "prof", "vs", "etc", "e", "g", "i":
		return true
	}
	return false
}

func sentenceIndexForOffset(off int, sentences []byteRange) int {
	for i, s := range sentences {
		if off >= s.start && off <= s.end {
			return i
		}
	}
	if len(sentences) > 0 && off > sentences[len(sentences)-1].end {
		return len(sentences) - 1
	}
	return 0
}

func isSpanCited(
	startByte, endByte int,
	sentences []byteRange,
	citeGroups []citations.CiteGroup,
	explicitItems []citations.CiteItem,
) (bool, []string) {
	if len(citeGroups) == 0 {
		if len(explicitItems) > 0 {
			keys := make([]string, 0, len(explicitItems))
			seen := make(map[string]bool)
			for _, it := range explicitItems {
				if it.Key != "" && !seen[it.Key] {
					seen[it.Key] = true
					keys = append(keys, it.Key)
				}
			}
			return len(keys) > 0, keys
		}
		return false, nil
	}

	spanStartSent := sentenceIndexForOffset(startByte, sentences)
	spanEndSent := sentenceIndexForOffset(maxInt(startByte, endByte-1), sentences)

	var keys []string
	seen := make(map[string]bool)
	for _, g := range citeGroups {
		cSent := sentenceIndexForOffset(g.Start, sentences)
		if cSent >= spanStartSent-1 && cSent <= spanEndSent+1 {
			for _, it := range g.Items {
				if it.Key != "" && !seen[it.Key] {
					seen[it.Key] = true
					keys = append(keys, it.Key)
				}
			}
		}
	}
	return len(keys) > 0, keys
}
