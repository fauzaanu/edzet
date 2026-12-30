package docmodel

import (
	"strings"
	"testing"

	"edzet/internal/citations"
)

func sampleCitationLibrary() *citations.Library {
	return &citations.Library{
		Version: 1,
		Items: []citations.Reference{
			{
				ID:             "smith2024",
				Type:           citations.TypeArticleJournal,
				Title:          "Coral Reef Resilience in the Indian Ocean",
				Author:         []citations.Name{{Family: "Smith", Given: "Jane"}},
				Issued:         &citations.Date{DateParts: [][]int{{2024}}},
				ContainerTitle: "Marine Ecology Journal",
				Volume:         "42",
				Issue:          "3",
				Page:           "112-130",
				DOI:            "10.1234/mej.2024.001",
			},
			{
				ID:        "ali2023",
				Type:      citations.TypeBook,
				Title:     "ދިވެހި ބަހުގެ ތާރީޚު",
				Author:    []citations.Name{{Family: "ޢަލީ", Given: "ޙަސަން"}},
				Issued:    &citations.Date{DateParts: [][]int{{2023}}},
				Publisher: "މާލެ ޕްރެސް",
				Language:  "dv",
			},
		},
	}
}

func TestAcademicPresets(t *testing.T) {
	want := map[string]struct {
		dir      string
		pageSize string
		columns  int
		style    string
		bibTitle string
		locale   string
	}{
		"apa7":        {dir: "", pageSize: "Letter", columns: 1, style: "apa7", bibTitle: "References"},
		"mla9":        {dir: "", pageSize: "Letter", columns: 1, style: "mla9", bibTitle: "Works Cited"},
		"chicago17":   {dir: "", pageSize: "Letter", columns: 1, style: "chicago17-notes", bibTitle: "Bibliography"},
		"ieee":        {dir: "", pageSize: "Letter", columns: 2, style: "ieee", bibTitle: "References"},
		"thesis":      {dir: "", pageSize: "A4", columns: 1, style: "apa7", bibTitle: "References"},
		"academic-dv": {dir: "rtl", pageSize: "A4", columns: 1, style: "apa7", bibTitle: "މަޞްދަރުތައް", locale: "dv"},
	}

	listed := map[string]bool{}
	for _, name := range Presets() {
		listed[name] = true
	}

	for name, tc := range want {
		if !listed[name] {
			t.Errorf("Presets() missing %q", name)
		}
		raw, dir, ok := Preset(name)
		if !ok {
			t.Fatalf("Preset(%q) not found", name)
		}
		if dir != tc.dir {
			t.Errorf("Preset(%q) dir = %q, want %q", name, dir, tc.dir)
		}
		layout, warnings := ParseLayoutJSON(raw)
		if len(warnings) != 0 {
			t.Errorf("Preset(%q) warnings = %v", name, warnings)
		}
		if layout.Page.Size != tc.pageSize {
			t.Errorf("Preset(%q) page.size = %q, want %q", name, layout.Page.Size, tc.pageSize)
		}
		if layout.Page.Columns.Count != tc.columns {
			t.Errorf("Preset(%q) columns = %d, want %d", name, layout.Page.Columns.Count, tc.columns)
		}
		if layout.Citations == nil {
			t.Fatalf("Preset(%q) missing citations config", name)
		}
		if layout.Citations.Style != tc.style || layout.Citations.BibliographyTitle != tc.bibTitle || !layout.Citations.AutoBibliography || layout.Citations.Locale != tc.locale {
			t.Errorf("Preset(%q) citations = %+v", name, layout.Citations)
		}
	}
}

func TestCitationInlineParsingAndNoFalsePositives(t *testing.T) {
	body := strings.Join([]string{
		"One [@smith2024] and two [@smith2024, p. 42] and [-@smith2024] and [+@smith2024] and [see @smith2024; @ali2023].",
		"",
		"Link [click](https://example.com) and [@user](https://example.com/u) and [ref][r1] and [foo@bar.com] and [info@example.org]{.Ref} and `[@code]` and \\[@esc] and note[^fn1].",
		"",
		"[r1]: https://example.com/ref",
		"",
		"[^fn1]: A footnote.",
	}, "\n")

	doc := Parse(body, Layout{Dialect: 2}, Options{})
	p1 := doc.Blocks[0]
	var cites []*Inline
	for _, in := range p1.Inlines {
		if in.Kind == InlineCitation {
			cites = append(cites, in)
		}
	}
	if len(cites) != 5 {
		t.Fatalf("expected 5 citations in p1, got %d: %+v", len(cites), p1.Inlines)
	}
	if cites[0].Arg != "smith2024" || cites[0].Text != "[@smith2024]" {
		t.Errorf("cite[0] = %+v", cites[0])
	}
	if cites[4].Arg != "smith2024,ali2023" {
		t.Errorf("cite[4].Arg = %q, want smith2024,ali2023", cites[4].Arg)
	}

	p2 := doc.Blocks[1]
	for _, in := range p2.Inlines {
		if in.Kind == InlineCitation {
			t.Errorf("unexpected false-positive citation in p2: %+v", in)
		}
	}
}

func TestEquationAutoNumberingAndListOf(t *testing.T) {
	body := strings.Join([]string{
		":::list-of{kind=equation title=\"Equations\"}",
		"",
		"See [](#eq-energy) and [](#eq-euler).",
		"",
		"{#eq-energy}",
		"$$",
		"E = mc^2",
		"$$",
		"",
		"$$",
		"a^2 + b^2 = c^2",
		"$$",
		"",
		"{number=true}",
		"$$",
		"F = ma",
		"$$",
		"",
		"{#eq-euler}",
		"$$",
		"e^{i\\pi} + 1 = 0",
		"$$",
	}, "\n")

	doc := Parse(body, Layout{Dialect: 2}, Options{})
	if len(doc.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", doc.Warnings)
	}

	if a, ok := doc.Anchors["eq-energy"]; !ok || a.Kind != "equation" || a.Label != "Equation 1" {
		t.Fatalf("eq-energy anchor = %+v", a)
	}
	if a, ok := doc.Anchors["eq-euler"]; !ok || a.Kind != "equation" || a.Label != "Equation 3" {
		t.Fatalf("eq-euler anchor = %+v", a)
	}

	// Check cross-reference link text resolved to Equation 1 and Equation 3.
	paraText := PlainText(doc.Blocks[1].Inlines)
	if paraText != "See Equation 1 and Equation 3." {
		t.Errorf("cross-ref text = %q, want %q", paraText, "See Equation 1 and Equation 3.")
	}

	// Check numbers on math blocks: (1), "", (2), (3).
	gotNums := []string{doc.Blocks[2].Number, doc.Blocks[3].Number, doc.Blocks[4].Number, doc.Blocks[5].Number}
	wantNums := []string{"(1)", "", "(2)", "(3)"}
	for i := range wantNums {
		if gotNums[i] != wantNums[i] {
			t.Errorf("math[%d].Number = %q, want %q", i, gotNums[i], wantNums[i])
		}
	}

	res := Resolve(doc, ResolveBase{})
	out, hw := HTML(res, HTMLOptions{NoMath: true})
	if len(hw) != 0 {
		t.Fatalf("HTML warnings: %v", hw)
	}
	for _, sub := range []string{
		`data-ez-kind="equation"`,
		`<a href="#ez-eq-energy">Equation 1</a>`,
		`Equation 2`,
		`<a href="#ez-eq-euler">Equation 3</a>`,
		`class="ez-math ez-math-numbered"`,
		`<span class="ez-eq-num">(1)</span>`,
		`<span class="ez-eq-num">(2)</span>`,
		`<span class="ez-eq-num">(3)</span>`,
	} {
		if !strings.Contains(out, sub) {
			t.Errorf("HTML missing %q\n%s", sub, out)
		}
	}
}

func TestCitationsHTMLAndBibliography(t *testing.T) {
	lib := sampleCitationLibrary()

	t.Run("APA7 auto bibliography", func(t *testing.T) {
		raw, _, _ := Preset("apa7")
		layout, _ := ParseLayoutJSON(raw)
		doc := Parse("Reefs recover [@smith2024, p. 115] alongside local history [@ali2023].\n", layout, Options{})
		res := Resolve(doc, ResolveBase{})
		out, hw := HTML(res, HTMLOptions{Citations: lib})
		if len(hw) != 0 {
			t.Fatalf("warnings: %v", hw)
		}
		for _, sub := range []string{
			`<span class="ez-cite" data-ez-keys="smith2024" dir="ltr"><bdi dir="ltr">(Smith, 2024, p. 115)</bdi></span>`,
			`<section class="ez-bibliography" role="doc-bibliography"`,
			`<h2 class="ez-bib-title">References</h2>`,
			`id="ez-ref-smith2024"`,
			`id="ez-ref-ali2023"`,
			`dir="rtl"`,
		} {
			if !strings.Contains(out, sub) {
				t.Errorf("HTML missing %q\n%s", sub, out)
			}
		}
	})

	t.Run("Chicago17 notes emits footnotes for paginate.js", func(t *testing.T) {
		raw, _, _ := Preset("chicago17")
		layout, _ := ParseLayoutJSON(raw)
		doc := Parse("Claim supported by research [@smith2024, p. 120].\n\n:::bibliography{title=\"Sources\"}\n", layout, Options{})
		res := Resolve(doc, ResolveBase{})
		out, hw := HTML(res, HTMLOptions{Citations: lib})
		if len(hw) != 0 {
			t.Fatalf("warnings: %v", hw)
		}
		for _, sub := range []string{
			`<sup class="ez-fnref ez-cite-fnref" id="ez-fnref-cite-1" data-ez-keys="smith2024"><a href="#ez-fn-cite-1">1</a></sup>`,
			`<section class="ez-footnotes" role="doc-endnotes">`,
			`<li id="ez-fn-cite-1">`,
			`<h2 class="ez-bib-title">Sources</h2>`,
		} {
			if !strings.Contains(out, sub) {
				t.Errorf("HTML missing %q\n%s", sub, out)
			}
		}
		// Must not auto-append a second bibliography when explicit :::bibliography exists.
		if strings.Count(out, `class="ez-bibliography"`) != 1 {
			t.Errorf("expected exactly 1 bibliography section, got %d", strings.Count(out, `class="ez-bibliography"`))
		}
	})

	t.Run("PlainMarkdown with and without library", func(t *testing.T) {
		raw, _, _ := Preset("apa7")
		layout, _ := ParseLayoutJSON(raw)
		doc := Parse("Findings [@smith2024].\n", layout, Options{})
		plain := PlainMarkdown(doc)
		if !strings.Contains(plain, "Findings [@smith2024].") {
			t.Errorf("PlainMarkdown without library = %q", plain)
		}
		resolved := PlainMarkdownWithOptions(doc, PlainMarkdownOptions{Citations: lib})
		if !strings.Contains(resolved, "Findings (Smith, 2024).") || !strings.Contains(resolved, "## References") || !strings.Contains(resolved, "Smith, J. (2024).") {
			t.Errorf("PlainMarkdown with library = %q", resolved)
		}
	})
}
