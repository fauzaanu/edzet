package citations

import (
	"strconv"
	"strings"
	"unicode"
)

var bibMonthMap = map[string]int{
	"jan": 1, "january": 1, "1": 1, "01": 1,
	"feb": 2, "february": 2, "2": 2, "02": 2,
	"mar": 3, "march": 3, "3": 3, "03": 3,
	"apr": 4, "april": 4, "4": 4, "04": 4,
	"may": 5, "5": 5, "05": 5,
	"jun": 6, "june": 6, "6": 6, "06": 6,
	"jul": 7, "july": 7, "7": 7, "07": 7,
	"aug": 8, "august": 8, "8": 8, "08": 8,
	"sep": 9, "sept": 9, "september": 9, "9": 9, "09": 9,
	"oct": 10, "october": 10, "10": 10,
	"nov": 11, "november": 11, "11": 11,
	"dec": 12, "december": 12, "12": 12,
}

var bibTypeToCSL = map[string]string{
	"article":       TypeArticleJournal,
	"book":          TypeBook,
	"booklet":       TypeBook,
	"incollection":  TypeChapter,
	"inbook":        TypeChapter,
	"inproceedings": TypePaperConference,
	"conference":    TypePaperConference,
	"proceedings":   TypePaperConference,
	"phdthesis":     TypeThesis,
	"mastersthesis": TypeThesis,
	"thesis":        TypeThesis,
	"techreport":    TypeReport,
	"report":        TypeReport,
	"online":        TypeWebpage,
	"electronic":    TypeWebpage,
	"www":           TypeWebpage,
	"webpage":       TypeWebpage,
	"dataset":       TypeDataset,
	"misc":          TypeMisc,
	"unpublished":   TypeMisc,
}

var cslTypeToBib = map[string]string{
	TypeArticleJournal:   "article",
	TypeArticleNewspaper: "article",
	TypeBook:             "book",
	TypeChapter:          "incollection",
	TypePaperConference:  "inproceedings",
	TypeThesis:           "phdthesis",
	TypeReport:           "techreport",
	TypeWebpage:          "online",
	TypeDataset:          "misc",
	TypeMisc:             "misc",
}

// ParseBibTeX parses one or more BibTeX entries into CSL-JSON References.
func ParseBibTeX(input string) []Reference {
	var refs []Reference
	macros := make(map[string]string)
	existing := make(map[string]bool)

	p := &bibParser{s: input}
	for p.pos < len(p.s) {
		p.skipToAt()
		if p.pos >= len(p.s) {
			break
		}
		p.pos++ // skip '@'
		entryType := strings.ToLower(p.readIdent())
		p.skipWS()
		if entryType == "" || p.pos >= len(p.s) {
			continue
		}
		open := p.s[p.pos]
		var closeCh byte
		if open == '{' {
			closeCh = '}'
		} else if open == '(' {
			closeCh = ')'
		} else {
			continue
		}
		p.pos++ // skip open

		if entryType == "comment" || entryType == "preamble" {
			p.skipBalanced(open, closeCh)
			continue
		}
		if entryType == "string" {
			p.skipWS()
			k := strings.ToLower(p.readIdent())
			p.skipWS()
			if p.pos < len(p.s) && p.s[p.pos] == '=' {
				p.pos++
				v := p.readValue(macros)
				if k != "" {
					macros[k] = v
				}
			}
			p.skipBalanced(open, closeCh)
			continue
		}

		// Read citekey up to ',' or closeCh.
		p.skipWS()
		keyStart := p.pos
		for p.pos < len(p.s) && p.s[p.pos] != ',' && p.s[p.pos] != closeCh {
			p.pos++
		}
		citeKey := strings.TrimSpace(p.s[keyStart:p.pos])
		if p.pos < len(p.s) && p.s[p.pos] == ',' {
			p.pos++
		}

		fields := make(map[string]string)
		for p.pos < len(p.s) {
			p.skipWS()
			if p.pos >= len(p.s) {
				break
			}
			if p.s[p.pos] == closeCh {
				p.pos++
				break
			}
			if p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			name := strings.ToLower(p.readIdent())
			p.skipWS()
			if name == "" || p.pos >= len(p.s) || p.s[p.pos] != '=' {
				// Skip unexpected char to prevent infinite loop.
				if p.pos < len(p.s) && p.s[p.pos] != closeCh {
					p.pos++
				}
				continue
			}
			p.pos++ // skip '='
			val := p.readValue(macros)
			if name != "" {
				fields[name] = val
			}
			p.skipWS()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
			}
		}

		ref := bibFieldsToReference(entryType, citeKey, fields, existing)
		existing[ref.ID] = true
		refs = append(refs, ref)
	}
	return refs
}

type bibParser struct {
	s   string
	pos int
}

func (p *bibParser) skipToAt() {
	for p.pos < len(p.s) && p.s[p.pos] != '@' {
		p.pos++
	}
}

func (p *bibParser) skipWS() {
	for p.pos < len(p.s) && isASCIIWhitespace(p.s[p.pos]) {
		p.pos++
	}
}

func (p *bibParser) readIdent() string {
	start := p.pos
	for p.pos < len(p.s) {
		b := p.s[p.pos]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-' {
			p.pos++
		} else {
			break
		}
	}
	return p.s[start:p.pos]
}

func (p *bibParser) skipBalanced(open, closeCh byte) {
	depth := 1
	for p.pos < len(p.s) && depth > 0 {
		b := p.s[p.pos]
		if b == '\\' && p.pos+1 < len(p.s) {
			p.pos += 2
			continue
		}
		if b == open {
			depth++
		} else if b == closeCh {
			depth--
		}
		p.pos++
	}
}

func (p *bibParser) readValue(macros map[string]string) string {
	var parts []string
	for {
		p.skipWS()
		if p.pos >= len(p.s) {
			break
		}
		b := p.s[p.pos]
		if b == '{' {
			parts = append(parts, p.readBraced())
		} else if b == '"' {
			parts = append(parts, p.readQuoted())
		} else {
			tok := p.readBareToken()
			if m, ok := macros[strings.ToLower(tok)]; ok {
				parts = append(parts, m)
			} else {
				parts = append(parts, tok)
			}
		}
		p.skipWS()
		if p.pos < len(p.s) && p.s[p.pos] == '#' {
			p.pos++
			continue
		}
		break
	}
	return strings.Join(parts, "")
}

func (p *bibParser) readBraced() string {
	p.pos++ // skip '{'
	start := p.pos
	depth := 1
	for p.pos < len(p.s) && depth > 0 {
		b := p.s[p.pos]
		if b == '\\' && p.pos+1 < len(p.s) {
			p.pos += 2
			continue
		}
		if b == '{' {
			depth++
		} else if b == '}' {
			depth--
			if depth == 0 {
				val := p.s[start:p.pos]
				p.pos++
				return val
			}
		}
		p.pos++
	}
	return p.s[start:p.pos]
}

func (p *bibParser) readQuoted() string {
	p.pos++ // skip '"'
	start := p.pos
	depth := 0
	for p.pos < len(p.s) {
		b := p.s[p.pos]
		if b == '\\' && p.pos+1 < len(p.s) {
			p.pos += 2
			continue
		}
		if b == '{' {
			depth++
		} else if b == '}' && depth > 0 {
			depth--
		} else if b == '"' && depth == 0 {
			val := p.s[start:p.pos]
			p.pos++
			return val
		}
		p.pos++
	}
	return p.s[start:p.pos]
}

func (p *bibParser) readBareToken() string {
	start := p.pos
	for p.pos < len(p.s) {
		b := p.s[p.pos]
		if b == ',' || b == '}' || b == ')' || b == '#' || isASCIIWhitespace(b) {
			break
		}
		p.pos++
	}
	return p.s[start:p.pos]
}

func bibFieldsToReference(entryType, citeKey string, f map[string]string, existing map[string]bool) Reference {
	cslType, ok := bibTypeToCSL[entryType]
	if !ok {
		cslType = TypeMisc
	}

	ref := Reference{
		ID:             citeKey,
		Type:           cslType,
		Title:          cleanBibValue(f["title"]),
		ShortTitle:     cleanBibValue(f["shorttitle"]),
		ContainerTitle: cleanBibValue(firstNonEmpty(f["journal"], f["journaltitle"], f["booktitle"])),
		Publisher:      cleanBibValue(firstNonEmpty(f["publisher"], f["institution"], f["school"], f["organization"])),
		PublisherPlace: cleanBibValue(firstNonEmpty(f["address"], f["location"])),
		Volume:         cleanBibValue(f["volume"]),
		Issue:          cleanBibValue(firstNonEmpty(f["number"], f["issue"])),
		Page:           formatPages(cleanBibValue(f["pages"]), false),
		DOI:            CleanDOI(cleanBibValue(f["doi"])),
		URL:            cleanBibValue(f["url"]),
		ISBN:           cleanBibValue(f["isbn"]),
		ISSN:           cleanBibValue(f["issn"]),
		Edition:        cleanBibValue(f["edition"]),
		Language:       cleanBibValue(f["language"]),
		Abstract:       cleanBibValue(f["abstract"]),
		Note:           cleanBibValue(f["note"]),
	}

	if rawAuthor := strings.TrimSpace(f["author"]); rawAuthor != "" {
		ref.Author = parseBibNames(rawAuthor)
	}
	if rawEditor := strings.TrimSpace(f["editor"]); rawEditor != "" {
		ref.Editor = parseBibNames(rawEditor)
	}

	// Issued date.
	yearStr := cleanBibValue(f["year"])
	if yearStr == "" {
		if d := cleanBibValue(f["date"]); d != "" {
			ref.Issued = parseDateString(d)
		}
	} else {
		y, err := strconv.Atoi(extractFourDigitYear(yearStr))
		if err == nil && y > 0 {
			parts := []int{y}
			if mStr := strings.ToLower(cleanBibValue(f["month"])); mStr != "" {
				if m, ok := bibMonthMap[mStr]; ok {
					parts = append(parts, m)
				}
			}
			ref.Issued = &Date{DateParts: [][]int{parts}}
		} else {
			ref.Issued = &Date{Raw: yearStr}
		}
	}

	if ud := cleanBibValue(f["urldate"]); ud != "" {
		ref.Accessed = parseDateString(ud)
	}

	if ref.ID == "" {
		ref.ID = GenerateCiteKey(ref, existing)
	}
	return ref
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func extractFourDigitYear(s string) string {
	runes := []rune(s)
	for i := 0; i+4 <= len(runes); i++ {
		if isASCIIDigit(runes[i]) && isASCIIDigit(runes[i+1]) && isASCIIDigit(runes[i+2]) && isASCIIDigit(runes[i+3]) {
			return string(runes[i : i+4])
		}
	}
	return ""
}

func parseDateString(s string) *Date {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	// Handle YYYY-MM-DD or YYYY/MM/DD.
	norm := strings.ReplaceAll(s, "/", "-")
	parts := strings.Split(norm, "-")
	var nums []int
	for idx, part := range parts {
		if idx >= 3 {
			break
		}
		part = strings.TrimSpace(part)
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 {
			break
		}
		nums = append(nums, n)
	}
	if len(nums) > 0 && nums[0] >= 1000 && nums[0] <= 9999 {
		return &Date{DateParts: [][]int{nums}}
	}
	return &Date{Raw: s}
}

// DecodeLaTeX decodes common LaTeX accents, escapes, and protective braces.
func DecodeLaTeX(s string) string {
	if s == "" {
		return ""
	}
	// First expand braced accent commands like {\"{o}}, {\'{e}}, {\c{c}}, etc.
	s = decodeLaTeXAccents(s)
	// Common escapes.
	replacer := strings.NewReplacer(
		`\&`, `&`,
		`\%`, `%`,
		`\$`, `$`,
		`\_`, `_`,
		`\#`, `#`,
		`\textendash`, `–`,
		`\textemdash`, `—`,
		`---`, `—`,
		`--`, `–`,
		`~`, ` `,
		`\aa`, `å`,
		`\AA`, `Å`,
		`\ae`, `æ`,
		`\AE`, `Æ`,
		`\oe`, `œ`,
		`\OE`, `Œ`,
		`\ss`, `ß`,
		`\o`, `ø`,
		`\O`, `Ø`,
		`\l`, `ł`,
		`\L`, `Ł`,
	)
	s = replacer.Replace(s)
	// Strip remaining unescaped braces.
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '{' || s[i+1] == '}') {
			sb.WriteByte(s[i+1])
			i++
			continue
		}
		if s[i] == '{' || s[i] == '}' {
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func cleanBibValue(s string) string {
	decoded := DecodeLaTeX(s)
	return collapseSpaces(decoded)
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var latexAccentTable = map[byte]map[byte]string{
	'"': {'a': "ä", 'e': "ë", 'i': "ï", 'o': "ö", 'u': "ü", 'y': "ÿ", 'A': "Ä", 'E': "Ë", 'I': "Ï", 'O': "Ö", 'U': "Ü"},
	'\'': {'a': "á", 'e': "é", 'i': "í", 'o': "ó", 'u': "ú", 'y': "ý", 'c': "ć", 'n': "ń", 's': "ś", 'z': "ź", 'A': "Á", 'E': "É", 'I': "Í", 'O': "Ó", 'U': "Ú", 'C': "Ć", 'N': "Ń"},
	'`': {'a': "à", 'e': "è", 'i': "ì", 'o': "ò", 'u': "ù", 'A': "À", 'E': "È", 'I': "Ì", 'O': "Ò", 'U': "Ù"},
	'^': {'a': "â", 'e': "ê", 'i': "î", 'o': "ô", 'u': "û", 'A': "Â", 'E': "Ê", 'I': "Î", 'O': "Ô", 'U': "Û"},
	'~': {'a': "ã", 'n': "ñ", 'o': "õ", 'A': "Ã", 'N': "Ñ", 'O': "Õ"},
	'=': {'a': "ā", 'e': "ē", 'i': "ī", 'o': "ō", 'u': "ū", 'A': "Ā", 'E': "Ē", 'I': "Ī", 'O': "Ō", 'U': "Ū"},
	'c': {'c': "ç", 'C': "Ç", 's': "ş", 'S': "Ş"},
	'v': {'c': "č", 'C': "Č", 's': "š", 'S': "Š", 'z': "ž", 'Z': "Ž", 'r': "ř", 'R': "Ř"},
	'u': {'a': "ă", 'g': "ğ", 'G': "Ğ"},
}

func decodeLaTeXAccents(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	n := len(s)
	for i := 0; i < n; i++ {
		// Handle {\cmd{ch}}, {\cmd ch}, \cmd{ch}, \cmd ch.
		if s[i] == '{' && i+2 < n && s[i+1] == '\\' {
			if rep, consumed := matchAccentAt(s, i+1); consumed > 0 {
				after := i + 1 + consumed
				if after < n && s[after] == '}' {
					sb.WriteString(rep)
					i = after
					continue
				}
			}
		}
		if s[i] == '\\' {
			if rep, consumed := matchAccentAt(s, i); consumed > 0 {
				sb.WriteString(rep)
				i += consumed - 1
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func matchAccentAt(s string, slashIdx int) (string, int) {
	n := len(s)
	if slashIdx+2 >= n {
		return "", 0
	}
	cmd := s[slashIdx+1]
	table, ok := latexAccentTable[cmd]
	if !ok {
		return "", 0
	}
	j := slashIdx + 2
	// Letter commands like \c or \v require {ch} or space+ch.
	isLetterCmd := (cmd >= 'a' && cmd <= 'z') || (cmd >= 'A' && cmd <= 'Z')
	if j < n && s[j] == '{' {
		if j+2 < n && s[j+2] == '}' {
			if rep, found := table[s[j+1]]; found {
				return rep, (j + 3) - slashIdx
			}
		}
		// Handle \i inside braces like {\'{\i}}
		if j+3 < n && s[j+1] == '\\' && s[j+2] == 'i' && s[j+3] == '}' {
			if rep, found := table['i']; found {
				return rep, (j + 4) - slashIdx
			}
		}
		return "", 0
	}
	if isLetterCmd {
		if j < n && s[j] == ' ' {
			j++
		} else {
			return "", 0
		}
	}
	if j < n {
		if rep, found := table[s[j]]; found {
			return rep, (j + 1) - slashIdx
		}
	}
	return "", 0
}

// splitBibAuthors splits an author string on top-level " and " (case-insensitive).
func splitBibAuthors(raw string) []string {
	var out []string
	depth := 0
	start := 0
	n := len(raw)
	for i := 0; i < n; i++ {
		if raw[i] == '{' {
			depth++
		} else if raw[i] == '}' && depth > 0 {
			depth--
		} else if depth == 0 && i+5 <= n {
			if isASCIIWhitespace(raw[i]) &&
				(raw[i+1] == 'a' || raw[i+1] == 'A') &&
				(raw[i+2] == 'n' || raw[i+2] == 'N') &&
				(raw[i+3] == 'd' || raw[i+3] == 'D') &&
				isASCIIWhitespace(raw[i+4]) {
				seg := strings.TrimSpace(raw[start:i])
				if seg != "" {
					out = append(out, seg)
				}
				start = i + 5
				i += 4
			}
		}
	}
	if tail := strings.TrimSpace(raw[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

var nameParticles = map[string]bool{
	"van": true, "von": true, "de": true, "del": true, "della": true,
	"der": true, "den": true, "la": true, "le": true, "di": true,
	"du": true, "da": true, "dos": true, "das": true, "bin": true, "binti": true,
}

func parseBibNames(raw string) []Name {
	parts := splitBibAuthors(raw)
	names := make([]Name, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// Corporate / literal author wrapped entirely in braces: {World Health Organization}.
		if isFullyBraced(part) {
			names = append(names, Name{Literal: cleanBibValue(part)})
			continue
		}
		names = append(names, parseSingleName(cleanBibValue(part)))
	}
	return names
}

func isFullyBraced(s string) bool {
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

func parseSingleName(s string) Name {
	s = strings.TrimSpace(s)
	if s == "" {
		return Name{}
	}
	if strings.Contains(s, ",") {
		segs := strings.Split(s, ",")
		for i := range segs {
			segs[i] = strings.TrimSpace(segs[i])
		}
		if len(segs) == 2 {
			particle, fam := splitParticle(segs[0])
			return Name{
				NonDroppingParticle: particle,
				Family:              fam,
				Given:               segs[1],
			}
		}
		if len(segs) >= 3 {
			particle, fam := splitParticle(segs[0])
			return Name{
				NonDroppingParticle: particle,
				Family:              fam,
				Suffix:              segs[1],
				Given:               segs[2],
			}
		}
	}
	// Given Family form.
	words := strings.Fields(s)
	if len(words) == 1 {
		return Name{Family: words[0]}
	}
	// Check for lowercase particle(s) right before last word.
	famIdx := len(words) - 1
	partStart := famIdx
	for partStart > 1 && isParticleToken(words[partStart-1]) {
		partStart--
	}
	given := strings.Join(words[:partStart], " ")
	particle := ""
	if partStart < famIdx {
		particle = strings.Join(words[partStart:famIdx], " ")
	}
	return Name{
		Given:               given,
		NonDroppingParticle: particle,
		Family:              words[famIdx],
	}
}

func splitParticle(familyPart string) (particle, family string) {
	words := strings.Fields(familyPart)
	if len(words) <= 1 {
		return "", familyPart
	}
	idx := 0
	for idx < len(words)-1 && isParticleToken(words[idx]) {
		idx++
	}
	if idx == 0 {
		return "", familyPart
	}
	return strings.Join(words[:idx], " "), strings.Join(words[idx:], " ")
}

func isParticleToken(w string) bool {
	if w == "" {
		return false
	}
	runes := []rune(w)
	if !unicode.IsLower(runes[0]) {
		return false
	}
	return nameParticles[w]
}

// FormatBibTeX serializes a slice of References to clean BibTeX format.
func FormatBibTeX(refs []Reference) string {
	var blocks []string
	for _, ref := range refs {
		bibType := cslTypeToBib[ref.Type]
		if bibType == "" {
			bibType = "misc"
		}
		key := ref.ID
		if key == "" {
			key = GenerateCiteKey(ref, nil)
		}
		var sb strings.Builder
		sb.WriteString("@")
		sb.WriteString(bibType)
		sb.WriteString("{")
		sb.WriteString(key)
		sb.WriteString(",\n")

		writeField := func(name, val string) {
			val = strings.TrimSpace(val)
			if val == "" {
				return
			}
			sb.WriteString("  ")
			sb.WriteString(name)
			sb.WriteString(" = {")
			sb.WriteString(escapeBibValue(val))
			sb.WriteString("},\n")
		}

		if len(ref.Author) > 0 {
			writeField("author", formatBibNames(ref.Author))
		}
		if len(ref.Editor) > 0 {
			writeField("editor", formatBibNames(ref.Editor))
		}
		writeField("title", ref.Title)
		if ref.ShortTitle != "" {
			writeField("shorttitle", ref.ShortTitle)
		}
		if ref.ContainerTitle != "" {
			if ref.Type == TypeChapter || ref.Type == TypePaperConference {
				writeField("booktitle", ref.ContainerTitle)
			} else {
				writeField("journal", ref.ContainerTitle)
			}
		}
		if y := ref.Issued.YearString(); y != "" {
			writeField("year", y)
		}
		if m := ref.Issued.Month(); m > 0 {
			writeField("month", strings.ToLower(monthNames[m][:3]))
		}
		writeField("volume", ref.Volume)
		writeField("number", ref.Issue)
		if ref.Page != "" {
			writeField("pages", strings.ReplaceAll(formatPages(ref.Page, false), "-", "--"))
		}
		writeField("publisher", ref.Publisher)
		writeField("address", ref.PublisherPlace)
		writeField("edition", ref.Edition)
		writeField("doi", CleanDOI(ref.DOI))
		writeField("url", ref.URL)
		writeField("isbn", ref.ISBN)
		writeField("issn", ref.ISSN)
		writeField("language", ref.Language)
		writeField("abstract", ref.Abstract)
		writeField("note", ref.Note)

		sb.WriteString("}")
		blocks = append(blocks, sb.String())
	}
	return strings.Join(blocks, "\n\n")
}

func formatBibNames(names []Name) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		if n.Literal != "" {
			parts = append(parts, "{"+n.Literal+"}")
			continue
		}
		fam := displayFamily(n)
		if n.Given != "" && fam != "" {
			if n.Suffix != "" {
				parts = append(parts, fam+", "+n.Suffix+", "+n.Given)
			} else {
				parts = append(parts, fam+", "+n.Given)
			}
		} else if fam != "" {
			parts = append(parts, fam)
		} else if n.Given != "" {
			parts = append(parts, n.Given)
		}
	}
	return strings.Join(parts, " and ")
}

func escapeBibValue(s string) string {
	return strings.NewReplacer(
		`&`, `\&`,
		`%`, `\%`,
		`$`, `\$`,
		`#`, `\#`,
		`_`, `\_`,
	).Replace(s)
}
