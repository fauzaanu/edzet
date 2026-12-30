package mcp

import (
	"context"

	"edzet/internal/academic"
	"edzet/internal/app"
	"edzet/internal/citations"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type exactPhrasesResult struct {
	DocumentID string                      `json:"documentId"`
	Queries    []academic.ExactPhraseQuery `json:"queries"`
}

func registerAcademicTools(cat *toolCatalog, w *app.Workspace) {
	// Read-only academic & citation tools (4)
	tool(cat, "academic", "list_references", "List a document's citation library (meta.citations), active citation style, locale, cite counts, and formatted reference previews.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (app.DocumentCitations, error) {
		return w.GetDocumentCitations(ctx, in.ID)
	})

	tool(cat, "academic", "audit_citations", "Run an offline citation & quote-fidelity audit on a document: detects orphan citations, uncited references, duplicates, missing style fields, malformed DOIs, missing quote locators, misquoted Browser Trail excerpts, unverified web sources, and uncited empirical claims.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (academic.AuditReport, error) {
		return w.AuditDocumentCitations(ctx, in.ID)
	})

	tool(cat, "academic", "check_phrase_overlap", "Run offline k-shingle exact-phrase overlap detection against local vault documents, saved Browser Trails, and imported PDF/text assets (.edzet-assets/ and assets/). Always includes an honest scope disclaimer.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.PhraseOverlapRequest) (academic.OverlapReport, error) {
		return w.CheckDocumentPhraseOverlap(ctx, in)
	})

	tool(cat, "academic", "extract_exact_phrases", "Extract high-specificity 7–10 word verbatim search queries from uncited prose paragraphs for transparent external source verification via Edzet Browser.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID         string `json:"id" jsonschema:"Document ID"`
		MaxQueries int    `json:"maxQueries,omitempty" jsonschema:"Maximum number of quoted queries to extract (default 8, max 50)"`
	}) (exactPhrasesResult, error) {
		queries, err := w.ExtractDocumentExactPhrases(ctx, in.ID, in.MaxQueries)
		if err != nil {
			return exactPhrasesResult{}, err
		}
		return exactPhrasesResult{DocumentID: in.ID, Queries: queries}, nil
	})

	// Write academic & citation tools (5)
	tool(cat, "academic", "add_reference", "Add a CSL-JSON reference to a document's citation library (meta.citations) at the expected version. Auto-generates a unique citekey if id is omitted and detects duplicates by DOI, URL, or author+year+title.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Reference citations.Reference `json:"reference" jsonschema:"CSL-JSON reference record (id optional; type, title, author, issued, container-title, DOI, URL, edzet provenance)"`
	}) (app.AddReferenceResult, error) {
		return w.AddReference(ctx, in.ID, in.Version, in.Reference)
	})

	tool(cat, "academic", "update_reference", "Update an existing reference in a document's citation library by citekey at the expected document version.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Key       string              `json:"key" jsonschema:"Existing citekey to update"`
		Reference citations.Reference `json:"reference" jsonschema:"Updated CSL-JSON reference fields"`
	}) (app.DocumentCitations, error) {
		return w.UpdateReference(ctx, in.ID, in.Version, in.Key, in.Reference)
	})

	tool(cat, "academic", "remove_reference", "Remove a reference from a document's citation library by citekey at the expected version. Blocks if still cited in the document body unless force is true.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Key   string `json:"key" jsonschema:"Citekey to remove"`
		Force bool   `json:"force,omitempty" jsonschema:"Set true to remove even if still cited in the document body"`
	}) (app.DocumentCitations, error) {
		return w.RemoveReference(ctx, in.ID, in.Version, in.Key, in.Force)
	})

	tool(cat, "academic", "import_bibtex", "Import one or more references in BibTeX, RIS, or CSL-JSON format (auto-detected by default) into a document's citation library with deduplication.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Format  string `json:"format,omitempty" jsonschema:"auto (default), bibtex, ris, or csl-json"`
		Content string `json:"content" jsonschema:"Raw BibTeX, RIS, or CSL-JSON text to import"`
	}) (app.ImportReferencesResult, error) {
		return w.ImportReferences(ctx, in.ID, in.Version, in.Format, in.Content)
	})

	tool(cat, "academic", "format_citations", "Set a document's citation style (apa7, mla9, chicago17-author-date, chicago17-notes, harvard, ieee, vancouver) and locale (auto, en, dv), optionally inserting a :::bibliography block if absent.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Style              string `json:"style" jsonschema:"apa7, mla9, chicago17-author-date, chicago17-notes, harvard, ieee, or vancouver"`
		Locale             string `json:"locale,omitempty" jsonschema:"auto (default), en, or dv"`
		InsertBibliography bool   `json:"insertBibliography,omitempty" jsonschema:"Append a :::bibliography container if none exists in the document"`
	}) (app.DocumentCitations, error) {
		return w.SetCitationStyle(ctx, in.ID, in.Version, in.Style, in.Locale, in.InsertBibliography)
	})
}
