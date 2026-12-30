package citations

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// StyleID identifies a supported citation and bibliography style.
type StyleID string

const (
	StyleAPA7              StyleID = "apa7"
	StyleMLA9              StyleID = "mla9"
	StyleChicago17Author   StyleID = "chicago17-author-date"
	StyleChicago17Notes    StyleID = "chicago17-notes"
	StyleHarvard           StyleID = "harvard"
	StyleIEEE              StyleID = "ieee"
	StyleVancouver         StyleID = "vancouver"
)

// CSL-JSON compatible reference types.
const (
	TypeArticleJournal   = "article-journal"
	TypeBook             = "book"
	TypeChapter          = "chapter"
	TypePaperConference  = "paper-conference"
	TypeWebpage          = "webpage"
	TypeThesis           = "thesis"
	TypeReport           = "report"
	TypeArticleNewspaper = "article-newspaper"
	TypeDataset          = "dataset"
	TypeMisc             = "misc"
)

// DefaultHeadingDV is the Dhivehi default bibliography heading.
const DefaultHeadingDV = "މަޞްދަރުތައް"

// StyleMeta describes a citation style for UI pickers and renderers.
type StyleMeta struct {
	ID               StyleID `json:"id"`
	Label            string  `json:"label"`
	ShortLabel       string  `json:"shortLabel"`
	Category         string  `json:"category"` // "author-date", "author-page", "notes", "numeric"
	IsNumeric        bool    `json:"isNumeric"`
	IsNote           bool    `json:"isNote"`
	DefaultHeading   string  `json:"defaultHeading"`
	DefaultHeadingDV string  `json:"defaultHeadingDv"`
}

var allStyles = []StyleMeta{
	{
		ID:               StyleAPA7,
		Label:            "APA 7th Edition",
		ShortLabel:       "APA 7",
		Category:         "author-date",
		DefaultHeading:   "References",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleMLA9,
		Label:            "MLA 9th Edition",
		ShortLabel:       "MLA 9",
		Category:         "author-page",
		DefaultHeading:   "Works Cited",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleChicago17Author,
		Label:            "Chicago 17th (Author-Date)",
		ShortLabel:       "Chicago Author-Date",
		Category:         "author-date",
		DefaultHeading:   "References",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleChicago17Notes,
		Label:            "Chicago 17th (Notes & Bibliography)",
		ShortLabel:       "Chicago Notes",
		Category:         "notes",
		IsNote:           true,
		DefaultHeading:   "Bibliography",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleHarvard,
		Label:            "Harvard",
		ShortLabel:       "Harvard",
		Category:         "author-date",
		DefaultHeading:   "Reference List",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleIEEE,
		Label:            "IEEE",
		ShortLabel:       "IEEE",
		Category:         "numeric",
		IsNumeric:        true,
		DefaultHeading:   "References",
		DefaultHeadingDV: DefaultHeadingDV,
	},
	{
		ID:               StyleVancouver,
		Label:            "Vancouver",
		ShortLabel:       "Vancouver",
		Category:         "numeric",
		IsNumeric:        true,
		DefaultHeading:   "References",
		DefaultHeadingDV: DefaultHeadingDV,
	},
}

// AllStyles returns metadata for all supported citation styles in display order.
func AllStyles() []StyleMeta {
	out := make([]StyleMeta, len(allStyles))
	copy(out, allStyles)
	return out
}

// ValidStyle reports whether id is a supported citation style.
func ValidStyle(id StyleID) bool {
	for _, s := range allStyles {
		if s.ID == id {
			return true
		}
	}
	return false
}

// NormalizeStyle returns id if valid, or StyleAPA7 as the default fallback.
func NormalizeStyle(id StyleID) StyleID {
	if ValidStyle(id) {
		return id
	}
	return StyleAPA7
}

// StyleInfo returns the StyleMeta for id, defaulting to APA 7th.
func StyleInfo(id StyleID) StyleMeta {
	norm := NormalizeStyle(id)
	for _, s := range allStyles {
		if s.ID == norm {
			return s
		}
	}
	return allStyles[0]
}

// DefaultHeading returns the default bibliography heading for style and locale.
func DefaultHeading(style StyleID, locale string) string {
	info := StyleInfo(style)
	if strings.EqualFold(locale, "dv") {
		return info.DefaultHeadingDV
	}
	return info.DefaultHeading
}

// Name represents a CSL-JSON person or institutional author/editor name.
type Name struct {
	Family              string `json:"family,omitempty" yaml:"family,omitempty"`
	Given               string `json:"given,omitempty" yaml:"given,omitempty"`
	Literal             string `json:"literal,omitempty" yaml:"literal,omitempty"`
	NonDroppingParticle string `json:"non-dropping-particle,omitempty" yaml:"non-dropping-particle,omitempty"`
	Suffix              string `json:"suffix,omitempty" yaml:"suffix,omitempty"`
}

// Date represents a CSL-JSON date value.
type Date struct {
	DateParts [][]int `json:"date-parts,omitempty" yaml:"date-parts,omitempty"`
	Raw       string  `json:"raw,omitempty" yaml:"raw,omitempty"`
	Season    string  `json:"season,omitempty" yaml:"season,omitempty"`
}

// Year extracts the 4-digit year if available, or 0 if undated.
func (d *Date) Year() int {
	if d == nil {
		return 0
	}
	if len(d.DateParts) > 0 && len(d.DateParts[0]) > 0 && d.DateParts[0][0] > 0 {
		return d.DateParts[0][0]
	}
	if d.Raw != "" {
		// Look for first 4-digit year in Raw.
		runes := []rune(d.Raw)
		for i := 0; i+4 <= len(runes); i++ {
			if isASCIIDigit(runes[i]) && isASCIIDigit(runes[i+1]) && isASCIIDigit(runes[i+2]) && isASCIIDigit(runes[i+3]) {
				if (i == 0 || !isASCIIDigit(runes[i-1])) && (i+4 == len(runes) || !isASCIIDigit(runes[i+4])) {
					if y, err := strconv.Atoi(string(runes[i : i+4])); err == nil && y >= 1000 && y <= 9999 {
						return y
					}
				}
			}
		}
	}
	return 0
}

// Month extracts the 1-12 month if present in DateParts, else 0.
func (d *Date) Month() int {
	if d == nil || len(d.DateParts) == 0 || len(d.DateParts[0]) < 2 {
		return 0
	}
	m := d.DateParts[0][1]
	if m < 1 || m > 12 {
		return 0
	}
	return m
}

// Day extracts the 1-31 day if present in DateParts, else 0.
func (d *Date) Day() int {
	if d == nil || len(d.DateParts) == 0 || len(d.DateParts[0]) < 3 {
		return 0
	}
	day := d.DateParts[0][2]
	if day < 1 || day > 31 {
		return 0
	}
	return day
}

// YearString returns the 4-digit year string, or "" if undated.
func (d *Date) YearString() string {
	y := d.Year()
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
}

// Provenance links a reference back to an Edzet Browser Trail, vault asset, or excerpt.
type Provenance struct {
	TrailDocID   string `json:"trailDocId,omitempty" yaml:"trailDocId,omitempty"`
	TrailNodeID  string `json:"trailNodeId,omitempty" yaml:"trailNodeId,omitempty"`
	AssetPath    string `json:"assetPath,omitempty" yaml:"assetPath,omitempty"`
	VerifiedAt   string `json:"verifiedAt,omitempty" yaml:"verifiedAt,omitempty"`
	QuoteExcerpt string `json:"quoteExcerpt,omitempty" yaml:"quoteExcerpt,omitempty"`
}

// Reference is a CSL-JSON compatible bibliographic record.
type Reference struct {
	ID             string      `json:"id" yaml:"id"`
	Type           string      `json:"type" yaml:"type"`
	Title          string      `json:"title" yaml:"title"`
	ShortTitle     string      `json:"short-title,omitempty" yaml:"short-title,omitempty"`
	Author         []Name      `json:"author,omitempty" yaml:"author,omitempty"`
	Editor         []Name      `json:"editor,omitempty" yaml:"editor,omitempty"`
	Issued         *Date       `json:"issued,omitempty" yaml:"issued,omitempty"`
	Accessed       *Date       `json:"accessed,omitempty" yaml:"accessed,omitempty"`
	ContainerTitle string      `json:"container-title,omitempty" yaml:"container-title,omitempty"`
	Publisher      string      `json:"publisher,omitempty" yaml:"publisher,omitempty"`
	PublisherPlace string      `json:"publisher-place,omitempty" yaml:"publisher-place,omitempty"`
	Volume         string      `json:"volume,omitempty" yaml:"volume,omitempty"`
	Issue          string      `json:"issue,omitempty" yaml:"issue,omitempty"`
	Page           string      `json:"page,omitempty" yaml:"page,omitempty"`
	DOI            string      `json:"DOI,omitempty" yaml:"DOI,omitempty"`
	URL            string      `json:"URL,omitempty" yaml:"URL,omitempty"`
	ISBN           string      `json:"ISBN,omitempty" yaml:"ISBN,omitempty"`
	ISSN           string      `json:"ISSN,omitempty" yaml:"ISSN,omitempty"`
	Edition        string      `json:"edition,omitempty" yaml:"edition,omitempty"`
	Language       string      `json:"language,omitempty" yaml:"language,omitempty"`
	Abstract       string      `json:"abstract,omitempty" yaml:"abstract,omitempty"`
	Note           string      `json:"note,omitempty" yaml:"note,omitempty"`
	Edzet          *Provenance `json:"edzet,omitempty" yaml:"edzet,omitempty"`
}

// Library stores a document's citation library (compatible with meta.citations YAML/JSON).
type Library struct {
	Version int         `json:"version" yaml:"version"`
	Items   []Reference `json:"items" yaml:"items"`
}

// ByID finds a reference by citekey.
func (l Library) ByID(id string) (Reference, bool) {
	for _, item := range l.Items {
		if item.ID == id {
			return item, true
		}
	}
	return Reference{}, false
}

// Index builds a citekey -> Reference map.
func (l Library) Index() map[string]Reference {
	m := make(map[string]Reference, len(l.Items))
	for _, item := range l.Items {
		if item.ID != "" {
			m[item.ID] = item
		}
	}
	return m
}

// ContainsThaana reports whether s contains any Thaana script character (U+0780..U+07BF).
func ContainsThaana(s string) bool {
	for _, r := range s {
		if r >= 0x0780 && r <= 0x07BF {
			return true
		}
	}
	return false
}

// IsThaanaRef reports whether a reference is in Dhivehi/Thaana script.
func IsThaanaRef(ref Reference) bool {
	lang := strings.ToLower(strings.TrimSpace(ref.Language))
	if lang == "dv" || strings.HasPrefix(lang, "dv-") || lang == "div" || lang == "dhivehi" {
		return true
	}
	if ContainsThaana(ref.Title) || ContainsThaana(ref.ContainerTitle) {
		return true
	}
	for _, a := range ref.Author {
		if ContainsThaana(a.Family) || ContainsThaana(a.Given) || ContainsThaana(a.Literal) {
			return true
		}
	}
	return false
}

// RefDir returns "rtl" for Thaana references and "ltr" otherwise.
func RefDir(ref Reference) string {
	if IsThaanaRef(ref) {
		return "rtl"
	}
	return "ltr"
}

var citeKeyStopWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "on": true, "in": true,
	"for": true, "to": true, "and": true, "or": true, "by": true, "with": true,
	"from": true, "at": true, "as": true, "is": true, "are": true, "into": true,
}

var latinFoldMap = map[rune]string{
	'á': "a", 'à': "a", 'â': "a", 'ä': "a", 'ã': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'æ': "ae",
	'ç': "c", 'ć': "c", 'č': "c", 'ĉ': "c",
	'ď': "d", 'đ': "d", 'ð': "d",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ĕ': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'ğ': "g", 'ĝ': "g",
	'ĥ': "h", 'ħ': "h",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ĩ': "i", 'ī': "i", 'į': "i", 'ı': "i",
	'ĵ': "j",
	'ķ': "k",
	'ĺ': "l", 'ļ': "l", 'ľ': "l", 'ł': "l",
	'ñ': "n", 'ń': "n", 'ņ': "n", 'ň': "n",
	'ó': "o", 'ò': "o", 'ô': "o", 'ö': "o", 'õ': "o", 'ø': "o", 'ō': "o", 'ő': "o",
	'œ': "oe",
	'ŕ': "r", 'ř': "r",
	'ś': "s", 'ŝ': "s", 'ş': "s", 'š': "s", 'ß': "ss",
	'ţ': "t", 'ť': "t", 'þ': "th",
	'ú': "u", 'ù': "u", 'û': "u", 'ü': "u", 'ũ': "u", 'ū': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'ŵ': "w",
	'ý': "y", 'ÿ': "y", 'ŷ': "y",
	'ź': "z", 'ż': "z", 'ž': "z",
}

var thaanaTranslitMap = map[rune]string{
	0x0780: "h",  // ހ
	0x0781: "sh", // ށ
	0x0782: "n",  // ނ
	0x0783: "r",  // ރ
	0x0784: "b",  // ބ
	0x0785: "lh", // ޅ
	0x0786: "k",  // ކ
	0x0787: "a",  // އ
	0x0788: "v",  // ވ
	0x0789: "m",  // މ
	0x078A: "f",  // ފ
	0x078B: "dh", // ދ
	0x078C: "th", // ތ
	0x078D: "l",  // ލ
	0x078E: "g",  // ގ
	0x078F: "gn", // ޏ
	0x0790: "s",  // ސ
	0x0791: "d",  // ޑ
	0x0792: "z",  // ޒ
	0x0793: "t",  // ޓ
	0x0794: "y",  // ޔ
	0x0795: "p",  // ޕ
	0x0796: "j",  // ޖ
	0x0797: "ch", // ޗ
	0x0798: "tt", // ޘ
	0x0799: "hh", // ޙ
	0x079A: "kh", // ޚ
	0x079B: "th", // ޛ
	0x079C: "z",  // ޜ
	0x079D: "sh", // ޝ
	0x079E: "s",  // ޞ
	0x079F: "d",  // ޟ
	0x07A0: "t",  // ޠ
	0x07A1: "z",  // ޡ
	0x07A2: "a",  // ޢ
	0x07A3: "gh", // ޣ
	0x07A4: "q",  // ޤ
	0x07A5: "w",  // ޥ
	0x07A6: "a",  // ަ
	0x07A7: "aa", // ާ
	0x07A8: "i",  // ި
	0x07A9: "ee", // ީ
	0x07AA: "u",  // ު
	0x07AB: "oo", // ޫ
	0x07AC: "e",  // ެ
	0x07AD: "ey", // ޭ
	0x07AE: "o",  // ޮ
	0x07AF: "oa", // ޯ
	0x07B0: "",   // ް (sukun)
	0x07B1: "n",  // ޱ
}

func toASCIIIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if rep, ok := latinFoldMap[r]; ok {
			b.WriteString(rep)
			continue
		}
		if rep, ok := thaanaTranslitMap[r]; ok {
			b.WriteString(rep)
			continue
		}
	}
	return b.String()
}

func splitWordsForKey(s string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || (r >= 0x0780 && r <= 0x07BF) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

// GenerateCiteKey generates a deterministic, collision-safe citation key
// such as "smith2024coral" from a Reference, handling Latin and Thaana cleanly.
func GenerateCiteKey(ref Reference, existing map[string]bool) string {
	authorPart := ""
	var primary *Name
	if len(ref.Author) > 0 {
		primary = &ref.Author[0]
	} else if len(ref.Editor) > 0 {
		primary = &ref.Editor[0]
	}
	if primary != nil {
		raw := primary.Family
		if raw == "" {
			raw = primary.Literal
		}
		if raw == "" {
			raw = primary.Given
		}
		words := splitWordsForKey(raw)
		if len(words) > 0 {
			authorPart = toASCIIIdent(words[0])
		} else {
			authorPart = toASCIIIdent(raw)
		}
	}
	if authorPart == "" {
		authorPart = "anon"
	}
	if len(authorPart) > 16 {
		authorPart = authorPart[:16]
	}

	yearPart := ref.Issued.YearString()
	if yearPart == "" {
		yearPart = "nd"
	}

	titlePart := ""
	for _, w := range splitWordsForKey(ref.Title) {
		ident := toASCIIIdent(w)
		if ident == "" || citeKeyStopWords[ident] {
			continue
		}
		titlePart = ident
		break
	}
	if len(titlePart) > 14 {
		titlePart = titlePart[:14]
	}

	base := authorPart + yearPart + titlePart
	if base == "" {
		base = "ref"
	}
	if existing == nil || !existing[base] {
		return base
	}
	for ch := 'a'; ch <= 'z'; ch++ {
		cand := base + string(ch)
		if !existing[cand] {
			return cand
		}
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s%d", base, n)
		if !existing[cand] {
			return cand
		}
	}
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}
