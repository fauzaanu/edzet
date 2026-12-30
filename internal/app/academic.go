package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"edzet/internal/academic"
	"edzet/internal/browser/trail"
	"edzet/internal/citations"
	"edzet/internal/convert"
	"edzet/internal/model"
)

const (
	overlapScopeVaultDocs     = "vault_docs"
	overlapScopeBrowserTrails = "browser_trails"
	overlapScopeVaultPDFs     = "vault_pdfs"
	maxOverlapAssetFiles      = 40
	maxOverlapAssetTotalBytes = 16 << 20 // 16 MiB total scan budget
	maxAssetTextCacheEntries  = 128
)

// PhraseOverlapRequest configures local offline exact-phrase overlap detection.
type PhraseOverlapRequest struct {
	DocumentID   string   `json:"documentId"`
	Scopes       []string `json:"scopes,omitempty"`
	ShingleSize  int      `json:"shingleSize,omitempty"`
	MinWords     int      `json:"minWords,omitempty"`
	WinnowWindow int      `json:"winnowWindow,omitempty"`
}

type cachedAssetText struct {
	modTime int64
	size    int64
	text    string
}

var (
	assetTextCacheMu sync.Mutex
	assetTextCache   = map[string]cachedAssetText{}
)

// AuditDocumentCitations runs an offline citation & quote-fidelity integrity audit
// on docID using its meta.citations library, active citation style, and linked
// Browser Trails in the same project.
func (w *Workspace) AuditDocumentCitations(ctx context.Context, docID string) (academic.AuditReport, error) {
	doc, err := w.store.GetDocument(ctx, docID)
	if err != nil {
		return academic.AuditReport{}, err
	}
	if !hasLayout(doc.Kind) {
		return academic.AuditReport{}, invalid("presentations, spreadsheets, browser workspaces, designs, and canvases do not support citation audits")
	}
	dc, err := w.GetDocumentCitations(ctx, docID)
	if err != nil {
		return academic.AuditReport{}, err
	}

	blocks := extractAcademicBlocks(doc.Body)
	sourceExcerpts := w.collectTrailExcerptsForLibrary(ctx, doc.ProjectID, dc.Library)

	report := academic.AuditCitations(blocks, dc.Library, dc.Style, sourceExcerpts)
	if report.Findings == nil {
		report.Findings = []academic.Finding{}
	}
	return report, nil
}

// CheckDocumentPhraseOverlap runs offline FNV-1a k-shingle Winnowing overlap
// detection comparing docID against local vault documents, saved Browser Trails,
// and imported PDFs/text assets in .edzet-assets/ and legacy assets/.
func (w *Workspace) CheckDocumentPhraseOverlap(ctx context.Context, req PhraseOverlapRequest) (academic.OverlapReport, error) {
	if strings.TrimSpace(req.DocumentID) == "" {
		return academic.OverlapReport{}, invalid("documentId is required")
	}
	scopes, err := parseOverlapScopes(req.Scopes)
	if err != nil {
		return academic.OverlapReport{}, err
	}

	doc, err := w.store.GetDocument(ctx, req.DocumentID)
	if err != nil {
		return academic.OverlapReport{}, err
	}
	if !hasLayout(doc.Kind) {
		return academic.OverlapReport{}, invalid("presentations, spreadsheets, browser workspaces, designs, and canvases do not support phrase overlap checks")
	}

	dc, err := w.GetDocumentCitations(ctx, doc.ID)
	if err != nil {
		return academic.OverlapReport{}, err
	}

	// Build provenance lookup tables so matched sources report their linked citekey when available.
	citeByTrailDoc := map[string]string{}
	citeByURL := map[string]string{}
	citeByAsset := map[string]string{}
	for _, ref := range dc.Library.Items {
		if norm := normalizeCitationURL(ref.URL); norm != "" {
			citeByURL[norm] = ref.ID
		}
		if ref.Edzet != nil {
			if ref.Edzet.TrailDocID != "" {
				citeByTrailDoc[ref.Edzet.TrailDocID] = ref.ID
			}
			if ref.Edzet.AssetPath != "" {
				citeByAsset[filepath.ToSlash(strings.TrimPrefix(ref.Edzet.AssetPath, "/"))] = ref.ID
			}
		}
	}

	var sources []academic.SourceCorpus

	if scopes[overlapScopeVaultDocs] || scopes[overlapScopeBrowserTrails] {
		projectDocs, listErr := w.ListProjectDocuments(ctx, doc.ProjectID)
		if listErr != nil {
			return academic.OverlapReport{}, listErr
		}
		for _, other := range projectDocs {
			if other.ID == doc.ID {
				continue
			}
			if other.Kind == model.DocumentBrowser {
				if !scopes[overlapScopeBrowserTrails] {
					continue
				}
				parsed, pErr := trail.Parse(other.Body)
				if pErr != nil {
					continue
				}
				text := buildTrailCorpusText(parsed)
				if strings.TrimSpace(text) == "" {
					continue
				}
				activeURL := ""
				if active := parsed.ActiveNode(); active != nil {
					activeURL = active.URL
				}
				citeKey := citeByTrailDoc[other.ID]
				if citeKey == "" && activeURL != "" {
					citeKey = citeByURL[normalizeCitationURL(activeURL)]
				}
				if citeKey == "" {
					for _, node := range parsed.Nodes {
						if k := citeByURL[normalizeCitationURL(node.URL)]; k != "" {
							citeKey = k
							break
						}
					}
				}
				sources = append(sources, academic.SourceCorpus{
					ID:      other.ID,
					Kind:    academic.SourceBrowserTrail,
					Title:   other.Title,
					URL:     activeURL,
					CiteKey: citeKey,
					Text:    text,
				})
				continue
			}
			if scopes[overlapScopeVaultDocs] && hasLayout(other.Kind) {
				if strings.TrimSpace(other.Body) == "" {
					continue
				}
				sources = append(sources, academic.SourceCorpus{
					ID:    other.ID,
					Kind:  academic.SourceVaultDoc,
					Title: other.Title,
					Text:  other.Body,
				})
			}
		}
	}

	if scopes[overlapScopeVaultPDFs] {
		assetSources := w.collectVaultAssetSources(ctx, citeByAsset)
		sources = append(sources, assetSources...)
	}

	blocks := extractAcademicBlocks(doc.Body)
	report := academic.CheckPhraseOverlap(blocks, sources, academic.OverlapOptions{
		ShingleSize:  req.ShingleSize,
		MinWords:     req.MinWords,
		WinnowWindow: req.WinnowWindow,
	})
	if report.Matches == nil {
		report.Matches = []academic.OverlapMatch{}
	}
	if report.ScopeDisclaimer == "" {
		report.ScopeDisclaimer = academic.ScopeDisclaimer
	}
	return report, nil
}

// ExtractDocumentExactPhrases extracts high-specificity 7–10 word verbatim phrases
// from uncited prose in docID for transparent external verification via Edzet Browser.
func (w *Workspace) ExtractDocumentExactPhrases(ctx context.Context, docID string, maxQueries int) ([]academic.ExactPhraseQuery, error) {
	doc, err := w.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	if !hasLayout(doc.Kind) {
		return nil, invalid("presentations, spreadsheets, browser workspaces, designs, and canvases do not support phrase extraction")
	}
	if maxQueries < 0 || maxQueries > 50 {
		return nil, invalid("maxQueries must be between 1 and 50")
	}
	blocks := extractAcademicBlocks(doc.Body)
	queries := academic.ExtractExactPhrases(blocks, academic.PhraseOptions{MaxQueries: maxQueries})
	if queries == nil {
		return []academic.ExactPhraseQuery{}, nil
	}
	return queries, nil
}

func parseOverlapScopes(raw []string) (map[string]bool, error) {
	if len(raw) == 0 {
		return map[string]bool{
			overlapScopeVaultDocs:     true,
			overlapScopeBrowserTrails: true,
			overlapScopeVaultPDFs:     true,
		}, nil
	}
	out := make(map[string]bool, len(raw))
	for _, s := range raw {
		norm := strings.ToLower(strings.TrimSpace(s))
		switch norm {
		case overlapScopeVaultDocs, overlapScopeBrowserTrails, overlapScopeVaultPDFs:
			out[norm] = true
		default:
			return nil, invalid("unknown overlap scope %q (supported: vault_docs, browser_trails, vault_pdfs)", s)
		}
	}
	return out, nil
}

func (w *Workspace) collectTrailExcerptsForLibrary(ctx context.Context, projectID string, lib citations.Library) map[string]string {
	excerpts := map[string]string{}
	if len(lib.Items) == 0 {
		return excerpts
	}
	projectDocs, err := w.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return excerpts
	}

	trailsByDoc := map[string]trail.Document{}
	trailsByURL := map[string][]string{}

	for _, d := range projectDocs {
		if d.Kind != model.DocumentBrowser {
			continue
		}
		parsed, pErr := trail.Parse(d.Body)
		if pErr != nil {
			continue
		}
		trailsByDoc[d.ID] = parsed

		nodeURLByID := map[string]string{}
		for _, node := range parsed.Nodes {
			if norm := normalizeCitationURL(node.URL); norm != "" {
				nodeURLByID[node.ID] = norm
			}
		}
		for _, ann := range parsed.Annotations {
			quote := strings.TrimSpace(ann.Quote)
			if quote == "" {
				quote = strings.TrimSpace(ann.Exact)
			}
			if quote == "" {
				continue
			}
			if u := nodeURLByID[ann.NodeID]; u != "" {
				trailsByURL[u] = append(trailsByURL[u], quote)
			}
		}
	}

	for _, ref := range lib.Items {
		var parts []string
		if ref.Edzet != nil {
			if q := strings.TrimSpace(ref.Edzet.QuoteExcerpt); q != "" {
				parts = append(parts, q)
			}
			if ref.Edzet.TrailDocID != "" {
				if parsed, ok := trailsByDoc[ref.Edzet.TrailDocID]; ok {
					for _, ann := range parsed.Annotations {
						if ref.Edzet.TrailNodeID != "" && ann.NodeID != ref.Edzet.TrailNodeID {
							continue
						}
						if q := strings.TrimSpace(ann.Quote); q != "" {
							parts = append(parts, q)
						} else if ex := strings.TrimSpace(ann.Exact); ex != "" {
							parts = append(parts, ex)
						}
					}
				}
			}
		}
		if normURL := normalizeCitationURL(ref.URL); normURL != "" {
			parts = append(parts, trailsByURL[normURL]...)
		}
		if len(parts) > 0 {
			excerpts[ref.ID] = strings.Join(parts, "\n\n")
		}
	}
	return excerpts
}

func buildTrailCorpusText(doc trail.Document) string {
	var b strings.Builder
	for _, node := range doc.Nodes {
		if title := strings.TrimSpace(node.Title); title != "" {
			b.WriteString(title)
			b.WriteByte('\n')
		}
	}
	for _, ann := range doc.Annotations {
		if q := strings.TrimSpace(ann.Quote); q != "" {
			b.WriteString(q)
			b.WriteString("\n\n")
		} else if ex := strings.TrimSpace(ann.Exact); ex != "" {
			b.WriteString(ex)
			b.WriteString("\n\n")
		}
		if note := strings.TrimSpace(ann.Body); note != "" {
			b.WriteString(note)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}

func (w *Workspace) collectVaultAssetSources(ctx context.Context, citeByAsset map[string]string) []academic.SourceCorpus {
	assets, err := w.ListFolderAssets(ctx)
	if err != nil || len(assets) == 0 {
		return nil
	}

	var sources []academic.SourceCorpus
	var totalBytes int64
	scannedFiles := 0

	for _, asset := range assets {
		if ctx.Err() != nil {
			break
		}
		if scannedFiles >= maxOverlapAssetFiles || totalBytes >= maxOverlapAssetTotalBytes {
			break
		}
		ext := strings.ToLower(filepath.Ext(asset.Name))
		if !isOverlapScannableAssetExt(ext) {
			continue
		}
		if asset.SizeBytes <= 0 || totalBytes+asset.SizeBytes > maxOverlapAssetTotalBytes {
			continue
		}

		fullPath, rErr := w.ResolveVaultFile(asset.Path)
		if rErr != nil {
			continue
		}
		info, sErr := os.Stat(fullPath)
		if sErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() <= 0 || totalBytes+info.Size() > maxOverlapAssetTotalBytes {
			continue
		}

		scannedFiles++
		totalBytes += info.Size()

		text, ok := extractCachedAssetText(ctx, fullPath, ext, info.ModTime().UnixNano(), info.Size())
		if !ok || strings.TrimSpace(text) == "" {
			continue
		}

		relNorm := filepath.ToSlash(strings.TrimPrefix(asset.Path, "/"))
		sources = append(sources, academic.SourceCorpus{
			ID:      relNorm,
			Kind:    academic.SourceVaultPDF,
			Title:   asset.Name,
			CiteKey: citeByAsset[relNorm],
			Text:    text,
		})
	}
	return sources
}

func isOverlapScannableAssetExt(ext string) bool {
	switch ext {
	case ".pdf", ".txt", ".md", ".markdown", ".csv", ".tsv", ".html", ".htm":
		return true
	default:
		return false
	}
}

func extractCachedAssetText(ctx context.Context, fullPath, ext string, modTime, size int64) (string, bool) {
	assetTextCacheMu.Lock()
	if cached, ok := assetTextCache[fullPath]; ok && cached.modTime == modTime && cached.size == size {
		assetTextCacheMu.Unlock()
		return cached.text, true
	}
	assetTextCacheMu.Unlock()

	f, err := os.Open(fullPath)
	if err != nil {
		return "", false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxOverlapAssetTotalBytes+1))
	if err != nil || int64(len(data)) > maxOverlapAssetTotalBytes {
		return "", false
	}

	var text string
	switch ext {
	case ".txt", ".md", ".markdown", ".csv", ".tsv":
		if !utf8.Valid(data) {
			return "", false
		}
		text = string(data)
	case ".pdf", ".html", ".htm":
		converted, cErr := convert.Document(ctx, filepath.Base(fullPath), data, nil)
		if cErr != nil {
			return "", false
		}
		text = converted.Body
	default:
		return "", false
	}

	assetTextCacheMu.Lock()
	if len(assetTextCache) >= maxAssetTextCacheEntries {
		clear(assetTextCache)
	}
	assetTextCache[fullPath] = cachedAssetText{
		modTime: modTime,
		size:    size,
		text:    text,
	}
	assetTextCacheMu.Unlock()

	return text, true
}

// extractAcademicBlocks parses a Markdown document body into logical BlockInput
// entries with 1-based line numbers, fenced code/bibliography flags, blockquote
// flags, and extracted Pandoc citation items.
func extractAcademicBlocks(body string) []academic.BlockInput {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var blocks []academic.BlockInput
	blockSeq := 0
	nextRef := func() string {
		blockSeq++
		return "b" + strconv.Itoa(blockSeq)
	}

	var paraLines []string
	paraStart := 0
	paraQuote := false

	flushPara := func() {
		if len(paraLines) == 0 {
			return
		}
		text := strings.TrimSpace(strings.Join(paraLines, " "))
		if text != "" && !isStandaloneAttrLine(text) {
			var citeItems []citations.CiteItem
			var citeLines []int
			// Group offsets are byte offsets in the space-joined paragraph.
			line, offset := 0, 0
			for _, g := range citations.ParseCitations(text) {
				for line+1 < len(paraLines) && offset+len(paraLines[line]) < g.Start {
					offset += len(paraLines[line]) + 1
					line++
				}
				for _, item := range g.Items {
					citeItems = append(citeItems, item)
					citeLines = append(citeLines, paraStart+line)
				}
			}
			blocks = append(blocks, academic.BlockInput{
				Ref:           nextRef(),
				Line:          paraStart,
				Text:          text,
				Citations:     citeItems,
				CitationLines: citeLines,
				IsQuote:       paraQuote,
			})
		}
		paraLines = nil
		paraStart = 0
		paraQuote = false
	}

	inFence := false
	fenceChar := byte(0)
	fenceStart := 0
	var fenceLines []string

	inBib := false
	bibStart := 0
	var bibLines []string

	for i, rawLine := range lines {
		lineNum := i + 1
		trimmed := strings.TrimSpace(rawLine)

		if inFence {
			fenceLines = append(fenceLines, rawLine)
			if isFenceDelimiter(trimmed, fenceChar) {
				blocks = append(blocks, academic.BlockInput{
					Ref:    nextRef(),
					Line:   fenceStart,
					Text:   strings.Join(fenceLines, "\n"),
					IsCode: true,
				})
				inFence = false
				fenceLines = nil
			}
			continue
		}

		if inBib {
			bibLines = append(bibLines, rawLine)
			if trimmed == ":::" {
				blocks = append(blocks, academic.BlockInput{
					Ref:            nextRef(),
					Line:           bibStart,
					Text:           strings.Join(bibLines, "\n"),
					IsBibliography: true,
				})
				inBib = false
				bibLines = nil
			}
			continue
		}

		if trimmed == "" {
			flushPara()
			continue
		}

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			flushPara()
			inFence = true
			fenceChar = trimmed[0]
			fenceStart = lineNum
			fenceLines = []string{rawLine}
			continue
		}

		if trimmed == ":::bibliography" || strings.HasPrefix(trimmed, ":::bibliography ") || strings.HasPrefix(trimmed, ":::bibliography{") {
			flushPara()
			inBib = true
			bibStart = lineNum
			bibLines = []string{rawLine}
			continue
		}

		if strings.HasPrefix(trimmed, ":::") {
			flushPara()
			continue
		}

		if isStandaloneAttrLine(trimmed) {
			flushPara()
			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			flushPara()
			blocks = append(blocks, academic.BlockInput{
				Ref:       nextRef(),
				Line:      lineNum,
				Text:      trimmed,
				IsHeading: true,
			})
			continue
		}

		if strings.HasPrefix(trimmed, ">") {
			if len(paraLines) > 0 && !paraQuote {
				flushPara()
			}
			if len(paraLines) == 0 {
				paraStart = lineNum
				paraQuote = true
			}
			stripped := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			if stripped != "" {
				paraLines = append(paraLines, stripped)
			}
			continue
		}

		if len(paraLines) > 0 && paraQuote {
			flushPara()
		}
		if len(paraLines) == 0 {
			paraStart = lineNum
			paraQuote = false
		}
		paraLines = append(paraLines, trimmed)
	}

	flushPara()
	if inFence && len(fenceLines) > 0 {
		blocks = append(blocks, academic.BlockInput{
			Ref:    nextRef(),
			Line:   fenceStart,
			Text:   strings.Join(fenceLines, "\n"),
			IsCode: true,
		})
	}
	if inBib && len(bibLines) > 0 {
		blocks = append(blocks, academic.BlockInput{
			Ref:            nextRef(),
			Line:           bibStart,
			Text:           strings.Join(bibLines, "\n"),
			IsBibliography: true,
		})
	}

	return blocks
}

func isFenceDelimiter(trimmed string, ch byte) bool {
	if len(trimmed) < 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func isStandaloneAttrLine(trimmed string) bool {
	return len(trimmed) >= 2 && strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && !strings.Contains(trimmed, " ")
}
