package convert

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/presentations"
)

func TestPresentationRelationshipOrder(t *testing.T) {
	t.Parallel()
	const manifest = `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst><p:sldId id="257" r:id="second"/><p:sldId id="256" r:id="first"/></p:sldIdLst></p:presentation>`
	const rels = `<Relationships><Relationship Id="first" Type="office/slide" Target="slides/slide1.xml"/><Relationship Id="second" Type="office/slide" Target="/ppt/slides/slide2.xml"/></Relationships>`
	slide := func(text string) string {
		return `<sld><cSld><spTree><sp><txBody><p><r><t>` + text + `</t></r></p></txBody></sp></spTree></cSld></sld>`
	}
	parts := []fixturePart{part("ppt/presentation.xml", manifest), part("ppt/_rels/presentation.xml.rels", rels), part("ppt/slides/slide1.xml", slide("First"))}
	if _, err := Presentation(t.Context(), zipped(t, parts...), nil); err == nil {
		t.Fatal("accepted a missing slide")
	}
	parts = append(parts, part("ppt/slides/slide2.xml", slide("Second")))
	body, err := Presentation(t.Context(), zipped(t, parts...), nil)
	if err != nil {
		t.Fatal(err)
	}
	deck, err := presentations.Parse(body)
	if err != nil || len(deck.Slides) != 2 || deck.Slides[0].Elements[0].Text != "Second" || deck.Slides[1].Elements[0].Text != "First" {
		t.Fatalf("wrong slide order: %v %v", deck.Slides, err)
	}
}

func TestPresentationLayersAndGroupedObjects(t *testing.T) {
	t.Parallel()
	const manifest = `<presentation xmlns:r="office"><sldSz cx="12192000" cy="6858000"/><sldIdLst><sldId r:id="one"/></sldIdLst></presentation>`
	const slide = `<sld show="0"><cSld><spTree>
 <sp><nvSpPr><nvPr><ph idx="9"/></nvPr></nvSpPr>
 <spPr><xfrm><off x="0" y="95250"/></xfrm></spPr><txBody><p><pPr algn="r"/><r><rPr b="0" i="1"><cs typeface="MV Boli"/></rPr><t>ދިވެހި</t></r></p></txBody></sp>
 <grpSp><grpSpPr><xfrm><off x="952500" y="952500"/><ext cx="190500" cy="190500"/><chOff x="95250" y="95250"/><chExt cx="95250" cy="95250"/></xfrm></grpSpPr>
 <grpSp><grpSpPr><xfrm><off x="95250" y="190500"/></xfrm></grpSpPr>
 <sp><spPr><xfrm rot="900000"><off x="-95250" y="0"/><ext cx="95250" cy="95250"/></xfrm><prstGeom prst="ellipse"/><solidFill><srgbClr val="012ABC"/></solidFill></spPr></sp>
 </grpSp></grpSp></spTree></cSld></sld>`
	const layout = `<sldLayout><cSld><spTree><sp><nvSpPr><nvPr><ph idx="9" type="ctrTitle"/></nvPr></nvSpPr><txBody><p><r><t>Layout prompt</t></r></p></txBody></sp></spTree></cSld></sldLayout>`
	const master = `<sldMaster><cSld><bg><bgPr><solidFill><schemeClr val="bg1"/></solidFill></bgPr></bg><spTree>
 <sp><spPr><xfrm><off x="-95250" y="0"/><ext cx="12382500" cy="95250"/></xfrm><prstGeom prst="rect"/><solidFill><srgbClr val="ABABAB"/></solidFill></spPr></sp>
 <sp><nvSpPr><nvPr><ph type="title"/></nvPr></nvSpPr><spPr><xfrm><off x="95250" y="0"/><ext cx="4762500" cy="952500"/></xfrm></spPr><txBody><p><r><t>Master prompt</t></r></p></txBody></sp></spTree></cSld>
 <clrMap bg1="lt1"/><txStyles><titleStyle><lvl1pPr><defRPr b="1" sz="2400"><solidFill><srgbClr val="224466"/></solidFill></defRPr></lvl1pPr></titleStyle></txStyles></sldMaster>`
	const theme = `<theme><themeElements><clrScheme><lt1><srgbClr val="EEF0FF"/></lt1></clrScheme></themeElements></theme>`
	const notes = `<notes><cSld><spTree><sp><nvSpPr><nvPr><ph type="body"/></nvPr></nvSpPr><txBody><p><r><t>Notes</t></r></p></txBody></sp></spTree></cSld></notes>`
	data := zipped(t,
		part("ppt/presentation.xml", manifest),
		part("ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="one" Type="office/slide" Target="slides/s.xml"/></Relationships>`),
		part("ppt/slides/s.xml", slide),
		part("ppt/slides/_rels/s.xml.rels", `<Relationships><Relationship Id="a" Type="office/slideLayout" Target="../slideLayouts/l.xml"/><Relationship Id="b" Type="office/notesSlide" Target="../notesSlides/n.xml"/><Relationship Id="c" Type="office/image" TargetMode="External" Target="https://example.invalid/image.png"/></Relationships>`),
		part("ppt/slideLayouts/l.xml", layout),
		part("ppt/slideLayouts/_rels/l.xml.rels", `<Relationships><Relationship Id="a" Type="office/slideMaster" Target="../slideMasters/m.xml"/></Relationships>`),
		part("ppt/slideMasters/m.xml", master),
		part("ppt/slideMasters/_rels/m.xml.rels", `<Relationships><Relationship Id="a" Type="office/theme" Target="../theme/t.xml"/></Relationships>`),
		part("ppt/theme/t.xml", theme), part("ppt/notesSlides/n.xml", notes))
	body, err := Presentation(t.Context(), data, nil)
	if err != nil {
		t.Fatal(err)
	}
	deck, err := presentations.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	s := deck.Slides[0]
	if len(s.Elements) != 3 || s.Background != "#EEF0FF" || s.Notes != "Notes" || !s.Hidden {
		t.Fatalf("unexpected slide: %+v", s)
	}
	band, title, dot := s.Elements[0], s.Elements[1], s.Elements[2]
	if band.X != -10 || band.W != 1300 || band.Shape != "rect" {
		t.Fatalf("master artwork: %+v", band)
	}
	if title.X != 0 || title.Y != 10 || title.W != 500 || title.H != 100 || title.Text != "ދިވެހި" {
		t.Fatalf("inherited title: %+v", title)
	}
	if st := title.Style; st == nil || st.Color != "#224466" || st.Bold || !st.Italic || st.FontSize != 32 || st.Align != "start" || st.FontFamily != "MV Boli" {
		t.Fatalf("text style: %+v", st)
	}
	if dot.X != 80 || dot.Y != 120 || dot.W != 20 || dot.H != 20 || dot.Rotation != 15 || dot.Shape != "ellipse" || dot.Style.Fill != "#012ABC" {
		t.Fatalf("nested shape: %+v", dot)
	}
}

func TestPresentationCachedCharts(t *testing.T) {
	t.Parallel()
	const manifest = `<presentation xmlns:r="office"><sldIdLst><sldId r:id="s"/></sldIdLst></presentation>`
	const slide = `<sld xmlns:r="office"><cSld><spTree><graphicFrame><xfrm><off x="914400" y="914400"/><ext cx="7315200" cy="4572000"/></xfrm><graphic><graphicData><chart r:id="c"/></graphicData></graphic></graphicFrame></spTree></cSld></sld>`
	for _, kind := range []string{"bar", "pie", "line"} {
		for _, number := range []string{"9", "NaN"} {
			xml := `<chartSpace><chart><plotArea><` + kind + `Chart><ser>
   <tx><v>Count</v></tx>
   <cat><strRef><strCache><ptCount val="2"/><pt idx="1"><v>B</v></pt><pt idx="0"><v>A</v></pt></strCache></strRef></cat>
   <val><numLit><ptCount val="2"/><pt idx="0"><v>4</v></pt><pt idx="1"><v>` + number + `</v></pt></numLit></val>
   </ser></` + kind + `Chart></plotArea></chart></chartSpace>`
			body, err := Presentation(t.Context(), zipped(t,
				part("ppt/presentation.xml", manifest),
				part("ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="s" Type="office/slide" Target="slides/s.xml"/></Relationships>`),
				part("ppt/slides/s.xml", slide),
				part("ppt/slides/_rels/s.xml.rels", `<Relationships><Relationship Id="c" Type="office/chart" Target="../charts/one.xml"/></Relationships>`),
				part("ppt/charts/one.xml", xml)), nil)
			if number == "NaN" {
				if err == nil {
					t.Fatalf("fabricated %s values from invalid cache", kind)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			deck, err := presentations.Parse(body)
			if err != nil {
				t.Fatal(err)
			}
			el := deck.Slides[0].Elements[0]
			c := el.Chart
			if el.X != 96 || el.H != 480 || c == nil || c.Type != kind || c.Labels[0] != "A" || c.Series[0].Name != "Count" || c.Series[0].Values[1] != 9 {
				t.Fatalf("chart: %+v %+v", el, c)
			}
		}
	}
}

func TestPresentationImageStretchCropAndReuse(t *testing.T) {
	t.Parallel()
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	pic := func(crop string) string {
		return `<pic><blipFill><blip embed="im"/>` + crop + `<stretch><fillRect/></stretch></blipFill><spPr><xfrm><off x="4572000" y="0"/><ext cx="4572000" cy="6858000"/></xfrm></spPr></pic>`
	}
	src := zipped(t,
		part("ppt/presentation.xml", `<presentation xmlns:r="office"><sldIdLst><sldId r:id="s"/></sldIdLst></presentation>`),
		part("ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="s" Type="office/slide" Target="slides/s.xml"/></Relationships>`),
		part("ppt/slides/s.xml", `<sld><cSld><spTree>`+pic("")+pic(`<srcRect l="50000"/>`)+`</spTree></cSld></sld>`),
		part("ppt/slides/_rels/s.xml.rels", `<Relationships><Relationship Id="im" Type="office/image" Target="../media/test.png"/></Relationships>`),
		fixturePart{name: "ppt/media/test.png", body: raster.Bytes()})
	dir := t.TempDir()
	saves := 0
	body, err := Presentation(t.Context(), src, func(name string, data []byte) (string, error) {
		saves++
		return "assets/" + name, os.WriteFile(filepath.Join(dir, name), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	deck, err := presentations.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	els := deck.Slides[0].Elements
	if saves != 1 || len(els) != 2 || els[0].Fit != "fill" || els[1].Fit != "cover" || els[1].Focus != "100% 50%" || els[0].Src != els[1].Src {
		t.Fatalf("image fitting: %+v", els)
	}
	markup, err := BuildSlideHTML(deck, 0, dir, 1280, 720)
	if err != nil || !strings.Contains(markup, "object-fit:fill;") || !strings.Contains(markup, "object-fit:cover;object-position:100% 50%;") {
		t.Fatalf("image fit lost in render: %v %s", err, markup)
	}
}
