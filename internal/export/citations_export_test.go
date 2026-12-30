package export

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/citations"
	"edzet/internal/docmodel"
	"edzet/internal/model"
)

func testExportCitationLibrary() *citations.Library {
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

func presetLayoutMap(t *testing.T, name string) (map[string]any, string) {
	t.Helper()
	raw, dir, ok := docmodel.Preset(name)
	if !ok {
		t.Fatalf("preset %q not found", name)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m, dir
}

func TestCitationsFromMeta(t *testing.T) {
	meta := map[string]any{
		"citations": map[string]any{
			"version": 1,
			"items": []any{
				map[string]any{
					"id":    "smith2024",
					"type":  "book",
					"title": "Reefs",
				},
			},
		},
	}
	lib := CitationsFromMeta(meta)
	if lib == nil || len(lib.Items) != 1 || lib.Items[0].ID != "smith2024" {
		t.Fatalf("CitationsFromMeta = %+v", lib)
	}
	if CitationsFromMeta(nil) != nil {
		t.Error("expected nil for nil meta")
	}
}

func TestExportHTMLAndMarkdownWithCitations(t *testing.T) {
	layout, _ := presetLayoutMap(t, "apa7")
	d := FromSnapshot(model.DocumentSnapshot{
		Kind:   model.DocumentNote,
		Title:  "Reef Study",
		Body:   "Prior work [@smith2024, p. 115] confirms this.\n\n{#eq-1}\n$$\nE = mc^2\n$$\n\nSee [](#eq-1).\n",
		Layout: layout,
	})
	d.Citations = testExportCitationLibrary()

	htmlBytes, warnings, err := RenderWithWarnings(context.Background(), d, model.ExportHTML, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected HTML warnings: %v", warnings)
	}
	htmlStr := string(htmlBytes)
	for _, want := range []string{
		`(Smith, 2024, p. 115)`,
		`class="ez-bibliography"`,
		`id="ez-ref-smith2024"`,
		`class="ez-eq-num">(1)</span>`,
		`>Equation 1</a>`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("HTML export missing %q", want)
		}
	}

	mdBytes, mdWarn, err := RenderWithWarnings(context.Background(), d, model.ExportMarkdown, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(mdWarn) != 0 {
		t.Fatalf("unexpected Markdown warnings: %v", mdWarn)
	}
	mdStr := string(mdBytes)
	if !strings.Contains(mdStr, "(Smith, 2024, p. 115)") || !strings.Contains(mdStr, "## References") {
		t.Errorf("Markdown export missing citations/bibliography:\n%s", mdStr)
	}
}

func TestExportDOCXCitationsBibliographyAndNumberedMath(t *testing.T) {
	lib := testExportCitationLibrary()

	t.Run("APA7 with hanging bibliography and numbered equation", func(t *testing.T) {
		layout, _ := presetLayoutMap(t, "apa7")
		d := FromSnapshot(model.DocumentSnapshot{
			Kind:   model.DocumentNote,
			Title:  "Academic Paper",
			Body:   "Evidence [@smith2024] supports [](#eq-1).\n\n{#eq-1}\n$$\n\\frac{a}{b} = c\n$$\n\n:::list-of{kind=equation title=\"List of Equations\"}\n",
			Layout: layout,
		})
		d.Citations = lib

		data, warnings, err := DOCXWithWarnings(d)
		if err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		pkg := unpackDOCX(t, data)
		checkPackage(t, pkg)

		docXML := pkg["word/document.xml"]
		for _, want := range []string{
			`(Smith, 2024)`,
			`References`,
			`w:pStyle w:val="Bibliography"`,
			`w:ind w:left="720" w:hanging="720"`,
			`<w:i/>`,
			`<m:oMath>`,
			`<w:tab w:val="right"`,
			`(1)`,
			`Equation 1`,
		} {
			if !strings.Contains(docXML, want) {
				t.Errorf("document.xml missing %q", want)
			}
		}
	})

	t.Run("Chicago17 notes emits genuine Word footnote", func(t *testing.T) {
		layout, _ := presetLayoutMap(t, "chicago17")
		d := FromSnapshot(model.DocumentSnapshot{
			Kind:   model.DocumentNote,
			Title:  "History Essay",
			Body:   "As argued in recent scholarship [@smith2024, p. 118].\n",
			Layout: layout,
		})
		d.Citations = lib

		data, warnings, err := DOCXWithWarnings(d)
		if err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		pkg := unpackDOCX(t, data)
		checkPackage(t, pkg)

		if !strings.Contains(pkg["word/document.xml"], `<w:footnoteReference w:id="1"/>`) {
			t.Error("document.xml missing Chicago footnote reference")
		}
		fnXML := pkg["word/footnotes.xml"]
		if !strings.Contains(fnXML, `Jane Smith`) || !strings.Contains(fnXML, `Marine Ecology Journal`) {
			t.Errorf("footnotes.xml missing formatted Chicago note:\n%s", fnXML)
		}
	})

	t.Run("Academic Dhivehi isolates Latin citation inside RTL paragraph", func(t *testing.T) {
		layout, dir := presetLayoutMap(t, "academic-dv")
		d := FromSnapshot(model.DocumentSnapshot{
			Kind:      model.DocumentNote,
			Title:     "ދިރާސާ",
			Direction: model.DocumentDirection(dir),
			Body:      "މި ދިރާސާގައި [@smith2024] އަދި [@ali2023] ބޭނުންކޮށްފައިވެއެވެ.\n",
			Layout:    layout,
		})
		d.Citations = lib

		data, warnings, err := DOCXWithWarnings(d)
		if err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		pkg := unpackDOCX(t, data)
		checkPackage(t, pkg)

		docXML := pkg["word/document.xml"]
		if !strings.Contains(docXML, `<w:rtl w:val="0"/>`) {
			t.Error("expected LTR run isolation (<w:rtl w:val=\"0\"/>) for Latin citation in RTL paragraph")
		}
		if !strings.Contains(docXML, `މަޞްދަރުތައް`) {
			t.Error("expected Dhivehi bibliography heading")
		}
	})
}
