package academic

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"edzet/internal/citations"
)

// Severity classifies an audit finding.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Standard finding codes emitted by AuditCitations.
const (
	CodeOrphanCitation      = "orphan_citation"
	CodeUncitedReference    = "uncited_reference"
	CodeDuplicateReference  = "duplicate_reference"
	CodeMissingField        = "missing_field"
	CodeMalformedDOI        = "malformed_doi"
	CodeMissingQuoteLocator = "missing_quote_locator"
	CodeQuoteMismatch       = "quote_mismatch"
	CodeUnverifiedSource    = "unverified_source"
	CodeUncitedClaim        = "uncited_claim"
)

// BlockInput represents one document paragraph, blockquote, heading, or code block
// supplied to the audit, overlap, and phrase extraction engines.
type BlockInput struct {
	Ref            string               `json:"ref"`
	Line           int                  `json:"line"`
	Text           string               `json:"text"`
	Citations      []citations.CiteItem `json:"citations,omitempty"`
	CitationLines  []int                `json:"-"` // Source lines parallel to Citations for wrapped paragraphs.
	IsQuote        bool                 `json:"isQuote,omitempty"`
	IsHeading      bool                 `json:"isHeading,omitempty"`
	IsCode         bool                 `json:"isCode,omitempty"`
	IsBibliography bool                 `json:"isBibliography,omitempty"`
}

// Finding describes a single citation or academic integrity issue.
type Finding struct {
	Severity     Severity `json:"severity"`
	Code         string   `json:"code"`
	BlockRef     string   `json:"blockRef,omitempty"`
	Line         int      `json:"line,omitempty"`
	CiteKey      string   `json:"citeKey,omitempty"`
	Excerpt      string   `json:"excerpt,omitempty"`
	Field        string   `json:"field,omitempty"`
	Message      string   `json:"message"`
	SuggestedFix string   `json:"suggestedFix,omitempty"`
	Advisory     bool     `json:"advisory,omitempty"`
}

// AuditSummary provides aggregate counts across an AuditReport.
type AuditSummary struct {
	Errors         int            `json:"errors"`
	Warnings       int            `json:"warnings"`
	Info           int            `json:"info"`
	TotalCitations int            `json:"totalCitations"`
	UniqueCited    int            `json:"uniqueCited"`
	LibrarySize    int            `json:"librarySize"`
	ByCode         map[string]int `json:"byCode"`
}

// AuditReport is the structured result returned by AuditCitations.
type AuditReport struct {
	Style    citations.StyleID `json:"style"`
	Findings []Finding         `json:"findings"`
	Summary  AuditSummary      `json:"summary"`
}

var (
	doiPattern           = regexp.MustCompile(`^10\.\d{4,9}/\S+$`)
	empiricalStatPattern = regexp.MustCompile(`(?i)(\b\d+(?:\.\d+)?\s*(?:%|percent|percentage|fold|times|x\b)|(?:\$|€|£|¥|MVR\s*)\d[\d,]*(?:\.\d+)?|\bn\s*=\s*\d+|\bp\s*[<≤=]\s*0?\.\d+|\b\d+(?:\.\d+)?\s*(?:million|billion|thousand)\b)`)
	reportingVerbPattern = regexp.MustCompile(`(?i)\b(found|showed|shown|demonstrated|reported|indicated|revealed|caused|increased|decreased|reduced|declined|rose|grew|led\s+to|correlates?|associated\s+with|according\s+to|studies|research|survey|evidence|data\s+show|analysis\s+shows?|estimated)\b`)
)

// AuditCitations runs a comprehensive offline Citation & Quote Integrity Audit
// against document blocks, the reference library, active style, and optional
// linked source excerpts (from Browser Trails or imported PDFs).
func AuditCitations(
	blocks []BlockInput,
	lib citations.Library,
	style citations.StyleID,
	sourceExcerpts map[string]string,
) AuditReport {
	normStyle := citations.NormalizeStyle(style)
	refMap := lib.Index()

	// Merge caller-supplied sourceExcerpts with ref.Edzet.QuoteExcerpt.
	excerpts := make(map[string]string, len(sourceExcerpts)+len(lib.Items))
	for _, ref := range lib.Items {
		if ref.Edzet != nil && strings.TrimSpace(ref.Edzet.QuoteExcerpt) != "" {
			excerpts[ref.ID] = ref.Edzet.QuoteExcerpt
		}
	}
	for k, v := range sourceExcerpts {
		if strings.TrimSpace(v) != "" {
			excerpts[k] = v
		}
	}

	var findings []Finding
	firstLine := make(map[string]int)
	totalCitations := 0

	requiresQuoteLocator := normStyle == citations.StyleAPA7 ||
		normStyle == citations.StyleMLA9 ||
		normStyle == citations.StyleChicago17Author ||
		normStyle == citations.StyleChicago17Notes ||
		normStyle == citations.StyleHarvard

	// 1. Per-block checks: orphan citations, missing quote locators, quote mismatch, uncited empirical claims.
	for _, b := range blocks {
		if b.IsCode || b.IsBibliography {
			continue
		}
		items := blockCiteItems(b)
		totalCitations += len(items)

		for i, item := range items {
			line := b.Line
			if i < len(b.CitationLines) {
				line = b.CitationLines[i]
			}
			if _, ok := refMap[item.Key]; !ok {
				findings = append(findings, Finding{
					Severity:     SeverityError,
					Code:         CodeOrphanCitation,
					BlockRef:     b.Ref,
					Line:         line,
					Excerpt:      auditExcerpt(b.Text),
					CiteKey:      item.Key,
					Message:      fmt.Sprintf("Citation [@%s] does not match any reference in the library.", item.Key),
					SuggestedFix: fmt.Sprintf("Add reference %q to the citation library or fix the citekey.", item.Key),
				})
			} else if _, seen := firstLine[item.Key]; !seen {
				firstLine[item.Key] = line
			}
		}

		// Extract direct quotes (>= 5 words) in this block.
		quotes := extractDirectQuotes(b.Text, b.IsQuote, 5)
		if len(quotes) > 0 && len(items) > 0 {
			// Check missing_quote_locator for styles requiring locators on direct quotes.
			if requiresQuoteLocator {
				hasLocator := false
				for _, item := range items {
					if strings.TrimSpace(item.Locator) != "" {
						hasLocator = true
						break
					}
				}
				if !hasLocator {
					primaryKey := items[0].Key
					findings = append(findings, Finding{
						Severity:     SeverityWarning,
						Code:         CodeMissingQuoteLocator,
						Excerpt:      auditExcerpt(quotes[0].text),
						BlockRef:     b.Ref,
						Line:         b.Line,
						CiteKey:      primaryKey,
						Message:      fmt.Sprintf("Direct quote cites [@%s] without a page or paragraph locator (required by %s).", primaryKey, citations.StyleInfo(normStyle).ShortLabel),
						SuggestedFix: fmt.Sprintf("Add a locator such as [@%s, p. 12] or [@%s, para. 3].", primaryKey, primaryKey),
					})
				}
			}

			// Check quote_mismatch against linked source excerpts.
			for _, q := range quotes {
				qTokens := tokenizeWords(q.text)
				if len(qTokens) < 5 {
					continue
				}
				for _, item := range items {
					srcText, ok := excerpts[item.Key]
					if !ok || strings.TrimSpace(srcText) == "" {
						continue
					}
					sim := bestWindowTokenSimilarity(qTokens, tokenizeWords(srcText))
					if sim >= 0.55 && sim < 0.95 {
						findings = append(findings, Finding{
							Severity:     SeverityWarning,
							Code:         CodeQuoteMismatch,
							Excerpt:      auditExcerpt(q.text),
							BlockRef:     b.Ref,
							Line:         b.Line,
							CiteKey:      item.Key,
							Message:      fmt.Sprintf("Direct quote citing [@%s] only partially matches the linked source excerpt (%.0f%% token match); possible misquoted wording.", item.Key, sim*100),
							SuggestedFix: "Verify exact quotation wording against the linked source or convert to a paraphrase.",
						})
					}
				}
			}
		}

		// Advisory check: uncited empirical claim in non-heading, non-quote prose paragraphs.
		if !b.IsHeading && !b.IsQuote && len(items) == 0 && !isMarkdownHeadingLine(b.Text) {
			if looksLikeUncitedEmpiricalClaim(b.Text) {
				findings = append(findings, Finding{
					Severity:     SeverityInfo,
					Code:         CodeUncitedClaim,
					Excerpt:      auditExcerpt(b.Text),
					BlockRef:     b.Ref,
					Line:         b.Line,
					Message:      "Advisory: paragraph reports empirical statistics or quantitative findings without any citation.",
					SuggestedFix: "Add a supporting [@citekey] if citing external data, or ignore if reporting original results.",
					Advisory:     true,
				})
			}
		}
	}

	// 2. Library-level checks: uncited references, duplicates, missing fields, malformed DOIs, unverified URLs.
	seenDOI := make(map[string]string)
	seenURL := make(map[string]string)
	seenMeta := make(map[string]string)

	for _, ref := range lib.Items {
		start := len(findings)
		line, cited := firstLine[ref.ID]
		if !cited {
			findings = append(findings, Finding{
				Severity:     SeverityWarning,
				Code:         CodeUncitedReference,
				CiteKey:      ref.ID,
				Message:      fmt.Sprintf("Reference %q is in the library but never cited in the document.", ref.ID),
				SuggestedFix: "Cite this reference in the text or remove it if unused.",
			})
		}

		// Duplicate detection by normalized DOI, URL, or author+year+title.
		if cleanDOI := strings.ToLower(citations.CleanDOI(ref.DOI)); cleanDOI != "" {
			if prev, dup := seenDOI[cleanDOI]; dup {
				findings = append(findings, Finding{
					Severity:     SeverityWarning,
					Code:         CodeDuplicateReference,
					CiteKey:      ref.ID,
					Message:      fmt.Sprintf("Reference %q duplicates %q (matching DOI %s).", ref.ID, prev, cleanDOI),
					SuggestedFix: fmt.Sprintf("Merge %q and %q into a single library entry.", prev, ref.ID),
				})
			} else {
				seenDOI[cleanDOI] = ref.ID
			}
		}
		if normURL := normalizeURLForDedup(ref.URL); normURL != "" {
			if prev, dup := seenURL[normURL]; dup {
				findings = append(findings, Finding{
					Severity:     SeverityWarning,
					Code:         CodeDuplicateReference,
					CiteKey:      ref.ID,
					Message:      fmt.Sprintf("Reference %q duplicates %q (matching URL).", ref.ID, prev),
					SuggestedFix: fmt.Sprintf("Merge %q and %q into a single library entry.", prev, ref.ID),
				})
			} else {
				seenURL[normURL] = ref.ID
			}
		}
		if metaKey := referenceMetaFingerprint(ref); metaKey != "" {
			if prev, dup := seenMeta[metaKey]; dup {
				// Avoid emitting a second duplicate_reference if DOI/URL already caught the exact same pair.
				if !hasDuplicateFinding(findings, ref.ID, prev) {
					findings = append(findings, Finding{
						Severity:     SeverityWarning,
						Code:         CodeDuplicateReference,
						CiteKey:      ref.ID,
						Message:      fmt.Sprintf("Reference %q appears to duplicate %q (matching author, year, and title).", ref.ID, prev),
						SuggestedFix: fmt.Sprintf("Merge %q and %q into a single library entry.", prev, ref.ID),
					})
				}
			} else {
				seenMeta[metaKey] = ref.ID
			}
		}

		// Malformed DOI check.
		if strings.TrimSpace(ref.DOI) != "" {
			clean := citations.CleanDOI(ref.DOI)
			if !doiPattern.MatchString(clean) {
				findings = append(findings, Finding{
					Severity:     SeverityWarning,
					Code:         CodeMalformedDOI,
					CiteKey:      ref.ID,
					Message:      fmt.Sprintf("Reference %q has a malformed DOI %q (expected format 10.XXXX/...).", ref.ID, ref.DOI),
					SuggestedFix: "Correct the DOI to match ^10.\\d{4,9}/\\S+$ or move non-DOI links to the URL field.",
				})
			}
		}

		// Style-aware missing required metadata fields.
		missing := missingRequiredFields(ref, normStyle)
		for _, field := range missing {
			label := field
			switch field {
			case "issued":
				label = "issued (year)"
			case "URL":
				label = "URL or DOI"
			}
			findings = append(findings, Finding{
				Severity:     SeverityWarning,
				Code:         CodeMissingField,
				Field:        field,
				CiteKey:      ref.ID,
				Message:      fmt.Sprintf("Reference %q is missing required %s field: %s.", ref.ID, citations.StyleInfo(normStyle).ShortLabel, label),
				SuggestedFix: fmt.Sprintf("Populate the %s field for %q.", label, ref.ID),
			})
		}

		// Unverified URL provenance check.
		if (strings.TrimSpace(ref.URL) != "" || ref.Type == citations.TypeWebpage) && !hasVerificationProvenance(ref) {
			findings = append(findings, Finding{
				Severity:     SeverityInfo,
				Code:         CodeUnverifiedSource,
				CiteKey:      ref.ID,
				Message:      fmt.Sprintf("Web/URL reference %q has no Browser Trail or verification provenance.", ref.ID),
				SuggestedFix: "Open and verify this source in Edzet Browser to attach Trail provenance.",
			})
		}
		if len(findings) > start {
			title := ref.Title
			if strings.TrimSpace(title) == "" && len(ref.Author) > 0 {
				author := ref.Author[0]
				title = strings.TrimSpace(author.Literal + " " + author.Given + " " + author.Family)
			}
			if strings.TrimSpace(title) == "" {
				title = ref.ID
			}
			excerpt := auditExcerpt(title)
			for i := start; i < len(findings); i++ {
				findings[i].Line = line
				findings[i].Excerpt = excerpt
			}
		}
	}

	// Build summary.
	summary := AuditSummary{
		TotalCitations: totalCitations,
		UniqueCited:    len(firstLine),
		LibrarySize:    len(lib.Items),
		ByCode:         make(map[string]int),
	}
	for _, f := range findings {
		summary.ByCode[f.Code]++
		switch f.Severity {
		case SeverityError:
			summary.Errors++
		case SeverityWarning:
			summary.Warnings++
		case SeverityInfo:
			summary.Info++
		}
	}

	return AuditReport{
		Style:    normStyle,
		Findings: findings,
		Summary:  summary,
	}
}

func auditExcerpt(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > 120 {
		return string(runes[:119]) + "…"
	}
	return string(runes)
}

func blockCiteItems(b BlockInput) []citations.CiteItem {
	if len(b.Citations) > 0 {
		return b.Citations
	}
	groups := citations.ParseCitations(b.Text)
	if len(groups) == 0 {
		return nil
	}
	var items []citations.CiteItem
	for _, g := range groups {
		items = append(items, g.Items...)
	}
	return items
}

func missingRequiredFields(ref citations.Reference, style citations.StyleID) []string {
	var missing []string
	if strings.TrimSpace(ref.Title) == "" {
		missing = append(missing, "title")
	}
	if len(ref.Author) == 0 && len(ref.Editor) == 0 {
		missing = append(missing, "author")
	}
	if ref.Issued.Year() == 0 && strings.TrimSpace(issuedRaw(ref.Issued)) == "" && ref.Type != citations.TypeWebpage {
		missing = append(missing, "issued")
	}
	switch ref.Type {
	case citations.TypeArticleJournal, citations.TypeArticleNewspaper:
		if strings.TrimSpace(ref.ContainerTitle) == "" {
			missing = append(missing, "container-title")
		}
	case citations.TypeChapter, citations.TypePaperConference:
		if strings.TrimSpace(ref.ContainerTitle) == "" {
			missing = append(missing, "container-title")
		}
	case citations.TypeWebpage:
		if strings.TrimSpace(ref.URL) == "" && strings.TrimSpace(ref.DOI) == "" {
			missing = append(missing, "URL")
		}
	case citations.TypeBook:
		if strings.TrimSpace(ref.Publisher) == "" {
			missing = append(missing, "publisher")
		}
		if (style == citations.StyleChicago17Author || style == citations.StyleChicago17Notes || style == citations.StyleHarvard) &&
			strings.TrimSpace(ref.PublisherPlace) == "" {
			missing = append(missing, "publisher-place")
		}
	}
	sort.Strings(missing)
	return missing
}

func issuedRaw(d *citations.Date) string {
	if d == nil {
		return ""
	}
	return d.Raw
}

func hasVerificationProvenance(ref citations.Reference) bool {
	if ref.Edzet == nil {
		return false
	}
	return strings.TrimSpace(ref.Edzet.TrailDocID) != "" ||
		strings.TrimSpace(ref.Edzet.VerifiedAt) != "" ||
		strings.TrimSpace(ref.Edzet.AssetPath) != ""
}

func normalizeURLForDedup(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "www.")
	s = strings.TrimRight(s, "/")
	return s
}

func referenceMetaFingerprint(ref citations.Reference) string {
	title := strings.Join(tokenizeWords(ref.Title), " ")
	if title == "" {
		return ""
	}
	year := ref.Issued.YearString()
	author := ""
	if len(ref.Author) > 0 {
		a := ref.Author[0]
		if a.Family != "" {
			author = strings.ToLower(strings.TrimSpace(a.Family))
		} else if a.Literal != "" {
			author = strings.ToLower(strings.TrimSpace(a.Literal))
		}
	}
	if author == "" && year == "" {
		return ""
	}
	return author + "|" + year + "|" + title
}

func hasDuplicateFinding(findings []Finding, curID, prevID string) bool {
	for _, f := range findings {
		if f.Code == CodeDuplicateReference && f.CiteKey == curID && strings.Contains(f.Message, prevID) {
			return true
		}
	}
	return false
}

type quoteSpan struct {
	start int
	end   int
	text  string
}

// extractDirectQuotes finds straight ("..."), curly (“...”), guillemet («...») quoted
// substrings or full blockquotes containing at least minWords words.
func extractDirectQuotes(text string, isBlockquote bool, minWords int) []quoteSpan {
	if isBlockquote {
		cleaned := stripCitationsFromText(text)
		if len(tokenizeWords(cleaned)) >= minWords {
			return []quoteSpan{{start: 0, end: len(text), text: cleaned}}
		}
		return nil
	}
	spans := findQuotedSpans(text)
	var out []quoteSpan
	for _, sp := range spans {
		if len(tokenizeWords(sp.text)) >= minWords {
			out = append(out, sp)
		}
	}
	return out
}

func findQuotedSpans(text string) []quoteSpan {
	var spans []quoteSpan
	runes := []rune(text)
	// Map rune indices to byte offsets.
	byteOff := make([]int, len(runes)+1)
	bIdx := 0
	for i, r := range runes {
		byteOff[i] = bIdx
		bIdx += len(string(r))
	}
	byteOff[len(runes)] = bIdx

	i := 0
	for i < len(runes) {
		open := runes[i]
		var closeRune rune
		switch open {
		case '"':
			closeRune = '"'
		case '“':
			closeRune = '”'
		case '«':
			closeRune = '»'
		default:
			i++
			continue
		}
		j := i + 1
		for j < len(runes) && runes[j] != closeRune {
			j++
		}
		if j < len(runes) {
			startByte := byteOff[i]
			endByte := byteOff[j+1]
			inner := text[byteOff[i+1]:byteOff[j]]
			spans = append(spans, quoteSpan{start: startByte, end: endByte, text: inner})
			i = j + 1
			continue
		}
		i++
	}
	return spans
}

// bestWindowTokenSimilarity computes the best normalized token similarity (0..1)
// of quoteTokens against any contiguous window of srcTokens using Sørensen-Dice /
// order-aware LCS ratio so a single altered word inside a 10-word quote yields ~0.85-0.90.
func bestWindowTokenSimilarity(quoteTokens, srcTokens []string) float64 {
	if len(quoteTokens) == 0 || len(srcTokens) == 0 {
		return 0
	}
	qLen := len(quoteTokens)
	if len(srcTokens) <= qLen+2 {
		return tokenOrderSimilarity(quoteTokens, srcTokens)
	}
	best := 0.0
	// Slide window of size qLen (and qLen±1) across srcTokens.
	for winSize := maxInt(1, qLen-1); winSize <= qLen+1; winSize++ {
		if winSize > len(srcTokens) {
			continue
		}
		for start := 0; start+winSize <= len(srcTokens); start++ {
			sim := tokenOrderSimilarity(quoteTokens, srcTokens[start:start+winSize])
			if sim > best {
				best = sim
				if best >= 0.999 {
					return 1.0
				}
			}
		}
	}
	return best
}

// tokenOrderSimilarity returns 2*LCS(a,b) / (len(a)+len(b)) in [0, 1].
func tokenOrderSimilarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				curr[j] = prev[j-1] + 1
			} else if prev[j] >= curr[j-1] {
				curr[j] = prev[j]
			} else {
				curr[j] = curr[j-1]
			}
		}
		prev, curr = curr, prev
		for j := range curr {
			curr[j] = 0
		}
	}
	lcs := prev[len(b)]
	return float64(2*lcs) / float64(len(a)+len(b))
}

func looksLikeUncitedEmpiricalClaim(text string) bool {
	if len(tokenizeWords(text)) < 8 {
		return false
	}
	return empiricalStatPattern.MatchString(text) && reportingVerbPattern.MatchString(text)
}

func isMarkdownHeadingLine(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "#")
}

func stripCitationsFromText(text string) string {
	groups := citations.ParseCitations(text)
	if len(groups) == 0 {
		return text
	}
	var sb strings.Builder
	last := 0
	for _, g := range groups {
		if g.Start > last {
			sb.WriteString(text[last:g.Start])
		}
		last = g.End
	}
	if last < len(text) {
		sb.WriteString(text[last:])
	}
	return sb.String()
}

func tokenizeWords(text string) []string {
	toks := tokenizeWithOffsets(text)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.norm
	}
	return out
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || (r >= 0x0780 && r <= 0x07BF)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
