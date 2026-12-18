package fonts

import (
	"embed"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"edzet/internal/model"
)

//go:embed assets/*.ttf assets/*.otf assets/*.woff2 assets/OFL-SourceSerif4.txt
var bundled embed.FS

var families = []model.SystemFont{
	{Family: "Faruma", Thaana: true},
	{Family: "MV Waheed", Thaana: true},
	{Family: "Source Serif 4", Latin: true},
}

func loadFace(name, file, mime, extra string) string {
	data, err := bundled.ReadFile("assets/" + file)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("@font-face{font-family:%q;src:url(data:font/%s;base64,%s);%s}\n", name, mime, base64.StdEncoding.EncodeToString(data), extra)
}

var (
	farumaCSS       = sync.OnceValue(func() string { return loadFace("Faruma", "Faruma.ttf", "ttf", "unicode-range:U+0780-07BF") })
	waheedCSS       = sync.OnceValue(func() string { return loadFace("MV Waheed", "MVWaheed.otf", "otf", "unicode-range:U+0780-07BF") })
	serifRegularCSS = sync.OnceValue(func() string { return loadFace("Source Serif 4", "SourceSerif4.woff2", "woff2", "font-weight:200 900") })
	serifItalicCSS  = sync.OnceValue(func() string {
		return loadFace("Source Serif 4", "SourceSerif4-Italic.woff2", "woff2", "font-weight:200 900;font-style:italic")
	})
)

// DocumentCSS supplies the same offline faces as the editor to the standalone
// HTML and print renderers. Limit the Thaana fonts to their own script.
var DocumentCSS = sync.OnceValue(func() string {
	return farumaCSS() + waheedCSS() + serifRegularCSS() + serifItalicCSS()
})

func isThaana(r rune) bool {
	return r >= 0x0780 && r <= 0x07BF
}

// DocumentCSSFor returns only the bundled @font-face rules actually needed by
// content (which may combine rendered HTML, title, and CSS). This avoids
// inlining ~232 KiB of unused fonts in remote/mobile renders.
func DocumentCSSFor(content string) string {
	var css strings.Builder
	// Faruma and MV Waheed are scoped to unicode-range:U+0780-07BF, so they can
	// only render glyphs when the content actually contains Thaana runes.
	hasThaana := strings.ContainsFunc(content, isThaana)
	if hasThaana {
		css.WriteString(farumaCSS())
		css.WriteString(waheedCSS())
	}
	hasCSS := strings.Contains(content, "font-family:")
	if strings.Contains(content, "Source Serif 4") || (!hasCSS && !hasThaana && len(content) > 0) {
		css.WriteString(serifRegularCSS())
		if !hasCSS || strings.Contains(content, "italic") || strings.Contains(content, "<em") || strings.Contains(content, "<i") {
			css.WriteString(serifItalicCSS())
		}
	}
	return css.String()
}
