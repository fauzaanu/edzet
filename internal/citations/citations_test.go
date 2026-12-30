package citations

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func marshalCanonicalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var updateGoldens = flag.Bool("update", false, "update golden fixture expectations in testdata/citations.json")

type goldenFile struct {
	Version      int               `json:"version"`
	Library      Library           `json:"library"`
	SyntaxCases  []syntaxCase      `json:"syntaxCases"`
	CiteKeyCases []citeKeyCase     `json:"citeKeyCases"`
	FormatCases  []formatTestCase  `json:"formatCases"`
}

type syntaxCase struct {
	Name     string              `json:"name"`
	Text     string              `json:"text"`
	Expected []syntaxExpectedGrp `json:"expected"`
}

type syntaxExpectedGrp struct {
	Raw   string     `json:"raw"`
	Items []CiteItem `json:"items"`
}

type citeKeyCase struct {
	Name     string    `json:"name"`
	Ref      Reference `json:"ref"`
	Existing []string  `json:"existing,omitempty"`
	Expected string    `json:"expected"`
}

type formatTestCase struct {
	Name     string        `json:"name"`
	Options  FormatOptions `json:"options"`
	Texts    []string      `json:"texts"`
	Expected FormatResult  `json:"expected"`
}

func TestGoldenParityFixtures(t *testing.T) {
	path := filepath.Join("testdata", "citations.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var gf goldenFile
	if err := json.Unmarshal(raw, &gf); err != nil {
		t.Fatalf("unmarshal golden fixture: %v", err)
	}

	if len(gf.SyntaxCases) == 0 || len(gf.CiteKeyCases) == 0 || len(gf.FormatCases) == 0 {
		t.Fatalf("golden fixture must have syntax, citeKey, and format cases")
	}

	updated := false

	for i := range gf.SyntaxCases {
		tc := &gf.SyntaxCases[i]
		t.Run("syntax/"+tc.Name, func(t *testing.T) {
			groups := ParseCitations(tc.Text)
			got := make([]syntaxExpectedGrp, len(groups))
			for j, g := range groups {
				if g.Start < 0 || g.End > len(tc.Text) || tc.Text[g.Start:g.End] != g.Raw {
					t.Fatalf("invalid slice [%d:%d] != %q", g.Start, g.End, g.Raw)
				}
				got[j] = syntaxExpectedGrp{Raw: g.Raw, Items: g.Items}
			}
			if *updateGoldens {
				tc.Expected = got
				updated = true
				return
			}
			want := tc.Expected
			if want == nil {
				want = []syntaxExpectedGrp{}
			}
			if !reflect.DeepEqual(got, want) {
				gotJSON, _ := json.MarshalIndent(got, "", "  ")
				wantJSON, _ := json.MarshalIndent(want, "", "  ")
				t.Errorf("syntax mismatch:\ngot:\n%s\nwant:\n%s", gotJSON, wantJSON)
			}
		})
	}

	for i := range gf.CiteKeyCases {
		tc := &gf.CiteKeyCases[i]
		t.Run("citekey/"+tc.Name, func(t *testing.T) {
			existing := make(map[string]bool, len(tc.Existing))
			for _, k := range tc.Existing {
				existing[k] = true
			}
			got := GenerateCiteKey(tc.Ref, existing)
			if *updateGoldens {
				tc.Expected = got
				updated = true
				return
			}
			if got != tc.Expected {
				t.Errorf("GenerateCiteKey = %q, want %q", got, tc.Expected)
			}
		})
	}

	for i := range gf.FormatCases {
		tc := &gf.FormatCases[i]
		t.Run("format/"+tc.Name, func(t *testing.T) {
			var allGroups []CiteGroup
			for _, txt := range tc.Texts {
				allGroups = append(allGroups, ParseCitations(txt)...)
			}
			got := FormatDocument(gf.Library, allGroups, tc.Options)
			if *updateGoldens {
				tc.Expected = got
				updated = true
				return
			}
			gotJSON, _ := marshalCanonicalJSON(got)
			wantJSON, _ := marshalCanonicalJSON(tc.Expected)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("format mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.Name, gotJSON, wantJSON)
			}
		})
	}

	if updated {
		out, err := marshalCanonicalJSON(gf)
		if err != nil {
			t.Fatalf("marshal updated goldens: %v", err)
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatalf("write updated goldens: %v", err)
		}
	}
}

func TestStyleMetadataAndHelpers(t *testing.T) {
	styles := AllStyles()
	if len(styles) != 7 {
		t.Fatalf("expected 7 style variants, got %d", len(styles))
	}
	for _, s := range styles {
		if !ValidStyle(s.ID) {
			t.Errorf("ValidStyle(%q) = false", s.ID)
		}
		if DefaultHeading(s.ID, "dv") != DefaultHeadingDV {
			t.Errorf("DefaultHeading(%q, dv) = %q, want %q", s.ID, DefaultHeading(s.ID, "dv"), DefaultHeadingDV)
		}
		if DefaultHeading(s.ID, "en") != s.DefaultHeading {
			t.Errorf("DefaultHeading(%q, en) = %q, want %q", s.ID, DefaultHeading(s.ID, "en"), s.DefaultHeading)
		}
	}
	if ValidStyle("unknown-style") {
		t.Errorf("expected unknown-style to be invalid")
	}
	if NormalizeStyle("unknown-style") != StyleAPA7 {
		t.Errorf("NormalizeStyle(unknown) = %q, want apa7", NormalizeStyle("unknown-style"))
	}
}

func TestBibTeXRoundTripAndAccents(t *testing.T) {
	input := `
@string{jmar = "Journal of Marine Ecology"}
@comment{ignored comment}

@article{smith2024coral,
  author = {Smith, Jane Anne and M{\"{u}}ller, Ren{\'{e}} and {World Coral Institute}},
  title = {Coral Reef Resilience in {COVID-19} Era: A Study of O{\c{c}}eans \& Atolls},
  journal = jmar,
  year = 2024,
  month = mar,
  volume = {12},
  number = {3},
  pages = {45--52},
  doi = {https://doi.org/10.1000/coral.2024.01}
}

@book{van2022atolls,
  author = {Pieter van der Berg},
  title = {Atoll Geomorphology},
  publisher = {Ocean Press},
  address = {Mal{\'e}},
  year = {2022},
  isbn = {978-0-123456-78-9}
}

@inproceedings{ali2023conf,
  author = {Ali, Ahmed},
  title = {Offline Document Engines},
  booktitle = {Proceedings of DocSys},
  year = {2023},
  pages = {10--18}
}
`
	refs := ParseBibTeX(input)
	if len(refs) != 3 {
		t.Fatalf("expected 3 BibTeX refs, got %d", len(refs))
	}

	r0 := refs[0]
	if r0.ID != "smith2024coral" || r0.Type != TypeArticleJournal {
		t.Fatalf("unexpected r0 id/type: %+v", r0)
	}
	if len(r0.Author) != 3 {
		t.Fatalf("expected 3 authors, got %+v", r0.Author)
	}
	if r0.Author[1].Family != "Müller" || r0.Author[1].Given != "René" {
		t.Errorf("accent decode failed: %+v", r0.Author[1])
	}
	if r0.Author[2].Literal != "World Coral Institute" {
		t.Errorf("corporate author failed: %+v", r0.Author[2])
	}
	if r0.Title != "Coral Reef Resilience in COVID-19 Era: A Study of Oçeans & Atolls" {
		t.Errorf("unexpected title: %q", r0.Title)
	}
	if r0.ContainerTitle != "Journal of Marine Ecology" {
		t.Errorf("@string macro failed: %q", r0.ContainerTitle)
	}
	if r0.Issued.Year() != 2024 || r0.Issued.Month() != 3 {
		t.Errorf("unexpected issued date: %+v", r0.Issued)
	}
	if r0.DOI != "10.1000/coral.2024.01" {
		t.Errorf("expected cleaned DOI, got %q", r0.DOI)
	}

	r1 := refs[1]
	if r1.Author[0].NonDroppingParticle != "van der" || r1.Author[0].Family != "Berg" || r1.Author[0].Given != "Pieter" {
		t.Errorf("particle parse failed: %+v", r1.Author[0])
	}
	if r1.PublisherPlace != "Malé" {
		t.Errorf("expected Malé, got %q", r1.PublisherPlace)
	}

	// Round-trip through FormatBibTeX -> ParseBibTeX.
	formatted := FormatBibTeX(refs)
	reparsed := ParseBibTeX(formatted)
	if len(reparsed) != len(refs) {
		t.Fatalf("round-trip count mismatch: %d vs %d", len(reparsed), len(refs))
	}
	for i := range refs {
		if reparsed[i].ID != refs[i].ID || reparsed[i].Title != refs[i].Title || reparsed[i].DOI != refs[i].DOI {
			t.Errorf("round-trip mismatch at %d:\ngot:  %+v\nwant: %+v", i, reparsed[i], refs[i])
		}
	}
}

func TestRISRoundTrip(t *testing.T) {
	input := `TY  - JOUR
ID  - smith2024coral
AU  - Smith, Jane A.
AU  - Jones, Bob
TI  - Coral Reef Resilience in Warming Oceans
JO  - Marine Ecology Progress
PY  - 2024/05/14
VL  - 12
IS  - 3
SP  - 45
EP  - 52
DO  - 10.1000/coral.2024.01
UR  - https://example.org/coral
SN  - 1234-5678
ER  - 

TY  - BOOK
AU  - Ali, Ahmed
TI  - Island Geographies
PB  - Atoll Press
CY  - Male
PY  - 2023
SN  - 978-1-23456-789-0
ER  - 
`
	refs := ParseRIS(input)
	if len(refs) != 2 {
		t.Fatalf("expected 2 RIS refs, got %d", len(refs))
	}
	if refs[0].ID != "smith2024coral" || refs[0].Page != "45-52" || refs[0].ISSN != "1234-5678" {
		t.Errorf("unexpected RIS ref[0]: %+v", refs[0])
	}
	if refs[0].Issued.Year() != 2024 || refs[0].Issued.Month() != 5 || refs[0].Issued.Day() != 14 {
		t.Errorf("unexpected RIS date: %+v", refs[0].Issued)
	}
	if refs[1].ID != "ali2023island" || refs[1].ISBN != "978-1-23456-789-0" {
		t.Errorf("unexpected RIS ref[1]: %+v", refs[1])
	}

	serialized := FormatRIS(refs)
	reparsed := ParseRIS(serialized)
	if len(reparsed) != 2 {
		t.Fatalf("RIS round-trip count mismatch: %d", len(reparsed))
	}
	if reparsed[0].Title != refs[0].Title || reparsed[0].Page != refs[0].Page || reparsed[1].Publisher != refs[1].Publisher {
		t.Errorf("RIS round-trip mismatch:\ngot:  %+v\nwant: %+v", reparsed, refs)
	}
}

func TestRenderBibliographyHTML(t *testing.T) {
	lib := Library{
		Version: 1,
		Items: []Reference{
			{
				ID:     "dv2024",
				Type:   TypeBook,
				Title:  "ދިވެހި ތާރީޚު",
				Author: []Name{{Family: "އަޙްމަދު", Given: "މުޙައްމަދު"}},
				Issued: &Date{DateParts: [][]int{{2024}}},
				Language: "dv",
			},
		},
	}
	res := FormatDocument(lib, ParseCitations("[@dv2024]"), FormatOptions{Style: StyleAPA7, Locale: "dv"})
	html := RenderBibliographyHTML(res)
	if !strings.Contains(html, `dir="rtl"`) || !strings.Contains(html, DefaultHeadingDV) || !strings.Contains(html, `ez-bib-hanging`) {
		t.Errorf("unexpected bibliography HTML: %s", html)
	}
}
