package convert

import (
	"testing"

	"edzet/internal/presentations"
)

func TestPresentationRelationshipOrder(t *testing.T) {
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
