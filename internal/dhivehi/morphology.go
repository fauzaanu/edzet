package dhivehi

import "strings"

// IsThaanaConsonant reports whether r is a Thaana consonant (U+0780..U+07A5 or U+07B1 ޱ).
func IsThaanaConsonant(r rune) bool {
	return (r >= 0x0780 && r <= 0x07A5) || r == 0x07B1
}

// IsFili reports whether r is a Thaana vowel sign or sukun (U+07A6..U+07B0).
func IsFili(r rune) bool {
	return r >= 0x07A6 && r <= 0x07B0
}

// IsThaanaLetter reports whether r is any Thaana consonant or fili.
func IsThaanaLetter(r rune) bool {
	return IsThaanaConsonant(r) || IsFili(r)
}

// ContainsThaana reports whether s contains at least one Thaana letter.
func ContainsThaana(s string) bool {
	for _, r := range s {
		if IsThaanaLetter(r) {
			return true
		}
	}
	return false
}

// CountThaanaConsonants returns the number of Thaana consonants in s.
func CountThaanaConsonants(s string) int {
	n := 0
	for _, r := range s {
		if IsThaanaConsonant(r) {
			n++
		}
	}
	return n
}

var dottedReplacer = strings.NewReplacer(
	"ޙ", "ހ",
	"ޚ", "ހ",
	"ޢ", "އ",
	"ޣ", "އ",
	"ޞ", "ސ",
	"ޝ", "ސ",
	"ޠ", "ތ",
	"ޡ", "ތ",
	"ޘ", "ތ",
	"ޛ", "ދ",
	"ޥ", "ވ",
	"ޤ", "ގ",
)

// NormalizeDotted folds dotted Thaana letters (thikijehi thaana) into their
// plain equivalents for fuzzy/phonetic dictionary matching.
func NormalizeDotted(s string) string {
	return dottedReplacer.Replace(s)
}

// literalSuffixes are Dhivehi clitics and suffixes ordered longest-match first.
var literalSuffixes = []string{
	"ފައެވެ",
	"އާއެކު",
	"އެވެ",
	"އަކީ",
	"އަށް",
	"އިން",
	"ތައް",
	"މެން",
	"އެއް",
	"ވެސް",
	"ނަމަ",
	"ކަން",
	"މުން",
	"ގައި",
	"ގެ",
	"ތަ",
}

// mergedSuffixes are vowel-initial suffixes where the initial އ merges into the
// stem's final consonant as a vowel fili (e.g. ރަށަށް -> ރަށް, ފޮތެއް -> ފޮތް).
type mergedSuffix struct {
	suffix      string
	restores    []string
	requireCons bool
}

var mergedSuffixes = []mergedSuffix{
	// -aaeku (އާއެކު) merged onto final consonant: ާއެކު
	{suffix: "ާއެކު", restores: []string{"ާ", "ަ", "ް"}, requireCons: true},
	// -faeve / -eve: ެ
	{suffix: "ައެވެ", restores: []string{"ް", "ަ", ""}, requireCons: true},
	{suffix: "ެއެވެ", restores: []string{"ް", "ެ", ""}, requireCons: true},
	// -akee (އަކީ)
	{suffix: "ަކީ", restores: []string{"ް", "ަ", "ާ", ""}, requireCons: true},
	// -ah (އަށް)
	{suffix: "ަށް", restores: []string{"ް", "ަ", "ާ"}, requireCons: true},
	// -in (އިން)
	{suffix: "ިން", restores: []string{"ް", "ި", "ީ"}, requireCons: true},
	// -eh (އެއް)
	{suffix: "ެއް", restores: []string{"ް", "ެ", "ޭ"}, requireCons: true},
	// -un (އުން) e.g. މީހުން -> މީހާ / މީހަ / މީހް
	{suffix: "ުން", restores: []string{"ާ", "ަ", "ް"}, requireCons: true},
	// -ugai (ުގައި) e.g. ފޮތުގައި -> ފޮތް
	{suffix: "ުގައި", restores: []string{"ް", "ު"}, requireCons: true},
}

func endsWithThaanaConsonant(s string) bool {
	runes := []rune(s)
	return len(runes) > 0 && IsThaanaConsonant(runes[len(runes)-1])
}

// stripOnce generates one-step candidate stems by stripping a single clitic or suffix.
func stripOnce(word string) []string {
	var out []string
	for _, suf := range literalSuffixes {
		if strings.HasSuffix(word, suf) {
			stem := strings.TrimSuffix(word, suf)
			if CountThaanaConsonants(stem) >= 2 {
				out = append(out, stem)
				// If stem ends with consonant + ު (e.g. ފޮތު from ފޮތުގައި), try ް.
				runes := []rune(stem)
				if len(runes) >= 2 && runes[len(runes)-1] == 'ު' && IsThaanaConsonant(runes[len(runes)-2]) {
					restored := string(runes[:len(runes)-1]) + "ް"
					if CountThaanaConsonants(restored) >= 2 {
						out = append(out, restored)
					}
				}
				// If stem ends with ޭ (e.g. މާލޭ from މާލޭގައި), try ެ.
				if len(runes) >= 2 && runes[len(runes)-1] == 'ޭ' && IsThaanaConsonant(runes[len(runes)-2]) {
					restored := string(runes[:len(runes)-1]) + "ެ"
					if CountThaanaConsonants(restored) >= 2 {
						out = append(out, restored)
					}
				}
			}
		}
	}
	for _, ms := range mergedSuffixes {
		if strings.HasSuffix(word, ms.suffix) {
			stem := strings.TrimSuffix(word, ms.suffix)
			if ms.requireCons && !endsWithThaanaConsonant(stem) {
				continue
			}
			if CountThaanaConsonants(stem) < 2 {
				continue
			}
			for _, r := range ms.restores {
				cand := stem + r
				if CountThaanaConsonants(cand) >= 2 {
					out = append(out, cand)
				}
			}
		}
	}
	return out
}

// CandidateLemmas returns an ordered, deduplicated list of candidate lemmas for
// word, starting with word itself and iteratively stripping Dhivehi clitics and
// inflectional suffixes while preserving at least 2 Thaana consonants.
func CandidateLemmas(word string) []string {
	word = strings.TrimSpace(word)
	if word == "" {
		return nil
	}
	seen := map[string]struct{}{word: {}}
	result := []string{word}

	frontier := []string{word}
	for pass := 0; pass < 3 && len(frontier) > 0; pass++ {
		var next []string
		for _, cur := range frontier {
			for _, cand := range stripOnce(cur) {
				if _, ok := seen[cand]; ok {
					continue
				}
				seen[cand] = struct{}{}
				result = append(result, cand)
				next = append(next, cand)
			}
		}
		frontier = next
	}
	return result
}
