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

// DocumentCSS supplies the same offline faces as the editor to the standalone
// HTML and print renderers. Limit the Thaana fonts to their own script.
var DocumentCSS = sync.OnceValue(func() string {
	var css strings.Builder
	face := func(name, file, mime, extra string) {
		data, err := bundled.ReadFile("assets/" + file)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&css, "@font-face{font-family:%q;src:url(data:font/%s;base64,%s);%s}\n", name, mime, base64.StdEncoding.EncodeToString(data), extra)
	}
	face("Faruma", "Faruma.ttf", "ttf", "unicode-range:U+0780-07BF")
	face("MV Waheed", "MVWaheed.otf", "otf", "unicode-range:U+0780-07BF")
	face("Source Serif 4", "SourceSerif4.woff2", "woff2", "font-weight:200 900")
	face("Source Serif 4", "SourceSerif4-Italic.woff2", "woff2", "font-weight:200 900;font-style:italic")
	return css.String()
})
