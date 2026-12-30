package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/academic"
	"edzet/internal/app"
	"edzet/internal/citations"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
)

func TestAcademicMCPTools(t *testing.T) {
	ctx := context.Background()
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dir := t.TempDir()

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := app.NewWorkspace(db, nil)
	defer w.CloseMediaVault()
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	exports := app.NewExports(w, dir)
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)

	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()

	openFolder, err := w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	projectID := openFolder.Workspace.ID

	// Create a second vault doc to trigger local phrase overlap.
	if _, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Background Source",
		Body:      "Long-term acoustic reef monitoring revealed rapid nocturnal recovery of parrotfish grazing corridors.",
	}); err != nil {
		t.Fatal(err)
	}

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Academic Paper",
		Body: strings.Join([]string{
			"Reef ecosystems exhibit remarkable resilience [@smith2024coral].",
			"",
			"Long-term acoustic reef monitoring revealed rapid nocturnal recovery of parrotfish grazing corridors.",
			"",
			"Regional oceanographic measurements confirmed 72% thermal tolerance across shallow lagoon microhabitats.",
		}, "\n"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Discover all 9 tools in the "academic" category.
	rwSess := overHTTP(t, loop.URL, loop.Token)
	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, rwSess, "search_tools", `{"category":"academic"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != 9 {
		t.Fatalf("expected 9 tools in academic category, got %+v", catRes)
	}

	// 2. Call add_reference.
	addArgs := map[string]any{
		"id":      doc.ID,
		"version": doc.Version,
		"reference": map[string]any{
			"id":              "smith2024coral",
			"type":            "article-journal",
			"title":           "Coral Reef Resilience in Warming Oceans",
			"author":          []map[string]any{{"family": "Smith", "given": "Jane"}},
			"issued":          map[string]any{"date-parts": [][]int{{2024}}},
			"container-title": "Marine Ecology",
			"DOI":             "10.1000/coral.2024.01",
		},
	}
	rawAddArgs, _ := json.Marshal(addArgs)
	var addOut app.AddReferenceResult
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_add_reference", string(rawAddArgs))), &addOut); err != nil {
		t.Fatal(err)
	}
	if addOut.Reference.ID != "smith2024coral" || addOut.Duplicate {
		t.Fatalf("unexpected add_reference result: %+v", addOut)
	}

	// 3. Call list_references.
	var listOut app.DocumentCitations
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_list_references", `{"id":"`+doc.ID+`"}`)), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Library.Items) != 1 || listOut.CiteCounts["smith2024coral"] != 1 {
		t.Fatalf("unexpected list_references result: %+v", listOut)
	}

	// 4. Call update_reference.
	updArgs := map[string]any{
		"id":      doc.ID,
		"version": listOut.Version,
		"key":     "smith2024coral",
		"reference": map[string]any{
			"id":              "smith2024coral",
			"type":            "article-journal",
			"title":           "Coral Reef Resilience in Warming Oceans",
			"author":          []map[string]any{{"family": "Smith", "given": "Jane"}},
			"issued":          map[string]any{"date-parts": [][]int{{2024}}},
			"container-title": "Marine Ecology",
			"volume":          "14",
			"DOI":             "10.1000/coral.2024.01",
		},
	}
	rawUpdArgs, _ := json.Marshal(updArgs)
	var updOut app.DocumentCitations
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_update_reference", string(rawUpdArgs))), &updOut); err != nil {
		t.Fatal(err)
	}
	if ref, ok := updOut.Library.ByID("smith2024coral"); !ok || ref.Volume != "14" {
		t.Fatalf("update_reference failed: %+v", updOut)
	}

	// 5. Call import_bibtex.
	impArgs := map[string]any{
		"id":      doc.ID,
		"version": updOut.Version,
		"format":  "auto",
		"content": `@book{ali2023atolls, author={Ali, Hassan}, title={Maldivian Atoll Ecology}, publisher={Malé Press}, year={2023}}`,
	}
	rawImpArgs, _ := json.Marshal(impArgs)
	var impOut app.ImportReferencesResult
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_import_bibtex", string(rawImpArgs))), &impOut); err != nil {
		t.Fatal(err)
	}
	if impOut.Format != "bibtex" || len(impOut.Added) != 1 || impOut.Added[0] != "ali2023atolls" {
		t.Fatalf("import_bibtex failed: %+v", impOut)
	}

	// 6. Call format_citations (IEEE + insert bibliography).
	fmtArgs := map[string]any{
		"id":                 doc.ID,
		"version":            impOut.Citations.Version,
		"style":              "ieee",
		"locale":             "en",
		"insertBibliography": true,
	}
	rawFmtArgs, _ := json.Marshal(fmtArgs)
	var fmtOut app.DocumentCitations
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_format_citations", string(rawFmtArgs))), &fmtOut); err != nil {
		t.Fatal(err)
	}
	if fmtOut.Style != citations.StyleIEEE {
		t.Fatalf("format_citations failed: %+v", fmtOut)
	}

	// 7. Call audit_citations.
	var auditOut academic.AuditReport
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_audit_citations", `{"id":"`+doc.ID+`"}`)), &auditOut); err != nil {
		t.Fatal(err)
	}
	if auditOut.Summary.ByCode[academic.CodeUncitedReference] != 1 {
		t.Fatalf("expected 1 uncited_reference (ali2023atolls), got %+v", auditOut.Summary)
	}

	// 8. Call check_phrase_overlap.
	var overlapOut academic.OverlapReport
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_check_phrase_overlap", `{"documentId":"`+doc.ID+`"}`)), &overlapOut); err != nil {
		t.Fatal(err)
	}
	if overlapOut.HighCount < 1 || overlapOut.ScopeDisclaimer != academic.ScopeDisclaimer {
		t.Fatalf("unexpected overlap report: %+v", overlapOut)
	}

	// 9. Call extract_exact_phrases.
	var phrasesOut exactPhrasesResult
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_extract_exact_phrases", `{"id":"`+doc.ID+`","maxQueries":5}`)), &phrasesOut); err != nil {
		t.Fatal(err)
	}
	if len(phrasesOut.Queries) == 0 {
		t.Fatalf("expected exact phrase candidates, got %+v", phrasesOut)
	}

	// 10. Call remove_reference on uncited reference.
	remArgs := map[string]any{
		"id":      doc.ID,
		"version": fmtOut.Version,
		"key":     "ali2023atolls",
	}
	rawRemArgs, _ := json.Marshal(remArgs)
	var remOut app.DocumentCitations
	if err := json.Unmarshal(successful(t, rwSess, "call_tool", viaCallTool("edzet_remove_reference", string(rawRemArgs))), &remOut); err != nil {
		t.Fatal(err)
	}
	if len(remOut.Library.Items) != 1 {
		t.Fatalf("remove_reference failed: %+v", remOut)
	}

	// 11. Read-only run grant exposes the 4 read-only academic tools and blocks the 5 write tools.
	roAccess, revoke := loop.Grant(ctx, true, nil, nil)
	defer revoke()
	roSess := overHTTP(t, loop.URL+"?mode=full", roAccess.Token)
	roCat := catalog(t, roSess)
	for _, readName := range []string{"edzet_list_references", "edzet_audit_citations", "edzet_check_phrase_overlap", "edzet_extract_exact_phrases"} {
		if _, ok := roCat[readName]; !ok {
			t.Fatalf("expected read-only grant to include %s", readName)
		}
	}
	for _, writeName := range []string{"edzet_add_reference", "edzet_update_reference", "edzet_remove_reference", "edzet_import_bibtex", "edzet_format_citations"} {
		if _, ok := roCat[writeName]; ok {
			t.Fatalf("read-only grant unexpectedly exposed write tool %s", writeName)
		}
	}
}
