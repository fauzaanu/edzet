# Rich documents

A document is one Markdown file: YAML frontmatter plus a body. Layout lives under the `edzet_layout` key; formatting in the body uses the extensions below. They apply when `edzet_layout.dialect` is `2`, which every new document has.

Through tools: pass `layout` or `preset` to `edzet_create_document`, patch `edzet_layout` with `edzet_update_document_layout` (JSON merge patch; `null` deletes), and edit the body with `edzet_edit_document_blocks`. Never write frontmatter into `body`.

## Block edits

Refs come from `edzet_get_document_blocks` and belong to the version it returned. Up to 64 operations apply together or not at all.

```json
{"id":"…","version":7,"operations":[
  {"op":"set_attributes","ref":"b3:9f3a01cc","attrs":{"align":"justify","firstLine":"10mm","style":"Body"}},
  {"op":"replace","ref":"b4:11c0ee21","markdown":"New paragraph."},
  {"op":"insert_after","ref":"b4:11c0ee21","markdown":":::pagebreak"},
  {"op":"delete","ref":"b9:77ab0912"},
  {"op":"format_text","ref":"b3:9f3a01cc","match":"92%","occurrence":1,"attrs":{"color":"#0b6e4f","bold":true}},
  {"op":"wrap","from":"b5:0a1b2c3d","to":"b7:4d5e6f70","container":"columns","attrs":{"count":2}}
]}
```

`insert_before` takes the same fields as `insert_after`. A `null` attribute removes it.

## Frontmatter schema

```yaml
edzet_layout:
  dialect: 2                      # body syntax; absent = 1 (classic Markdown)
  page:
    size: A4                      # A3|A4|A5|B5|Letter|Legal|custom
    width: 210mm                  # only with size: custom
    height: 297mm
    orientation: portrait         # portrait|landscape
    margins: {top: 25mm, bottom: 25mm, start: 25mm, end: 20mm, header: 12mm, footer: 12mm, gutter: 0mm}
    mirrorMargins: false          # swap start/end on even pages
    verticalAlign: top            # top|center|bottom
    columns: {count: 1, gap: 8mm, rule: false}
    border: {line: "1pt solid #333333", offset: 8mm, pages: all}   # all|first|notFirst
    background: "#ffffff"
  defaults:                       # becomes the Normal style
    font: {dhivehi: "MV Faseyha", english: "Georgia"}
    size: 12pt
    dhivehiSize: 13pt             # optional; defaults to size
    lineHeight: 1.6
    dhivehiLineHeight: 1.9        # optional
    color: "#111111"
    spaceAfter: 6pt
    tabWidth: 12.7mm              # default tab interval
    digits: latin                 # latin|arabic-indic (fields and list numbers)
  styles:
    Heading1: {size: 20pt, weight: 700, color: "#0b3d62", spaceBefore: 18pt, keepNext: true}
    Lead:     {basedOn: Normal, size: 13pt, color: "#444444", next: Normal}
    Ref:      {type: character, font: {english: "Courier New"}, size: 10pt}
    Ledger:   {type: table, borders: horizontal, headerBg: "#e8eef4", stripe: "#f7f9fb"}
  headers:
    default: {start: "{title}", center: "", end: "{page} / {pages}"}
    first:   none                 # none = blank; absent = same as default
    even:    {start: "{page}"}
    appendix: {center: "Appendix"}   # any other name is selectable by a section
  footers:
    default: {center: "{page}", rule: true, style: FooterText}
  watermark: {text: "DRAFT", color: "#888888", opacity: 0.15, angle: -35, size: 96pt}
  # or watermark: {image: assets/seal.png, width: 60%, opacity: 0.1}
  numbering:
    headings: {enabled: true, levels: ["%1.", "%1.%2", "%1.%2.%3"], format: decimal}
    pages: {start: 1, format: decimal}    # decimal|lower-roman|upper-roman|arabic-indic|thaana
    captions: {figure: "Figure {n}", table: "Table {n}"}
  notes: {footnoteFormat: decimal, endnoteFormat: lower-roman, restart: never}  # never|page|section
  comments:                       # bodies for {comment=id} spans
    c1: {author: "Reviewer", date: 2026-01-15, text: "Check this figure."}
```

A header or footer slot value is a single line of inline Markdown, or `{blocks: "multi-line markdown"}` for letterheads. `start`/`center`/`end` are logical and mirror in RTL.

## Properties

**Property set** (shared by styles, attribute lines and, where inline, spans).

| Group | Keys | Values |
|---|---|---|
| Run | `font` (Latin, or both if the family covers both), `dvFont`, `enFont`, `size`, `dvSize`, `weight`, `bold`, `italic`, `color`, `bg`, `highlight`, `u`, `uColor`, `strike`, `sup`, `sub`, `smallCaps`, `caps`, `tracking`, `hidden`, `dir`, `lang` | `u`: `single double dotted dashed wave thick` or `true`. `strike`: `true` or `double` |
| Paragraph | `align`, `dir`, `indent` (start), `indentEnd`, `firstLine`, `hanging`, `lineHeight`, `dvLineHeight`, `spaceBefore`, `spaceAfter`, `keepNext`, `keepTogether`, `pageBreakBefore`, `widows`, `border`, `borderTop`, `borderBottom`, `borderStart`, `borderEnd`, `bg`, `padding`, `tabs`, `outlineLevel`, `dropCap`, `toc` (`false` excludes) | `align`: `start end left right center justify` |
| Style only | `type` (`paragraph` default, `character`, `table`), `basedOn`, `next` | |

`font="Faruma"` sets the Dhivehi slot if the family has only Thaana coverage, the Latin slot if only Latin, both otherwise. `dvFont`/`enFont` are explicit and win. When the family is not installed, `font` fills both slots.

**Lengths**: number + `pt|mm|cm|in|em|%`. **Colors**: `#rgb`, `#rrggbb`, or a fixed list of CSS basic names. **Borders**: `"<width> <solid|dashed|dotted|double> <color>"` or `none`. **Tabs**: `"4cm:start,9cm:center,12cm:decimal,15cm:end:dot"`, leader `none|dot|dash|underline|heavy`.

**Built-in styles** (always defined, overridable): `Normal, Title, Subtitle, Heading1..Heading6, Quote, Caption, Code, ListParagraph, TableText, TableHeader, Header, Footer, FootnoteText, TOC1..TOC6, Signature`.

**Cascade** (lowest to highest): built-in → app settings fonts (`dhivehiFontFamily`, `englishFontFamily`, `lineHeight`) → `defaults` → paragraph style chain (`basedOn`, cycle-checked, depth ≤ 8) → containing table/box style → block attributes → character style → span attributes.

**Direction**: span `dir` → block `dir` → section `dir` → document `direction` → per-block detection from the text.

## Body grammar

#### Block precedence

Each line is tested in this order; the first match wins.

| Order | Construct | Rule |
|---|---|---|
| 1 | Fenced code | ``` or ~~~. Contents are literal; nothing below applies |
| 2 | Math block | A line `$$` opens; a line `$$` closes |
| 3 | Container fence | `^ {0,3}:{3,}\s*(name)(\{attrs\})?\s*$` opens; `^ {0,3}:{3,}\s*$` closes the innermost open container |
| 4 | Attribute line | The whole line is a valid attribute list and the next line is non-blank. Applies to the following block |
| 5 | Footnote definition | `^\[\^id\]:`; continuation lines are indented ≥ 2 spaces or a tab |
| 6 | CommonMark + GFM blocks | ATX/setext heading, thematic break, quote, list, pipe table. **Indented code blocks are disabled** |
| 7 | Paragraph | Everything else, **including lines starting with tabs or spaces** |

Leading whitespace in a paragraph is content: each `\t` advances to the next tab stop, each space is a preserved space. Inside a list item, indentation keeps its CommonMark meaning (nesting and continuation). Single newlines remain hard breaks. Raw HTML remains literal text.

Escapes: `\{`, `\[`, `\:::`, `\$`, `\^`, `\<`.

#### Attribute lists

```
attrs  = "{" item (WS item)* "}"
item   = "#" id | "." styleName | key "=" value
value  = bareword | '"' (escaped chars) '"'
id     = [\p{L}\p{N}_-]{1,64}
```

A bare word without `=` is **not** an item, so `{page}` or `{TODO}` are never attribute lists. `.Quote` is shorthand for `style=Quote`.

Block form:

```markdown
{style=Quote dvFont="Faruma" enFont="Inter" size=14pt align=justify indent=1.5cm firstLine=1cm lineHeight=1.8 spaceBefore=6pt spaceAfter=12pt keepNext=true}
The paragraph this applies to.
```

Headings may also carry a trailing list: `## Findings {#sec-findings align=center}`.

#### Inline spans

```
[text]{font="Georgia" size=12pt color="#a00000" bg="#fff3b0" weight=700 italic=true u=double strike=true smallCaps=true tracking=0.05em dir=ltr}
[2]{sup=true}   [H]{.Ref}
[inserted]{ins="Author|2026-01-15"}   [removed]{del="Author|2026-01-15"}   [flagged]{comment=c1}
[term]{index="Budget"}
```

A span is `[inline content]` immediately followed by a valid attribute list. `[text](url)` and `[text][ref]` keep their meaning. Spans nest.

#### Inline tokens

Only these exact forms are tokens; any other `{...}` stays literal.

| Token | Meaning |
|---|---|
| literal TAB or `{tab}` | Advance to next tab stop. Edzet writes the literal tab; `{tab}` is accepted for tools that cannot emit one |
| `{page}`, `{pages}`, `{sectionpages}` | Page fields |
| `{title}`, `{date}`, `{date:iso}`, `{date:long}`, `{date:dv}` | Document fields (`dv` uses Dhivehi month names) |
| `{blank:4cm}` | Fill-in line of that width |
| `{check}`, `{checked}` | Checkbox |
| `{select:"A|B|C"}`, `{datefield}` | Form dropdown and date control |
| `{pageref:id}` | Page number of a bookmark |
| `{br}` | Line break (useful in table cells) |
| `$x^2$` | Inline math. Opening `$` not followed by space; closing not preceded by space and not followed by a digit, so currency stays text |

#### Containers

| Container | Attributes | Content |
|---|---|---|
| `:::section` | `size orientation margin columns gap rule header footer break=next\|continuous\|odd\|even pageStart pageFormat dir verticalAlign lineNumbers` | Any blocks. `margin` is `"top end bottom start"`. `header`/`footer` name an entry in `headers`/`footers` or `none`. Not nestable |
| `:::columns` | `count=2..4 gap=1cm rule=true widths="60%,40%" balance=true` | Any blocks |
| `:::callout` | `type=info\|note\|tip\|warning\|danger title="..." border bg` | Any blocks |
| `:::box` | `border bg padding width align radius float=start\|end position=page x y` | Any blocks. `position=page` places absolutely (certificates, stamps) |
| `:::grid` | `cols="1fr 1fr" gap=16pt valign=top` with `:::cell{align valign}` children | Letterheads, signature blocks, side-by-side |
| `:::keep` | | Keeps its blocks on one page |
| `:::pagebreak`, `:::colbreak` | | Leaf, no closing fence |
| `:::toc` | `depth=3 title="Contents" leader=dot` | Leaf |
| `:::list-of` | `kind=figure\|table title` | Leaf |
| `:::index` | `title` | Leaf |
| `:::table` | see below | One pipe table, or `:::row` children |

Unknown names render their children in a plain wrapper, keep their source, and raise a warning. Maximum nesting depth is 8. An unclosed container closes at end of file with a warning.

#### Tables

Plain GFM tables keep working unchanged.

**Form A: pipe table with layout.**

```markdown
:::table{#tbl-budget widths="40%,30%,30%" borders=all stripe=true repeatHeader=true headerRows=2 caption="Budget"}
| Item          | Amount                 | <          |
|---------------|-----------------------:|-----------:|
| ^             | Planned                | Actual     |
| Equipment     | 12,000                 | 11,450     |
| {bg=#fdecea align=center} Total exceeds plan | < | <  |
:::
```

- A cell containing only `<` merges into the cell on its logical start side (colspan). Only `^` merges into the cell above (rowspan). These apply **only inside `:::table`**.
- A cell may begin with an attribute list: `bg color align valign border borderTop… padding style dir`.
- The GFM delimiter row stays on the second line, so the table is still valid GFM. `headerRows=N` (default 1) marks the first N rows, not counting the delimiter, as repeating header rows.
- Invalid merges (non-rectangular, first row `^`) render the marker as text and warn.

**Form B: block cells** (lists, several paragraphs, images, nested tables):

```markdown
:::table{widths="30%,70%" borders=horizontal}
:::row{header=true}
:::cell
Step
:::
:::cell
Detail
:::
:::
:::row{cantSplit=true}
:::cell{rowspan=2 valign=middle}
Setup
:::
:::cell
- Install the application
- Open a folder
:::
:::
:::
```

Table attributes: `widths borders=all|none|horizontal|vertical|outer border stripe headerBg repeatHeader headerRows width align padding style caption dir`. `dir=rtl` puts the first column on the right.

#### Lists

```markdown
{list=thaana}
1. ...

{list="decimal,lower-alpha,lower-roman" marker="%1.,(%2),%3)" start=4}
4. Clause
   1. Sub-clause

{list=bullet bullets="✓,–,•"}
- item
```

`list`: `decimal lower-alpha upper-alpha lower-roman upper-roman arabic-indic thaana bullet`, comma-separated per level, up to 9 levels. `thaana` counts ހ ށ ނ ރ ބ ޅ ކ އ ވ މ ފ ދ ތ ލ ގ ޏ ސ ޑ ޒ ޓ ޔ ޕ ޖ ޗ, then doubles. `start=N` and `continue=true` control restarts. GFM task items stay as today.

#### Images, notes, references, math

```markdown
![Alt text](assets/chart.png){#fig-growth width=60% align=center wrap=start border="1pt solid #ccc" caption="{n}: Growth by quarter"}

Result confirmed.[^src] See [](#fig-growth) on page {pageref:fig-growth}.

[^src]: Annual summary, section 2.
[^later]: {note=end} This one is an endnote.

$$
E = mc^2
$$
```

`wrap` accepts `start|end|none` (and `left|right` as physical aliases). `{n}` in a caption expands to the numbered label from `numbering.captions`. An internal link with empty text renders the target's label ("Figure 1", or the heading number and text). Anchors: `{#id}` on any heading, block, image or table. A thematic break accepts attributes (`{border="3pt double #0b3d62" width=40% align=center}` above `---`).

## Example 1: bilingual report

````markdown
---
edzet: 1
id: 3f6f6c1e-8a2b-4a2d-9a53-1d0a8d1b2c11
title: Annual Service Report
edzet_layout:
  dialect: 2
  page: {size: A4, margins: {top: 25mm, bottom: 22mm, start: 22mm, end: 22mm, header: 12mm, footer: 10mm}}
  defaults:
    font: {dhivehi: "Faruma", english: "Georgia"}
    size: 11pt
    dhivehiSize: 12.5pt
    lineHeight: 1.5
    dhivehiLineHeight: 1.9
    spaceAfter: 6pt
  styles:
    Title: {size: 26pt, color: "#0b3d62", align: center}
    Heading1: {size: 17pt, color: "#0b3d62", spaceBefore: 16pt, keepNext: true, borderBottom: "1pt solid #0b3d62"}
    Lead: {basedOn: Normal, size: 13pt, color: "#444444"}
    Metric: {type: character, font: {english: "Helvetica"}, weight: 700, color: "#0b6e4f"}
    Ledger: {type: table, borders: horizontal, headerBg: "#e8eef4", stripe: "#f7f9fb"}
  headers:
    default: {start: "{title}", end: "{date:long}"}
    first: none
  footers:
    default: {center: "{page} / {pages}", rule: true}
  numbering:
    headings: {enabled: true, levels: ["%1.", "%1.%2"]}
    captions: {figure: "Figure {n}", table: "Table {n}"}
---

{style=Title}
Annual Service Report

{align=center dir=rtl}
އަހަރީ ޚިދުމަތު ރިޕޯޓު

:::toc{depth=2 title="Contents"}
:::pagebreak

# Summary {#sec-summary}

{style=Lead}
Requests answered within one day rose to [92%]{.Metric}, up from [81%]{.Metric}.[^method]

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

![Quarterly chart](assets/quarterly.png){#fig-quarterly width=70% align=center caption="{n}: Requests per quarter"}

# Figures {#sec-figures}

See [](#tbl-quarters) and [](#fig-quarterly).

:::table{#tbl-quarters style=Ledger widths="40%,30%,30%" repeatHeader=true headerRows=2 caption="{n}: Requests by quarter"}
| Quarter | Requests | <        |
|:--------|---------:|---------:|
| ^       | Received | Resolved |
| First   | 1,204    | 1,150    |
| Second  | 1,388    | 1,321    |
| {align=center bg=#eef6f0} Both quarters met the target | < | < |
:::

[^method]: Measured from submission time to first reply.
````

## Example 2: formal Dhivehi letter

The gaps after labels such as `ނަންބަރު:` are literal tab characters.

````markdown
---
edzet: 1
id: 9b1d4f0a-2c77-4a53-8f0e-6a4f0b9d7e21
title: ޗުއްޓީއަށް އެދޭ ސިޓީ
direction: rtl
edzet_layout:
  dialect: 2
  page: {size: A4, margins: {top: 20mm, bottom: 25mm, start: 25mm, end: 20mm, footer: 12mm}}
  defaults:
    font: {dhivehi: "MV Faseyha", english: "Times New Roman"}
    size: 12pt
    dhivehiSize: 13pt
    lineHeight: 1.9
    spaceAfter: 6pt
  styles:
    Ref: {type: character, font: {english: "Courier New"}, size: 10.5pt}
    Body: {basedOn: Normal, align: justify, firstLine: 12.7mm}
  footers:
    default: {center: "{page}", rule: true}
---

:::grid{cols="1fr 2fr 1fr" valign=middle}
:::cell
![Logo](assets/logo.png){width=24mm}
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
ނަންބަރު: [EX-OFF/2026/014]{.Ref dir=ltr}	ތާރީޚް: [15 January 2026]{.Ref dir=ltr}

{hanging=22mm tabs="22mm:start"}
އަށް:	ޑިރެކްޓަރ، މިސާލު އިދާރާ

{hanging=22mm tabs="22mm:start" bold=true}
މައުޟޫޢު:	ޗުއްޓީއަށް އެދުން

އައްސަލާމް ޢަލައިކުމް

{style=Body}
ވަކި އަމިއްލަ ބޭނުމަކަށްޓަކައި ތިން ދުވަހުގެ ޗުއްޓީއެއް ދެއްވުން އެދެމެވެ.

{style=Body}
އިޙްތިރާމް ޤަބޫލު ކުރެއްވުން އެދެމެވެ.

{spaceBefore=18pt tabs="100mm:end:dot"}
ނަން:	

{tabs="100mm:end:dot"}
މަޤާމު:	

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
````
