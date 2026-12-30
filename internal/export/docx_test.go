package export

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/vault"
)

// Element sequences from ECMA-376 Part 1 (transitional schema), kept apart
// from the writer's own lists on purpose: the test must catch a writer
// that orders children wrongly or writes a child the schema does not allow.
var schemaSequences = map[string][]string{
	"pPr": {"pStyle", "keepNext", "keepLines", "pageBreakBefore", "framePr", "widowControl", "numPr",
		"suppressLineNumbers", "pBdr", "shd", "tabs", "suppressAutoHyphens", "kinsoku", "wordWrap", "overflowPunct",
		"topLinePunct", "autoSpaceDE", "autoSpaceDN", "bidi", "adjustRightInd", "snapToGrid", "spacing", "ind",
		"contextualSpacing", "mirrorIndents", "suppressOverlap", "jc", "textDirection", "textAlignment",
		"textboxTightWrap", "outlineLvl", "divId", "cnfStyle", "rPr", "sectPr", "pPrChange"},
	"rPr": {"rStyle", "rFonts", "b", "bCs", "i", "iCs", "caps", "smallCaps", "strike", "dstrike", "outline",
		"shadow", "emboss", "imprint", "noProof", "snapToGrid", "vanish", "webHidden", "color", "spacing", "w",
		"kern", "position", "sz", "szCs", "highlight", "u", "effect", "bdr", "shd", "fitText", "vertAlign", "rtl",
		"cs", "em", "lang", "eastAsianLayout", "specVanish", "oMath"},
	"tblPr": {"tblStyle", "tblpPr", "tblOverlap", "bidiVisual", "tblStyleRowBandSize", "tblStyleColBandSize",
		"tblW", "jc", "tblCellSpacing", "tblInd", "tblBorders", "shd", "tblLayout", "tblCellMar", "tblLook",
		"tblCaption", "tblDescription"},
	"trPr": {"cnfStyle", "divId", "gridBefore", "gridAfter", "wBefore", "wAfter", "cantSplit", "trHeight",
		"tblHeader", "tblCellSpacing", "jc", "hidden"},
	"tcPr": {"cnfStyle", "tcW", "gridSpan", "hMerge", "vMerge", "tcBorders", "shd", "noWrap", "tcMar",
		"textDirection", "tcFitText", "vAlign", "hideMark"},
	"sectPr": {"headerReference", "footerReference", "footnotePr", "endnotePr", "type", "pgSz", "pgMar",
		"paperSrc", "pgBorders", "lnNumType", "pgNumType", "cols", "formProt", "vAlign", "noEndnote", "titlePg",
		"textDirection", "bidi", "rtlGutter", "docGrid", "printerSettings"},
	"pBdr":       {"top", "left", "bottom", "right", "between", "bar"},
	"tblBorders": {"top", "left", "start", "bottom", "right", "end", "insideH", "insideV"},
	"tcBorders":  {"top", "left", "start", "bottom", "right", "end", "insideH", "insideV", "tl2br", "tr2bl"},
	"pgBorders":  {"top", "left", "bottom", "right"},
	// "a|b" is a choice group whose members may repeat in any order.
	"tbl": {"tblPr", "tblGrid", "tr|bookmarkStart|bookmarkEnd"},
	"tc":  {"tcPr", "p|tbl|sdt|bookmarkStart|bookmarkEnd"},
	"tr":  {"tblPrEx", "trPr", "tc|sdt"},
	"lvl": {"start", "numFmt", "lvlRestart", "pStyle", "isLgl", "suff", "lvlText", "lvlPicBulletId", "legacy",
		"lvlJc", "pPr", "rPr"},
	"style": {"name", "aliases", "basedOn", "next", "link", "autoRedefine", "hidden", "uiPriority", "semiHidden",
		"unhideWhenUsed", "qFormat", "locked", "personal", "personalCompose", "personalReply", "rsid", "pPr", "rPr",
		"tblPr", "trPr", "tcPr", "tblStylePr"},
	"settings": {"writeProtection", "view", "zoom", "removePersonalInformation", "mirrorMargins",
		"gutterAtTop", "defaultTabStop", "evenAndOddHeaders", "characterSpacingControl", "footnotePr", "endnotePr",
		"compat", "docVars", "rsids", "mathPr", "themeFontLang"},
}

// docxPackage is an unzipped DOCX.
type docxPackage map[string]string

func unpackDOCX(t *testing.T, data []byte) docxPackage {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	pkg := docxPackage{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		pkg[f.Name] = string(b)
	}
	return pkg
}

// checkPackage parses every XML part with encoding/xml, checks content
// types, relationship targets and ids, and the schema order of children.
func checkPackage(t *testing.T, pkg docxPackage) {
	t.Helper()
	for _, required := range []string{"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml",
		"word/document.xml", "word/_rels/document.xml.rels", "word/styles.xml", "word/settings.xml", "word/fontTable.xml"} {
		if _, ok := pkg[required]; !ok {
			t.Errorf("missing part %s", required)
		}
	}
	var types struct {
		Defaults []struct {
			Extension   string `xml:"Extension,attr"`
			ContentType string `xml:"ContentType,attr"`
		} `xml:"Default"`
		Overrides []struct {
			PartName    string `xml:"PartName,attr"`
			ContentType string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if err := xml.Unmarshal([]byte(pkg["[Content_Types].xml"]), &types); err != nil {
		t.Fatal(err)
	}
	defaults := map[string]bool{}
	for _, d := range types.Defaults {
		defaults[d.Extension] = true
	}
	overrides := map[string]bool{}
	for _, o := range types.Overrides {
		if _, ok := pkg[strings.TrimPrefix(o.PartName, "/")]; !ok {
			t.Errorf("content type override for missing part %s", o.PartName)
		}
		overrides[strings.TrimPrefix(o.PartName, "/")] = true
	}
	for name, content := range pkg {
		ext := strings.TrimPrefix(path.Ext(name), ".")
		if !defaults[ext] && !overrides[name] {
			t.Errorf("part %s has no content type", name)
		}
		if strings.HasPrefix(name, "word/") && strings.HasSuffix(name, ".xml") && !strings.Contains(name, "_rels") &&
			!overrides[name] {
			t.Errorf("word part %s lacks an Override", name)
		}
		if ext == "xml" || ext == "rels" {
			checkXML(t, name, content)
		}
	}
	// Relationships: every target exists, every id used in a part is defined.
	for name, content := range pkg {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		var rels struct {
			Items []struct {
				Id         string `xml:"Id,attr"`
				Type       string `xml:"Type,attr"`
				Target     string `xml:"Target,attr"`
				TargetMode string `xml:"TargetMode,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal([]byte(content), &rels); err != nil {
			t.Fatal(err)
		}
		dir := path.Dir(path.Dir(name))
		source := path.Join(dir, strings.TrimSuffix(path.Base(name), ".rels"))
		ids := map[string]bool{}
		for _, r := range rels.Items {
			if ids[r.Id] {
				t.Errorf("%s: duplicate id %s", name, r.Id)
			}
			ids[r.Id] = true
			if r.TargetMode == "External" {
				continue
			}
			target := path.Join(dir, r.Target)
			if dir == "." {
				target = r.Target
			}
			if _, ok := pkg[target]; !ok {
				t.Errorf("%s: relationship %s targets missing %s", name, r.Id, target)
			}
		}
		if body, ok := pkg[source]; ok {
			for _, m := range regexp.MustCompile(`r:(?:id|embed)="([^"]+)"`).FindAllStringSubmatch(body, -1) {
				if !ids[m[1]] {
					t.Errorf("%s uses undefined relationship %s", source, m[1])
				}
			}
		}
	}
	for name, content := range pkg {
		if strings.HasPrefix(name, "word/") && strings.HasSuffix(name, ".xml") {
			if regexp.MustCompile(`r:(?:id|embed)="`).MatchString(content) {
				dir, file := splitPartName(name)
				if _, ok := pkg[dir+"_rels/"+file+".rels"]; !ok {
					t.Errorf("%s uses relationships but has no .rels part", name)
				}
			}
		}
	}
	if strings.Contains(pkg["word/settings.xml"], "updateFields") {
		t.Error("settings must not ask Word to update fields on open")
	}
}

// checkXML parses a part and checks the child order of every ordered
// WordprocessingML container.
func checkXML(t *testing.T, name, content string) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(content))
	type frame struct {
		name string
		last int
	}
	var stack []frame
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%s is not well-formed XML: %v", name, err)
		}
		switch el := token.(type) {
		case xml.StartElement:
			if len(stack) > 0 && el.Name.Space == wordNS {
				parent := &stack[len(stack)-1]
				if order, ok := schemaSequences[parent.name]; ok {
					i := slices.IndexFunc(order, func(group string) bool {
						return slices.Contains(strings.Split(group, "|"), el.Name.Local)
					})
					switch {
					case i < 0:
						t.Errorf("%s: <w:%s> is not allowed in <w:%s>", name, el.Name.Local, parent.name)
					case i < parent.last:
						t.Errorf("%s: <w:%s> is out of schema order in <w:%s>", name, el.Name.Local, parent.name)
					default:
						parent.last = i
					}
				}
			}
			local := ""
			if el.Name.Space == wordNS {
				local = el.Name.Local
			}
			stack = append(stack, frame{name: local})
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
}

func requireAll(t *testing.T, label, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: missing %q", label, w)
		}
	}
}

func refuteAll(t *testing.T, label, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Errorf("%s: unexpected %q", label, w)
		}
	}
}

func fixtureDocument(t *testing.T, name string) Document {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "docmodel", "testdata", name+".input.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Title  string         `json:"title"`
		Layout map[string]any `json:"layout"`
		Body   string         `json:"body"`
	}
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	d := Document{Title: input.Title, Source: input.Body, Layout: input.Layout, Dialect: 1, Date: "2026-01-15"}
	if len(input.Layout) > 0 {
		d.Dialect = docmodel.Dialect(model.LayoutJSON(input.Layout))
	}
	return d
}

// TestDOCXGoldenFixtures exports every shared docmodel fixture and checks the
// package structure of each.
func TestDOCXGoldenFixtures(t *testing.T) {
	t.Parallel()
	matches, err := filepath.Glob(filepath.Join("..", "docmodel", "testdata", "*.input.json"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, match := range matches {
		name := strings.TrimSuffix(filepath.Base(match), ".input.json")
		t.Run(name, func(t *testing.T) {
			d := fixtureDocument(t, name)
			data, warnings, err := DOCXWithWarnings(d)
			if err != nil {
				t.Fatal(err)
			}
			pkg := unpackDOCX(t, data)
			checkPackage(t, pkg)
			_ = warnings
		})
	}
}

func writeVaultImages(t *testing.T) *vault.Disk {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	disk, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disk.Close() })
	var raster bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y * 2), B: 90, A: 255})
		}
	}
	if err := png.Encode(&raster, img); err != nil {
		t.Fatal(err)
	}
	// A 1x1 lossless WebP.
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	for name, data := range map[string][]byte{"assets/chart.png": raster.Bytes(), "assets/seal.webp": webp, "assets/drawing.svg": []byte("<svg/>")} {
		if err := disk.Write(name, data, true); err != nil {
			t.Fatal(err)
		}
	}
	return disk
}

const featureLayout = `{
 "dialect": 2,
 "page": {"size": "A4", "margins": {"top": "25mm", "bottom": "25mm", "start": "25mm", "end": "20mm", "header": "12mm", "footer": "12mm", "gutter": "5mm"},
   "mirrorMargins": true, "border": {"line": "1pt solid #333333", "offset": "8mm", "pages": "all"}},
 "defaults": {"font": {"dhivehi": "Faruma", "english": "Georgia"}, "size": "12pt", "dhivehiSize": "13pt", "lineHeight": 1.6, "tabWidth": "12.7mm"},
 "styles": {
   "Lead": {"basedOn": "Normal", "size": "13pt", "color": "#444444", "next": "Normal"},
   "Ref": {"type": "character", "font": {"english": "Courier New"}, "size": "10pt"},
   "Ledger": {"type": "table", "borders": "horizontal", "headerBg": "#e8eef4", "stripe": "#f7f9fb"}
 },
 "headers": {"default": {"start": "{title}", "center": "", "end": "{page} / {pages}"}, "first": "none", "even": {"start": "{page}"}, "appendix": {"center": "Appendix"}},
 "footers": {"default": {"center": "{page}", "rule": true}},
 "watermark": {"text": "DRAFT", "color": "#888888", "opacity": 0.15, "angle": -35, "size": "96pt"},
 "numbering": {"headings": {"enabled": true, "levels": ["%1.", "%1.%2"], "format": "decimal"}, "pages": {"start": 1, "format": "decimal"},
   "captions": {"figure": "Figure {n}", "table": "Table {n}"}},
 "notes": {"footnoteFormat": "decimal", "endnoteFormat": "lower-roman"},
 "comments": {"c1": {"author": "Reviewer", "date": "2026-01-15", "text": "Check this figure."}}
}`

const featureBody = `:::toc{depth=2 title="Contents"}

# Summary {#sec-summary}

{style=Lead align=justify indent=1cm firstLine=0.5cm spaceBefore=6pt spaceAfter=12pt keepNext=true keepTogether=true widows=2 border="1pt solid #333333" bg="#fff3b0" outlineLevel=2 tabs="4cm:start,9cm:center:dot,15cm:end:dash"}
Lead text	with tabs [bold]{weight=700} [it]{italic=true} [col]{color="#a00000" bg="#eeeeee" u=double uColor="#0000ff" strike=double sup=true smallCaps=true caps=true tracking=0.05em hidden=true} [hl]{highlight="#ffff00"} [H]{.Ref} [x]{sub=true} [one]{strike=true}.[^n1]

{dir=rtl align=start}
ދިވެހި ބަސް English mixed

{dir=rtl align=right}
ރައްޔިތުން ކަނާތްފަރާތަށް

{dir=rtl align=left}
ވާތްފަރާތަށް

{dropCap=3}
Dropped capital paragraph text.

{pageBreakBefore=true}
After a forced break. See [](#fig-1) on page {pageref:fig-1}. Date {date:iso} {title} {sectionpages}. Fill {blank:4cm} {check} {checked} {select:"A|B|C"} {datefield} and $x^2$.[^e1]

[ins]{ins="Author|2026-01-15"} [del]{del="Author|2026-01-15"} [flagged]{comment=c1} [term]{index="Budget"}

[link](https://example.com)

![Chart](assets/chart.png){#fig-1 width=60% align=center wrap=start caption="{n}: Growth"}

![Seal](assets/seal.webp)

![Vector](assets/drawing.svg)

:::table{#tbl-1 widths="40%,30%,30%" borders=all stripe=true repeatHeader=true headerRows=2 caption="{n}: Budget" dir=rtl}
| Item | Amount | < |
|---|---:|---:|
| ^ | Planned | Actual |
| Equipment | 12 | 11 |
| Travel | 3 | 4 |
| {bg=#fdecea align=center} Total | < | < |
:::

:::table{.Ledger widths="30%,70%" borders=horizontal}
:::row{header=true}
:::cell
Step
:::
:::cell
Detail
:::
:::
:::row{cantSplit=true}
:::cell{valign=middle border="1pt solid #ff0000" padding=4pt}
Setup
:::
:::cell
- Install
- Open
:::
:::
:::

:::grid{cols="1fr 2fr" gap=8pt}
:::cell
Left
:::
:::cell
Right
:::
:::

:::callout{type=warning title="Careful"}
Inside callout.
:::

:::box{width=40% float=end bg="#eeeeee"}
Floating box.
:::

:::box{position=page x=2cm y=3cm}
Stamp.
:::

{list="decimal,lower-alpha" marker="%1.,(%2)" start=4}
4. First
   1. Sub

{list=thaana}
1. ހ

- bullet

:::columns{count=2 gap=1cm rule=true widths="60%,40%"}
Column one.

:::colbreak

Column two.
:::

## Second

:::keep
Kept one.

Kept two.
:::

:::list-of{kind=figure title="Figures"}

:::index{title="Index"}

$$
\frac{1}{2} + \sqrt{x}
$$

---

:::section{size=A4 orientation=landscape margin="20mm 20mm 20mm 20mm" columns=2 gap=8mm rule=true header=appendix break=odd pageStart=5 pageFormat=lower-roman verticalAlign=center lineNumbers=true}
# Appendix

Landscape text.

:::pagebreak

Next page.
:::

[^n1]: A footnote.
[^e1]: {note=end} An endnote.
`

func featureDocument(t *testing.T) Document {
	t.Helper()
	var layout map[string]any
	if err := json.Unmarshal([]byte(featureLayout), &layout); err != nil {
		t.Fatal(err)
	}
	return Document{Title: "Feature Report", Source: featureBody, Layout: layout, Dialect: 2, Date: "2026-01-15",
		Media: writeVaultImages(t)}
}

// TestDOCXFeatures asserts every row of the DOCX tables in section 4.1 of
// the rich-documents RFC (agentdocs/issue-98/04-architecture-and-spec.md).
func TestDOCXFeatures(t *testing.T) {
	t.Parallel()
	d := featureDocument(t)
	data, warnings, err := DOCXWithWarnings(d)
	if err != nil {
		t.Fatal(err)
	}
	pkg := unpackDOCX(t, data)
	checkPackage(t, pkg)
	doc := pkg["word/document.xml"]
	styles := pkg["word/styles.xml"]
	settings := pkg["word/settings.xml"]
	numbering := pkg["word/numbering.xml"]
	var headers, footers string
	for name, content := range pkg {
		if strings.HasPrefix(name, "word/header") {
			headers += content
		}
		if strings.HasPrefix(name, "word/footer") {
			footers += content
		}
	}

	t.Run("parts", func(t *testing.T) {
		for _, part := range []string{"word/numbering.xml", "word/footnotes.xml", "word/endnotes.xml", "word/comments.xml",
			"word/header1.xml", "word/footer1.xml", "word/media/image1.png"} {
			if _, ok := pkg[part]; !ok {
				t.Errorf("missing %s", part)
			}
		}
		requireAll(t, "content types", pkg["[Content_Types].xml"], `Extension="png" ContentType="image/png"`, ctFootnotes, ctComments, ctHeader, ctFooter)
		requireAll(t, "footnotes", pkg["word/footnotes.xml"], `w:type="separator" w:id="-1"`, `w:type="continuationSeparator" w:id="0"`, `<w:footnote w:id="1">`, "<w:footnoteRef/>", "A footnote.")
		requireAll(t, "endnotes", pkg["word/endnotes.xml"], `w:type="separator" w:id="-1"`, `w:id="0"`, "<w:endnoteRef/>", "An endnote.")
		requireAll(t, "settings", settings, `<w:footnote w:id="-1"/><w:footnote w:id="0"/>`, `<w:endnote w:id="-1"/>`, `<w:numFmt w:val="lowerRoman"/>`)
	})

	t.Run("typography", func(t *testing.T) {
		requireAll(t, "docDefaults", styles,
			`<w:rFonts w:ascii="Georgia" w:hAnsi="Georgia" w:eastAsia="Georgia" w:cs="Faruma"/>`, // dual-script fonts
			`<w:sz w:val="24"/><w:szCs w:val="26"/>`,                                             // Latin and Dhivehi sizes
			`w:line="384" w:lineRule="auto"/>`,                                                   // 1.6 line height
		)
		requireAll(t, "runs", doc,
			"<w:b/><w:bCs/>", "<w:i/><w:iCs/>", `<w:color w:val="A00000"/>`, `<w:highlight w:val="yellow"/>`,
			`<w:shd w:val="clear" w:color="auto" w:fill="EEEEEE"/>`, `<w:u w:val="double" w:color="0000FF"/>`,
			"<w:dstrike/>", "<w:strike/>", `<w:vertAlign w:val="superscript"/>`, `<w:vertAlign w:val="subscript"/>`,
			"<w:caps/>", "<w:smallCaps/>", `<w:spacing w:val="13"/>`, "<w:vanish/>",
			"<w:rtl/>", `<w:lang w:val="en-US" w:bidi="dv-MV"/>`, `<w:rStyle w:val="Ref"/>`)
		// Letter spacing is never written on a Thaana run.
		for _, run := range regexp.MustCompile(`<w:r>(.*?)</w:r>`).FindAllStringSubmatch(doc, -1) {
			if strings.Contains(run[1], "<w:rtl/>") && regexp.MustCompile(`<w:spacing w:val=`).MatchString(run[1]) {
				t.Errorf("tracking on a Thaana run: %s", run[1])
			}
		}
		requireAll(t, "named styles", styles, `w:styleId="Lead"`, `<w:basedOn w:val="Normal"/><w:next w:val="Normal"/>`,
			`<w:style w:type="character" w:styleId="Ref">`, `w:styleId="Ledger"`, `<w:name w:val="heading 1"/>`)
	})

	t.Run("paragraphs", func(t *testing.T) {
		requireAll(t, "paragraph properties", doc,
			`<w:pStyle w:val="Lead"/>`, "<w:keepNext/>", "<w:keepLines/>", "<w:pageBreakBefore/>", "<w:widowControl/>",
			`<w:outlineLvl w:val="1"/>`, `<w:pBdr><w:top w:val="single" w:sz="8"`, `<w:shd w:val="clear" w:color="auto" w:fill="FFF3B0"/>`,
			`<w:tab w:val="left" w:leader="none" w:pos="2268"/>`, `<w:tab w:val="center" w:leader="dot" w:pos="5102"/>`,
			`<w:tab w:val="right" w:leader="hyphen" w:pos="8504"/>`, "<w:tab/>",
			`<w:spacing w:before="120" w:after="240"/>`, `<w:ind w:left="567" w:firstLine="283"/>`, `<w:jc w:val="both"/>`,
			`<w:framePr w:dropCap="drop" w:lines="3"`, "<w:bidi/>")
	})

	t.Run("rtl alignment", func(t *testing.T) {
		// In a w:bidi paragraph Word reads jc=left as the leading edge (visual
		// right) and jc=right as the trailing edge (visual left).
		para := func(text string) string {
			i := strings.Index(doc, text)
			if i < 0 {
				t.Fatalf("missing %q", text)
			}
			start := strings.LastIndex(doc[:i], "<w:p>")
			return doc[start:i]
		}
		requireAll(t, "rtl start", para("ދިވެހި ބަސް"), "<w:bidi/>", `<w:jc w:val="left"/>`)
		requireAll(t, "rtl right", para("ރައްޔިތުން"), "<w:bidi/>", `<w:jc w:val="left"/>`)
		requireAll(t, "rtl left", para("ވާތްފަރާތަށް"), "<w:bidi/>", `<w:jc w:val="right"/>`)
		for _, c := range []struct {
			align string
			rtl   bool
			want  string
		}{{"start", false, "left"}, {"end", false, "right"}, {"left", false, "left"}, {"right", false, "right"},
			{"start", true, "left"}, {"end", true, "right"}, {"left", true, "right"}, {"right", true, "left"},
			{"center", true, "center"}, {"justify", true, "both"}} {
			if got := wordJC(c.align, c.rtl); got != c.want {
				t.Errorf("wordJC(%s, rtl=%v) = %s, want %s", c.align, c.rtl, got, c.want)
			}
		}
	})

	t.Run("page and sections", func(t *testing.T) {
		requireAll(t, "sections", doc,
			`<w:pgSz w:w="11906" w:h="16838"/>`, `w:orient="landscape"`, `w:gutter="283"`,
			`<w:type w:val="oddPage"/>`, `<w:type w:val="continuous"/>`,
			`<w:cols w:num="2" w:space="567" w:sep="1" w:equalWidth="0"><w:col w:w=`, `<w:cols w:num="2" w:space="454" w:sep="1"/>`,
			`<w:br w:type="column"/>`, `<w:br w:type="page"/>`,
			`<w:headerReference w:type="default"`, `<w:headerReference w:type="first"`, `<w:headerReference w:type="even"`,
			`<w:footerReference w:type="default"`, "<w:titlePg/>",
			`<w:pgNumType w:fmt="lowerRoman" w:start="5"/>`, `<w:pgBorders w:offsetFrom="page" w:display="allPages">`,
			`<w:vAlign w:val="center"/>`, `<w:lnNumType w:countBy="1"`)
		// Page margins map start/end to physical sides: LTR start = left.
		requireAll(t, "margins", doc, `<w:pgMar w:top="1417" w:right="1134" w:bottom="1417" w:left="1417"`)
		requireAll(t, "settings", settings, "<w:mirrorMargins/>", "<w:evenAndOddHeaders/>", `<w:defaultTabStop w:val="720"/>`)
		requireAll(t, "header slots", headers, `<w:tab w:val="center" w:leader="none"`, `<w:tab w:val="right" w:leader="none"`,
			`<w:instrText xml:space="preserve"> PAGE </w:instrText>`, `<w:instrText xml:space="preserve"> NUMPAGES </w:instrText>`,
			"Feature Report", "Appendix", `<v:textpath style="font-family:&quot;Calibri&quot;;font-size:1pt" string="DRAFT"/>`)
		requireAll(t, "footer rule", footers, `<w:pBdr><w:top w:val="single"`)
		// The section is last, so its properties become the body's final sectPr.
		if !strings.HasSuffix(doc, `<w:bidi/></w:sectPr></w:body></w:document>`) && !strings.Contains(doc[strings.LastIndex(doc, "<w:sectPr>"):], `w:orient="landscape"`) {
			t.Error("final sectPr should describe the trailing landscape section")
		}
	})

	t.Run("tables", func(t *testing.T) {
		requireAll(t, "tables", doc,
			`<w:tblW w:w="5000" w:type="pct"/>`, `<w:tblBorders><w:top w:val="single"`, `<w:tblLayout w:type="fixed"/>`,
			"<w:tblCellMar>", "<w:bidiVisual/>", `<w:tblCaption w:val="Table 1: Budget"/>`, `<w:gridCol w:w="`,
			`<w:gridSpan w:val="2"/>`, `<w:gridSpan w:val="3"/>`, `<w:vMerge w:val="restart"/>`, "<w:vMerge/>",
			`<w:tcW w:w="`, `<w:tcBorders><w:top w:val="single" w:sz="8" w:space="0" w:color="FF0000"/>`,
			`<w:shd w:val="clear" w:color="auto" w:fill="FDECEA"/>`, `<w:tcMar><w:top w:w="80"`, `<w:vAlign w:val="center"/>`,
			"<w:tblHeader/>", "<w:cantSplit/>", `<w:tblStyle w:val="Ledger"/>`, `<w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/>`)
		// Grid: borderless fixed table. Callout and boxes: single-cell tables.
		requireAll(t, "grid", doc, `<w:tblBorders><w:top w:val="nil"/>`)
		requireAll(t, "boxes", doc, `w:tblpXSpec="right"`, `<w:tblpPr w:vertAnchor="page" w:horzAnchor="page" w:tblpX="1134" w:tblpY="1701"/>`,
			"Careful", `<w:shd w:val="clear" w:color="auto" w:fill="FFF4E5"/>`)
	})

	t.Run("lists and numbering", func(t *testing.T) {
		requireAll(t, "numbering", numbering, "<w:abstractNum ", `<w:numFmt w:val="lowerLetter"/>`, `<w:lvlText w:val="(%2)"/>`,
			`<w:startOverride w:val="4"/>`, `<w:numFmt w:val="bullet"/>`, `<w:pStyle w:val="Heading1"/>`, `<w:lvlText w:val="%1.%2"/>`)
		requireAll(t, "numbered paragraphs", doc, "<w:numPr>", "ހ.</w:t><w:tab/>")
		found := false
		for _, w := range warnings {
			if w.Code == docmodel.WarnDocxFallback && strings.Contains(w.Message, "thaana") {
				found = true
			}
		}
		if !found {
			t.Errorf("Thaana list numbering should report docx_fallback, got %v", warnings)
		}
	})

	t.Run("controls, images and fields", func(t *testing.T) {
		requireAll(t, "controls", doc, "<w14:checkbox>", `<w14:checked w14:val="1"/>`, "<w:dropDownList>",
			`<w:listItem w:displayText="B" w:value="B"/>`, "<w:date>", `<w:fitText w:val="2268"`)
		requireAll(t, "images", doc, "<wp:anchor ", `<wp:wrapSquare wrapText="bothSides"/>`, "<wp:inline ", `<a:blip r:embed="`)
		if _, ok := pkg["word/media/image2.png"]; !ok {
			t.Error("WebP image should be converted to PNG")
		}
		requireAll(t, "fields", doc, `SEQ Figure \* ARABIC`, `SEQ Table \* ARABIC`, " PAGEREF ez_fig_1 \\h ", " REF ez_fig_1 \\h ",
			` DATE \@ &#34;yyyy-MM-dd&#34; `, " TITLE ", " SECTIONPAGES ", "2026-01-15")
		requireAll(t, "toc", doc, ` TOC \o &#34;1-2&#34; \h \z \u `, `<w:hyperlink w:anchor="ez_sec_summary" w:history="1">`,
			`<w:pStyle w:val="TOC1"/>`, ` TOC \h \z \c &#34;Figure&#34; `, " INDEX ", ` XE "Budget" `, "Budget</w:t><w:tab/>")
		requireAll(t, "bookmarks and links", doc, `<w:bookmarkStart w:id="`, `w:name="ez_fig_1"/>`, "<w:bookmarkEnd ",
			`<w:hyperlink r:id="`)
		requireAll(t, "rels", pkg["word/_rels/document.xml.rels"], `Target="https://example.com" TargetMode="External"`)
		requireAll(t, "notes", doc, `<w:footnoteReference w:id="1"/>`, `<w:endnoteReference w:id="1"/>`)
		requireAll(t, "comments", doc, `<w:commentRangeStart w:id="0"/>`, `<w:commentRangeEnd w:id="0"/>`, `<w:commentReference w:id="0"/>`)
		requireAll(t, "comments.xml", pkg["word/comments.xml"], `w:author="Reviewer"`, `w:date="2026-01-15T00:00:00Z"`, "Check this figure.")
		requireAll(t, "revisions", doc, `<w:ins w:id="`, `w:author="Author" w:date="2026-01-15T00:00:00Z"`, "<w:del ", "<w:delText")
		requireAll(t, "math", doc, "<m:oMathPara><m:oMath>", "<m:f>", "<m:rad>", "<m:sSup>")
		missing := false
		for _, w := range warnings {
			if w.Code == docmodel.WarnMissingMedia && strings.Contains(w.Message, "drawing.svg") {
				missing = true
			}
		}
		if !missing {
			t.Errorf("an SVG should be reported as not embedded: %v", warnings)
		}
		requireAll(t, "svg fallback", doc, "[Vector (drawing.svg)]")
	})
}

// TestDOCXClassicDefaults covers dialect 1 without a layout: A4, 900-twip
// margins, 12pt and the app's line-height setting rather than a fixed 360.
func TestDOCXClassicDefaults(t *testing.T) {
	t.Parallel()
	d := FromSnapshot(model.DocumentSnapshot{Title: "Classic", Body: "Plain paragraph.\n\n## Heading\n\n- item"})
	d.Typography.LineHeight = 2
	data, err := DOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	pkg := unpackDOCX(t, data)
	checkPackage(t, pkg)
	requireAll(t, "page", pkg["word/document.xml"], `<w:pgSz w:w="11906" w:h="16838"/>`,
		`<w:pgMar w:top="900" w:right="900" w:bottom="900" w:left="900" w:header="450" w:footer="450" w:gutter="0"/>`,
		`<w:pStyle w:val="Title"/>`, "Classic", `<w:pStyle w:val="Heading2"/>`)
	requireAll(t, "defaults", pkg["word/styles.xml"], `<w:sz w:val="24"/>`, `w:line="480" w:lineRule="auto"`)
	refuteAll(t, "defaults", pkg["word/document.xml"], `w:line="360"`)
}

func TestDOCXRTLDocument(t *testing.T) {
	t.Parallel()
	d := fixtureDocument(t, "letter-dv")
	d.ExplicitDirection = "rtl"
	data, err := DOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	pkg := unpackDOCX(t, data)
	checkPackage(t, pkg)
	doc := pkg["word/document.xml"]
	// An RTL section mirrors its start/end margins onto the physical sides.
	requireAll(t, "rtl", doc, "<w:bidiVisual/>", "<w:bidi/></w:sectPr>", "<w:rtl/>")
}
