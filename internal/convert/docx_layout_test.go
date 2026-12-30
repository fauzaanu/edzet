package convert

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/vault"
)

func TestDOCXLayoutAfterReopen(t *testing.T) {
	t.Parallel()
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	doc := `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><w:body>
<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:rPr><w:sz w:val="38"/><w:color w:val="007799"/><w:rFonts w:ascii="Arial"/></w:rPr><w:t>Field notes</w:t></w:r></w:p>
<w:p><w:r><w:t>Coast</w:t></w:r><w:r><w:drawing><wp:anchor><wp:positionH relativeFrom="margin"><wp:align>right</wp:align></wp:positionH><wp:extent cx="1828800" cy="1097280"/><wp:wrapSquare wrapText="bothSides"/><a:blip r:embed="img"/></wp:anchor></w:drawing></w:r></w:p>
<w:p><w:pPr><w:bidi/><w:jc w:val="left"/><w:spacing w:after="120" w:line="360"/></w:pPr><w:r><w:rPr><w:rFonts w:cs="Faruma"/><w:szCs w:val="24"/></w:rPr><w:t>ދިވެހި</w:t></w:r></w:p>
<w:tbl><w:tblPr><w:tblW w:type="dxa" w:w="5400"/><w:jc w:val="right"/></w:tblPr><w:tblGrid><w:gridCol w:w="3600"/><w:gridCol w:w="1800"/></w:tblGrid>
<w:tr><w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p><w:r><w:t>Sites</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>Point A</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:drawing><wp:inline><wp:extent cx="914400" cy="548640"/><a:blip r:embed="img"/></wp:inline></w:drawing></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:br w:type="page"/><w:t>Next</w:t><w:br w:type="column"/><w:t>End</w:t></w:r></w:p>
<w:sectPr><w:pgSz w:w="14400" w:h="10800"/><w:pgMar w:left="720" w:right="900"/><w:cols w:num="2" w:space="480" w:sep="1"/></w:sectPr></w:body></w:document>`
	rels := `<Relationships><Relationship Id="img" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/photo.png"/></Relationships>`
	for _, xml := range []string{doc, strings.Replace(doc, "<wp:align>right</wp:align>", "<wp:posOffset>6000000</wp:posOffset>", 1)} {
		data := zipped(t, part("word/document.xml", xml), part("word/_rels/document.xml.rels", rels), fixturePart{name: "word/media/photo.png", body: imageData.Bytes()})
		saves := 0
		f, err := Document(t.Context(), "Field.docx", data, func(string, []byte) (string, error) { saves++; return "assets/photo.png", nil })
		if err != nil || saves != 1 {
			t.Fatalf("saves=%d err=%v", saves, err)
		}
		stored, err := f.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		f, err = vault.Parse("Field.edzet", stored)
		if err != nil || f.String("title") != "Field notes" {
			t.Fatalf("%v %q", err, f.String("title"))
		}
		layout, warnings := docmodel.ParseLayoutJSON(f.Layout())
		page := layout.Page
		if len(warnings) > 0 || layout.Dialect != 2 || page.Width != 14400 || page.Height != 10800 || page.Margins.Start != 720 || page.Margins.End != 900 || page.Columns.Count != 2 || page.Columns.Gap != 480 || !page.Columns.Rule {
			t.Fatalf("%+v %v", page, warnings)
		}
		d := docmodel.Parse(f.Body, layout, docmodel.Options{Direction: string(f.Direction())})
		if len(d.Warnings) != 0 {
			t.Fatalf("%+v\n%s", d.Warnings, f.Body)
		}
		html, _ := docmodel.HTML(docmodel.Resolve(d, docmodel.ResolveBase{}), docmodel.HTMLOptions{})
		assertContains(t, html, `ez-wrap-end`, `width:144pt;height:86.4pt`, `dir="rtl"`, `width:270pt`, `colspan="2"`, `width:72pt;height:43.2pt`)
		if strings.Index(html, "<figure") > strings.Index(html, "Coast") {
			t.Fatal("floating image followed anchor text")
		}
		assertContains(t, f.Body, ":::pagebreak", ":::colbreak", "size=19pt", "dvSize=12pt", "spaceAfter=6pt", `dvFont="Faruma"`)
	}
}

func TestDOCXRichLiteralAndScript(t *testing.T) {
	t.Parallel()
	doc := `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
	<w:p><w:pPr><w:bidi/></w:pPr><w:r><w:rPr><w:rFonts w:cs="Faruma"/><w:szCs w:val="24"/></w:rPr><w:t>ދިވެހި ބަސް ދިވެހި ބަސް {page} $2$ &lt; &amp; &gt;</w:t></w:r></w:p>
	</w:body></w:document>`
	f, err := Document(t.Context(), "Literal.docx", zipped(t, part("word/document.xml", doc)), nil)
	if err != nil || f.Direction() != "rtl" || f.String("lang") != "dv" {
		t.Fatalf("%v %+v", err, f)
	}
	layout, _ := docmodel.ParseLayoutJSON(f.Layout())
	d := docmodel.Parse(f.Body, layout, docmodel.Options{Direction: string(f.Direction())})
	assertContains(t, docmodel.RenderedText(d), "{page} $2$ < & >")

	// Literal HTML entity text must stay literal rather than unescaping into < / >.
	if got := richText("&lt;div&gt;"); got != `\&lt;div\&gt;` {
		t.Fatalf("richText literal entity = %q, want %q", got, `\&lt;div\&gt;`)
	}
}

func TestDOCXSectionDirectionOverridesScriptCounts(t *testing.T) {
	t.Parallel()
	const doc = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>English in an RTL section</w:t></w:r></w:p><w:sectPr><w:bidi/></w:sectPr></w:body></w:document>`
	f, err := Document(t.Context(), "mixed.docx", zipped(t, part("word/document.xml", doc)), nil)
	if err != nil || f.Direction() != "rtl" || f.String("dir") != "rtl" || f.String("lang") != "en" {
		t.Fatalf("direction=%q dir=%q lang=%q err=%v", f.Direction(), f.String("dir"), f.String("lang"), err)
	}
}
