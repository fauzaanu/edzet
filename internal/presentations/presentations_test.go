package presentations

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/deck.md")

// sampleDeck covers every element type, escaping edge cases, Thaana and
// English text, notes and per-slide transitions. The frontend parses the same
// golden file (frontend/tests/presentations.test.mjs) to keep both in step.
func sampleDeck() Deck {
	deck := Deck{Settings: DefaultSettings(Size16x9)}
	deck.Settings.Theme.HeadingFont = "MV Faseyha"
	deck.Settings.Transition = Transition{Type: "fade", DurationMs: 400, Advance: "click"}
	title := deck.NewSlide(LayoutTitle)
	title.ID = "s1"
	title.SetPlaceholder("title", "ދިވެހި ރިޕޯޓް")
	title.SetPlaceholder("subtitle", "Annual **review** 2026")
	title.Notes = "Welcome everyone.\n---\nKeep it short --> then move on."
	content := deck.NewSlide(LayoutTitleContent)
	content.ID = "s2"
	content.Transition = &Transition{Type: "slide", Advance: "delay", DelaySeconds: 5}
	content.SetPlaceholder("title", "Agenda")
	content.SetPlaceholder("body", "- First point\n  - Nested *detail*\n1. ފުރަތަމަ ނުކުތާ\n---\n\\---\n<!-- slide not a slide -->")
	content.Elements = append(content.Elements,
		Element{ID: "img", Type: ElementImage, X: 900, Y: 400, W: 300, H: 200, Src: "assets/cover%20art.png", Alt: "Cover [art]"},
		Element{ID: "box", Type: ElementShape, Shape: "roundRect", X: 60, Y: 600, W: 300, H: 80, Text: "Inside", Style: &Style{Fill: "#0f766e", Stroke: "#000000", StrokeWidth: 2}},
		Element{ID: "rule", Type: ElementLine, X: 60, Y: 590, W: 1100, H: 0, Style: &Style{Stroke: "#b45309", StrokeWidth: 3}},
	)
	data := deck.NewSlide(LayoutBlank)
	data.ID = "s3"
	data.Hidden = true
	data.Background = "#f4f4f5"
	data.Elements = append(data.Elements,
		Element{ID: "t1", Type: ElementTable, X: 60, Y: 60, W: 560, H: 240, Table: [][]string{{"Atoll", "Count"}, {"Malé | North", "12"}, {"ހއ", "multi\nline"}}},
		Element{ID: "c1", Type: ElementChart, X: 660, Y: 60, W: 560, H: 400, Chart: &Chart{Type: "bar", Title: "Visitors", Labels: []string{"Q1", "Q2", "Q3"}, Series: []Series{{Name: "2026", Values: []float64{3, 4.5, 2}}}}},
		Element{ID: "a1", Type: ElementAudio, X: 60, Y: 500, W: 300, H: 60, Src: "assets/intro.mp3"},
		Element{ID: "v1", Type: ElementVideo, X: 400, Y: 500, W: 320, H: 180, Src: "assets/clip.mp4", Alt: "Clip"},
	)
	deck.Slides = []Slide{title, content, data}
	return deck
}

func TestGoldenRoundTrip(t *testing.T) {
	body := Serialize(sampleDeck())
	golden := filepath.Join("testdata", "deck.md")
	if *update {
		if err := os.WriteFile(golden, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if body != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("serialized deck differs from golden file:\n%s", body)
	}
	deck, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if again := Serialize(deck); again != body {
		t.Fatalf("round trip changed the body:\n%s\n---- want ----\n%s", again, body)
	}
	if len(deck.Slides) != 3 || deck.Slides[0].Notes != "Welcome everyone.\n---\nKeep it short --> then move on." {
		t.Fatalf("notes lost: %#v", deck.Slides[0].Notes)
	}
	body2 := deck.Slides[1].Elements[1].Text
	if !strings.Contains(body2, "\n---\n\\---\n<!-- slide not a slide -->") {
		t.Fatalf("escaped content lost: %q", body2)
	}
	img := deck.Slides[1].Elements[2]
	if img.Src != "assets/cover%20art.png" || img.Alt != "Cover [art]" || img.W != 300 {
		t.Fatalf("image lost: %#v", img)
	}
	table := deck.Slides[2].Elements[0].Table
	if table[1][0] != "Malé | North" || table[2][1] != "multi\nline" {
		t.Fatalf("table lost: %#v", table)
	}
	if c := deck.Slides[2].Elements[1].Chart; c == nil || c.Series[0].Values[1] != 4.5 {
		t.Fatalf("chart lost: %#v", c)
	}
	if !deck.Slides[2].Hidden || deck.Slides[1].Transition.DelaySeconds != 5 {
		t.Fatalf("slide metadata lost")
	}
}

func TestSplitAndJoinBody(t *testing.T) {
	body := Serialize(sampleDeck())
	settings, slides, err := SplitBody(body)
	if err != nil || settings.Theme.HeadingFont != "MV Faseyha" || strings.HasPrefix(slides, "\n") || !strings.HasPrefix(slides, slidePrefix) {
		t.Fatalf("split: %v %#v %q", err, settings.Theme, slides[:20])
	}
	if JoinBody(settings, slides) != body {
		t.Fatal("join does not restore the body")
	}
	if _, _, err := SplitBody(deckPrefix + "{broken -->\n"); err == nil {
		t.Fatal("broken deck settings were accepted")
	}
}

func TestPlainMarpMarkdown(t *testing.T) {
	deck, err := Parse("# Hello\n\n- one\n- two\n\n---\n\n# Second\n\n<!-- notes\nSay hi\n-->\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(deck.Slides) != 2 || SlideTitle(deck.Slides[0]) != "Hello" || deck.Slides[1].Notes != "Say hi" {
		t.Fatalf("plain deck: %#v", deck.Slides)
	}
	if deck.Slides[0].Elements[1].Placeholder != "body" || deck.Slides[0].Elements[1].Text != "- one\n- two" {
		t.Fatalf("body placeholder: %#v", deck.Slides[0].Elements)
	}
	if deck.Settings.Size != Size16x9 || len(deck.Settings.Masters) != len(Layouts) {
		t.Fatal("defaults were not applied")
	}
}

func TestSlideOperations(t *testing.T) {
	deck := sampleDeck()
	if _, err := deck.Duplicate(0); err != nil {
		t.Fatal(err)
	}
	if len(deck.Slides) != 4 || deck.Slides[1].ID == "s1" || SlideTitle(deck.Slides[1]) != "ދިވެހި ރިޕޯޓް" {
		t.Fatalf("duplicate: %#v", deck.Slides[1])
	}
	deck.Slides[1].SetPlaceholder("title", "Copy")
	if SlideTitle(deck.Slides[0]) != "ދިވެހި ރިޕޯޓް" {
		t.Fatal("duplicate shares state with its source")
	}
	if err := deck.Reorder([]string{"s3", "s2", "s1"}); err == nil {
		t.Fatal("partial reorder was accepted")
	}
	ids := []string{"s3", deck.Slides[1].ID, "s2", "s1"}
	if err := deck.Reorder(ids); err != nil || deck.Slides[0].ID != "s3" {
		t.Fatalf("reorder: %v", err)
	}
	if err := deck.Reorder([]string{"s3", "s3", "s2", "s1"}); err == nil {
		t.Fatal("repeated IDs were accepted")
	}
	i, err := deck.Locate("", 4)
	if err != nil || deck.Slides[i].ID != "s1" {
		t.Fatalf("locate: %v", err)
	}
	if _, err := deck.Locate("missing", 0); err == nil {
		t.Fatal("missing slide was found")
	}
	if err := deck.Delete(i); err != nil || len(deck.Slides) != 3 {
		t.Fatal("delete failed")
	}
	if _, err := deck.Insert(deck.NewSlide("unknown"), 0); err != nil || deck.Slides[0].Layout != LayoutTitleContent {
		t.Fatal("unknown layouts fall back to title and content")
	}
}

func TestMasterInheritance(t *testing.T) {
	deck := sampleDeck()
	resolved := deck.Resolved(deck.Slides[1])
	if resolved[0].Placeholder != "title" || resolved[0].W != 1152 || resolved[0].Style.FontSize != 40 {
		t.Fatalf("title does not inherit the master: %#v", resolved[0])
	}
	master := deck.Settings.Masters[LayoutTitleContent]
	master.Elements[0].Y = 10
	master.Elements[0].Style = &Style{FontSize: 60, Bold: true, Color: "#ff0000"}
	master.Elements = append(master.Elements, Element{ID: "logo", Type: ElementText, X: 1100, Y: 680, W: 160, H: 30, Text: "Edzet"})
	deck.Settings.Masters[LayoutTitleContent] = master
	resolved = deck.Resolved(deck.Slides[1])
	if resolved[0].Text != "Edzet" {
		t.Fatalf("master decoration is not drawn first: %#v", resolved[0])
	}
	if resolved[1].Y != 10 || resolved[1].Style.FontSize != 60 || resolved[1].Style.Color != "#ff0000" {
		t.Fatalf("master edit does not reach the slide: %#v", resolved[1])
	}
	own := deck.Slides[1]
	own.Elements[0].X, own.Elements[0].Y, own.Elements[0].W, own.Elements[0].H = 1, 2, 3, 4
	own.Elements[0].Style = &Style{FontSize: 12}
	if r := deck.Resolved(own)[1]; r.Y != 2 || r.Style.FontSize != 12 || r.Style.Color != "#ff0000" {
		t.Fatalf("slide overrides are lost: %#v", r)
	}
	deck.SetSize(Size4x3)
	if got := deck.Settings.Masters[LayoutTitleContent].Elements[1].W; got != 1152*0.75 {
		t.Fatalf("size change did not scale masters: %v", got)
	}
}

func TestParagraphs(t *testing.T) {
	ps := Paragraphs("# Head\n- one **bold** and *it*\n  - two\n3. three\nsnake_case_name\nދިވެހި English")
	if len(ps) != 6 || ps[0].Heading != 1 || ps[1].List != "bullet" || ps[2].Level != 1 || ps[3].List != "number" {
		t.Fatalf("paragraphs: %#v", ps)
	}
	if runs := ps[1].Runs; len(runs) != 4 || !runs[1].Bold || runs[1].Text != "bold" || !runs[3].Italic {
		t.Fatalf("runs: %#v", runs)
	}
	if ps[4].Plain() != "snake_case_name" {
		t.Fatalf("underscores in words became italic: %#v", ps[4].Runs)
	}
	if !ps[5].RTL() || ps[1].RTL() || IsRTL("123 ދިވެހި") != true {
		t.Fatal("direction detection")
	}
}

func TestPPTXExport(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	var asked []string
	data, err := PPTX("Report <2026>", sampleDeck(), func(src string) ([]byte, error) {
		asked = append(asked, src)
		return png, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "assets/cover art.png" {
		t.Fatalf("media requests: %v", asked)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(rc)
		rc.Close()
		parts[f.Name] = string(content)
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			decoder := xml.NewDecoder(bytes.NewReader(content))
			for {
				if _, err := decoder.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s is not well-formed XML: %v", f.Name, err)
				}
			}
		}
	}
	if zr.File[0].Name != "[Content_Types].xml" {
		t.Fatal("content types must be the first part")
	}
	for _, name := range []string{"ppt/presentation.xml", "ppt/slides/slide3.xml", "ppt/notesSlides/notesSlide1.xml",
		"ppt/notesMasters/notesMaster1.xml", "ppt/theme/theme1.xml", "ppt/media/image1.png", "docProps/core.xml"} {
		if _, ok := parts[name]; !ok {
			t.Fatalf("missing part %s", name)
		}
	}
	types := parts["[Content_Types].xml"]
	for _, want := range []string{`PartName="/ppt/slides/slide1.xml"`, `PartName="/ppt/notesSlides/notesSlide3.xml"`, `Extension="png"`} {
		if !strings.Contains(types, want) {
			t.Fatalf("content types miss %s", want)
		}
	}
	slide1 := parts["ppt/slides/slide1.xml"]
	// The Thaana title flows right to left with Dhivehi runs.
	thaana := slide1[strings.Index(slide1, `<a:p>`):strings.Index(slide1, "ދިވެހި ރިޕޯޓް")]
	for _, want := range []string{`rtl="1"`, `algn="ctr"`, `lang="dv-MV"`} {
		if !strings.Contains(thaana, want) {
			t.Fatalf("Thaana title paragraph misses %s: %s", want, thaana)
		}
	}
	slide2 := parts["ppt/slides/slide2.xml"]
	i := strings.Index(slide2, "ފުރަތަމަ ނުކުތާ")
	numbered := slide2[strings.LastIndex(slide2[:i], "<a:p>"):i]
	for _, want := range []string{`algn="r"`, `rtl="1"`, `lang="dv-MV"`, `buAutoNum`} {
		if !strings.Contains(numbered, want) {
			t.Fatalf("Thaana list paragraph misses %s: %s", want, numbered)
		}
	}
	english := slide2[strings.LastIndex(slide2[:strings.Index(slide2, "First point")], "<a:p>"):strings.Index(slide2, "First point")]
	if strings.Contains(english, `rtl="1"`) || !strings.Contains(english, `algn="l"`) || !strings.Contains(english, `lang="en-US"`) {
		t.Fatalf("English paragraph should stay left to right: %s", english)
	}
	for _, want := range []string{`prst="roundRect"`, `prst="line"`, `<a:blip r:embed="rId3"/>`, `<p:push dir="l"/>`, `advTm="5000"`, `<a:t>Inside</a:t>`} {
		if !strings.Contains(slide2, want) {
			t.Fatalf("slide 2 misses %s", want)
		}
	}
	if !strings.Contains(parts["ppt/slides/_rels/slide2.xml.rels"], `Target="../media/image1.png"`) {
		t.Fatal("image relationship missing")
	}
	slide3 := parts["ppt/slides/slide3.xml"]
	for _, want := range []string{`show="0"`, `<a:tbl>`, `<a:t>Malé | North</a:t>`, `<a:t>Visitors</a:t>`, `Audio: intro.mp3`, `Video: Clip`, `F4F4F5`} {
		if !strings.Contains(slide3, want) {
			t.Fatalf("slide 3 misses %s", want)
		}
	}
	if !strings.Contains(parts["ppt/notesSlides/notesSlide1.xml"], "Keep it short --&gt; then move on.") {
		t.Fatal("speaker notes missing from notes slide")
	}
	if !strings.Contains(parts["docProps/core.xml"], "Report &lt;2026&gt;") {
		t.Fatal("title is not escaped")
	}
	if !strings.Contains(parts["ppt/theme/theme1.xml"], `typeface="MV Faseyha"`) {
		t.Fatal("theme heading font missing")
	}
}
