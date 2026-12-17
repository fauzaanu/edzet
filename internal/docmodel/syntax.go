package docmodel

import (
	"fmt"
	"strings"
)

var syntaxTopics = map[string]string{
	"blocks": `# Edzet rich document body (edzet_layout.dialect: 2)
- Attribute line: put {key=value ...} alone on the line above a block. {#id} sets an anchor, {.Name} applies a named style.
  {style=Lead align=justify indent=10mm firstLine=8mm lineHeight=1.8 spaceBefore=6pt spaceAfter=12pt keepNext=true}
- Headings take trailing attributes: ## Findings {#sec-findings align=center}
- Paragraph properties: align (start end left right center justify), dir (rtl ltr), indent, indentEnd, firstLine, hanging, lineHeight, dvLineHeight, spaceBefore, spaceAfter, keepNext, keepTogether, pageBreakBefore, widows, border, borderTop, borderBottom, borderStart, borderEnd, bg, padding, tabs, outlineLevel, dropCap, toc=false.
- Containers: :::name{attrs} ... ::: (nest up to 8). section, columns{count=2 gap=8mm rule=true}, callout{type=info|note|tip|warning|danger title="..."}, box{border bg padding width float=start|end position=page x y}, grid{cols="1fr 2fr" gap=12pt valign=top} with :::cell{align valign} children, keep, table.
- Leaves (no closing fence): :::pagebreak  :::colbreak  :::toc{depth=3 title="Contents"}  :::list-of{kind=figure}  :::index
- Lists: {list=thaana} or {list="decimal,lower-alpha,lower-roman" marker="%1.,(%2),%3)" start=4} or {list=bullet bullets="✓,–,•"} above the list. Formats: decimal lower-alpha upper-alpha lower-roman upper-roman arabic-indic thaana bullet.
- Images: ![Alt](assets/chart.png){#fig-1 width=60% align=center wrap=start caption="{n}: Growth"}
- Math: $x^2$ inline, or a $$ line, the formula, and a closing $$ line.
- Footnotes: text[^src] and a definition line [^src]: Note text. Endnote: [^id]: {note=end} Text.
- Indented code is not code in dialect 2; use fenced code. Leading tabs and spaces are content. Raw HTML stays text.
- Escapes: \{ \[ \::: \$ \^ \<`,
	"spans": `# Inline formatting
- Span: [text]{font="Georgia" size=12pt color="#a00000" bg="#fff3b0" weight=700 italic=true u=double strike=true smallCaps=true tracking=0.05em dir=ltr}
- Character style: [H]{.Ref}. Superscript: [2]{sup=true}. Revisions: [new]{ins="Author|2026-01-15"} [old]{del="Author|2026-01-15"}. Comment: [text]{comment=c1}. Index term: [term]{index="Budget"}.
- Run properties: font dvFont enFont size dvSize weight bold italic color bg highlight u uColor strike sup sub smallCaps caps tracking hidden dir lang.
- Fields: {page} {pages} {sectionpages} {title} {date} {date:iso} {date:long} {date:dv} {pageref:id}
- Merge fields: {{name}} or {{name | date:dv | dir=ltr | default="N/A" | sample="Preview"}} (see topic "merge").
- Form fields: {blank:4cm} {check} {checked} {select:"A|B|C"} {datefield}
- Breaks: {br} line break, a literal tab or {tab} jumps to the next tab stop.
- Cross reference: [](#fig-1) shows the target's label ("Figure 1").
- Also: **bold** *italic* ~~strike~~ ==highlight== ` + "`code`" + ` [link](https://example.com)`,
	"tables": `# Tables
- Plain GFM pipe tables work unchanged.
- Form A: wrap a pipe table in :::table{widths="40%,30%,30%" borders=all|none|horizontal|vertical|outer stripe=true headerBg="#e8eef4" repeatHeader=true headerRows=2 caption="{n}: Budget" style=Ledger dir=rtl} ... :::
  A cell holding only < merges into the cell before it (colspan); only ^ merges into the cell above (rowspan).
  A cell may start with attributes: | {bg=#fdecea align=center valign=middle} Total | < |
- Form B (block cells): :::table, then :::row{header=true cantSplit=true} holding :::cell{colspan=2 rowspan=2 valign=middle bg padding} children, each closed with :::.
- Table styles live in edzet_layout.styles with type: table (borders, headerBg, stripe, padding).`,
	"page": `# Page setup (edzet_layout, patched with edzet_update_document_layout)
- page: {size: A4|A3|A5|B5|Letter|Legal|custom, width, height, orientation: portrait|landscape, margins: {top, bottom, start, end, header, footer, gutter}, mirrorMargins, verticalAlign, columns: {count, gap, rule}, border: {line: "1pt solid #333333", offset, pages: all|first|notFirst}, background}
- profile: english or dhivehi, or a full custom snapshot such as {id: editorial, name: Editorial, defaults: {enFont: "Source Serif 4", dvFont: Faruma, size: "12pt", lineHeight: 1.6}, styles: {Heading1: {dvFont: "MV Waheed", size: "22pt"}}}. Supplying a snapshot replaces the old profile. Use null to follow document direction or the first strong letter. Document defaults, named styles and block or span attributes override the profile.
- defaults: {font: {dhivehi: "MV Faseyha", english: "Georgia"}, size, dhivehiSize, lineHeight, dhivehiLineHeight, color, spaceAfter, tabWidth, digits: latin|arabic-indic}
- styles: {Name: {basedOn, next, type: paragraph|character|table, ...properties}}. Built in: Normal Title Subtitle Heading1-6 Quote Caption Code ListParagraph TableText TableHeader Header Footer FootnoteText TOC1-6 Signature.
- headers / footers: {default: {start: "{title}", center: "", end: "{page} / {pages}", rule: true}, first: none, even: {...}, <name>: {...}}. A slot is one line of inline Markdown or {blocks: "markdown"}.
- watermark: {text: DRAFT, color, opacity, angle, size} or {image: assets/seal.png, width, opacity}
- numbering: {headings: {enabled: true, levels: ["%1.", "%1.%2"]}, pages: {start, format}, captions: {figure: "Figure {n}", table: "Table {n}"}}
- notes: {footnoteFormat, endnoteFormat, restart: never|page|section}; comments: {c1: {author, date, text}}
- Sections: :::section{size orientation margin="top end bottom start" columns gap header footer break=next|continuous|odd|even pageStart pageFormat} ... :::
- Lengths: pt mm cm in em %. Colors: #rgb, #rrggbb or a basic name. Borders: "1pt solid|dashed|dotted|double #333333" or none. Tabs: "4cm:start,9cm:center,12cm:decimal,15cm:end:dot".`,
	"rtl": `# Dhivehi and right-to-left
- Set direction: rtl in the frontmatter for Dhivehi documents; blocks inherit it. Override per block or span with dir=ltr.
- Use logical values: align=start|end, indent/indentEnd, borderStart/borderEnd, margins start/end. They mirror in RTL.
- Set fonts separately: defaults.font.dhivehi and defaults.font.english, or dvFont / enFont on blocks and spans. dvSize and dvLineHeight size Thaana runs.
- Give Thaana line height 1.75 to 2.0.
- Wrap English references, numbers with slashes and email addresses as [...]{dir=ltr}.
- Thaana list numbering: {list=thaana}; Arabic-Indic: {list=arabic-indic}. {date:dv} prints Dhivehi month names.
- Tabs with leaders mirror in RTL: {tabs="100mm:end:dot"} then a literal tab.`,
	"merge": `# Dynamic merge fields (dialect 2)
- Inline token: {{name}} or {{name | mod1 | mod2 ...}}.
- Field names are trimmed, 1–100 Unicode characters (Thaana supported, e.g. {{ނަން}}, {{Full Name}}, {{recipient_name}}), and cannot contain {, }, |, or newlines.
- Supported modifiers (separated by |):
  - Format shorthand or format=<val>: date:iso, date:long, date:dv, currency:<1-6 letters> (e.g. currency:MVR, currency:USD), number, number:0..6, percent, percent:0..6.
  - Direction: dir=ltr or dir=rtl (wraps resolved output in <bdi dir="...">).
  - Fallback default when missing or empty: default="text" (supports \" and \\ escapes).
  - Template preview text: sample="text".
- Literal braces: escape with \{{name}} to keep {{name}} as plain text.
- Works across body blocks (paragraphs, headings, tables, lists, callouts, footnotes), headers/footers, and watermark text.
- Block edit operation: make_merge_field replaces a matched text occurrence with a canonical merge token (takes ref, match, optional occurrence, field, and optional attrs: format, dir, default, sample).`,
}

// SyntaxTopics lists the topics SyntaxReference knows.
func SyntaxTopics() []string { return []string{"blocks", "spans", "tables", "page", "rtl", "merge"} }

// SyntaxReference returns a compact reference of the document syntax for a
// topic, or for all topics when topic is empty.
func SyntaxReference(topic string) (string, error) {
	topic = strings.ToLower(strings.TrimSpace(topic))
	if topic == "" || topic == "all" {
		parts := make([]string, 0, len(syntaxTopics))
		for _, t := range SyntaxTopics() {
			parts = append(parts, syntaxTopics[t])
		}
		return strings.Join(parts, "\n\n"), nil
	}
	text, ok := syntaxTopics[topic]
	if !ok {
		return "", fmt.Errorf("unknown topic %q; use one of %s", topic, strings.Join(SyntaxTopics(), ", "))
	}
	return text, nil
}
