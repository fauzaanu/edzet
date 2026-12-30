package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/academic"
	"edzet/internal/browser/trail"
	"edzet/internal/citations"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func newTestAcademicWorkspace(t *testing.T) (*Workspace, string, string) {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := NewWorkspace(db, nil)
	t.Cleanup(func() { w.CloseMediaVault() })

	root := t.TempDir()
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	return w, opened.Workspace.ID, opened.Path
}

func TestCitationsCRUDImportExportAndStyle(t *testing.T) {
	ctx := t.Context()
	w, projectID, vaultRoot := newTestAcademicWorkspace(t)

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Coral Study",
		Body:      "Reef resilience is documented [@smith2024coral, p. 14].",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. AddReference auto-generates citekey when omitted, and saves into meta.citations on disk.
	added, err := w.AddReference(ctx, doc.ID, doc.Version, citations.Reference{
		Type:  citations.TypeArticleJournal,
		Title: "Coral Reef Resilience in Warming Oceans",
		Author: []citations.Name{
			{Family: "Smith", Given: "Jane"},
		},
		Issued:         &citations.Date{DateParts: [][]int{{2024}}},
		ContainerTitle: "Marine Ecology Progress",
		DOI:            "https://doi.org/10.1000/coral.2024.01",
	})
	if err != nil {
		t.Fatal(err)
	}
	if added.Duplicate || added.Reference.ID != "smith2024coral" {
		t.Fatalf("unexpected AddReference result: %+v", added)
	}
	if added.Citations.Version != doc.Version+1 {
		t.Fatalf("version did not bump: got %d want %d", added.Citations.Version, doc.Version+1)
	}
	if added.Citations.CiteCounts["smith2024coral"] != 1 {
		t.Fatalf("expected cite count 1, got %+v", added.Citations.CiteCounts)
	}
	if added.Citations.Previews["smith2024coral"].Text == "" {
		t.Fatalf("expected formatted preview for smith2024coral")
	}

	// Verify YAML frontmatter persistence under meta.citations.
	rawDisk, err := os.ReadFile(filepath.Join(vaultRoot, "Coral Study.edzet"))
	if err != nil {
		t.Fatal(err)
	}
	parsedFile, err := vault.Parse("Coral Study.edzet", rawDisk)
	if err != nil {
		t.Fatal(err)
	}
	if parsedFile.Meta("citations") == nil {
		t.Fatalf("meta.citations missing from .edzet frontmatter:\n%s", string(rawDisk))
	}

	// 2. Duplicate detection by DOI prevents duplicate insertion.
	dupRes, err := w.AddReference(ctx, doc.ID, added.Citations.Version, citations.Reference{
		Type:  citations.TypeArticleJournal,
		Title: "Different Title Same DOI",
		DOI:   "10.1000/coral.2024.01",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dupRes.Duplicate || dupRes.ExistingID != "smith2024coral" || len(dupRes.Citations.Library.Items) != 1 {
		t.Fatalf("expected duplicate detection, got %+v", dupRes)
	}

	// 3. Stale version is rejected with ErrConflict.
	if _, err := w.UpdateReference(ctx, doc.ID, doc.Version, "smith2024coral", added.Reference); err == nil {
		t.Fatal("expected ErrConflict for stale version")
	} else {
		var domErr *model.Error
		if !errors.As(err, &domErr) || domErr.Code != model.ErrConflict {
			t.Fatalf("expected ErrConflict, got %v", err)
		}
	}

	// 4. UpdateReference updates metadata cleanly.
	updatedRef := added.Reference
	updatedRef.Volume = "12"
	updatedRef.Page = "10-25"
	afterUpdate, err := w.UpdateReference(ctx, doc.ID, added.Citations.Version, "smith2024coral", updatedRef)
	if err != nil {
		t.Fatal(err)
	}
	gotRef, ok := afterUpdate.Library.ByID("smith2024coral")
	if !ok || gotRef.Volume != "12" || gotRef.Page != "10-25" {
		t.Fatalf("updated ref mismatch: %+v", gotRef)
	}

	// 5. RemoveReference blocks when cited unless force=true.
	if _, err := w.RemoveReference(ctx, doc.ID, afterUpdate.Version, "smith2024coral", false); err == nil {
		t.Fatal("expected ErrConflict removing cited reference without force")
	} else {
		var domErr *model.Error
		if !errors.As(err, &domErr) || domErr.Code != model.ErrConflict {
			t.Fatalf("expected ErrConflict, got %v", err)
		}
	}

	// 6. ImportReferences (auto-detect BibTeX + deduplication).
	bibRaw := `
@article{smith2024coral,
  author = {Smith, Jane},
  title = {Coral Reef Resilience in Warming Oceans},
  journal = {Marine Ecology Progress},
  year = {2024},
  doi = {10.1000/coral.2024.01}
}
@book{ali2023atolls,
  author = {Ali, Hassan},
  title = {Maldivian Atoll Ecology},
  publisher = {Malé Press},
  year = {2023}
}
`
	imp, err := w.ImportReferences(ctx, doc.ID, afterUpdate.Version, "auto", bibRaw)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Format != "bibtex" || len(imp.Added) != 1 || imp.Added[0] != "ali2023atolls" || len(imp.Skipped) != 1 {
		t.Fatalf("unexpected import result: %+v", imp)
	}

	// 7. ExportReferences supports BibTeX, RIS, and CSL-JSON.
	for _, fmtName := range []string{"bibtex", "ris", "csl-json"} {
		exported, err := w.ExportReferences(ctx, doc.ID, fmtName)
		if err != nil || !strings.Contains(exported, "Maldivian Atoll Ecology") {
			t.Fatalf("ExportReferences(%s) failed: err=%v out=%q", fmtName, err, exported)
		}
	}

	// 8. SetCitationStyle validates style, updates edzet_layout.citations, and inserts :::bibliography.
	if _, err := w.SetCitationStyle(ctx, doc.ID, imp.Citations.Version, "invalid-style", "en", false); err == nil {
		t.Fatal("expected validation error for unsupported style")
	}
	styled, err := w.SetCitationStyle(ctx, doc.ID, imp.Citations.Version, "ieee", "en", true)
	if err != nil {
		t.Fatal(err)
	}
	if styled.Style != citations.StyleIEEE || styled.Locale != "en" {
		t.Fatalf("style mismatch: %+v", styled)
	}
	savedDoc, err := w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(savedDoc.Body, ":::bibliography") {
		t.Fatalf("expected :::bibliography inserted into body, got:\n%s", savedDoc.Body)
	}

	// 9. Force removal succeeds even when cited.
	afterRemove, err := w.RemoveReference(ctx, doc.ID, styled.Version, "smith2024coral", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRemove.Library.Items) != 1 || afterRemove.Library.Items[0].ID != "ali2023atolls" {
		t.Fatalf("expected only ali2023atolls remaining, got %+v", afterRemove.Library.Items)
	}
}

func TestAcademicAuditOverlapAndExactPhrases(t *testing.T) {
	ctx := t.Context()
	w, projectID, vaultRoot := newTestAcademicWorkspace(t)

	// Create a Browser Trail with an annotation quote for quote-fidelity & overlap checks.
	trailDoc, err := w.CreateBrowserFile(ctx, CreateBrowserFileRequest{
		ProjectID:  projectID,
		Title:      "Ocean Research Trail",
		InitialURL: "https://example.org/coral-report",
		PageTitle:  "Coral Bleaching Report",
	})
	if err != nil {
		t.Fatal(err)
	}
	td := trailDoc.Document
	nodeID := td.ActiveNode().ID
	_, err = td.AddAnnotation(trail.Annotation{
		NodeID: nodeID,
		Quote:  "thermal bleaching events devastated shallow coral colonies across the northern atolls during severe warming",
		Body:   "Key observation from field report",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.UpdateDocument(ctx, model.Document{
		Record:    model.Record{ID: trailDoc.ID},
		ProjectID: projectID,
		Kind:      model.DocumentBrowser,
		Title:     trailDoc.Title,
		Body:      trail.SerializeStored(td),
	}, trailDoc.Version); err != nil {
		t.Fatal(err)
	}

	// Create another vault document for vault_docs overlap detection.
	if _, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Prior Field Notes",
		Body:      "Long-term acoustic reef monitoring revealed rapid nocturnal recovery of parrotfish grazing corridors.",
	}); err != nil {
		t.Fatal(err)
	}

	// Place a text source in .edzet-assets/ to test vault_pdfs/assets scanning.
	assetsDir := filepath.Join(vaultRoot, vault.BrowserAssetsDir)
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "marine-excerpt.txt"), []byte(
		"Satellite bathymetry measurements confirm significant lagoon sediment redistribution following monsoonal storm surges.",
	), 0644); err != nil {
		t.Fatal(err)
	}

	// Create the main academic paper under review.
	paperBody := strings.Join([]string{
		"# Atoll Resilience Review",
		"",
		"According to field records,",
		`"thermal bleaching events devastated shallow coral colonies across the northern atolls during severe warming" [@coral2024].`,
		"",
		"Long-term acoustic reef monitoring revealed rapid nocturnal recovery of parrotfish grazing corridors.",
		"",
		"Satellite bathymetry measurements confirm significant lagoon sediment redistribution following monsoonal storm surges.",
		"",
		"Independent oceanographic surveys showed that 68% of outer reef slopes retained calcifying algae cover across nine distinct biogeographic zones.",
		"",
		"See also [@missing2025] and [@coral2024].",
	}, "\n")

	paper, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Atoll Resilience Paper",
		Body:      paperBody,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attach one verified reference linked to the Browser Trail.
	addRes, err := w.AddReference(ctx, paper.ID, paper.Version, citations.Reference{
		ID:     "coral2024",
		Type:   citations.TypeReport,
		Title:  "Coral Bleaching Report",
		Author: []citations.Name{{Family: "Hassan", Given: "Amina"}},
		URL:    "https://example.org/coral-report",
		Edzet: &citations.Provenance{
			TrailDocID:  trailDoc.ID,
			TrailNodeID: nodeID,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. AuditDocumentCitations detects orphan citation, missing quote locator, and uncited empirical claim.
	audit, err := w.AuditDocumentCitations(ctx, paper.ID)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Summary.ByCode[academic.CodeMissingField] != 1 {
		t.Fatalf("expected missing year, got %+v", audit.Findings)
	}
	for _, f := range audit.Findings {
		if f.Code == academic.CodeMissingField && (f.Field != "issued" || f.Line != 4 || f.Excerpt != "Coral Bleaching Report") {
			t.Errorf("expected title and first citation line: %+v", f)
		}
		if f.Code == academic.CodeOrphanCitation && (f.Line != 12 || !strings.Contains(f.Excerpt, "See also")) {
			t.Errorf("expected document context: %+v", f)
		}
	}
	if audit.Summary.ByCode[academic.CodeOrphanCitation] != 1 {
		t.Fatalf("expected 1 orphan_citation, got %+v", audit.Summary.ByCode)
	}
	if audit.Summary.ByCode[academic.CodeMissingQuoteLocator] != 1 {
		t.Fatalf("expected 1 missing_quote_locator, got %+v", audit.Summary.ByCode)
	}
	if audit.Summary.ByCode[academic.CodeUncitedClaim] < 1 {
		t.Fatalf("expected advisory uncited_claim finding, got %+v", audit.Summary.ByCode)
	}
	if audit.Summary.LibrarySize != 1 || addRes.Reference.ID != "coral2024" {
		t.Fatalf("unexpected library size in audit: %+v", audit.Summary)
	}

	// 2. CheckDocumentPhraseOverlap scans vault_docs, browser_trails, and .edzet-assets/.
	overlap, err := w.CheckDocumentPhraseOverlap(ctx, PhraseOverlapRequest{
		DocumentID: paper.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if overlap.ScopeDisclaimer != academic.ScopeDisclaimer {
		t.Fatalf("missing honest scope disclaimer: %q", overlap.ScopeDisclaimer)
	}
	if overlap.SourcesScanned < 3 {
		t.Fatalf("expected >= 3 local sources scanned (vault doc, trail, asset), got %d", overlap.SourcesScanned)
	}
	seenKind := map[academic.SourceKind]academic.OverlapStatus{}
	for _, m := range overlap.Matches {
		seenKind[m.SourceKind] = m.Status
	}
	if seenKind[academic.SourceBrowserTrail] != academic.OverlapQuotedVerified {
		t.Fatalf("expected QUOTED_VERIFIED for browser trail match, got %+v", overlap.Matches)
	}
	if seenKind[academic.SourceVaultDoc] != academic.OverlapVerbatimUncited {
		t.Fatalf("expected VERBATIM_UNCITED for vault doc match, got %+v", overlap.Matches)
	}
	if seenKind[academic.SourceVaultPDF] != academic.OverlapVerbatimUncited {
		t.Fatalf("expected VERBATIM_UNCITED for .edzet-assets file match, got %+v", overlap.Matches)
	}

	// 3. ExtractDocumentExactPhrases produces ready-to-run quoted queries from uncited prose.
	phrases, err := w.ExtractDocumentExactPhrases(ctx, paper.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(phrases) == 0 {
		t.Fatal("expected at least 1 exact-phrase candidate from uncited prose")
	}
	for _, q := range phrases {
		if !strings.HasPrefix(q.Query, `"`) || !strings.HasSuffix(q.Query, `"`) {
			t.Fatalf("expected quoted query, got %q", q.Query)
		}
	}
}

func TestExportDocumentPopulatesMetaCitations(t *testing.T) {
	ctx := t.Context()
	w, projectID, _ := newTestAcademicWorkspace(t)
	exp := NewExports(w, t.TempDir())

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Reef Export Study",
		Body:      "Prior studies confirm rapid bleaching recovery [@smith2024, p. 115].\n\n:::bibliography\n:::\n",
		Layout:    map[string]any{"dialect": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.AddReference(ctx, doc.ID, doc.Version, citations.Reference{
		ID:             "smith2024",
		Type:           citations.TypeArticleJournal,
		Title:          "Coral Reef Resilience in the Indian Ocean",
		Author:         []citations.Name{{Family: "Smith", Given: "Jane"}},
		Issued:         &citations.Date{DateParts: [][]int{{2024}}},
		ContainerTitle: "Marine Ecology Journal",
		Volume:         "42",
		Page:           "112-130",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.SetCitationStyle(ctx, doc.ID, res.Citations.Version, "apa7", "en", false); err != nil {
		t.Fatal(err)
	}

	htmlRes, err := exp.ExportDocument(ctx, model.ExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportHTML,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(Smith, 2024, p. 115)", `class="ez-bibliography"`, `id="ez-ref-smith2024"`} {
		if !strings.Contains(htmlRes.Content, want) {
			t.Errorf("HTML export missing %q", want)
		}
	}

	mdRes, err := exp.ExportDocument(ctx, model.ExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportMarkdown,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mdRes.Content, "(Smith, 2024, p. 115)") || !strings.Contains(mdRes.Content, "## References") {
		t.Errorf("Markdown export missing formatted citation/bibliography:\n%s", mdRes.Content)
	}
}
