package citations

import (
	"fmt"
	"strings"
)

var risTypeToCSL = map[string]string{
	"JOUR":  TypeArticleJournal,
	"EJOUR": TypeArticleJournal,
	"JFULL": TypeArticleJournal,
	"BOOK":  TypeBook,
	"EBOOK": TypeBook,
	"CHAP":  TypeChapter,
	"ECHAP": TypeChapter,
	"CONF":  TypePaperConference,
	"CPAPER": TypePaperConference,
	"ELEC":  TypeWebpage,
	"WEB":   TypeWebpage,
	"THES":  TypeThesis,
	"RPRT":  TypeReport,
	"NEWS":  TypeArticleNewspaper,
	"DATA":  TypeDataset,
	"GEN":   TypeMisc,
}

var cslTypeToRIS = map[string]string{
	TypeArticleJournal:   "JOUR",
	TypeBook:             "BOOK",
	TypeChapter:          "CHAP",
	TypePaperConference:  "CONF",
	TypeWebpage:          "ELEC",
	TypeThesis:           "THES",
	TypeReport:           "RPRT",
	TypeArticleNewspaper: "NEWS",
	TypeDataset:          "DATA",
	TypeMisc:             "GEN",
}

// ParseRIS parses one or more RIS bibliographic records into CSL-JSON References.
func ParseRIS(input string) []Reference {
	var refs []Reference
	existing := make(map[string]bool)

	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	var cur map[string][]string
	var lastTag string

	flush := func() {
		if cur == nil {
			return
		}
		ref := risFieldsToReference(cur, existing)
		if ref.Title != "" || len(ref.Author) > 0 || ref.DOI != "" || ref.URL != "" {
			existing[ref.ID] = true
			refs = append(refs, ref)
		}
		cur = nil
		lastTag = ""
	}

	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		tag, val, ok := parseRISLine(line)
		if ok {
			if tag == "TY" {
				flush()
				cur = make(map[string][]string)
			}
			if tag == "ER" {
				flush()
				continue
			}
			if cur == nil {
				cur = make(map[string][]string)
			}
			cur[tag] = append(cur[tag], val)
			lastTag = tag
		} else if cur != nil && lastTag != "" && strings.TrimSpace(line) != "" {
			// Continuation of previous tag value.
			vals := cur[lastTag]
			if len(vals) > 0 {
				vals[len(vals)-1] = strings.TrimSpace(vals[len(vals)-1] + " " + strings.TrimSpace(line))
			}
		}
	}
	flush()
	return refs
}

func parseRISLine(line string) (tag, val string, ok bool) {
	if len(line) < 6 {
		return "", "", false
	}
	t0, t1 := line[0], line[1]
	isTagChar := func(b byte) bool {
		return (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
	}
	if !isTagChar(t0) || !isTagChar(t1) {
		return "", "", false
	}
	if line[2] != ' ' || line[3] != ' ' || line[4] != '-' {
		return "", "", false
	}
	if len(line) > 5 && line[5] != ' ' {
		return "", "", false
	}
	val = ""
	if len(line) > 6 {
		val = strings.TrimSpace(line[6:])
	}
	return line[:2], val, true
}

func risFieldsToReference(f map[string][]string, existing map[string]bool) Reference {
	first := func(tags ...string) string {
		for _, tag := range tags {
			if vals := f[tag]; len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
				return strings.TrimSpace(vals[0])
			}
		}
		return ""
	}
	all := func(tags ...string) []string {
		var out []string
		for _, tag := range tags {
			for _, v := range f[tag] {
				if strings.TrimSpace(v) != "" {
					out = append(out, strings.TrimSpace(v))
				}
			}
		}
		return out
	}

	risType := strings.ToUpper(first("TY"))
	cslType, ok := risTypeToCSL[risType]
	if !ok {
		cslType = TypeMisc
	}

	ref := Reference{
		ID:             first("ID"),
		Type:           cslType,
		Title:          first("TI", "T1"),
		ShortTitle:     first("ST"),
		ContainerTitle: first("JO", "JF", "T2", "JA"),
		Publisher:      first("PB"),
		PublisherPlace: first("CY"),
		Volume:         first("VL"),
		Issue:          first("IS"),
		DOI:            CleanDOI(first("DO")),
		URL:            first("UR", "L1"),
		Edition:        first("ET"),
		Language:       first("LA"),
		Abstract:       first("AB", "N2"),
		Note:           first("N1"),
	}

	sp := first("SP")
	ep := first("EP")
	if sp != "" && ep != "" {
		ref.Page = sp + "-" + ep
	} else if sp != "" {
		ref.Page = sp
	}

	if sn := first("SN"); sn != "" {
		cleaned := strings.ReplaceAll(sn, "-", "")
		if len(cleaned) == 8 {
			ref.ISSN = sn
		} else {
			ref.ISBN = sn
		}
	}

	for _, a := range all("AU", "A1") {
		ref.Author = append(ref.Author, parseSingleName(a))
	}
	for _, e := range all("ED", "A2") {
		ref.Editor = append(ref.Editor, parseSingleName(e))
	}

	if py := first("PY", "Y1", "DA"); py != "" {
		ref.Issued = parseDateString(py)
	}
	if y2 := first("Y2"); y2 != "" {
		ref.Accessed = parseDateString(y2)
	}

	if ref.ID == "" {
		ref.ID = GenerateCiteKey(ref, existing)
	}
	return ref
}

// FormatRIS serializes References into standard RIS format.
func FormatRIS(refs []Reference) string {
	var records []string
	for _, ref := range refs {
		risType := cslTypeToRIS[ref.Type]
		if risType == "" {
			risType = "GEN"
		}
		var sb strings.Builder
		writeTag := func(tag, val string) {
			val = strings.TrimSpace(val)
			if val == "" {
				return
			}
			sb.WriteString(tag)
			sb.WriteString("  - ")
			sb.WriteString(val)
			sb.WriteString("\n")
		}

		writeTag("TY", risType)
		writeTag("ID", ref.ID)
		for _, a := range ref.Author {
			writeTag("AU", formatRISName(a))
		}
		for _, e := range ref.Editor {
			writeTag("ED", formatRISName(e))
		}
		writeTag("TI", ref.Title)
		writeTag("ST", ref.ShortTitle)
		if ref.Type == TypeArticleJournal || ref.Type == TypeArticleNewspaper {
			writeTag("JO", ref.ContainerTitle)
		} else {
			writeTag("T2", ref.ContainerTitle)
		}
		if ref.Issued != nil {
			writeTag("PY", formatRISDate(ref.Issued))
		}
		if ref.Accessed != nil {
			writeTag("Y2", formatRISDate(ref.Accessed))
		}
		writeTag("VL", ref.Volume)
		writeTag("IS", ref.Issue)
		if ref.Page != "" {
			p := formatPages(ref.Page, false)
			if idx := strings.IndexByte(p, '-'); idx > 0 {
				writeTag("SP", strings.TrimSpace(p[:idx]))
				writeTag("EP", strings.TrimSpace(p[idx+1:]))
			} else {
				writeTag("SP", p)
			}
		}
		writeTag("PB", ref.Publisher)
		writeTag("CY", ref.PublisherPlace)
		writeTag("ET", ref.Edition)
		writeTag("DO", CleanDOI(ref.DOI))
		writeTag("UR", ref.URL)
		if ref.ISSN != "" {
			writeTag("SN", ref.ISSN)
		} else if ref.ISBN != "" {
			writeTag("SN", ref.ISBN)
		}
		writeTag("LA", ref.Language)
		writeTag("AB", ref.Abstract)
		writeTag("N1", ref.Note)
		sb.WriteString("ER  - ")
		records = append(records, sb.String())
	}
	return strings.Join(records, "\n\n")
}

func formatRISName(n Name) string {
	if n.Literal != "" {
		return n.Literal
	}
	fam := displayFamily(n)
	if n.Given != "" && fam != "" {
		return fam + ", " + n.Given
	}
	if fam != "" {
		return fam
	}
	return n.Given
}

func formatRISDate(d *Date) string {
	if d == nil {
		return ""
	}
	y := d.Year()
	m := d.Month()
	day := d.Day()
	if y > 0 && m > 0 && day > 0 {
		return fmt.Sprintf("%04d/%02d/%02d", y, m, day)
	}
	if y > 0 && m > 0 {
		return fmt.Sprintf("%04d/%02d", y, m)
	}
	if y > 0 {
		return fmt.Sprintf("%04d", y)
	}
	return strings.TrimSpace(d.Raw)
}
