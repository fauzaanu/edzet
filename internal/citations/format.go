package citations

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// FormatOptions configures citation and bibliography rendering.
type FormatOptions struct {
	Style  StyleID `json:"style"`
	Locale string  `json:"locale,omitempty"` // "en", "dv", or "auto" (default "auto")
}

// RenderedCite is a single formatted citation group or Chicago footnote.
type RenderedCite struct {
	Index       int      `json:"index"`
	Text        string   `json:"text"`
	HTML        string   `json:"html"`
	Dir         string   `json:"dir"`
	IsNote      bool     `json:"isNote,omitempty"`
	NoteNumber  int      `json:"noteNumber,omitempty"`
	MissingKeys []string `json:"missingKeys,omitempty"`
}

// RenderedBibEntry is a single formatted bibliography/reference list entry.
type RenderedBibEntry struct {
	ID      string `json:"id"`
	Number  int    `json:"number,omitempty"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
	Dir     string `json:"dir"`
	SortKey string `json:"sortKey"`
}

// FormatResult holds all rendered citations and the generated bibliography for a document.
type FormatResult struct {
	Style        StyleID            `json:"style"`
	Heading      string             `json:"heading"`
	Dir          string             `json:"dir"`
	Citations    []RenderedCite     `json:"citations"`
	Bibliography []RenderedBibEntry `json:"bibliography"`
	MissingKeys  []string           `json:"missingKeys,omitempty"`
}

type spanKind int

const (
	spanPlain spanKind = iota
	spanItalic
	spanLink
)

type span struct {
	kind spanKind
	text string
	href string
}

type richBuf struct {
	spans []span
}

func (b *richBuf) plain(s string) {
	if s == "" {
		return
	}
	b.spans = append(b.spans, span{kind: spanPlain, text: s})
}

func (b *richBuf) italic(s string) {
	if s == "" {
		return
	}
	b.spans = append(b.spans, span{kind: spanItalic, text: s})
}

func (b *richBuf) link(text, href string) {
	if text == "" {
		return
	}
	if href == "" {
		b.plain(text)
		return
	}
	b.spans = append(b.spans, span{kind: spanLink, text: text, href: href})
}

func (b *richBuf) appendBuf(other *richBuf) {
	b.spans = append(b.spans, other.spans...)
}

func (b *richBuf) text() string {
	var sb strings.Builder
	for _, s := range b.spans {
		sb.WriteString(s.text)
	}
	return sb.String()
}

func (b *richBuf) html() string {
	var sb strings.Builder
	for _, s := range b.spans {
		switch s.kind {
		case spanPlain:
			sb.WriteString(escapeHTML(s.text))
		case spanItalic:
			sb.WriteString("<em>")
			sb.WriteString(escapeHTML(s.text))
			sb.WriteString("</em>")
		case spanLink:
			sb.WriteString(`<a href="`)
			sb.WriteString(escapeHTML(s.href))
			sb.WriteString(`">`)
			sb.WriteString(escapeHTML(s.text))
			sb.WriteString("</a>")
		}
	}
	return sb.String()
}

func escapeHTML(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			sb.WriteString("&amp;")
		case '<':
			sb.WriteString("&lt;")
		case '>':
			sb.WriteString("&gt;")
		case '"':
			sb.WriteString("&quot;")
		default:
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

type formatContext struct {
	style      StyleID
	docLocale  string
	refMap     map[string]Reference
	citeOrder  []string
	citeNum    map[string]int
	disambig   map[string]string
	seenInNote map[string]bool
}

// FormatDocument renders all citation groups in document order and builds the bibliography.
func FormatDocument(lib Library, groups []CiteGroup, opts FormatOptions) FormatResult {
	style := NormalizeStyle(opts.Style)
	info := StyleInfo(style)
	refMap := lib.Index()

	// Collect unique cited keys in appearance order and missing keys.
	citeOrder := make([]string, 0)
	citeNum := make(map[string]int)
	missingSet := make(map[string]bool)

	for _, g := range groups {
		for _, item := range g.Items {
			if _, ok := refMap[item.Key]; ok {
				if _, seen := citeNum[item.Key]; !seen {
					citeOrder = append(citeOrder, item.Key)
					citeNum[item.Key] = len(citeOrder)
				}
			} else if item.Key != "" {
				missingSet[item.Key] = true
			}
		}
	}

	// Resolve document locale ("en" or "dv").
	docLocale := resolveDocLocale(opts.Locale, citeOrder, refMap)
	docDir := "ltr"
	if docLocale == "dv" {
		docDir = "rtl"
	}

	// Compute author-date year disambiguation suffixes ("a", "b", ...) for colliding references.
	disambig := computeYearDisambiguation(style, citeOrder, refMap)

	ctx := &formatContext{
		style:      style,
		docLocale:  docLocale,
		refMap:     refMap,
		citeOrder:  citeOrder,
		citeNum:    citeNum,
		disambig:   disambig,
		seenInNote: make(map[string]bool),
	}

	renderedCites := make([]RenderedCite, len(groups))
	for i, g := range groups {
		rc := formatGroup(ctx, i, g)
		if info.IsNote {
			rc.IsNote = true
			rc.NoteNumber = i + 1
		}
		renderedCites[i] = rc
	}

	bib := buildBibliography(ctx)

	var missingKeys []string
	if len(missingSet) > 0 {
		missingKeys = make([]string, 0, len(missingSet))
		for k := range missingSet {
			missingKeys = append(missingKeys, k)
		}
		sort.Strings(missingKeys)
	}

	return FormatResult{
		Style:        style,
		Heading:      DefaultHeading(style, docLocale),
		Dir:          docDir,
		Citations:    renderedCites,
		Bibliography: bib,
		MissingKeys:  missingKeys,
	}
}

func resolveDocLocale(optLocale string, citeOrder []string, refMap map[string]Reference) string {
	loc := strings.ToLower(strings.TrimSpace(optLocale))
	if loc == "dv" || loc == "div" || loc == "dhivehi" {
		return "dv"
	}
	if loc == "en" {
		return "en"
	}
	// "auto" or empty: check cited references; if majority are Thaana, use "dv".
	if len(citeOrder) == 0 {
		return "en"
	}
	thaanaCount := 0
	for _, k := range citeOrder {
		if IsThaanaRef(refMap[k]) {
			thaanaCount++
		}
	}
	if thaanaCount > 0 && thaanaCount*2 >= len(citeOrder) {
		return "dv"
	}
	return "en"
}

func computeYearDisambiguation(style StyleID, citeOrder []string, refMap map[string]Reference) map[string]string {
	out := make(map[string]string)
	if style != StyleAPA7 && style != StyleChicago17Author && style != StyleHarvard {
		return out
	}

	type bucketEntry struct {
		id      string
		sortKey string
	}
	buckets := make(map[string][]bucketEntry)
	for _, id := range citeOrder {
		ref := refMap[id]
		year := ref.Issued.YearString()
		if year == "" {
			continue
		}
		authorKey := disambigAuthorKey(style, ref)
		key := authorKey + "|" + year
		buckets[key] = append(buckets[key], bucketEntry{
			id:      id,
			sortKey: normalizeSortTitle(ref.Title) + "|" + id,
		})
	}
	for _, entries := range buckets {
		if len(entries) < 2 {
			continue
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].sortKey < entries[j].sortKey
		})
		for idx, e := range entries {
			if idx < 26 {
				out[e.id] = string(rune('a' + idx))
			} else {
				out[e.id] = strconv.Itoa(idx + 1)
			}
		}
	}
	return out
}

func disambigAuthorKey(style StyleID, ref Reference) string {
	switch style {
	case StyleAPA7:
		return strings.ToLower(formatInTextAuthors(ref, " & ", 3))
	case StyleChicago17Author:
		return strings.ToLower(formatInTextAuthors(ref, " and ", 4))
	case StyleHarvard:
		return strings.ToLower(formatInTextAuthors(ref, " and ", 3))
	default:
		return strings.ToLower(formatInTextAuthors(ref, " and ", 3))
	}
}

func formatGroup(ctx *formatContext, idx int, g CiteGroup) RenderedCite {
	var missing []string
	for _, item := range g.Items {
		if _, ok := ctx.refMap[item.Key]; !ok {
			missing = append(missing, item.Key)
		}
	}

	var buf richBuf
	switch ctx.style {
	case StyleAPA7:
		formatAPA7Group(ctx, g, &buf)
	case StyleMLA9:
		formatMLA9Group(ctx, g, &buf)
	case StyleChicago17Author:
		formatChicagoAuthorGroup(ctx, g, &buf)
	case StyleChicago17Notes:
		formatChicagoNotesGroup(ctx, g, &buf)
	case StyleHarvard:
		formatHarvardGroup(ctx, g, &buf)
	case StyleIEEE:
		formatIEEEGroup(ctx, g, &buf)
	case StyleVancouver:
		formatVancouverGroup(ctx, g, &buf)
	default:
		formatAPA7Group(ctx, g, &buf)
	}

	plainText := buf.text()
	innerHTML := buf.html()
	dir := "ltr"
	if ContainsThaana(plainText) {
		dir = "rtl"
	}

	isNote := StyleInfo(ctx.style).IsNote
	finalHTML := innerHTML
	if !isNote {
		// Isolate bidi direction for inline citations so Latin citations in RTL Dhivehi prose
		// never scramble parentheses, brackets, or punctuation.
		finalHTML = `<bdi dir="` + dir + `">` + innerHTML + `</bdi>`
	}

	return RenderedCite{
		Index:       idx,
		Text:        plainText,
		HTML:        finalHTML,
		Dir:         dir,
		MissingKeys: missing,
	}
}

func buildBibliography(ctx *formatContext) []RenderedBibEntry {
	info := StyleInfo(ctx.style)
	entries := make([]RenderedBibEntry, 0, len(ctx.citeOrder))

	for _, id := range ctx.citeOrder {
		ref := ctx.refMap[id]
		num := ctx.citeNum[id]
		var buf richBuf
		switch ctx.style {
		case StyleAPA7:
			formatAPA7Bib(ctx, ref, &buf)
		case StyleMLA9:
			formatMLA9Bib(ctx, ref, &buf)
		case StyleChicago17Author:
			formatChicagoAuthorBib(ctx, ref, &buf)
		case StyleChicago17Notes:
			formatChicagoNotesBib(ctx, ref, &buf)
		case StyleHarvard:
			formatHarvardBib(ctx, ref, &buf)
		case StyleIEEE:
			formatIEEEBib(ctx, ref, num, &buf)
		case StyleVancouver:
			formatVancouverBib(ctx, ref, num, &buf)
		default:
			formatAPA7Bib(ctx, ref, &buf)
		}

		sk := bibSortKey(ref, ctx.disambig[id])
		entryNum := 0
		if info.IsNumeric {
			entryNum = num
		}
		entries = append(entries, RenderedBibEntry{
			ID:      id,
			Number:  entryNum,
			Text:    buf.text(),
			HTML:    buf.html(),
			Dir:     RefDir(ref),
			SortKey: sk,
		})
	}

	if !info.IsNumeric {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].SortKey < entries[j].SortKey
		})
	}
	return entries
}

// RenderBibliographyHTML wraps a FormatResult's bibliography into a semantic HTML section
// with hanging-indent styling classes and RTL/LTR direction attributes.
func RenderBibliographyHTML(res FormatResult) string {
	if len(res.Bibliography) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(`<section class="ez-bibliography" dir="`)
	sb.WriteString(escapeHTML(res.Dir))
	sb.WriteString(`"><h2>`)
	sb.WriteString(escapeHTML(res.Heading))
	sb.WriteString(`</h2><div class="ez-bib-list ez-bib-hanging">`)
	for _, entry := range res.Bibliography {
		sb.WriteString(`<p class="ez-bib-entry" data-cite-id="`)
		sb.WriteString(escapeHTML(entry.ID))
		sb.WriteString(`" dir="`)
		sb.WriteString(escapeHTML(entry.Dir))
		sb.WriteString(`">`)
		sb.WriteString(entry.HTML)
		sb.WriteString(`</p>`)
	}
	sb.WriteString(`</div></section>`)
	return sb.String()
}

// --- Shared formatting utilities ---

func displayFamily(n Name) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if n.NonDroppingParticle != "" && n.Family != "" {
		return strings.TrimSpace(n.NonDroppingParticle) + " " + strings.TrimSpace(n.Family)
	}
	if n.Family != "" {
		return strings.TrimSpace(n.Family)
	}
	return strings.TrimSpace(n.Given)
}

func displayFullName(n Name) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	fam := displayFamily(n)
	if n.Given == "" {
		return fam
	}
	if fam == "" {
		return strings.TrimSpace(n.Given)
	}
	res := strings.TrimSpace(n.Given) + " " + fam
	if n.Suffix != "" {
		res += ", " + strings.TrimSpace(n.Suffix)
	}
	return res
}

func displayInvertedName(n Name) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if ContainsThaana(n.Family) || ContainsThaana(n.Given) {
		return displayFullName(n)
	}
	fam := displayFamily(n)
	if n.Given == "" {
		return fam
	}
	if fam == "" {
		return strings.TrimSpace(n.Given)
	}
	res := fam + ", " + strings.TrimSpace(n.Given)
	if n.Suffix != "" {
		res += ", " + strings.TrimSpace(n.Suffix)
	}
	return res
}

func formatInitials(given string, dotted bool, spaced bool) string {
	given = strings.TrimSpace(given)
	if given == "" {
		return ""
	}
	if ContainsThaana(given) {
		return given
	}
	parts := strings.Fields(given)
	initials := make([]string, 0, len(parts))
	for _, part := range parts {
		// Handle hyphenated given names like "Jean-Luc" -> "J.-L." or "JL"
		sub := strings.Split(part, "-")
		subOut := make([]string, 0, len(sub))
		for _, s := range sub {
			s = strings.Trim(s, ".")
			if s == "" {
				continue
			}
			runes := []rune(s)
			init := strings.ToUpper(string(runes[0]))
			if dotted {
				init += "."
			}
			subOut = append(subOut, init)
		}
		if len(subOut) > 0 {
			if dotted {
				initials = append(initials, strings.Join(subOut, "-"))
			} else {
				initials = append(initials, strings.Join(subOut, ""))
			}
		}
	}
	if spaced {
		return strings.Join(initials, " ")
	}
	return strings.Join(initials, "")
}

func primaryAuthors(ref Reference) []Name {
	if len(ref.Author) > 0 {
		return ref.Author
	}
	if len(ref.Editor) > 0 {
		return ref.Editor
	}
	return nil
}

// formatInTextAuthors formats author surnames for in-text citations.
// etAlThreshold is the author count at which "et al." kicks in (3 for APA/MLA/Harvard, 4 for Chicago).
func formatInTextAuthors(ref Reference, twoConnector string, etAlThreshold int) string {
	authors := primaryAuthors(ref)
	if len(authors) == 0 {
		return shortTitleText(ref)
	}
	thaana := IsThaanaRef(ref)
	if thaana {
		if len(authors) == 1 {
			return displayFamily(authors[0])
		}
		if len(authors) == 2 {
			return displayFamily(authors[0]) + " އަދި " + displayFamily(authors[1])
		}
		if len(authors) >= etAlThreshold {
			return displayFamily(authors[0]) + " އަދި އެހެން ބޭފުޅުން"
		}
		// 3 authors when threshold is 4
		parts := make([]string, len(authors))
		for i, a := range authors {
			parts[i] = displayFamily(a)
		}
		return strings.Join(parts[:len(parts)-1], "، ") + " އަދި " + parts[len(parts)-1]
	}

	if len(authors) == 1 {
		return displayFamily(authors[0])
	}
	if len(authors) == 2 {
		return displayFamily(authors[0]) + twoConnector + displayFamily(authors[1])
	}
	if len(authors) >= etAlThreshold {
		return displayFamily(authors[0]) + " et al."
	}
	// 3 authors (Chicago 17th)
	return displayFamily(authors[0]) + ", " + displayFamily(authors[1]) + "," + twoConnector + displayFamily(authors[2])
}

func shortTitleText(ref Reference) string {
	if ref.ShortTitle != "" {
		return strings.TrimSpace(ref.ShortTitle)
	}
	t := strings.TrimSpace(ref.Title)
	if idx := strings.Index(t, ":"); idx > 0 {
		t = strings.TrimSpace(t[:idx])
	}
	words := strings.Fields(t)
	if len(words) > 4 {
		return strings.Join(words[:4], " ")
	}
	return t
}

func yearWithDisambig(ctx *formatContext, ref Reference, allowND bool) string {
	y := ref.Issued.YearString()
	if y == "" {
		if !allowND {
			return ""
		}
		if IsThaanaRef(ref) {
			return "ތާރީޚެއް ނެތް"
		}
		return "n.d."
	}
	return y + ctx.disambig[ref.ID]
}

// SentenceCase converts an English title to APA/Vancouver sentence case while
// preserving acronyms, camelCase/internal-capital words, Thaana text, and the
// first word after a colon, question mark, or exclamation mark.
func SentenceCase(title string) string {
	title = strings.TrimSpace(title)
	if title == "" || ContainsThaana(title) {
		return title
	}
	words := strings.Fields(title)
	if len(words) == 0 {
		return ""
	}
	capNext := true
	for i, w := range words {
		words[i] = sentenceCaseWord(w, capNext)
		// Capitalize word after subtitle delimiter (: ? ! —).
		trimmed := strings.TrimRight(w, `"'”’)]`)
		capNext = strings.HasSuffix(trimmed, ":") ||
			strings.HasSuffix(trimmed, "?") ||
			strings.HasSuffix(trimmed, "!") ||
			strings.HasSuffix(trimmed, "—")
	}
	return strings.Join(words, " ")
}

func sentenceCaseWord(w string, capitalizeFirst bool) string {
	// Handle hyphenated subwords.
	if strings.Contains(w, "-") && !strings.HasPrefix(w, "-") && !strings.HasSuffix(w, "-") {
		parts := strings.Split(w, "-")
		for i, p := range parts {
			parts[i] = sentenceCaseAtom(p, capitalizeFirst && i == 0)
		}
		return strings.Join(parts, "-")
	}
	return sentenceCaseAtom(w, capitalizeFirst)
}

func sentenceCaseAtom(w string, capitalizeFirst bool) string {
	runes := []rune(w)
	// Find first and last letter indices.
	firstLetter := -1
	upperCount := 0
	letterCount := 0
	hasInternalUpper := false
	for idx, r := range runes {
		if unicode.IsLetter(r) {
			if firstLetter < 0 {
				firstLetter = idx
			} else if unicode.IsUpper(r) {
				hasInternalUpper = true
			}
			letterCount++
			if unicode.IsUpper(r) {
				upperCount++
			}
		}
	}
	if firstLetter < 0 {
		return w
	}
	// Preserve all-caps acronyms (e.g., AI, DNA, UNESCO, COVID, US) and single-letter "I".
	if (letterCount >= 2 && upperCount == letterCount) || (letterCount == 1 && runes[firstLetter] == 'I') {
		return w
	}
	// Preserve mixed-case words with internal capitals (e.g., iOS, LaTeX, JavaScript, McDonald).
	if hasInternalUpper {
		if capitalizeFirst && unicode.IsLower(runes[firstLetter]) {
			runes[firstLetter] = unicode.ToUpper(runes[firstLetter])
			return string(runes)
		}
		return w
	}
	if capitalizeFirst {
		out := make([]rune, len(runes))
		for idx, r := range runes {
			if idx == firstLetter {
				out[idx] = unicode.ToUpper(r)
			} else {
				out[idx] = unicode.ToLower(r)
			}
		}
		return string(out)
	}
	return strings.ToLower(w)
}

// FormatDOI normalizes a DOI string into a canonical https://doi.org/... URL.
func FormatDOI(doi string) string {
	clean := CleanDOI(doi)
	if clean == "" {
		return ""
	}
	return "https://doi.org/" + clean
}

// CleanDOI strips optional URL or "doi:" prefixes from a DOI string.
func CleanDOI(doi string) string {
	s := strings.TrimSpace(doi)
	lower := strings.ToLower(s)
	for _, p := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/", "doi:"} {
		if strings.HasPrefix(lower, p) {
			s = strings.TrimSpace(s[len(p):])
			break
		}
	}
	return s
}

func formatPages(page string, enDash bool) string {
	s := strings.TrimSpace(page)
	if s == "" {
		return ""
	}
	// Normalize double hyphen "--" to single first.
	s = strings.ReplaceAll(s, "--", "-")
	if enDash {
		return strings.ReplaceAll(s, "-", "–")
	}
	return strings.ReplaceAll(s, "–", "-")
}

func formatLocator(label, locator string, style StyleID) string {
	loc := strings.TrimSpace(locator)
	if loc == "" {
		return ""
	}
	enDash := style != StyleVancouver
	loc = formatPages(loc, enDash)
	lbl := strings.TrimSpace(label)

	switch style {
	case StyleMLA9, StyleChicago17Author, StyleChicago17Notes:
		if lbl == "" || lbl == "p." || lbl == "pp." {
			return loc
		}
		return lbl + " " + loc
	case StyleVancouver:
		if lbl == "" || lbl == "p." || lbl == "pp." {
			return "p. " + loc
		}
		return lbl + " " + loc
	default: // APA7, Harvard, IEEE
		if lbl == "" {
			if strings.ContainsAny(loc, "-–,") {
				lbl = "pp."
			} else {
				lbl = "p."
			}
		}
		return lbl + " " + loc
	}
}

func missingPlaceholder(key string) string {
	return "[?" + key + "]"
}

func normalizeSortTitle(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	for _, art := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(t, art) {
			t = strings.TrimSpace(t[len(art):])
			break
		}
	}
	return t
}

func bibSortKey(ref Reference, disambig string) string {
	authors := primaryAuthors(ref)
	authorKey := ""
	if len(authors) > 0 {
		parts := make([]string, 0, len(authors))
		for _, a := range authors {
			parts = append(parts, strings.ToLower(displayFamily(a)+" "+a.Given))
		}
		authorKey = strings.Join(parts, "; ")
	} else {
		authorKey = normalizeSortTitle(ref.Title)
	}
	year := ref.Issued.YearString()
	if year == "" {
		year = "9999"
	}
	return authorKey + "|" + year + disambig + "|" + normalizeSortTitle(ref.Title) + "|" + ref.ID
}

var monthNames = []string{
	"", "January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func formatLongDate(d *Date) string {
	if d == nil {
		return ""
	}
	y := d.Year()
	m := d.Month()
	day := d.Day()
	if y > 0 && m > 0 && day > 0 {
		return strconv.Itoa(day) + " " + monthNames[m] + " " + strconv.Itoa(y)
	}
	if y > 0 && m > 0 {
		return monthNames[m] + " " + strconv.Itoa(y)
	}
	if y > 0 {
		return strconv.Itoa(y)
	}
	return strings.TrimSpace(d.Raw)
}

func ensureTrailingPeriod(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") {
		return s
	}
	return s + "."
}

func commaForRef(ref Reference) string {
	if IsThaanaRef(ref) {
		return "، "
	}
	return ", "
}

func appendPrefix(s, prefix string) string {
	if prefix == "" {
		return s
	}
	return prefix + " " + s
}
