package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"edzet/internal/citations"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

const citationsMetaNamespace = "citations"

// FormattedReferencePreview holds a single reference's formatted preview in the
// active citation style for display in the Citations panel and MCP responses.
type FormattedReferencePreview struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	HTML   string `json:"html"`
	Dir    string `json:"dir"`
	Number int    `json:"number,omitempty"`
}

// DocumentCitations is the full citation state of a single document: its CSL-JSON
// library, active style/locale, per-citekey usage counts, and formatted previews.
type DocumentCitations struct {
	DocumentID string                               `json:"documentId"`
	Version    int                                  `json:"version"`
	Library    citations.Library                    `json:"library"`
	Style      citations.StyleID                    `json:"style"`
	Locale     string                               `json:"locale"`
	CiteCounts map[string]int                       `json:"citeCounts"`
	Previews   map[string]FormattedReferencePreview `json:"previews"`
}

// AddReferenceResult reports the outcome of AddReference, including duplicate detection.
type AddReferenceResult struct {
	Reference  citations.Reference `json:"reference"`
	Duplicate  bool                `json:"duplicate,omitempty"`
	ExistingID string              `json:"existingId,omitempty"`
	Citations  DocumentCitations   `json:"citations"`
}

// ImportReferencesResult summarizes a batch BibTeX, RIS, or CSL-JSON import.
type ImportReferencesResult struct {
	Format    string            `json:"format"`
	Added     []string          `json:"added"`
	Skipped   []string          `json:"skipped"`
	Warnings  []string          `json:"warnings,omitempty"`
	Citations DocumentCitations `json:"citations"`
}

// GetDocumentCitations returns the document's citation library, active style/locale,
// citation usage counts, and live formatted reference previews.
func (w *Workspace) GetDocumentCitations(ctx context.Context, docID string) (DocumentCitations, error) {
	doc, err := w.store.GetDocument(ctx, docID)
	if err != nil {
		return DocumentCitations{}, err
	}
	if !hasLayout(doc.Kind) {
		return DocumentCitations{}, invalid("presentations, spreadsheets, browser workspaces, designs, and canvases do not support citations")
	}
	meta, err := w.GetDocumentMeta(ctx, docID, citationsMetaNamespace)
	if err != nil {
		return DocumentCitations{}, err
	}
	lib, metaStyle, metaLocale := decodeCitationsMeta(meta)
	style, locale := resolveDocumentCitationConfig(doc.Layout, metaStyle, metaLocale)
	return buildDocumentCitations(doc, lib, style, locale), nil
}

// AddReference adds a reference to the document's citation library in meta.citations.
// Auto-generates a collision-safe citekey if omitted, and detects duplicates by
// normalized DOI, URL, or author+year+title fingerprint.
func (w *Workspace) AddReference(ctx context.Context, docID string, version int, ref citations.Reference) (AddReferenceResult, error) {
	ref = normalizeReferenceInput(ref)
	if err := validateReferenceInput(ref); err != nil {
		return AddReferenceResult{}, err
	}

	var out AddReferenceResult
	err := w.mutateCitations(ctx, "add_reference", docID, version, func(doc *model.Document, lib *citations.Library, style *citations.StyleID, locale *string) (bool, error) {
		if existing, dup := findDuplicateReference(lib.Items, ref); dup {
			out.Reference = existing
			out.Duplicate = true
			out.ExistingID = existing.ID
			return false, nil
		}

		existingKeys := existingKeySet(lib.Items)
		if ref.ID == "" {
			ref.ID = citations.GenerateCiteKey(ref, existingKeys)
		} else if existingKeys[ref.ID] {
			return false, invalid("reference with citekey %q already exists", ref.ID)
		}

		if lib.Version == 0 {
			lib.Version = 1
		}
		lib.Items = append(lib.Items, ref)
		out.Reference = ref
		return true, nil
	}, func(dc DocumentCitations) {
		out.Citations = dc
	})
	return out, err
}

// UpdateReference replaces an existing reference identified by key in meta.citations.
func (w *Workspace) UpdateReference(ctx context.Context, docID string, version int, key string, ref citations.Reference) (DocumentCitations, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return DocumentCitations{}, invalid("reference key is required")
	}
	ref = normalizeReferenceInput(ref)
	if ref.ID == "" {
		ref.ID = key
	}
	if err := validateReferenceInput(ref); err != nil {
		return DocumentCitations{}, err
	}

	var out DocumentCitations
	err := w.mutateCitations(ctx, "update_reference", docID, version, func(doc *model.Document, lib *citations.Library, style *citations.StyleID, locale *string) (bool, error) {
		idx := -1
		for i, item := range lib.Items {
			if item.ID == key {
				idx = i
				break
			}
		}
		if idx < 0 {
			return false, &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("reference %q not found", key)}
		}
		if ref.ID != key {
			for i, item := range lib.Items {
				if i != idx && item.ID == ref.ID {
					return false, invalid("reference with citekey %q already exists", ref.ID)
				}
			}
		}
		if lib.Version == 0 {
			lib.Version = 1
		}
		lib.Items[idx] = ref
		return true, nil
	}, func(dc DocumentCitations) {
		out = dc
	})
	return out, err
}

// RemoveReference removes a reference from meta.citations. Blocks with ErrConflict
// if the key is still cited in the document body unless force is true.
func (w *Workspace) RemoveReference(ctx context.Context, docID string, version int, key string, force bool) (DocumentCitations, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return DocumentCitations{}, invalid("reference key is required")
	}

	var out DocumentCitations
	err := w.mutateCitations(ctx, "remove_reference", docID, version, func(doc *model.Document, lib *citations.Library, style *citations.StyleID, locale *string) (bool, error) {
		idx := -1
		for i, item := range lib.Items {
			if item.ID == key {
				idx = i
				break
			}
		}
		if idx < 0 {
			return false, &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("reference %q not found", key)}
		}
		counts := countBodyCitations(doc.Body)
		if counts[key] > 0 && !force {
			return false, &model.Error{
				Code:    model.ErrConflict,
				Message: fmt.Sprintf("reference %q is cited %d time(s) in the document; pass force=true to remove it", key, counts[key]),
			}
		}
		lib.Items = slices.Delete(lib.Items, idx, idx+1)
		return true, nil
	}, func(dc DocumentCitations) {
		out = dc
	})
	return out, err
}

// ImportReferences parses BibTeX, RIS, or CSL-JSON references (with auto-detection),
// deduplicates against existing items, and persists newly added references.
func (w *Workspace) ImportReferences(ctx context.Context, docID string, version int, format, raw string) (ImportReferencesResult, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ImportReferencesResult{}, invalid("import content is empty")
	}

	detectedFormat, parsed, warnings, err := parseReferenceImport(format, raw)
	if err != nil {
		return ImportReferencesResult{}, err
	}

	result := ImportReferencesResult{
		Format:   detectedFormat,
		Added:    []string{},
		Skipped:  []string{},
		Warnings: warnings,
	}

	err = w.mutateCitations(ctx, "import_references", docID, version, func(doc *model.Document, lib *citations.Library, style *citations.StyleID, locale *string) (bool, error) {
		existingKeys := existingKeySet(lib.Items)
		changed := false
		for _, candidate := range parsed {
			candidate = normalizeReferenceInput(candidate)
			if validateReferenceInput(candidate) != nil {
				result.Warnings = append(result.Warnings, "skipped empty or invalid reference entry")
				continue
			}
			if existing, dup := findDuplicateReference(lib.Items, candidate); dup {
				result.Skipped = append(result.Skipped, existing.ID)
				continue
			}
			origID := candidate.ID
			if candidate.ID == "" || existingKeys[candidate.ID] {
				candidate.ID = citations.GenerateCiteKey(candidate, existingKeys)
				if origID != "" && origID != candidate.ID {
					result.Warnings = append(result.Warnings, fmt.Sprintf("renamed colliding citekey %q to %q", origID, candidate.ID))
				}
			}
			if lib.Version == 0 {
				lib.Version = 1
			}
			lib.Items = append(lib.Items, candidate)
			existingKeys[candidate.ID] = true
			result.Added = append(result.Added, candidate.ID)
			changed = true
		}
		return changed, nil
	}, func(dc DocumentCitations) {
		result.Citations = dc
	})
	return result, err
}

// ExportReferences exports the document's citation library as BibTeX, RIS, or CSL-JSON.
func (w *Workspace) ExportReferences(ctx context.Context, docID, format string) (string, error) {
	dc, err := w.GetDocumentCitations(ctx, docID)
	if err != nil {
		return "", err
	}
	items := dc.Library.Items
	if items == nil {
		items = []citations.Reference{}
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "bibtex", "bib":
		return citations.FormatBibTeX(items), nil
	case "ris":
		return citations.FormatRIS(items), nil
	case "csl-json", "csl", "json":
		data, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data) + "\n", nil
	default:
		return "", invalid("unsupported export format %q (expected bibtex, ris, or csl-json)", format)
	}
}

// SetCitationStyle validates and updates the document's citation style and locale
// in both edzet_layout.citations and meta.citations, optionally inserting a
// :::bibliography container if absent.
func (w *Workspace) SetCitationStyle(ctx context.Context, docID string, version int, style, locale string, insertBibliography bool) (DocumentCitations, error) {
	styleID := citations.StyleID(strings.ToLower(strings.TrimSpace(style)))
	if !citations.ValidStyle(styleID) {
		return DocumentCitations{}, invalid("unsupported citation style %q (supported: apa7, mla9, chicago17-author-date, chicago17-notes, harvard, ieee, vancouver)", style)
	}
	normLocale, err := normalizeCitationLocale(locale)
	if err != nil {
		return DocumentCitations{}, err
	}

	var out DocumentCitations
	err = w.mutateCitations(ctx, "set_citation_style", docID, version, func(doc *model.Document, lib *citations.Library, curStyle *citations.StyleID, curLocale *string) (bool, error) {
		*curStyle = styleID
		*curLocale = normLocale

		nextLayout := cloneLayoutMap(doc.Layout)
		if _, ok := nextLayout["dialect"]; !ok {
			nextLayout["dialect"] = 2
		}
		nextLayout["citations"] = map[string]any{
			"style":  string(styleID),
			"locale": normLocale,
		}
		doc.Layout = nextLayout

		if insertBibliography && !hasBibliographyBlock(doc.Body) {
			trimmed := strings.TrimRight(doc.Body, "\r\n")
			if trimmed == "" {
				doc.Body = ":::bibliography\n:::\n"
			} else {
				doc.Body = trimmed + "\n\n:::bibliography\n:::\n"
			}
		}
		return true, nil
	}, func(dc DocumentCitations) {
		out = dc
	})
	return out, err
}

// mutateCitations atomically checks version, loads meta.citations + edzet_layout.citations,
// runs mutator, bumps document version in SQLite, persists both the document and
// meta.citations to disk, and publishes workspace:changed.
func (w *Workspace) mutateCitations(
	ctx context.Context,
	operation string,
	docID string,
	version int,
	mutator func(doc *model.Document, lib *citations.Library, style *citations.StyleID, locale *string) (changed bool, err error),
	onResult func(DocumentCitations),
) error {
	if strings.TrimSpace(docID) == "" {
		return invalid("document id is required")
	}

	var finalDoc model.Document
	var finalLib citations.Library
	var finalStyle citations.StyleID
	var finalLocale string

	event := change(operation)
	var syncedSnapshot bool

	err := w.atomicSync(ctx, &syncedSnapshot, func(tx *store.Store, files *fileChanges) error {
		current, err := tx.GetDocument(ctx, docID)
		if err != nil {
			return err
		}
		if current.Version != version {
			return &model.Error{
				Code:    model.ErrConflict,
				Message: fmt.Sprintf("expected version %d, found %d", version, current.Version),
			}
		}
		if !hasLayout(current.Kind) {
			return invalid("presentations, spreadsheets, browser workspaces, designs, and canvases do not support citations")
		}

		// Load existing meta.citations from disk if vault-backed.
		var rawMeta map[string]any
		var disk *vault.Disk
		var entry store.VaultEntry
		var hasDiskFile bool

		if files != nil {
			if root, rErr := tx.VaultRoot(ctx, current.ProjectID); rErr == nil {
				if ve, eErr := tx.VaultEntryByID(ctx, docID); eErr == nil && !ve.Directory && ve.ProjectID == current.ProjectID {
					d, oErr := files.open(root)
					if oErr != nil {
						return vaultFailure(oErr)
					}
					prior, cErr := checkedBytes(d, ve)
					if cErr != nil {
						return cErr
					}
					parsedFile, pErr := vault.Parse(ve.Path, prior)
					if pErr != nil {
						return vaultFailure(pErr)
					}
					rawMeta = parsedFile.Meta(citationsMetaNamespace)
					disk = d
					entry = ve
					hasDiskFile = true
				}
			}
		}

		lib, metaStyle, metaLocale := decodeCitationsMeta(rawMeta)
		style, locale := resolveDocumentCitationConfig(current.Layout, metaStyle, metaLocale)

		next := current
		next.Layout = cloneLayoutMap(current.Layout)
		changed, err := mutator(&next, &lib, &style, &locale)
		if err != nil {
			return err
		}
		if !changed {
			finalDoc = current
			finalLib = lib
			finalStyle = style
			finalLocale = locale
			return nil
		}

		// Keep edzet_layout.citations in sync whenever a style/locale exists or changes.
		if next.Layout == nil {
			next.Layout = map[string]any{"dialect": 2}
		}
		if _, ok := next.Layout["dialect"]; !ok {
			next.Layout["dialect"] = 2
		}
		next.Layout["citations"] = map[string]any{
			"style":  string(style),
			"locale": locale,
		}

		updated, err := tx.UpdateDocument(ctx, next, current.Version)
		if err != nil {
			return err
		}
		event.document(updated)

		if files != nil {
			if err := files.sync(ctx, tx, w.activeProject, &event); err != nil {
				return vaultFailure(err)
			}
			// Re-resolve disk entry after files.sync (in case the document was just materialized)
			// and persist meta.citations cleanly into YAML frontmatter.
			if !hasDiskFile {
				if root, rErr := tx.VaultRoot(ctx, updated.ProjectID); rErr == nil {
					if ve, eErr := tx.VaultEntryByID(ctx, docID); eErr == nil && !ve.Directory && ve.ProjectID == updated.ProjectID {
						d, oErr := files.open(root)
						if oErr != nil {
							return vaultFailure(oErr)
						}
						disk = d
						entry = ve
						hasDiskFile = true
					}
				}
			} else if ve, eErr := tx.VaultEntryByID(ctx, docID); eErr == nil {
				entry = ve
			}

			if hasDiskFile {
				prior, rErr := disk.Read(entry.Path)
				if rErr != nil {
					return vaultFailure(rErr)
				}
				file, pErr := vault.Parse(entry.Path, prior)
				if pErr != nil {
					return vaultFailure(pErr)
				}
				metaPayload := encodeCitationsMeta(lib, style, locale)
				if metaPayload == nil {
					if err := file.DeleteMeta(citationsMetaNamespace, ""); err != nil {
						return invalid("%s", err)
					}
				} else {
					if err := file.SetMeta(citationsMetaNamespace, metaPayload); err != nil {
						return invalid("%s", err)
					}
				}
				nextBytes, bErr := file.Bytes()
				if bErr != nil {
					return vaultFailure(bErr)
				}
				if err := files.write(disk, entry.Path, nextBytes, prior); err != nil {
					return vaultFailure(err)
				}
				key, kErr := disk.Key(entry.Path)
				if kErr != nil {
					return vaultFailure(kErr)
				}
				entry.Key = key
				entry.Hash = vault.Hash(nextBytes)
				if err := tx.SetVaultEntry(ctx, entry); err != nil {
					return err
				}
				files.written = append(files.written, writtenFile{
					root:      disk.Path,
					path:      entry.Path,
					oldPath:   entry.Path,
					hash:      entry.Hash,
					key:       entry.Key,
					hasCSS:    updated.HTMLCSS != nil,
					hasLayout: len(updated.Layout) > 0,
					direction: updated.Direction,
				})
				event.parsedFile(updated.ID, file)
			}
		}

		finalDoc = updated
		finalLib = lib
		finalStyle = style
		finalLocale = locale
		return nil
	})
	if err != nil {
		return err
	}

	if len(event.DocumentIDs) > 0 {
		if syncedSnapshot {
			w.publish(event)
		} else {
			w.emit(event)
		}
	}
	if onResult != nil {
		onResult(buildDocumentCitations(finalDoc, finalLib, finalStyle, finalLocale))
	}
	return nil
}

func buildDocumentCitations(doc model.Document, lib citations.Library, style citations.StyleID, locale string) DocumentCitations {
	if lib.Version == 0 {
		lib.Version = 1
	}
	if lib.Items == nil {
		lib.Items = []citations.Reference{}
	}
	counts := countBodyCitations(doc.Body)
	previews := buildReferencePreviews(doc.Body, lib, style, locale)
	return DocumentCitations{
		DocumentID: doc.ID,
		Version:    doc.Version,
		Library:    lib,
		Style:      style,
		Locale:     locale,
		CiteCounts: counts,
		Previews:   previews,
	}
}

func buildReferencePreviews(body string, lib citations.Library, style citations.StyleID, locale string) map[string]FormattedReferencePreview {
	previews := make(map[string]FormattedReferencePreview, len(lib.Items))
	if len(lib.Items) == 0 {
		return previews
	}
	opts := citations.FormatOptions{Style: style, Locale: locale}

	// First render cited entries in authentic document order (preserves numeric numbering & year disambiguation).
	groups := citations.ParseCitations(body)
	docFormatted := citations.FormatDocument(lib, groups, opts)
	for _, entry := range docFormatted.Bibliography {
		previews[entry.ID] = FormattedReferencePreview{
			ID:     entry.ID,
			Text:   entry.Text,
			HTML:   entry.HTML,
			Dir:    entry.Dir,
			Number: entry.Number,
		}
	}

	// Fill formatted previews for uncited references in the library as well.
	var uncited []citations.CiteItem
	for _, ref := range lib.Items {
		if _, ok := previews[ref.ID]; !ok {
			uncited = append(uncited, citations.CiteItem{Key: ref.ID})
		}
	}
	if len(uncited) > 0 {
		extra := citations.FormatDocument(lib, []citations.CiteGroup{{Items: uncited}}, opts)
		for _, entry := range extra.Bibliography {
			previews[entry.ID] = FormattedReferencePreview{
				ID:   entry.ID,
				Text: entry.Text,
				HTML: entry.HTML,
				Dir:  entry.Dir,
			}
		}
	}
	return previews
}

func countBodyCitations(body string) map[string]int {
	counts := make(map[string]int)
	for _, group := range citations.ParseCitations(body) {
		for _, item := range group.Items {
			if item.Key != "" {
				counts[item.Key]++
			}
		}
	}
	return counts
}

func decodeCitationsMeta(meta map[string]any) (citations.Library, citations.StyleID, string) {
	lib := citations.Library{Version: 1, Items: []citations.Reference{}}
	if len(meta) == 0 {
		return lib, "", ""
	}
	var style citations.StyleID
	if s, ok := meta["style"].(string); ok {
		style = citations.StyleID(strings.TrimSpace(s))
	}
	var locale string
	if l, ok := meta["locale"].(string); ok {
		locale = strings.TrimSpace(l)
	}
	// Round-trip through JSON so YAML map[string]any decodes cleanly into citations.Library structs.
	raw, err := json.Marshal(meta)
	if err == nil {
		var decoded citations.Library
		if json.Unmarshal(raw, &decoded) == nil {
			if decoded.Version > 0 {
				lib.Version = decoded.Version
			}
			if decoded.Items != nil {
				lib.Items = decoded.Items
			}
		}
	}
	return lib, style, locale
}

func encodeCitationsMeta(lib citations.Library, style citations.StyleID, locale string) map[string]any {
	if len(lib.Items) == 0 && style == "" && locale == "" {
		return nil
	}
	if lib.Version == 0 {
		lib.Version = 1
	}
	if lib.Items == nil {
		lib.Items = []citations.Reference{}
	}
	raw, err := json.Marshal(lib)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	if style != "" {
		out["style"] = string(citations.NormalizeStyle(style))
	}
	if locale != "" {
		out["locale"] = locale
	}
	return out
}

func resolveDocumentCitationConfig(layout map[string]any, metaStyle citations.StyleID, metaLocale string) (citations.StyleID, string) {
	style := metaStyle
	locale := metaLocale
	if layout != nil {
		if rawCit, ok := layout["citations"].(map[string]any); ok {
			if s, ok := rawCit["style"].(string); ok && strings.TrimSpace(s) != "" {
				style = citations.StyleID(strings.TrimSpace(s))
			}
			if l, ok := rawCit["locale"].(string); ok && strings.TrimSpace(l) != "" {
				locale = strings.TrimSpace(l)
			}
		}
	}
	normStyle := citations.NormalizeStyle(style)
	normLocale, err := normalizeCitationLocale(locale)
	if err != nil {
		normLocale = "auto"
	}
	return normStyle, normLocale
}

func normalizeCitationLocale(locale string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "", "auto":
		return "auto", nil
	case "en", "english":
		return "en", nil
	case "dv", "div", "dhivehi":
		return "dv", nil
	default:
		return "", invalid("unsupported citation locale %q (expected auto, en, or dv)", locale)
	}
}

func normalizeReferenceInput(ref citations.Reference) citations.Reference {
	ref.ID = strings.TrimSpace(ref.ID)
	ref.Type = strings.TrimSpace(ref.Type)
	if ref.Type == "" {
		ref.Type = citations.TypeMisc
	}
	ref.Title = strings.TrimSpace(ref.Title)
	ref.ShortTitle = strings.TrimSpace(ref.ShortTitle)
	ref.ContainerTitle = strings.TrimSpace(ref.ContainerTitle)
	ref.Publisher = strings.TrimSpace(ref.Publisher)
	ref.PublisherPlace = strings.TrimSpace(ref.PublisherPlace)
	ref.Volume = strings.TrimSpace(ref.Volume)
	ref.Issue = strings.TrimSpace(ref.Issue)
	ref.Page = strings.TrimSpace(ref.Page)
	ref.DOI = citations.CleanDOI(ref.DOI)
	ref.URL = strings.TrimSpace(ref.URL)
	ref.ISBN = strings.TrimSpace(ref.ISBN)
	ref.ISSN = strings.TrimSpace(ref.ISSN)
	ref.Edition = strings.TrimSpace(ref.Edition)
	ref.Language = strings.TrimSpace(ref.Language)
	ref.Abstract = strings.TrimSpace(ref.Abstract)
	ref.Note = strings.TrimSpace(ref.Note)
	for i := range ref.Author {
		ref.Author[i].Family = strings.TrimSpace(ref.Author[i].Family)
		ref.Author[i].Given = strings.TrimSpace(ref.Author[i].Given)
		ref.Author[i].Literal = strings.TrimSpace(ref.Author[i].Literal)
		ref.Author[i].NonDroppingParticle = strings.TrimSpace(ref.Author[i].NonDroppingParticle)
		ref.Author[i].Suffix = strings.TrimSpace(ref.Author[i].Suffix)
	}
	for i := range ref.Editor {
		ref.Editor[i].Family = strings.TrimSpace(ref.Editor[i].Family)
		ref.Editor[i].Given = strings.TrimSpace(ref.Editor[i].Given)
		ref.Editor[i].Literal = strings.TrimSpace(ref.Editor[i].Literal)
		ref.Editor[i].NonDroppingParticle = strings.TrimSpace(ref.Editor[i].NonDroppingParticle)
		ref.Editor[i].Suffix = strings.TrimSpace(ref.Editor[i].Suffix)
	}
	return ref
}

func validateReferenceInput(ref citations.Reference) error {
	if ref.Title == "" && len(ref.Author) == 0 && ref.DOI == "" && ref.URL == "" {
		return invalid("reference must include at least a title, author, DOI, or URL")
	}
	if ref.ID != "" {
		for _, r := range ref.ID {
			if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '[' || r == ']' || r == ';' || r == '@' || r == ',' {
				return invalid("citekey %q contains invalid whitespace or citation delimiter characters", ref.ID)
			}
		}
	}
	return nil
}

func existingKeySet(items []citations.Reference) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		if item.ID != "" {
			set[item.ID] = true
		}
	}
	return set
}

func findDuplicateReference(items []citations.Reference, cand citations.Reference) (citations.Reference, bool) {
	candDOI := strings.ToLower(citations.CleanDOI(cand.DOI))
	candURL := normalizeCitationURL(cand.URL)
	candFP := citationMetaFingerprint(cand)

	for _, existing := range items {
		if candDOI != "" && strings.ToLower(citations.CleanDOI(existing.DOI)) == candDOI {
			return existing, true
		}
		if candURL != "" && normalizeCitationURL(existing.URL) == candURL {
			return existing, true
		}
		if candFP != "" && citationMetaFingerprint(existing) == candFP {
			return existing, true
		}
	}
	return citations.Reference{}, false
}

func normalizeCitationURL(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "www.")
	return strings.TrimRight(s, "/")
}

func citationMetaFingerprint(ref citations.Reference) string {
	title := strings.Join(strings.Fields(strings.ToLower(ref.Title)), " ")
	if title == "" {
		return ""
	}
	year := ref.Issued.YearString()
	author := ""
	if len(ref.Author) > 0 {
		a := ref.Author[0]
		switch {
		case a.Family != "":
			author = strings.ToLower(strings.TrimSpace(a.Family))
		case a.Literal != "":
			author = strings.ToLower(strings.TrimSpace(a.Literal))
		case a.Given != "":
			author = strings.ToLower(strings.TrimSpace(a.Given))
		}
	}
	if author == "" && year == "" {
		return ""
	}
	return author + "|" + year + "|" + title
}

func parseReferenceImport(format, raw string) (string, []citations.Reference, []string, error) {
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	if fmtLower == "" || fmtLower == "auto" {
		fmtLower = detectImportFormat(raw)
	}
	switch fmtLower {
	case "bibtex", "bib":
		refs := citations.ParseBibTeX(raw)
		if len(refs) == 0 {
			return "bibtex", nil, []string{"no valid BibTeX entries found"}, nil
		}
		return "bibtex", refs, nil, nil
	case "ris":
		refs := citations.ParseRIS(raw)
		if len(refs) == 0 {
			return "ris", nil, []string{"no valid RIS records found"}, nil
		}
		return "ris", refs, nil, nil
	case "csl-json", "csl", "json":
		refs, err := parseCSLJSON(raw)
		if err != nil {
			return "csl-json", nil, nil, invalid("invalid CSL-JSON: %s", err.Error())
		}
		if len(refs) == 0 {
			return "csl-json", nil, []string{"no references found in CSL-JSON payload"}, nil
		}
		return "csl-json", refs, nil, nil
	default:
		return "", nil, nil, invalid("unsupported import format %q (expected auto, bibtex, ris, or csl-json)", format)
	}
}

func detectImportFormat(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		return "csl-json"
	}
	for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
		if len(line) >= 6 && line[0] >= 'A' && line[0] <= 'Z' && line[1] >= 'A' && line[1] <= 'Z' && line[2:5] == "  -" {
			if line[:2] == "TY" {
				return "ris"
			}
		}
	}
	if strings.Contains(trimmed, "@") {
		return "bibtex"
	}
	return "bibtex"
}

func parseCSLJSON(raw string) ([]citations.Reference, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		var list []citations.Reference
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var wrapper struct {
		Items []citations.Reference `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &wrapper); err == nil && len(wrapper.Items) > 0 {
		return wrapper.Items, nil
	}
	var single citations.Reference
	if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
		return nil, err
	}
	if single.Title == "" && len(single.Author) == 0 && single.DOI == "" && single.URL == "" {
		return nil, errors.New("JSON object is not a CSL-JSON reference or library")
	}
	return []citations.Reference{single}, nil
}

func hasBibliographyBlock(body string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == ":::bibliography" || strings.HasPrefix(trimmed, ":::bibliography ") || strings.HasPrefix(trimmed, ":::bibliography{") {
			return true
		}
	}
	return false
}

func cloneLayoutMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	maps.Copy(out, src)
	return out
}
