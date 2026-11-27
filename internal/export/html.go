package export

import (
	"bytes"
	"html/template"
)

var page = template.Must(template.New("document").Parse(`<!doctype html>
<html lang="{{.Language}}" dir="{{.Direction}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
  @page { size: A4; }
  body { font-family: ` + fontStack + `; font-size: 12pt; line-height: 1.8; margin: 0 auto; max-width: 44rem; }
  main { padding-inline: 1rem; overflow-wrap: anywhere; }
  h1, h2 { line-height: 1.4; break-after: avoid; }
  h1 { font-size: 1.65em; }
  h2 { font-size: 1.25em; }
  p, dd { white-space: pre-wrap; orphans: 2; widows: 2; }
  dl { margin-block: 1em 1.5em; }
  dt { font-weight: bold; }
  dd { margin: 0 0 .5em; }
  .official header { border-bottom: 1px solid; margin-bottom: 1.5em; }
  .closing { margin-block-start: 2em; }
  @media screen { main { padding-block: 1rem; } }
</style>
</head>
<body><main class="{{.Variant}}">
<header>{{if .Title}}<h1 dir="auto">{{.Title}}</h1>{{end}}
{{if .Metadata}}<dl>{{range .Metadata}}<dt>{{.Label}}</dt><dd dir="auto">{{.Text}}</dd>{{end}}</dl>{{end}}</header>
{{range .Blocks}}{{if .Heading}}<h2 dir="auto">{{.Text}}</h2>{{else}}<p dir="auto"{{if .Closing}} class="closing"{{end}}>{{.Text}}</p>{{end}}
{{end}}</main></body>
</html>
`))

func HTML(d Document) ([]byte, error) {
	var out bytes.Buffer
	err := page.Execute(&out, d)
	return out.Bytes(), err
}
