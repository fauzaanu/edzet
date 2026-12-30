package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/model"
)

// showcase is a realistic document that a word processor user would expect to
// make. Each must parse, resolve and export without a single warning.
type showcase struct {
	name      string
	title     string
	direction model.DocumentDirection
	layout    string
	body      string
	// docx lists fragments word/document.xml must hold.
	docx []string
	// text lists wording that must survive into HTML and plain Markdown.
	text []string
}

var showcases = []showcase{
	{
		name:  "bilingual executive report",
		title: "Annual Service Report",
		layout: `{"dialect":2,
			"page":{"size":"A4","margins":{"top":"25mm","bottom":"22mm","start":"22mm","end":"22mm"}},
			"defaults":{"font":{"dhivehi":"Faruma","english":"Georgia"},"size":"11pt","dhivehiSize":"12.5pt","lineHeight":1.5,"dhivehiLineHeight":1.9},
			"styles":{"Title":{"size":"26pt","color":"#0b3d62","align":"center"},"Metric":{"type":"character","weight":700,"color":"#0b6e4f"},"Ledger":{"type":"table","borders":"horizontal","headerBg":"#e8eef4"}},
			"headers":{"default":{"start":"{title}","end":"{date:long}"},"first":"none"},
			"footers":{"default":{"center":"{page} / {pages}","rule":true}},
			"numbering":{"headings":{"enabled":true,"levels":["%1.","%1.%2"]},"captions":{"table":"Table {n}"}}}`,
		body: `{style=Title}
Annual Service Report

{align=center dir=rtl}
އަހަރީ ޚިދުމަތު ރިޕޯޓު

:::toc{depth=2 title="Contents"}
:::pagebreak

# Summary {#sec-summary}

Requests answered within one day rose to [92%]{.Metric}.[^method]

{dir=rtl}
މި އަހަރު ޚިދުމަތުގެ ހަލުވިކަން ރަނގަޅުވެފައިވެއެވެ.

:::callout{type=info title="Key point"}
Response time improved while request volume grew by a fifth.
:::

:::columns{count=2 gap=8mm rule=true}
## What worked

A single intake form replaced three older channels.

:::colbreak

## What is next

[Weekend coverage]{u=dotted} is the main remaining gap.
:::

# Figures {#sec-figures}

See [](#tbl-quarters).

:::table{#tbl-quarters style=Ledger widths="40%,30%,30%" repeatHeader=true headerRows=2 caption="{n}: Requests by quarter"}
| Quarter | Requests | <        |
|:--------|---------:|---------:|
| ^       | Received | Resolved |
| First   | 1,204    | 1,150    |
:::

[^method]: Measured from submission time to first reply.
`,
		docx: []string{"<w:tbl>", "<w:gridSpan", "<w:vMerge", "<w:footnoteReference", "<w:cols ", "TOC"},
		text: []string{"Annual Service Report", "އަހަރީ ޚިދުމަތު ރިޕޯޓު", "Requests by quarter"},
	},
	{
		name:      "Dhivehi formal letter",
		title:     "ޗުއްޓީއަށް އެދޭ ސިޓީ",
		direction: model.DirectionRTL,
		layout: `{"dialect":2,
			"page":{"size":"A4","margins":{"top":"20mm","bottom":"25mm","start":"25mm","end":"20mm"}},
			"defaults":{"font":{"dhivehi":"MV Faseyha","english":"Times New Roman"},"size":"12pt","lineHeight":1.9},
			"styles":{"Ref":{"type":"character","size":"10.5pt"},"Body":{"basedOn":"Normal","align":"justify","firstLine":"12.7mm"}},
			"footers":{"default":{"center":"{page}","rule":true}}}`,
		body: `:::grid{cols="1fr 2fr 1fr" valign=middle}
:::cell
މިސާލު
:::
:::cell{align=center}
{size=18pt bold=true}
މިސާލު އިދާރާ

[Example Organisation]{size=10pt dir=ltr}
:::
:::cell{align=end}
[info@example.org]{.Ref dir=ltr}
:::
:::

{border="none" borderBottom="2pt double #333333"}
---

{tabs="130mm:end"}
ނަންބަރު: [EX-OFF/2026/014]{.Ref dir=ltr}` + "\t" + `ތާރީޚް: [15 January 2026]{.Ref dir=ltr}

{style=Body}
ވަކި އަމިއްލަ ބޭނުމަކަށްޓަކައި ތިން ދުވަހުގެ ޗުއްޓީއެއް ދެއްވުން އެދެމެވެ.

{spaceBefore=18pt tabs="100mm:end:dot"}
ނަން:` + "\t" + `

{tabs="100mm:end:dot"}
މަޤާމު:` + "\t" + `

:::keep
:::grid{cols="1fr 1fr" gap=20mm}
:::cell{align=center}
{spaceBefore=36pt borderTop="0.75pt solid #000000"}
ސޮއި
:::
:::cell{align=center}
{spaceBefore=36pt borderTop="0.75pt solid #000000"}
ތާރީޚް
:::
:::
:::
`,
		docx: []string{"<w:bidi", `w:leader="dot"`, "<w:tbl>"},
		text: []string{"މިސާލު އިދާރާ", "EX-OFF/2026/014", "ސޮއި"},
	},
	{
		name:   "fill-in form",
		title:  "Membership Form",
		layout: `{"dialect":2,"page":{"size":"A4"},"footers":{"default":{"end":"{page}"}}}`,
		body: `# Membership Form

Full name: {blank:9cm}

Address: {blank:10cm}

{check} New member {checked} Renewal

Plan: {select:"Monthly|Yearly|Lifetime"}

Joining date: {datefield}

:::table{widths="35%,65%" borders=all}
| Office use | Reference |
|---|---|
| Approved by | {blank:6cm} |
:::
`,
		docx: []string{"<w:sdt>", "<w:tbl>"},
		text: []string{"Full name", "Joining date", "Approved by"},
	},
	{
		name:  "certificate",
		title: "Certificate of Completion",
		layout: `{"dialect":2,
			"page":{"size":"A4","orientation":"landscape","verticalAlign":"center","border":{"line":"3pt double #0b3d62","offset":"8mm","pages":"all"}},
			"defaults":{"font":{"english":"Georgia"},"size":"14pt"}}`,
		body: `{style=Title align=center}
Certificate of Completion

{align=center}
This certifies that

{align=center size=24pt bold=true}
Aishath Ali

{align=center}
has completed the Thaana typography workshop.

:::box{position=page x=210mm y=160mm width=50mm border="1pt solid #0b3d62" padding=4mm}
Official seal
:::
`,
		docx: []string{"<w:pgBorders", `w:orient="landscape"`},
		text: []string{"Certificate of Completion", "Aishath Ali", "Official seal"},
	},
	{
		name:  "contract with clause numbering",
		title: "Services Agreement",
		layout: `{"dialect":2,"page":{"size":"A4"},"defaults":{"size":"11pt","lineHeight":1.5},
			"headers":{"default":{"end":"{title}"}},"footers":{"default":{"center":"Page {page} of {pages}"}}}`,
		body: `{style=Title}
Services Agreement

{list="decimal,lower-alpha,lower-roman" marker="%1.,(%2),(%3)"}
1. Definitions
   1. "Service" means the work described in clause 2.
   2. "Fee" means the amount payable.
      1. Taxes are added separately.
2. Services
   1. The supplier performs the Service with care.
3. Termination

:::keep
:::grid{cols="1fr 1fr" gap=20mm}
:::cell
Client: {blank:5cm}
:::
:::cell
Supplier: {blank:5cm}
:::
:::
:::
`,
		docx: []string{"<w:numPr>", `<w:ilvl w:val="2"`},
		text: []string{"Definitions", "Taxes are added separately", "Termination"},
	},
	{
		name:   "meeting minutes",
		title:  "Committee Minutes",
		layout: `{"dialect":2,"page":{"size":"A4"},"footers":{"default":{"center":"{page}"}}}`,
		body: `# Committee Minutes

:::callout{type=note title="Attendance"}
Five members present, one apology.
:::

:::table{widths="25%,50%,25%" borders=all headerBg="#e8eef4"}
| Item | Decision | Owner |
|---|---|---|
| Budget | Approved as presented | Treasurer |
| ^ | Review again in June | Chair |
| {align=center} No further business | < | < |
:::

:::callout{type=warning title="Action"}
Send the signed minutes within a week.
:::

- [x] Circulate agenda
- [ ] Book the next room
`,
		docx: []string{"<w:gridSpan", "<w:vMerge"},
		text: []string{"Attendance", "No further business", "Book the next room"},
	},
	{
		name:   "portrait report with landscape appendix",
		title:  "Survey Results",
		layout: `{"dialect":2,"page":{"size":"A4"},"footers":{"default":{"center":"{page}"}}}`,
		body: `# Survey Results

The full figures are in the appendix.

:::section{orientation=landscape break=next}
# Appendix

:::table{widths="20%,16%,16%,16%,16%,16%" borders=all repeatHeader=true caption="{n}: Responses by region"}
| Region | Mon | Tue | Wed | Thu | Fri |
|---|--:|--:|--:|--:|--:|
| North | 12 | 14 | 9 | 17 | 11 |
| South | 8 | 10 | 13 | 7 | 15 |
:::
:::
`,
		docx: []string{`w:orient="landscape"`, "<w:tblHeader", "<w:sectPr>"},
		text: []string{"Appendix", "Responses by region", "South"},
	},
}

func TestShowcaseDocuments(t *testing.T) {
	t.Parallel()
	for _, item := range showcases {
		t.Run(item.name, func(t *testing.T) {
			var layout map[string]any
			if err := json.Unmarshal([]byte(item.layout), &layout); err != nil {
				t.Fatal(err)
			}
			parsed, warnings := docmodel.ParseLayout(layout)
			if len(warnings) != 0 {
				t.Fatalf("layout warnings: %v", warnings)
			}
			doc := docmodel.Parse(item.body, parsed, docmodel.Options{Dialect: 2, Direction: string(item.direction)})
			if len(doc.Warnings) != 0 {
				t.Fatalf("parse warnings: %v", doc.Warnings)
			}
			if res := docmodel.Resolve(doc, docmodel.ResolveBase{}); len(res.Warnings) != 0 {
				t.Fatalf("resolve warnings: %v", res.Warnings)
			}

			d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentNote, Title: item.title, Body: item.body,
				Direction: item.direction, Layout: layout})
			d.Date = "2026-01-15"
			render := func(format model.ExportFormat) []byte {
				data, warnings, err := RenderWithWarnings(context.Background(), d, format, "")
				if err != nil || len(warnings) != 0 || len(data) == 0 {
					t.Fatalf("%s: %d bytes, err=%v, warnings=%v", format, len(data), err, warnings)
				}
				return data
			}

			body := checkDOCXParts(t, render(model.ExportDOCX))
			for _, want := range item.docx {
				if !strings.Contains(body, want) {
					t.Errorf("word/document.xml lacks %q", want)
				}
			}
			page := string(render(model.ExportHTML))
			plain := string(render(model.ExportMarkdown))
			for _, want := range item.text {
				if !strings.Contains(page, want) {
					t.Errorf("HTML lacks %q", want)
				}
				if !strings.Contains(plain, want) {
					t.Errorf("Markdown lacks %q:\n%s", want, plain)
				}
			}
		})
	}
}

// checkDOCXParts parses every XML part of a DOCX and returns word/document.xml.
func checkDOCXParts(t *testing.T, data []byte) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var document string
	for _, file := range archive.File {
		if !strings.HasSuffix(file.Name, ".xml") && !strings.HasSuffix(file.Name, ".rels") {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		decoder := xml.NewDecoder(bytes.NewReader(content))
		for {
			if _, err := decoder.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", file.Name, err)
			}
		}
		if file.Name == "word/document.xml" {
			document = string(content)
		}
	}
	if document == "" {
		t.Fatal("DOCX has no word/document.xml")
	}
	return document
}
