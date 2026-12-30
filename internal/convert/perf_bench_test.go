package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"edzet/internal/presentations"
)

func buildSyntheticPPTX(t testing.TB, slideCount, masterShapes int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	var sldIds, presRels strings.Builder
	for i := 1; i <= slideCount; i++ {
		fmt.Fprintf(&sldIds, `<p:sldId id="%d" r:id="rId%d"/>`, 255+i, i)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, i, i)
	}
	add("ppt/presentation.xml", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`+
		`<p:sldIdLst>`+sldIds.String()+`</p:sldIdLst>`+
		`<p:sldSz cx="12192000" cy="6858000"/>`+
		`</p:presentation>`)
	add("ppt/_rels/presentation.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+presRels.String()+`</Relationships>`)

	add("ppt/theme/theme1.xml", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">`+
		`<a:themeElements>`+
		`<a:clrScheme name="Office"><a:dk1><a:srgbClr val="112233"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:accent1><a:srgbClr val="0066CC"/></a:accent1></a:clrScheme>`+
		`<a:fontScheme name="Office"><a:majorFont><a:latin typeface="Calibri"/><a:font script="Thaa" typeface="MV Waheed"/></a:majorFont><a:minorFont><a:latin typeface="Calibri"/><a:font script="Thaa" typeface="Faruma"/></a:minorFont></a:fontScheme>`+
		`</a:themeElements></a:theme>`)

	var masterSp strings.Builder
	for j := 0; j < masterShapes; j++ {
		fmt.Fprintf(&masterSp, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Decor %d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`+
			`<p:spPr><a:xfrm><a:off x="%d" y="100000"/><a:ext cx="200000" cy="200000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:schemeClr val="accent1"/></a:solidFill></p:spPr>`+
			`<p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr sz="1400"><a:latin typeface="+mn-lt"/></a:rPr><a:t>Brand %d</a:t></a:r></a:p></p:txBody></p:sp>`,
			10+j, j, 100000+j*250000, j)
	}
	add("ppt/slideMasters/slideMaster1.xml", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<p:sldMaster xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">`+
		`<p:cSld><p:bg><p:bgPr><a:solidFill><a:schemeClr val="lt1"/></a:solidFill></p:bgPr></p:bg><p:spTree>`+masterSp.String()+`</p:spTree></p:cSld>`+
		`<p:clrMap bg1="lt1" tx1="dk1" accent1="accent1"/></p:sldMaster>`)
	add("ppt/slideMasters/_rels/slideMaster1.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/>`+
		`</Relationships>`)

	add("ppt/slideLayouts/slideLayout1.xml", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<p:sldLayout xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">`+
		`<p:cSld><p:spTree>`+
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="457200" y="274638"/><a:ext cx="8229600" cy="1143000"/></a:xfrm></p:spPr></p:sp>`+
		`</p:spTree></p:cSld></p:sldLayout>`)
	add("ppt/slideLayouts/_rels/slideLayout1.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>`+
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="../slideMasters/slideMaster1.xml"/>`+
		`</Relationships>`)

	for i := 1; i <= slideCount; i++ {
		showAttr := ""
		if i == slideCount && slideCount > 1 {
			showAttr = ` showMasterSp="0"`
		}
		add(fmt.Sprintf("ppt/slides/slide%d.xml", i), `<?xml version="1.0" encoding="UTF-8"?>`+
			`<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`+showAttr+`>`+
			`<p:cSld><p:spTree>`+
			`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>`+
			`<p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr b="1" sz="3200"><a:solidFill><a:schemeClr val="dk1"/></a:solidFill><a:latin typeface="+mj-lt"/></a:rPr><a:t>Slide `+fmt.Sprintf("%d", i)+`</a:t></a:r></a:p></p:txBody></p:sp>`+
			`</p:spTree></p:cSld></p:sld>`)
		add(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", i), `<?xml version="1.0" encoding="UTF-8"?>`+
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`+
			`</Relationships>`)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPPTXMasterCachingCorrectness(t *testing.T) {
	t.Parallel()
	data := buildSyntheticPPTX(t, 10, 5)
	body, err := Presentation(context.Background(), data, nil)
	if err != nil {
		t.Fatalf("Presentation failed: %v", err)
	}
	deck, err := presentations.Parse(body)
	if err != nil {
		t.Fatalf("Parse serialized deck failed: %v", err)
	}
	if len(deck.Slides) != 10 {
		t.Fatalf("expected 10 slides, got %d", len(deck.Slides))
	}
	seenIDs := map[string]bool{}
	for i, s := range deck.Slides {
		wantEls := 6 // 5 master shapes + 1 title
		if i == 9 {
			wantEls = 1 // showMasterSp="0" on last slide
		}
		if len(s.Elements) != wantEls {
			t.Fatalf("slide %d: got %d elements, want %d", i, len(s.Elements), wantEls)
		}
		if s.Background != "#FFFFFF" {
			t.Fatalf("slide %d: got background %q, want #FFFFFF", i, s.Background)
		}
		for _, el := range s.Elements {
			if seenIDs[el.ID] {
				t.Fatalf("duplicate element ID %q on slide %d", el.ID, i)
			}
			seenIDs[el.ID] = true
		}
	}
}

func BenchmarkPPTXConvert_100Slides(b *testing.B) {
	data := buildSyntheticPPTX(b, 100, 15)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		body, err := Presentation(ctx, data, nil)
		if err != nil || len(body) == 0 {
			b.Fatalf("Presentation failed: %v", err)
		}
	}
}

func BenchmarkDOCXConvert_5000Runs(b *testing.B) {
	var docXML strings.Builder
	docXML.WriteString(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for i := 0; i < 500; i++ {
		docXML.WriteString(`<w:p><w:pPr><w:jc w:val="both"/><w:spacing w:before="120" w:after="120" w:line="360"/><w:ind w:left="240" w:firstLine="120"/></w:pPr>`)
		for j := 0; j < 10; j++ {
			docXML.WriteString(`<w:r><w:rPr><w:b/><w:i/><w:rFonts w:ascii="Georgia" w:cs="Faruma"/><w:sz w:val="24"/><w:color w:val="112233"/><w:u w:val="single"/></w:rPr><w:t>Hello </w:t></w:r>`)
		}
		docXML.WriteString(`</w:p>`)
	}
	docXML.WriteString(`</w:body></w:document>`)
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		b.Fatal(err)
	}
	_, _ = w.Write([]byte(docXML.String()))
	_ = zw.Close()
	data := zbuf.Bytes()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := docx(data, nil)
		if err != nil || len(res.File.Body) == 0 {
			b.Fatalf("docxDocument failed: %v", err)
		}
	}
}

func BenchmarkHTMLConvert_RepeatedDataURI(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	var htmlBuf strings.Builder
	htmlBuf.WriteString("<html><body>")
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&htmlBuf, `<p dir="rtl" style="direction:rtl; text-align:right; color:#112233; break-before:auto"><span style="color:#0055aa; font-size:14pt">Text %d</span> <img src="%s" alt="pic" style="width:120px; float:left"></p>`, i, uri)
	}
	htmlBuf.WriteString("</body></html>")
	data := []byte(htmlBuf.String())
	saver := func(name string, _ []byte) (string, error) { return "assets/" + name, nil }

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := htmlDocument(data, saver)
		if err != nil || len(res.File.Body) == 0 {
			b.Fatalf("htmlDocument failed: %v", err)
		}
	}
}

func BenchmarkOfficeAvailable(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = OfficeAvailable()
	}
}
