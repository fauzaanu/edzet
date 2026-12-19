package convert

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"edzet/internal/legacy"
	"edzet/internal/model"
	"edzet/internal/presentations"
)

const (
	slideRenderTimeout = 30 * time.Second
	maxSlideAssetBytes = 16 << 20
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// RenderSlidePNG renders a single slide from deck to PNG bytes using a locally
// installed headless Chromium-family browser (never opening a visible window).
// If width or height is <= 0, the deck's canonical dimensions (1280x720 or 960x720) are used.
func RenderSlidePNG(ctx context.Context, deck presentations.Deck, slideIndex int, assetsDir string, width, height int) ([]byte, error) {
	deck.Normalize()
	if slideIndex < 0 || slideIndex >= len(deck.Slides) {
		return nil, &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("slide index %d out of range (deck has %d slides)", slideIndex, len(deck.Slides))}
	}
	dw, dh := presentations.Dimensions(deck.Settings.Size)
	if width <= 0 {
		width = int(dw)
	}
	if height <= 0 {
		height = int(dh)
	}
	markup, err := buildSlideHTMLCached(deck, slideIndex, assetsDir, width, height, map[string]string{})
	if err != nil {
		return nil, err
	}
	return renderHTMLToPNG(ctx, []byte(markup), width, height)
}

// RenderSlidesPNG renders multiple slides from deck to PNG bytes, sharing
// in-memory media asset data URIs and reusing a single headless Chromium CDP
// session across the batch instead of spawning a cold browser per slide.
func RenderSlidesPNG(ctx context.Context, deck presentations.Deck, slideIndices []int, assetsDir string, width, height int) ([][]byte, error) {
	if len(slideIndices) == 0 {
		return nil, nil
	}
	deck.Normalize()
	dw, dh := presentations.Dimensions(deck.Settings.Size)
	if width <= 0 {
		width = int(dw)
	}
	if height <= 0 {
		height = int(dh)
	}
	for _, idx := range slideIndices {
		if idx < 0 || idx >= len(deck.Slides) {
			return nil, &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("slide index %d out of range (deck has %d slides)", idx, len(deck.Slides))}
		}
	}
	assetCache := make(map[string]string)
	markups := make([]string, len(slideIndices))
	for i, idx := range slideIndices {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m, err := buildSlideHTMLCached(deck, idx, assetsDir, width, height, assetCache)
		if err != nil {
			return nil, err
		}
		markups[i] = m
	}
	if len(markups) == 1 {
		png, err := renderHTMLToPNG(ctx, []byte(markups[0]), width, height)
		if err != nil {
			return nil, err
		}
		return [][]byte{png}, nil
	}
	if results, err := renderHTMLBatchCDP(ctx, markups, width, height); err == nil {
		return results, nil
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	results := make([][]byte, len(markups))
	for i, m := range markups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		png, err := renderHTMLToPNG(ctx, []byte(m), width, height)
		if err != nil {
			return nil, err
		}
		results[i] = png
	}
	return results, nil
}

// RasterizeSVGToPNG rasterizes raw SVG bytes into PNG at the requested width
// and height using the headless browser path. The SVG is embedded as a data URI
// inside an <img> element so embedded scripts never execute.
func RasterizeSVGToPNG(ctx context.Context, svg []byte, width, height int) ([]byte, error) {
	if len(bytes.TrimSpace(svg)) == 0 {
		return nil, &model.Error{Code: model.ErrValidation, Message: "SVG input is empty"}
	}
	if width <= 0 {
		width = 800
	}
	if height <= 0 {
		height = 600
	}
	encoded := base64.StdEncoding.EncodeToString(svg)
	markup := fmt.Sprintf(`<!doctype html>
<html>
<head>
<meta charset="utf-8">
<style>
  html, body { margin: 0; padding: 0; width: %dpx; height: %dpx; overflow: hidden; background: transparent; }
  img { display: block; width: %dpx; height: %dpx; object-fit: contain; }
</style>
</head>
<body><img src="data:image/svg+xml;base64,%s" alt=""></body>
</html>`, width, height, width, height, encoded)
	return renderHTMLToPNG(ctx, []byte(markup), width, height)
}

// BuildSlideHTML builds standalone, safe HTML for a single slide using resolved
// Theme v2 roles, variants, backgrounds, typography, and layout elements.
func BuildSlideHTML(deck presentations.Deck, slideIndex int, assetsDir string, width, height int) (string, error) {
	deck.Normalize()
	return buildSlideHTMLCached(deck, slideIndex, assetsDir, width, height, map[string]string{})
}

func buildSlideHTMLCached(deck presentations.Deck, slideIndex int, assetsDir string, width, height int, assetCache map[string]string) (string, error) {
	if slideIndex < 0 || slideIndex >= len(deck.Slides) {
		return "", &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("slide index %d out of range", slideIndex)}
	}
	dw, dh := presentations.Dimensions(deck.Settings.Size)
	if width <= 0 {
		width = int(dw)
	}
	if height <= 0 {
		height = int(dh)
	}

	slide := deck.Slides[slideIndex]
	theme := deck.Settings.Theme
	rt := presentations.ResolveTheme(theme)
	roles := presentations.ResolveSlideVariant(deck, slide)

	var els []presentations.Element
	if len(slide.Slots) > 0 || isKnownV2Layout(slide.Layout, deck.Settings.Layouts) {
		els = presentations.ResolveLayout(deck, slide, deck.Settings.Layouts)
	} else {
		els = deck.Resolved(slide)
	}

	bgCSS, scrimHTML := slideBackgroundCSS(theme, roles, slide, assetsDir, assetCache)
	headingFont := fontStack(rt.Type.Heading, "system-ui, -apple-system, sans-serif")
	bodyFont := fontStack(rt.Type.Body, "system-ui, -apple-system, sans-serif")

	scaleX := float64(width) / dw
	scaleY := float64(height) / dh
	scale := math.Min(scaleX, scaleY)

	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<style>\n")
	fmt.Fprintf(&b, "* { box-sizing: border-box; }\n")
	fmt.Fprintf(&b, "html, body { margin: 0; padding: 0; width: %dpx; height: %dpx; overflow: hidden; background: %s; color: %s; font-family: %s; }\n",
		width, height, roles.Surface, roles.OnSurface, bodyFont)
	fmt.Fprintf(&b, ".stage { position: relative; width: %.0fpx; height: %.0fpx; transform: scale(%.6f); transform-origin: top left; %s overflow: hidden; }\n",
		dw, dh, scale, bgCSS)
	b.WriteString(".el { position: absolute; overflow: hidden; }\n")
	b.WriteString(".el-text { white-space: pre-wrap; word-wrap: break-word; }\n")
	b.WriteString(".el-text p { margin: 0 0 0.35em 0; }\n")
	b.WriteString(".el-text ul, .el-text ol { margin: 0 0 0.35em 0; padding-inline-start: 1.25em; }\n")
	b.WriteString(".el-table table { width: 100%; height: 100%; border-collapse: collapse; font-size: 16px; }\n")
	b.WriteString(".el-table th, .el-table td { padding: 8px 12px; border: 1px solid rgba(128,128,128,0.25); text-align: start; }\n")
	b.WriteString("</style>\n</head>\n<body>\n<div class=\"stage\">\n")
	if scrimHTML != "" {
		b.WriteString(scrimHTML)
		b.WriteByte('\n')
	}

	for _, el := range els {
		renderElementHTML(&b, el, theme, roles, headingFont, bodyFont, assetsDir, assetCache)
	}

	b.WriteString("</div>\n</body>\n</html>\n")
	return b.String(), nil
}

var builtInV2LayoutIDs = sync.OnceValue(func() map[string]bool {
	layouts := presentations.BuiltInLayouts()
	m := make(map[string]bool, len(layouts))
	for _, l := range layouts {
		m[l.ID] = true
	}
	return m
})

func isKnownV2Layout(name string, extra map[string]presentations.LayoutDef) bool {
	if _, ok := extra[name]; ok {
		return true
	}
	return builtInV2LayoutIDs()[name]
}

func fontStack(sf *presentations.ScriptFont, fallback string) string {
	var parts []string
	if sf != nil {
		if latin := strings.TrimSpace(sf.Latin); latin != "" && pptFont.MatchString(latin) {
			parts = append(parts, fmt.Sprintf("%q", latin))
		}
		if thaana := strings.TrimSpace(sf.Thaana); thaana != "" && pptFont.MatchString(thaana) {
			parts = append(parts, fmt.Sprintf("%q", thaana))
		}
	}
	parts = append(parts, fallback)
	return strings.Join(parts, ", ")
}

func slideBackgroundCSS(theme presentations.Theme, roles presentations.ResolvedRoles, slide presentations.Slide, assetsDir string, assetCache map[string]string) (string, string) {
	bg := slide.EffectiveBackground()
	if bg == nil {
		return fmt.Sprintf("background: %s;", roles.Surface), ""
	}
	switch bg.Type {
	case "", "solid":
		c := presentations.ResolveColor(theme, roles, bg.Color, roles.Surface)
		return fmt.Sprintf("background: %s;", c), ""
	case "gradient":
		if len(bg.Stops) >= 2 {
			stops := make([]string, len(bg.Stops))
			for i, s := range bg.Stops {
				stops[i] = presentations.ResolveColor(theme, roles, s, roles.Surface)
			}
			return fmt.Sprintf("background: linear-gradient(%.0fdeg, %s);", bg.Angle, strings.Join(stops, ", ")), ""
		}
		return fmt.Sprintf("background: %s;", roles.Surface), ""
	case "image":
		css := fmt.Sprintf("background-color: %s;", roles.Surface)
		if dataURI, ok := readAssetDataURICached(assetsDir, bg.Src, assetCache); ok {
			fit := "cover"
			if bg.Fit == "contain" {
				fit = "contain"
			}
			focus := "center"
			if f := strings.TrimSpace(bg.Focus); f != "" && slideFocus.MatchString(f) {
				focus = f
			}
			css = fmt.Sprintf("background-color: %s; background-image: url('%s'); background-size: %s; background-position: %s; background-repeat: no-repeat;",
				roles.Surface, dataURI, fit, focus)
		}
		var scrim string
		if bg.Scrim != nil && bg.Scrim.Opacity > 0 {
			sc := presentations.ResolveColor(theme, roles, bg.Scrim.Color, "#000000")
			scrim = fmt.Sprintf(`<div style="position:absolute;inset:0;background:%s;opacity:%.3f;pointer-events:none;"></div>`, sc, bg.Scrim.Opacity)
		}
		return css, scrim
	default:
		return fmt.Sprintf("background: %s;", roles.Surface), ""
	}
}

var slideFocus = regexp.MustCompile(`^(?:center|top|bottom|left|right|[0-9]{1,3}%)(?: (?:center|top|bottom|left|right|[0-9]{1,3}%))?$`)

func renderElementHTML(b *strings.Builder, el presentations.Element, theme presentations.Theme, roles presentations.ResolvedRoles, headingFont, bodyFont, assetsDir string, assetCache map[string]string) {
	style := fmt.Sprintf("left:%.1fpx;top:%.1fpx;width:%.1fpx;height:%.1fpx;", el.X, el.Y, el.W, el.H)
	if el.Opacity > 0 && el.Opacity < 1 {
		style += fmt.Sprintf("opacity:%.3f;", el.Opacity)
	}
	if el.Rotation != 0 {
		style += fmt.Sprintf("transform:rotate(%.1fdeg);", el.Rotation)
	}
	if el.Radius > 0 {
		style += fmt.Sprintf("border-radius:%.1fpx;", el.Radius)
	}
	switch el.Shadow {
	case "soft":
		style += "box-shadow:0 8px 24px rgba(0,0,0,0.12);"
	case "lifted":
		style += "box-shadow:0 16px 40px rgba(0,0,0,0.22);"
	}

	switch el.Type {
	case presentations.ElementLine:
		stroke := roles.Muted
		sw := 2.0
		if el.Style != nil {
			if el.Style.Stroke != "" {
				stroke = presentations.ResolveColor(theme, roles, el.Style.Stroke, roles.Muted)
			}
			if el.Style.StrokeWidth > 0 {
				sw = el.Style.StrokeWidth
			}
		}
		fmt.Fprintf(b, `<div class="el el-line" style="%sborder-top:%.1fpx solid %s;"></div>`+"\n", style, sw, stroke)

	case presentations.ElementImage:
		if el.Frame == "circle" {
			style += "border-radius:9999px;"
		} else if el.Frame == "rounded" && el.Radius == 0 {
			style += "border-radius:12px;"
		}
		if dataURI, ok := readAssetDataURICached(assetsDir, el.Src, assetCache); ok {
			fit := "cover"
			if el.Fit == "contain" || el.Fit == "fill" {
				fit = el.Fit
			}
			focus := "center"
			if slideFocus.MatchString(el.Focus) {
				focus = el.Focus
			}
			fmt.Fprintf(b, `<div class="el el-image" style="%s"><img src="%s" alt="%s" style="width:100%%;height:100%%;object-fit:%s;object-position:%s;display:block;"></div>`+"\n",
				style, dataURI, html.EscapeString(el.Alt), fit, focus)
		} else {
			fmt.Fprintf(b, `<div class="el el-image" style="%sbackground:%s;display:flex;align-items:center;justify-content:center;color:%s;font-size:14px;">%s</div>`+"\n",
				style, roles.SurfaceAlt, roles.Muted, html.EscapeString(el.Alt))
		}

	case presentations.ElementIcon:
		color := roles.Primary
		if el.Style != nil && el.Style.Color != "" {
			color = presentations.ResolveColor(theme, roles, el.Style.Color, roles.Primary)
		}
		fmt.Fprintf(b, `<div class="el el-icon" style="%sdisplay:flex;align-items:center;justify-content:center;color:%s;font-weight:700;font-size:14px;">%s</div>`+"\n",
			style, color, html.EscapeString(el.Icon))

	case presentations.ElementTable:
		fmt.Fprintf(b, `<div class="el el-table" style="%s"><table>`, style)
		for rIdx, row := range el.Table {
			b.WriteString("<tr>")
			tag := "td"
			cellStyle := ""
			if rIdx == 0 {
				tag = "th"
				cellStyle = fmt.Sprintf(` style="background:%s;color:%s;"`, roles.SurfaceAlt, roles.OnSurface)
			}
			for _, cell := range row {
				fmt.Fprintf(b, `<%s%s dir="auto">%s</%s>`, tag, cellStyle, html.EscapeString(cell), tag)
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</table></div>\n")

	case presentations.ElementChart:
		fmt.Fprintf(b, `<div class="el el-chart" style="%sbackground:%s;border-radius:10px;padding:12px;display:flex;align-items:center;justify-content:center;color:%s;font-size:16px;">`,
			style, roles.SurfaceAlt, roles.OnSurface)
		label := "Chart"
		if el.Chart != nil && el.Chart.Title != "" {
			label = el.Chart.Title
		}
		b.WriteString(html.EscapeString(label))
		b.WriteString("</div>\n")

	case presentations.ElementShape:
		fill := roles.SurfaceAlt
		if el.Style != nil && el.Style.Fill != "" {
			fill = presentations.ResolveColor(theme, roles, el.Style.Fill, roles.SurfaceAlt)
		}
		style += fmt.Sprintf("background:%s;", fill)
		if el.Style != nil && el.Style.Stroke != "" {
			stroke := presentations.ResolveColor(theme, roles, el.Style.Stroke, roles.Muted)
			sw := el.Style.StrokeWidth
			if sw <= 0 {
				sw = 1
			}
			style += fmt.Sprintf("border:%.1fpx solid %s;", sw, stroke)
		}
		if el.Shape == "ellipse" {
			style += "border-radius:9999px;"
		}
		if el.Text == "" {
			fmt.Fprintf(b, `<div class="el el-shape" style="%s"></div>`+"\n", style)
			return
		}
		style += "display:flex;align-items:center;justify-content:center;"
		fallthrough
	case presentations.ElementText:
		color := roles.OnSurface
		fontSize := 22.0
		align := "start"
		fontFam := bodyFont
		weight := "400"
		italic := "normal"
		if el.Style != nil {
			if el.Style.Color != "" {
				color = presentations.ResolveColor(theme, roles, el.Style.Color, roles.OnSurface)
			}
			if el.Style.FontSize > 0 {
				fontSize = el.Style.FontSize
			}
			if el.Style.Align != "" {
				align = el.Style.Align
			}
			if el.Style.Bold {
				weight = "700"
				fontFam = headingFont
			}
			if pptFont.MatchString(el.Style.FontFamily) {
				fontFam = "'" + el.Style.FontFamily + "', " + fontFam
			}
			if el.Style.Italic {
				italic = "italic"
			}
			if el.Type == presentations.ElementText && el.Style.Fill != "" {
				fill := presentations.ResolveColor(theme, roles, el.Style.Fill, "transparent")
				style += fmt.Sprintf("background:%s;padding:12px;", fill)
			}
		}
		lineH := 1.35
		if presentations.HasThaana(el.Text) {
			lineH = 1.65
		}
		style += fmt.Sprintf("color:%s;font-size:%.1fpx;text-align:%s;font-family:%s;font-weight:%s;font-style:%s;line-height:%.2f;",
			color, fontSize, align, html.EscapeString(fontFam), weight, italic, lineH)
		fmt.Fprintf(b, `<div class="el el-text" dir="auto" style="%s">%s</div>`+"\n", style, renderSlideTextHTML(el.Text))
	}
}

func renderSlideTextHTML(text string) string {
	ps := presentations.Paragraphs(text)
	if len(ps) == 0 {
		return html.EscapeString(text)
	}
	var b strings.Builder
	inList := ""
	closeList := func() {
		if inList != "" {
			fmt.Fprintf(&b, "</%s>", inList)
			inList = ""
		}
	}
	for _, p := range ps {
		switch p.List {
		case "bullet":
			if inList != "ul" {
				closeList()
				b.WriteString("<ul>")
				inList = "ul"
			}
			fmt.Fprintf(&b, `<li dir="auto">%s</li>`, html.EscapeString(p.Plain()))
		case "number":
			if inList != "ol" {
				closeList()
				b.WriteString("<ol>")
				inList = "ol"
			}
			fmt.Fprintf(&b, `<li dir="auto">%s</li>`, html.EscapeString(p.Plain()))
		default:
			closeList()
			fmt.Fprintf(&b, `<p dir="auto">%s</p>`, html.EscapeString(p.Plain()))
		}
	}
	closeList()
	return b.String()
}

func readAssetDataURI(assetsDir, src string) (string, bool) {
	return readAssetDataURICached(assetsDir, src, nil)
}

func readAssetDataURICached(assetsDir, src string, cache map[string]string) (string, bool) {
	if strings.TrimSpace(assetsDir) == "" || strings.TrimSpace(src) == "" {
		return "", false
	}
	if cache != nil {
		if cached, ok := cache[src]; ok {
			return cached, cached != ""
		}
	}
	if err := presentations.ValidateAssetPath(src); err != nil {
		if cache != nil {
			cache[src] = ""
		}
		return "", false
	}
	relPath := strings.TrimPrefix(path.Clean(src), "assets/")
	fullPath := filepath.Join(assetsDir, filepath.FromSlash(relPath))
	if info, err := os.Stat(fullPath); err != nil || info.Size() <= 0 || info.Size() > maxSlideAssetBytes {
		if cache != nil {
			cache[src] = ""
		}
		return "", false
	}
	data, err := os.ReadFile(fullPath)
	if err != nil || len(data) == 0 || len(data) > maxSlideAssetBytes {
		if cache != nil {
			cache[src] = ""
		}
		return "", false
	}
	mime := "application/octet-stream"
	switch strings.ToLower(filepath.Ext(fullPath)) {
	case ".png":
		mime = "image/png"
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".gif":
		mime = "image/gif"
	case ".webp":
		mime = "image/webp"
	case ".svg":
		mime = "image/svg+xml"
	}
	prefix := "data:" + mime + ";base64,"
	var out strings.Builder
	out.Grow(len(prefix) + base64.StdEncoding.EncodedLen(len(data)))
	out.WriteString(prefix)
	enc := base64.NewEncoder(base64.StdEncoding, &out)
	_, _ = enc.Write(data)
	_ = enc.Close()
	uri := out.String()
	if cache != nil {
		cache[src] = uri
	}
	return uri, true
}

func renderHTMLToPNG(ctx context.Context, markup []byte, width, height int) ([]byte, error) {
	browser, err := findHeadlessBrowser()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "edzet-slide-render-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	source := filepath.Join(dir, "slide.html")
	if err := os.WriteFile(source, markup, 0600); err != nil {
		return nil, err
	}
	output := filepath.Join(dir, "slide.png")
	profile := filepath.Join(dir, "profile")
	if err := os.Mkdir(profile, 0700); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, slideRenderTimeout)
	defer cancel()

	args := []string{
		"--headless",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--mute-audio",
		"--hide-scrollbars",
		"--force-device-scale-factor=1",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--user-data-dir=" + profile,
		"--screenshot=" + output,
		slideFileURL(source),
	}

	cmd := exec.CommandContext(ctx, browser, args...)
	cmd.Dir = dir
	cmd.Env = headlessBrowserEnv(dir)
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "headless slide renderer timed out"}
		}
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "headless slide renderer failed to capture PNG"}
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "headless slide renderer produced no PNG output"}
	}
	if len(data) < len(pngSignature) || !bytes.HasPrefix(data, pngSignature) {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "headless slide renderer produced an invalid PNG"}
	}
	return data, nil
}

func slideFileURL(p string) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

func headlessBrowserEnv(dir string) []string {
	keep := []string{
		"PATH", "LANG", "LC_ALL", "LC_CTYPE", "FONTCONFIG_PATH", "FONTCONFIG_FILE",
		"XDG_DATA_DIRS", "XDG_RUNTIME_DIR",
		"SystemRoot", "SYSTEMROOT", "windir", "SystemDrive", "ProgramFiles", "ProgramFiles(x86)",
		"ProgramW6432", "CommonProgramFiles", "ProgramData", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	}
	env := []string{"TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	if runtime.GOOS == "windows" {
		env = append(env, "LOCALAPPDATA="+dir, "APPDATA="+dir, "USERPROFILE="+dir)
	} else {
		env = append(env, "HOME="+dir)
	}
	for _, name := range keep {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

var headlessBrowserCache struct {
	mu      sync.Mutex
	key     string
	path    string
	err     error
	expires time.Time
}

func findHeadlessBrowser() (string, error) {
	if override := strings.TrimSpace(legacy.Getenv("PDF_BROWSER")); override != "" {
		if !filepath.IsAbs(override) {
			return "", &model.Error{Code: model.ErrValidation, Message: "EDZET_PDF_BROWSER must be an absolute path to a browser executable"}
		}
		if isExecutableFile(override) {
			return override, nil
		}
		return "", &model.Error{Code: model.ErrUnavailable, Message: "EDZET_PDF_BROWSER does not name an executable browser"}
	}
	cacheKey := os.Getenv("PATH")
	now := time.Now()
	headlessBrowserCache.mu.Lock()
	if headlessBrowserCache.key == cacheKey && now.Before(headlessBrowserCache.expires) {
		p, err := headlessBrowserCache.path, headlessBrowserCache.err
		headlessBrowserCache.mu.Unlock()
		return p, err
	}
	headlessBrowserCache.mu.Unlock()

	var found string
	for _, name := range headlessBrowserCommands() {
		if p, err := exec.LookPath(name); err == nil && filepath.IsAbs(p) {
			found = p
			break
		}
	}
	if found == "" {
		for _, p := range headlessBrowserPaths() {
			if isExecutableFile(p) {
				found = p
				break
			}
		}
	}
	var findErr error
	if found == "" {
		findErr = &model.Error{
			Code:    model.ErrUnavailable,
			Message: "Slide PNG rendering requires Google Chrome, Microsoft Edge, or Chromium installed locally (or set EDZET_PDF_BROWSER).",
		}
	}
	headlessBrowserCache.mu.Lock()
	headlessBrowserCache.key = cacheKey
	headlessBrowserCache.path = found
	headlessBrowserCache.err = findErr
	headlessBrowserCache.expires = now.Add(30 * time.Second)
	headlessBrowserCache.mu.Unlock()
	return found, findErr
}

func headlessBrowserCommands() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"msedge.exe", "chrome.exe", "chromium.exe", "brave.exe"}
	case "darwin":
		return nil
	default:
		return []string{
			"chromium", "chromium-browser", "google-chrome-stable", "google-chrome",
			"microsoft-edge-stable", "microsoft-edge", "brave-browser",
		}
	}
}

func headlessBrowserPaths() []string {
	switch runtime.GOOS {
	case "windows":
		var paths []string
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base == "" || !filepath.IsAbs(base) {
				continue
			}
			paths = append(paths,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Chromium", "Application", "chrome.exe"),
				filepath.Join(base, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			)
		}
		return paths
	case "darwin":
		paths := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Arc.app/Contents/MacOS/Arc",
			"/Applications/Vivaldi.app/Contents/MacOS/Vivaldi",
			"/Applications/Opera.app/Contents/MacOS/Opera",
		}
		if home, err := os.UserHomeDir(); err == nil {
			cache := filepath.Join(home, "Library", "Caches", "ms-playwright", "chromium*")
			for _, pattern := range []string{"*/chrome-headless-shell", "*/headless_shell", "*/Chromium.app/Contents/MacOS/Chromium", "Chromium.app/Contents/MacOS/Chromium", "*/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"} {
				matches, _ := filepath.Glob(filepath.Join(cache, pattern))
				for i := len(matches) - 1; i >= 0; i-- {
					paths = append(paths, matches[i])
				}
			}
		}
		return paths
	default:
		return []string{"/snap/bin/chromium", "/usr/lib/chromium/chromium", "/opt/google/chrome/chrome", "/opt/microsoft/msedge/msedge"}
	}
}

func isExecutableFile(p string) bool {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0
}
