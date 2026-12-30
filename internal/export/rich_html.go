package export

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"html/template"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"edzet/internal/docmodel"
	"edzet/internal/fonts"
	"edzet/internal/vault"
)

// htmlMode selects how a rich document is laid out.
type htmlMode int

const (
	// modeFlow is the HTML export: continuous flow, one header and footer,
	// and @page rules so a browser prints it at the document's page size.
	modeFlow htmlMode = iota
	// modePagedInjected lays out fixed pages for the WebKit PDF engine,
	// which injects the paginator itself with page JavaScript turned off.
	modePagedInjected
	// modePagedScript inlines the paginator for Chromium, allowed by a
	// script-src hash in the Content-Security-Policy.
	modePagedScript
)

var paginateScriptHash = sync.OnceValue(func() string {
	sum := sha256.Sum256([]byte(docmodel.PaginateJS()))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
})

var richPage = template.Must(template.New("rich").Parse(`<!doctype html>
<html lang="{{.Language}}" dir="{{.Direction}}">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline';{{if .ScriptHash}} script-src '{{.ScriptHash}}';{{end}} base-uri 'none'; form-action 'none'; font-src data:">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{if .HeadTags}}{{.HeadTags}}
{{end}}<style>
{{.BaseCSS}}
</style>
<style>
{{.LayoutCSS}}
</style>
<style>
{{.PageCSS}}
</style>
{{if .DesignCSS}}<style>
  body { print-color-adjust: exact; -webkit-print-color-adjust: exact; }
{{.DesignCSS}}
</style>
{{end}}</head>
<body>
{{if .Paged}}<template id="ez-pages" data-config="{{.Config}}"{{if .Script}} data-auto="true"{{end}}>{{.Bands}}</template>
{{end}}{{.Body}}
{{if .Script}}<script>{{.Script}}</script>
{{end}}</body>
</html>
`))

type richHTMLOpts struct {
	bodyOverride         string
	omitBands            map[string]bool
	chargeMediaOnce      bool
	remote               bool
	preDesignCSS         *string
	preDesignPageIgnored bool
	preHeadHTML          *string
	preLayoutCSS         string
	sharedMedia          *embeddedMediaShared
}

// richHTML renders a dialect-2 (or laid-out) document through docmodel.
func richHTML(d Document, headHTML string, mode htmlMode) ([]byte, []docmodel.Warning, error) {
	return richHTMLFromModel(d, d.model(), headHTML, mode, richHTMLOpts{})
}

func richHTMLFromModel(d Document, m *richModel, headHTML string, mode htmlMode, ro richHTMLOpts) ([]byte, []docmodel.Warning, error) {
	bodyOverride := ro.bodyOverride
	omitBands := ro.omitBands
	var design string
	warnings := append([]docmodel.Warning(nil), m.warnings...)
	if ro.preDesignCSS != nil {
		design = *ro.preDesignCSS
		if ro.preDesignPageIgnored {
			warnings = append(warnings, docmodel.Warning{Code: "design_page_ignored", Message: "@page in the design CSS is ignored; set the page in the document layout"})
		}
	} else {
		if d.HTMLCSS != nil {
			var err error
			design, err = SanitizeCSS(*d.HTMLCSS)
			if err != nil {
				return nil, nil, err
			}
		}
		// Page geometry of a rich document comes from its layout only. A classic
		// document without a layout reaches here for paged output, where its
		// saved @page rules are left alone.
		if !m.legacy {
			if stripped, found := stripPageRules(design); found {
				design = stripped
				warnings = append(warnings, docmodel.Warning{Code: "design_page_ignored", Message: "@page in the design CSS is ignored; set the page in the document layout"})
			}
		}
	}
	title := d.Title
	if d.MergeValues != nil && strings.Contains(title, "{{") {
		var tw []docmodel.Warning
		title, tw = docmodel.ResolveMergeText(title, d.MergeValues)
		if d.WarnUnresolvedMerge {
			warnings = append(warnings, tw...)
		}
	}
	opts := docmodel.HTMLOptions{
		Title:               title,
		Date:                d.Date,
		Bands:               mode == modeFlow && len(omitBands) == 0,
		MergeValues:         d.MergeValues,
		WarnUnresolvedMerge: d.WarnUnresolvedMerge,
		Citations:           d.Citations,
	}
	body := bodyOverride
	if body == "" {
		var w []docmodel.Warning
		body, w = docmodel.HTML(m.res, opts)
		warnings = append(warnings, w...)
	}
	if strings.TrimSpace(d.RenderedHTML) != "" && bodyOverride == "" {
		// The webview rendered the body with the TypeScript docmodel because
		// a plugin changed the Markdown or how it renders. Go sanitizes it
		// again; the page CSS still comes from Go's own resolve.
		body = SanitizeHTML(d.RenderedHTML)
	}
	media := &embeddedMedia{disk: d.Media, remaining: maxEmbeddedMedia, chargeOnce: ro.chargeMediaOnce || ro.remote, shared: ro.sharedMedia}
	if mode != modeFlow {
		media = &embeddedMedia{disk: d.Media, remaining: maxPDFMedia, perImage: maxPDFImage, chargeOnce: ro.chargeMediaOnce || ro.remote, shared: ro.sharedMedia}
	}
	if ro.remote {
		media.maxEdge = remoteImageMaxEdge
	}
	body, missing := inlineImages(body, media)
	for _, name := range missing {
		warnings = append(warnings, docmodel.Warning{Code: "image_skipped", Message: "image " + name + " is missing, unsupported or over the size budget"})
	}

	layout := m.doc.Layout
	dir := m.doc.Direction
	if dir != "rtl" && dir != "ltr" {
		dir = "auto"
	}
	layoutCSS := ro.preLayoutCSS
	if layoutCSS == "" {
		layoutCSS = docmodel.CSS(m.res)
	}
	fontCSS := fonts.DocumentCSS()
	if ro.remote {
		fontCSS = fonts.DocumentCSSFor(title + "\n" + body + "\n" + layoutCSS + "\n" + design)
	}
	sanitizedHead := ""
	if ro.preHeadHTML != nil {
		sanitizedHead = *ro.preHeadHTML
	} else {
		sanitizedHead = SanitizeHeadHTML(headHTML)
	}
	data := struct {
		Language, Direction, Title  string
		HeadTags                    template.HTML
		BaseCSS, LayoutCSS, PageCSS template.CSS
		DesignCSS                   template.CSS
		Paged                       bool
		Config                      string
		Bands, Body                 template.HTML
		Script                      template.JS
		ScriptHash                  string
	}{
		Language:  d.Language,
		Direction: dir,
		Title:     title,
		HeadTags:  template.HTML(sanitizedHead),
		BaseCSS:   template.CSS(fontCSS + docmodel.DocumentCSS()),
		LayoutCSS: template.CSS(layoutCSS),
		DesignCSS: template.CSS(design),
		Body:      template.HTML(body),
	}
	if data.Language == "" {
		data.Language = "dv"
	}
	if mode == modeFlow {
		data.PageCSS = template.CSS(flowPageCSS(layout.Page, m.doc.Direction == "rtl"))
	} else {
		data.Paged = true
		data.PageCSS = template.CSS(pagedCSS(layout.Page))
		cfg := pageConfig(layout, m.doc.Direction, media)
		if d.MergeValues != nil && layout.Watermark != nil && strings.Contains(layout.Watermark.Text, "{{") {
			wmText, wmw := docmodel.ResolveMergeText(layout.Watermark.Text, d.MergeValues)
			if d.WarnUnresolvedMerge {
				warnings = append(warnings, wmw...)
			}
			if wmMap, ok := cfg["watermark"].(map[string]any); ok {
				wmMap["text"] = wmText
			}
		}
		raw, _ := json.Marshal(cfg)
		data.Config = string(raw)
		bands, bw := bandTemplates(m.res, opts, media, omitBands)
		warnings = append(warnings, bw...)
		data.Bands = template.HTML(bands)
		if mode == modePagedScript {
			data.Script = template.JS(docmodel.PaginateJS())
			data.ScriptHash = paginateScriptHash()
		}
	}
	var out strings.Builder
	if err := richPage.Execute(&out, data); err != nil {
		return nil, nil, err
	}
	return []byte(out.String()), warnings, nil
}

// stripPageRules removes every @page rule, margin boxes included, from
// sanitized CSS. Comments and strings are skipped so their braces do not count.
func stripPageRules(css string) (string, bool) {
	src := cssComment.ReplaceAllString(css, " ")
	var out strings.Builder
	found, last := false, 0
	for _, at := range pageRule.FindAllStringIndex(src, -1) {
		if at[0] < last {
			continue
		}
		depth, quote, end := 0, byte(0), len(src)
	scan:
		for i := at[1]; i < len(src); i++ {
			switch c := src[i]; {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '{':
				depth++
			case c == '}':
				if depth--; depth <= 0 {
					end = i + 1
					break scan
				}
			}
		}
		out.WriteString(src[last:at[0]])
		last, found = end, true
	}
	if !found {
		return css, false
	}
	out.WriteString(src[last:])
	return strings.TrimSpace(out.String()), true
}

var pageRule = regexp.MustCompile(`(?i)@page\b`)

var imgSrc = regexp.MustCompile(`<img class="ez-img" src="([^"]*)"`)

// inlineImages swaps vault image paths for data URIs. An image that cannot
// be embedded loses its src, so the page never reaches for the network.
func inlineImages(body string, media *embeddedMedia) (string, []string) {
	var missing []string
	out := imgSrc.ReplaceAllStringFunc(body, func(tag string) string {
		src := html.UnescapeString(imgSrc.FindStringSubmatch(tag)[1])
		name := unescapePath(src)
		for strings.HasPrefix(name, "./") {
			name = strings.TrimPrefix(name, "./")
		}
		uri := ""
		if kind, ok := vault.MediaPath(name); ok && media.disk != nil {
			uri = media.image(name, kind)
		}
		if uri == "" {
			missing = append(missing, name)
			return `<img class="ez-img" data-ez-missing="` + html.EscapeString(name) + `"`
		}
		return `<img class="ez-img" src="` + uri + `"`
	})
	return out, missing
}

func pt(twips int) string { return strconv.FormatFloat(float64(twips)/20, 'f', -1, 64) + "pt" }

// flowPageCSS sets the print page for the HTML export, plus a named page for
// every built-in size so sections with their own size print on it.
func flowPageCSS(p docmodel.Page, rtl bool) string {
	left, right := p.Margins.Start, p.Margins.End
	if rtl {
		left, right = right, left
	}
	var b strings.Builder
	b.WriteString("@page { size: " + pt(p.Width) + " " + pt(p.Height) + "; margin: " + pt(p.Margins.Top) + " " + pt(right) + " " + pt(p.Margins.Bottom) + " " + pt(left) + "; }\n")
	for _, size := range []string{"A3", "A4", "A5", "B5", "Letter", "Legal"} {
		for _, o := range []string{"portrait", "landscape"} {
			name := "ez-" + strings.ToLower(size) + "-" + o
			b.WriteString("@page " + name + " { size: " + size + " " + o + "; }\n")
			sel := `.ez-section[data-ez-size="` + size + `"]`
			if o == "landscape" {
				sel += `[data-ez-orientation="landscape"]`
			} else {
				sel += `:not([data-ez-orientation="landscape"])`
			}
			b.WriteString(sel + " { page: " + name + "; }\n")
		}
	}
	b.WriteString(".ez-section[data-ez-orientation=\"landscape\"]:not([data-ez-size]) { page: ez-landscape; }\n@page ez-landscape { size: landscape; }\n")
	b.WriteString("body { margin: 0; }\n@media screen { body > .ez-doc { max-width: calc(" + pt(p.Width) + " - " + pt(p.Margins.Start+p.Margins.End) + "); margin: 0 auto; padding: 1rem; } }\n")
	b.WriteString(".ez-header, .ez-footer, .ez-merge-band-header, .ez-merge-band-footer { display: flex; gap: 1em; }\n.ez-header > *, .ez-footer > *, .ez-merge-band-header > *, .ez-merge-band-footer > * { flex: 1; }\n.ez-band-center { text-align: center; }\n.ez-band-end { text-align: end; }\n.ez-header[data-ez-rule=\"true\"], .ez-merge-band-header[data-ez-rule=\"true\"] { border-block-end: 0.75pt solid; }\n.ez-footer[data-ez-rule=\"true\"], .ez-merge-band-footer[data-ez-rule=\"true\"] { border-block-start: 0.75pt solid; }\n.ez-section[data-ez-break=\"next\"] + .ez-section { break-before: page; page-break-before: always; }\n")
	return b.String()
}

func pagedCSS(p docmodel.Page) string {
	return "@page { size: " + pt(p.Width) + " " + pt(p.Height) + "; margin: 0; }\n" +
		"html, body { margin: 0; padding: 0; }\n" +
		".ez-pages { margin: 0; padding: 0; }\n" +
		".ez-page { background: var(--ez-page-background, #ffffff); }\n" +
		".ez-page:last-child { break-after: auto !important; page-break-after: auto !important; }\n" +
		".ez-page-header, .ez-page-footer { display: block; }\n" +
		".ez-page-header > .ez-header, .ez-page-footer > .ez-footer, .ez-merge-band-header, .ez-merge-band-footer { display: flex; gap: 1em; }\n" +
		".ez-page-header > * > *, .ez-page-footer > * > *, .ez-merge-band-header > *, .ez-merge-band-footer > * { flex: 1; }\n" +
		".ez-band-center { text-align: center; }\n.ez-band-end { text-align: end; }\n" +
		".ez-header[data-ez-rule=\"true\"], .ez-merge-band-header[data-ez-rule=\"true\"] { border-block-end: 0.75pt solid; }\n.ez-footer[data-ez-rule=\"true\"], .ez-merge-band-footer[data-ez-rule=\"true\"] { border-block-start: 0.75pt solid; }\n" +
		".ez-page-footnotes { margin-block-start: 0.5em; }\n"
}

// pageConfig is the paginator config for a layout (lengths in twips).
func pageConfig(l docmodel.Layout, direction string, media *embeddedMedia) map[string]any {
	p := l.Page
	tw := func(v int) string { return strconv.Itoa(v) + "tw" }
	cfg := map[string]any{
		"width":  tw(p.Width),
		"height": tw(p.Height),
		"margin": map[string]string{
			"top": tw(p.Margins.Top), "end": tw(p.Margins.End),
			"bottom": tw(p.Margins.Bottom), "start": tw(p.Margins.Start),
		},
		"headerOffset":   tw(p.Margins.Header),
		"footerOffset":   tw(p.Margins.Footer),
		"differentFirst": hasLayoutBandVariant(l, "first"),
		"evenOdd":        hasLayoutBandVariant(l, "even"),
		"pageStart":      max(1, l.Numbering.Pages.Start),
		"pageFormat":     l.Numbering.Pages.Format,
	}
	if direction == "rtl" || direction == "ltr" {
		cfg["direction"] = direction
	}
	if p.Columns.Count > 1 {
		cfg["columns"] = p.Columns.Count
		cfg["gap"] = tw(p.Columns.Gap)
		cfg["rule"] = p.Columns.Rule
	}
	if p.Border != nil {
		if b, ok := docmodel.ParseBorder(p.Border.Line); ok && !b.None {
			cfg["border"] = b.CSS()
		}
	}
	if wm := l.Watermark; wm != nil {
		out := map[string]any{}
		if wm.Text != "" {
			out["text"] = wm.Text
		}
		if wm.Image != "" {
			name := unescapePath(wm.Image)
			if kind, ok := vault.MediaPath(name); ok && media.disk != nil {
				if uri := media.image(name, kind); uri != "" {
					out["image"] = uri
				}
			}
		}
		if wm.Opacity > 0 {
			out["opacity"] = wm.Opacity
		}
		if wm.Angle != 0 {
			out["angle"] = wm.Angle
		}
		if wm.Color != "" {
			out["color"] = wm.Color
		}
		if len(out) > 0 {
			cfg["watermark"] = out
		}
	}
	return cfg
}

func hasLayoutBandVariant(l docmodel.Layout, name string) bool {
	if l.Headers[name] != nil || l.Footers[name] != nil {
		return true
	}
	suffix := "_" + name
	for k, b := range l.Headers {
		if b != nil && strings.HasSuffix(k, suffix) {
			return true
		}
	}
	for k, b := range l.Footers {
		if b != nil && strings.HasSuffix(k, suffix) {
			return true
		}
	}
	return false
}

func orderedLayoutBandKeys(bands map[string]*docmodel.Band) []string {
	var out, extra []string
	for _, k := range []string{"default", "first", "even"} {
		if _, ok := bands[k]; ok {
			out = append(out, k)
		}
	}
	for k := range bands {
		if k != "default" && k != "first" && k != "even" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

// bandTemplates renders every header and footer variant (including named and
// per-record bands) as `<div data-ez-band="header:first">…</div>` for the
// paginator.
func bandTemplates(res *docmodel.Resolved, opts docmodel.HTMLOptions, media *embeddedMedia, omitBands map[string]bool) (string, []docmodel.Warning) {
	var out strings.Builder
	var warnings []docmodel.Warning
	l := res.Doc.Layout
	for _, kind := range []string{"header", "footer"} {
		if omitBands[kind] {
			continue
		}
		bands := l.Headers
		if kind == "footer" {
			bands = l.Footers
		}
		for _, variant := range orderedLayoutBandKeys(bands) {
			band := bands[variant]
			if band == nil {
				continue
			}
			if band.None {
				out.WriteString(`<div data-ez-band="` + kind + ":" + html.EscapeString(variant) + `" data-ez-none="true"></div>`)
				continue
			}
			doc := *res.Doc
			doc.Blocks = nil
			doc.Layout.Headers, doc.Layout.Footers = nil, nil
			one := map[string]*docmodel.Band{"default": band}
			if kind == "header" {
				doc.Layout.Headers = one
			} else {
				doc.Layout.Footers = one
			}
			r := *res
			r.Doc = &doc
			o := opts
			o.Bands = true
			markup, w := docmodel.HTML(&r, o)
			warnings = append(warnings, w...)
			markup, _ = inlineImages(markup, media)
			start := strings.Index(markup, "<"+kind)
			end := strings.LastIndex(markup, "</"+kind+">")
			if start < 0 || end < start {
				continue
			}
			out.WriteString(`<div data-ez-band="` + kind + ":" + html.EscapeString(variant) + `">` + markup[start:end+len(kind)+3] + `</div>`)
		}
	}
	return out.String(), warnings
}
