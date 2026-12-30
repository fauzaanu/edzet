package vault

import "testing"

func TestDetectLanguage(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, title, body, lang, dir string
	}{
		{"empty defaults to English", "", "", "en", "ltr"},
		{"English", "Notes", "Plain English text", "en", "ltr"},
		{"Thaana", "ސިޓީ", "މިއީ ދިވެހިބަހުގެ ލިޔުމެއް", "dv", "rtl"},
		{"Arabic", "", "هذه جملة عربية واضحة", "ar", "rtl"},
		{"link URLs are ignored", "", "ދިވެހި ލިޔުން [ފޮޓޯ](assets/a-very-long-english-file-name.png)", "dv", "rtl"},
	} {
		t.Run(test.name, func(t *testing.T) {
			lang, dir := DetectLanguage(test.title, test.body)
			if lang != test.lang || dir != test.dir {
				t.Fatalf("DetectLanguage() = %s, %s; want %s, %s", lang, dir, test.lang, test.dir)
			}
		})
	}
}
