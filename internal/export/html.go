package export

import (
	"bytes"
	"html/template"
	"strings"

	"edzet/internal/fonts"
)

var page = template.Must(template.New("document").Parse(`<!doctype html>
<html lang="{{.Language}}" dir="{{.Direction}}">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; font-src data:">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{if .HeadTags}}{{.HeadTags}}
{{end}}<style>
{{.FontCSS}}
  :root { --writing-font: {{.WritingFont}}; }
  @page { size: A4; }
  body { font-family: var(--writing-font); font-size: 12pt; line-height: 1.8; margin: 0 auto; max-width: 44rem; }
  main { padding-inline: 1rem; overflow-wrap: anywhere; }
  {{if eq .Language "dv"}}h1, h2, h3, h4, h5, h6 { font-family: "MV Waheed", var(--writing-font); }{{end}}
  h1, h2 { line-height: 1.4; break-after: avoid; }
  h1 { font-size: 1.65em; }
  h2 { font-size: 1.25em; }
  .vault-image { display: block; max-width: 100%; max-height: 200mm; object-fit: contain; border-radius: 4px; break-inside: avoid; }
  .media-caption { color: #555; font-size: .9em; }
  p, dd { orphans: 2; widows: 2; }
  dd, .closing, .literal-html { white-space: pre-wrap; }
  h3, h4, h5, h6 { line-height: 1.4; break-after: avoid; }
  ul, ol { padding-inline-start: 1.5em; padding-inline-end: 0; }
  li { text-align: start; }
  ul > li:has(> input[type="checkbox"]), ul > li:has(> p > input[type="checkbox"]) { list-style: none; }
  blockquote { border-inline-start: 2px solid #aaa; margin-inline: 0; padding-inline-start: .75em; }
  hr { border: 0; border-block-start: 1px solid #aaa; }
  table { border-collapse: collapse; max-width: 100%; }
  th, td { border: 1px solid #ccc; padding: .25em .55em; text-align: start; }
  pre { direction: ltr; unicode-bidi: isolate; white-space: pre-wrap; text-align: left; padding: .5em; background: #f5f5f5; }
  code { direction: ltr; unicode-bidi: isolate; font-family: monospace; }
  mark { color: inherit; background: #fde7a1; print-color-adjust: exact; -webkit-print-color-adjust: exact; }
  dl { margin-block: 1em 1.5em; }
  dt { font-weight: bold; }
  dd { margin-inline: 0; margin-block: 0 .5em; }
  .official header { border-block-end: 1px solid; margin-block-end: 1.5em; }
  .closing { margin-block-start: 2em; }
  @media screen { main { padding-block: 1rem; } }
</style>
{{if .CustomCSS}}<style>
  body { print-color-adjust: exact; -webkit-print-color-adjust: exact; }
{{.CustomCSS}}
</style>
{{end}}</head>
<body><main class="{{.Variant}}">
<header>{{if .Title}}<h1{{if .AutoDirection}} dir="auto"{{end}}>{{.Title}}</h1>{{end}}
{{if .Metadata}}<dl>{{range .Metadata}}<dt>{{.Label}}</dt><dd{{if $.AutoDirection}} dir="auto"{{end}}>{{.Text}}</dd>{{end}}</dl>{{end}}</header>
{{if .PreRenderedHTML}}{{.PreRenderedHTML}}{{else}}{{range .Blocks}}{{if .Heading}}<h2{{if $.AutoDirection}} dir="auto"{{end}}>{{.Text}}</h2>{{else if .Closing}}<p{{if $.AutoDirection}} dir="auto"{{end}} class="closing">{{.Text}}</p>{{else}}{{.HTML}}{{end}}
{{end}}{{end}}</main></body>
</html>
`))

func HTML(d Document) ([]byte, error) {
	return HTMLWithHead(d, "")
}

// HTMLWithHead renders like HTML and adds head tags that plugins supplied
// through the html:head filter. Only inert meta and link tags survive
// SanitizeHeadHTML, so the page's Content-Security-Policy stays in force.
func HTMLWithHead(d Document, headHTML string) ([]byte, error) {
	return htmlWithPrepared(d, headHTML, nil, nil, nil)
}

func htmlWithPrepared(d Document, headHTML string, preCSS, preHead *string, sharedMedia *embeddedMediaShared) ([]byte, error) {
	var css string
	if preCSS != nil {
		css = *preCSS
	} else if d.HTMLCSS != nil {
		var err error
		css, err = SanitizeCSS(*d.HTMLCSS)
		if err != nil {
			return nil, err
		}
	}
	markdownRenderer := manuscriptMarkdown.Renderer()
	if d.Media != nil {
		markdownRenderer = newManuscriptRenderer(&embeddedMedia{disk: d.Media, remaining: maxEmbeddedMedia, shared: sharedMedia})
	}
	sanitizedHead := ""
	if preHead != nil {
		sanitizedHead = *preHead
	} else {
		sanitizedHead = SanitizeHeadHTML(headHTML)
	}
	type htmlBlock struct {
		Block
		HTML template.HTML
	}
	data := struct {
		Document
		Blocks          []htmlBlock
		PreRenderedHTML template.HTML
		HeadTags        template.HTML
		CustomCSS       template.CSS
		WritingFont     template.CSS
		FontCSS         template.CSS
	}{
		Document:    d,
		Blocks:      make([]htmlBlock, 0, len(d.Blocks)),
		CustomCSS:   template.CSS(css),
		WritingFont: template.CSS(d.Typography.Stack()),
		FontCSS:     template.CSS(fonts.DocumentCSS()),
		HeadTags:    template.HTML(sanitizedHead),
	}
	if strings.TrimSpace(d.RenderedHTML) != "" {
		data.PreRenderedHTML = template.HTML(SanitizeHTML(d.RenderedHTML))
	} else {
		for _, block := range d.Blocks {
			entry := htmlBlock{Block: block}
			if block.Heading == 0 && !block.Closing {
				var err error
				entry.HTML, err = markdownHTML(markdownRenderer, block.Text)
				if err != nil {
					return nil, err
				}
			}
			data.Blocks = append(data.Blocks, entry)
		}
	}
	var out bytes.Buffer
	err := page.Execute(&out, data)
	return out.Bytes(), err
}
