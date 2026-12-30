package academic

import (
	"strings"
	"testing"

	"edzet/internal/citations"
)

func TestAuditCitationsAllChecks(t *testing.T) {
	lib := citations.Library{
		Version: 1,
		Items: []citations.Reference{
			{
				ID:             "smith2024coral",
				Type:           citations.TypeArticleJournal,
				Title:          "Coral Reef Resilience in Warming Oceans",
				Author:         []citations.Name{{Family: "Smith", Given: "Jane"}},
				Issued:         &citations.Date{DateParts: [][]int{{2024}}},
				ContainerTitle: "Marine Ecology Progress",
				DOI:            "10.1000/coral.2024.01",
				Edzet: &citations.Provenance{
					TrailDocID:   "trail-1",
					VerifiedAt:   "2026-01-10T00:00:00Z",
					QuoteExcerpt: "Shallow coral colonies recover rapidly when summer thermal anomalies stay below one degree Celsius.",
				},
			},
			{
				ID:             "smith2024dup",
				Type:           citations.TypeArticleJournal,
				Title:          "Coral Reef Resilience in Warming Oceans",
				Author:         []citations.Name{{Family: "Smith", Given: "Jane"}},
				Issued:         &citations.Date{DateParts: [][]int{{2024}}},
				ContainerTitle: "Marine Ecology Progress",
				DOI:            "https://doi.org/10.1000/coral.2024.01",
			},
			{
				ID:    "badmeta2024",
				Type:  citations.TypeArticleJournal,
				Title: "Missing Container and Bad DOI",
				DOI:   "not-a-valid-doi",
				URL:   "https://example.org/unverified-paper",
			},
			{
				ID:             "uncited2020",
				Type:           citations.TypeBook,
				Title:          "Unused Reference Book",
				Author:         []citations.Name{{Family: "Ali", Given: "Ahmed"}},
				Issued:         &citations.Date{DateParts: [][]int{{2020}}},
				Publisher:      "Atoll Press",
				PublisherPlace: "Male",
			},
		},
	}

	blocks := []BlockInput{
		{
			Ref:  "b1",
			Line: 3,
			Text: `As reported previously [@missing_key], recovery varies widely.`,
		},
		{
			Ref:  "b2",
			Line: 7,
			// Direct quote >= 5 words without locator AND with 1 altered word ("slowly" vs "rapidly") -> triggers BOTH missing_quote_locator AND quote_mismatch!
			Text: `Smith noted that "shallow coral colonies recover slowly when summer thermal anomalies stay below one degree Celsius" [@smith2024coral].`,
		},
		{
			Ref:  "b3",
			Line: 11,
			// Exact quote WITH locator -> should NOT trigger missing_quote_locator or quote_mismatch.
			Text: `Exact match: "Shallow coral colonies recover rapidly when summer thermal anomalies stay below one degree Celsius" [@smith2024coral, p. 48].`,
		},
		{
			Ref:  "b4",
			Line: 15,
			// Uncited empirical claim with % + reporting verb -> advisory uncited_claim.
			Text: `A regional survey showed that bleaching incidence increased by 42% across shallow atoll lagoons after extreme warming events.`,
		},
		{
			Ref:       "b5",
			Line:      19,
			IsHeading: true,
			Text:      `# Survey showed 42% increase`,
		},
		{
			Ref:  "b6",
			Line: 22,
			Text: `Another cited point [@badmeta2024; @smith2024dup].`,
		},
	}

	blocks = append(blocks, BlockInput{Line: 30, Text: "Again [@badmeta2024; @smith2024dup]."})
	report := AuditCitations(blocks, lib, citations.StyleAPA7, nil)
	fields := map[string]bool{}
	for _, f := range report.Findings {
		if f.Excerpt == "" || len([]rune(f.Excerpt)) > 120 {
			t.Errorf("bad excerpt: %+v", f)
		}
		switch f.Code {
		case CodeOrphanCitation:
			if f.Excerpt != blocks[0].Text || f.Line != 3 {
				t.Errorf("orphan context: %+v", f)
			}
		case CodeMissingField, CodeMalformedDOI, CodeUnverifiedSource, CodeDuplicateReference:
			if f.Line != 22 || f.Excerpt != lib.Index()[f.CiteKey].Title {
				t.Errorf("reference context: %+v", f)
			}
			if f.Code == CodeMissingField {
				fields[f.Field] = true
			}
		case CodeUncitedReference:
			if f.Line != 0 {
				t.Errorf("uncited reference has a location: %+v", f)
			}
		}
	}
	for _, field := range []string{"issued", "author", "container-title"} {
		if !fields[field] {
			t.Errorf("missing field %s in %v", field, fields)
		}
	}

	expectedCodes := []string{
		CodeOrphanCitation,
		CodeUncitedReference,
		CodeDuplicateReference,
		CodeMissingField,
		CodeMalformedDOI,
		CodeMissingQuoteLocator,
		CodeQuoteMismatch,
		CodeUnverifiedSource,
		CodeUncitedClaim,
	}
	for _, code := range expectedCodes {
		if report.Summary.ByCode[code] == 0 {
			t.Errorf("expected finding code %q to be triggered; got summary %+v", code, report.Summary.ByCode)
		}
	}

	if report.Summary.Errors != 1 {
		t.Errorf("expected 1 error (orphan_citation), got %d", report.Summary.Errors)
	}

	// Verify advisory flag on uncited_claim and that heading b5 did NOT trigger uncited_claim.
	for _, f := range report.Findings {
		if f.Code == CodeUncitedClaim {
			if !f.Advisory {
				t.Errorf("uncited_claim finding must have Advisory=true: %+v", f)
			}
			if f.BlockRef == "b5" {
				t.Errorf("heading b5 should not trigger uncited_claim")
			}
		}
		if f.BlockRef == "b3" && (f.Code == CodeMissingQuoteLocator || f.Code == CodeQuoteMismatch) {
			t.Errorf("exact quote with locator in b3 should not warn: %+v", f)
		}
	}
}

func TestAuditQuoteMismatchThresholdAndNumericStyle(t *testing.T) {
	lib := citations.Library{
		Version: 1,
		Items: []citations.Reference{
			{
				ID:             "ref1",
				Type:           citations.TypeArticleJournal,
				Title:          "Test",
				Author:         []citations.Name{{Family: "Lee", Given: "Sara"}},
				Issued:         &citations.Date{DateParts: [][]int{{2024}}},
				ContainerTitle: "Test Journal",
			},
		},
	}
	blocks := []BlockInput{
		{
			Ref:  "p1",
			Line: 1,
			Text: `She wrote "coastal ecosystems adapt gradually under prolonged warming cycles" [@ref1].`,
		},
	}
	excerpts := map[string]string{
		"ref1": "Completely unrelated discussion about semiconductor lithography and optical masks.",
	}
	// IEEE does not require page locators on quotes, and unrelated excerpt similarity < 0.55 must not trigger quote_mismatch.
	report := AuditCitations(blocks, lib, citations.StyleIEEE, excerpts)
	if report.Summary.ByCode[CodeMissingQuoteLocator] != 0 {
		t.Errorf("IEEE should not warn missing_quote_locator")
	}
	if report.Summary.ByCode[CodeQuoteMismatch] != 0 {
		t.Errorf("unrelated excerpt (<0.55 similarity) should not trigger quote_mismatch")
	}
}

func TestCheckPhraseOverlapClassificationsAndThaana(t *testing.T) {
	sources := []SourceCorpus{
		{
			ID:      "trail-coral",
			Kind:    SourceBrowserTrail,
			Title:   "Indian Ocean Reef Assessment",
			URL:     "https://example.org/reef-assessment",
			CiteKey: "smith2024coral",
			Text:    "Elevated sea surface temperatures trigger widespread symbiont expulsion across shallow tropical coral reefs during prolonged summer doldrums. Recovery trajectories depend strongly on local herbivore biomass and water clarity.",
		},
		{
			ID:      "vault-dv",
			Kind:    SourceVaultDoc,
			Title:   "ދިވެހި ތިމާވެށި",
			CiteKey: "dv2024",
			Text:    "ދިވެހިރާއްޖޭގެ މުރަކަ ފަރުތައް ރައްކާތެރިކުރުމަކީ މުސްތަޤުބަލުގެ ޖީލުތަކަށްޓަކައި ކޮންމެހެން ކުރަންޖެހޭ މުހިންމު މަސައްކަތެކެވެ.",
		},
	}

	blocks := []BlockInput{
		{
			Ref:  "b_uncited",
			Line: 4,
			// Verbatim unquoted & uncited -> VERBATIM_UNCITED (high)
			Text: "Recent work shows elevated sea surface temperatures trigger widespread symbiont expulsion across shallow tropical coral reefs in the basin.",
		},
		{
			Ref:  "b_patchwriting",
			Line: 8,
			// Verbatim unquoted WITH citation -> UNQUOTED_CITED (medium)
			Text: "Elevated sea surface temperatures trigger widespread symbiont expulsion across shallow tropical coral reefs [@smith2024coral].",
		},
		{
			Ref:  "b_verified",
			Line: 12,
			// Properly quoted AND cited -> QUOTED_VERIFIED (pass)
			Text: `As documented in the assessment, "elevated sea surface temperatures trigger widespread symbiont expulsion across shallow tropical coral reefs" [@smith2024coral, p. 14].`,
		},
		{
			Ref:  "b_thaana",
			Line: 16,
			// Thaana verbatim overlap (7 words, uncited) -> VERBATIM_UNCITED (high)
			Text: "ދިވެހިރާއްޖޭގެ މުރަކަ ފަރުތައް ރައްކާތެރިކުރުމަކީ މުސްތަޤުބަލުގެ ޖީލުތަކަށްޓަކައި ކޮންމެހެން ކުރަންޖެހޭ މުހިންމު މަސައްކަތެކެވެ.",
		},
	}

	report := CheckPhraseOverlap(blocks, sources, OverlapOptions{})
	if report.ScopeDisclaimer != ScopeDisclaimer {
		t.Fatalf("ScopeDisclaimer mismatch: %q", report.ScopeDisclaimer)
	}
	if report.SourcesScanned != 2 || report.BlocksScanned != 4 {
		t.Fatalf("unexpected scan counts: %+v", report)
	}
	if report.HighCount != 2 || report.MediumCount != 1 || report.VerifiedCount != 1 {
		t.Fatalf("expected High=2 Medium=1 Verified=1, got High=%d Medium=%d Verified=%d; matches=%+v",
			report.HighCount, report.MediumCount, report.VerifiedCount, report.Matches)
	}

	byBlock := make(map[string]OverlapMatch)
	for _, m := range report.Matches {
		byBlock[m.BlockRef] = m
		// Verify byte offsets slice cleanly back into original block text.
		for _, b := range blocks {
			if b.Ref == m.BlockRef {
				if m.StartOffset < 0 || m.EndOffset > len(b.Text) || b.Text[m.StartOffset:m.EndOffset] != m.MatchedText {
					t.Errorf("offset mismatch for %s: [%d:%d] != %q", m.BlockRef, m.StartOffset, m.EndOffset, m.MatchedText)
				}
			}
		}
	}

	if byBlock["b_uncited"].Status != OverlapVerbatimUncited || byBlock["b_uncited"].Severity != "high" {
		t.Errorf("b_uncited misclassified: %+v", byBlock["b_uncited"])
	}
	if byBlock["b_patchwriting"].Status != OverlapUnquotedCited || byBlock["b_patchwriting"].Severity != "medium" {
		t.Errorf("b_patchwriting misclassified: %+v", byBlock["b_patchwriting"])
	}
	if byBlock["b_verified"].Status != OverlapQuotedVerified || byBlock["b_verified"].Severity != "pass" {
		t.Errorf("b_verified misclassified: %+v", byBlock["b_verified"])
	}
	if byBlock["b_thaana"].Status != OverlapVerbatimUncited || byBlock["b_thaana"].WordCount < 6 {
		t.Errorf("b_thaana misclassified: %+v", byBlock["b_thaana"])
	}
}

func TestWinnowingAndLongSpanRecall(t *testing.T) {
	// Direct test of Winnowing algorithm (window 4).
	hashes := []uint64{77, 74, 42, 17, 98, 50, 17, 98, 8, 88, 67, 39, 77, 74, 42, 17, 98}
	fps := winnow(hashes, 4)
	if len(fps) == 0 {
		t.Fatal("expected winnowing fingerprints")
	}
	// Verify every window of size 4 has its minimum represented in fps.
	fpPos := make(map[int]uint64)
	for _, fp := range fps {
		fpPos[fp.pos] = fp.hash
	}
	for start := 0; start+4 <= len(hashes); start++ {
		minVal := hashes[start]
		for j := start + 1; j < start+4; j++ {
			if hashes[j] < minVal {
				minVal = hashes[j]
			}
		}
		found := false
		for j := start; j < start+4; j++ {
			if h, ok := fpPos[j]; ok && h == minVal {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("window [%d:%d] minimum %d missing from winnowed fingerprints %+v", start, start+4, minVal, fps)
		}
	}

	// End-to-end Winnowing window 4 with minWords = 10, shingleSize = 6.
	srcText := "Prefix text here. Autonomous benthic photogrammetry reconstructs millimeter-scale reef topography across submerged carbonate platforms efficiently. Suffix text."
	docText := "Unrelated lead. Autonomous benthic photogrammetry reconstructs millimeter-scale reef topography across submerged carbonate platforms efficiently."
	rep := CheckPhraseOverlap(
		[]BlockInput{{Ref: "b1", Line: 1, Text: docText}},
		[]SourceCorpus{{ID: "s1", Kind: SourceVaultPDF, Title: "PDF", Text: srcText}},
		OverlapOptions{ShingleSize: 6, MinWords: 10, WinnowWindow: 4},
	)
	if len(rep.Matches) != 1 || rep.Matches[0].WordCount < 10 {
		t.Fatalf("expected 1 match >= 10 words under WinnowWindow=4, got %+v", rep.Matches)
	}
}

func TestExtractExactPhrases(t *testing.T) {
	blocks := []BlockInput{
		{
			Ref:       "h1",
			Line:      1,
			IsHeading: true,
			Text:      "# Hydrodynamic Sediment Transport Across Tropical Carbonate Atolls",
		},
		{
			Ref:    "code1",
			Line:   3,
			IsCode: true,
			Text:   "func computeCarbonateFlux(salinity float64, alkalinity float64) float64 { return salinity * alkalinity }",
		},
		{
			Ref:  "p_cited",
			Line: 6,
			Text: "Previous field surveys measured bathymetric wave attenuation across fringing reef crests [@smith2024coral].",
		},
		{
			Ref:     "p_quote",
			Line:    9,
			IsQuote: true,
			Text:    "Quoted block text about pelagic larval connectivity across equatorial currents should be ignored.",
		},
		{
			Ref:  "p_prose_1",
			Line: 12,
			Text: `Hydrodynamic wave dissipation across shallow carbonate reef platforms regulates shoreline sediment accretion during southwest monsoon surges. Meanwhile, "this quoted clause about tropical cyclones must stay excluded" in the analysis.`,
		},
		{
			Ref:  "p_prose_2",
			Line: 18,
			Text: "In this paper we present a general summary. Autonomous acoustic hydrophones recorded nocturnal snapping shrimp chorus frequencies exceeding 18 kilohertz across degraded rubble patches.",
		},
		{
			Ref:            "bib1",
			Line:           25,
			IsBibliography: true,
			Text:           "Smith, J. A. (2024). Coral reef resilience in warming oceans.",
		},
	}

	queries := ExtractExactPhrases(blocks, PhraseOptions{MaxQueries: 4})
	if len(queries) == 0 {
		t.Fatal("expected extracted exact-phrase queries")
	}
	if len(queries) > 4 {
		t.Fatalf("expected at most 4 queries, got %d", len(queries))
	}

	for _, q := range queries {
		if !strings.HasPrefix(q.Query, `"`) || !strings.HasSuffix(q.Query, `"`) {
			t.Errorf("query must be wrapped in double quotes: %q", q.Query)
		}
		if q.WordCount < 7 || q.WordCount > 10 {
			t.Errorf("query word count %d out of [7,10]: %+v", q.WordCount, q)
		}
		if q.BlockRef == "h1" || q.BlockRef == "code1" || q.BlockRef == "p_cited" || q.BlockRef == "p_quote" || q.BlockRef == "bib1" {
			t.Errorf("excluded block %s leaked into queries: %+v", q.BlockRef, q)
		}
		if strings.Contains(strings.ToLower(q.Phrase), "quoted clause") {
			t.Errorf("quoted inline span leaked into query: %q", q.Phrase)
		}
		if strings.Contains(strings.ToLower(q.Phrase), "in this paper we") {
			t.Errorf("boilerplate phrase leaked into query: %q", q.Phrase)
		}
	}
}
