package export

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"edzet/internal/docmodel"
	"edzet/internal/model"
)

// MaxMergedZIPBytes caps the total uncompressed (and buffered archive) size of
// an in-memory mail-merge ZIP archive (128 MiB).
const MaxMergedZIPBytes = 128 << 20

var maxMergedZIPBytes int64 = MaxMergedZIPBytes

var zipReservedWindowsNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// MergedRecordInput supplies one resolved mail-merge record for batch rendering.
type MergedRecordInput struct {
	Filename string
	Title    string
	Values   map[string]string
}

// RenderMergedCombined renders all records into a single combined output file
// in the chosen format (md, html, docx, pdf, or html_pdf).
//
//   - Markdown joins rendered records with "\n\n---\n\n".
//   - HTML, PDF, and HTML-PDF wrap each record in a section with break=next and
//     pageStart=1 so page numbering resets per record, rendering in one pass.
//   - DOCX separates records with OOXML section breaks (<w:sectPr> with
//     <w:pgNumType w:start="1"/>) and supports per-record merged headers,
//     footers, and watermarks.
func RenderMergedCombined(ctx context.Context, base Document, records []MergedRecordInput, format model.ExportFormat, headHTML string) ([]byte, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(records) == 0 {
		return nil, nil, &model.Error{Code: model.ErrValidation, Message: "no records to merge"}
	}
	if err := validateMailMergeFormat(format); err != nil {
		return nil, nil, err
	}

	switch format {
	case model.ExportMarkdown:
		return renderMergedCombinedMarkdown(ctx, base, records)
	case model.ExportHTML:
		return renderMergedCombinedHTML(ctx, base, records, headHTML, modeFlow)
	case model.ExportPDF:
		base.HTMLCSS = nil
		markup, warnings, err := renderMergedCombinedHTML(ctx, base, records, headHTML, richPDFMode)
		if err != nil {
			return nil, nil, err
		}
		data, err := renderPagedPDF(ctx, markup)
		return data, warnings, err
	case model.ExportHTMLPDF:
		markup, warnings, err := renderMergedCombinedHTML(ctx, base, records, headHTML, richPDFMode)
		if err != nil {
			return nil, nil, err
		}
		data, err := renderPagedPDF(ctx, markup)
		return data, warnings, err
	case model.ExportDOCX:
		return renderMergedCombinedDOCX(ctx, base, records)
	default:
		return nil, nil, &model.Error{Code: model.ErrValidation, Message: "unsupported mail merge export format"}
	}
}

// RenderMergedZIP renders each record individually in the chosen format and
// packs them into an in-memory ZIP archive using each record's sanitized
// Filename. Cancellation via ctx is checked before each record.
// Shared document parsing, style resolution, CSS/head sanitization, and media
// encoding are hoisted once per batch rather than repeated per record.
func RenderMergedZIP(ctx context.Context, base Document, records []MergedRecordInput, format model.ExportFormat, headHTML string, onProgress func(done, total int, filename string)) ([]byte, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(records) == 0 {
		return nil, nil, &model.Error{Code: model.ErrValidation, Message: "no records to merge"}
	}
	if err := validateMailMergeFormat(format); err != nil {
		return nil, nil, err
	}
	info, err := Format(format)
	if err != nil {
		return nil, nil, err
	}

	if format == model.ExportPDF {
		base.HTMLCSS = nil
	}

	// Hoist shared per-batch preparation once before the record loop.
	var (
		baseModel       *richModel
		mergeFields     []docmodel.MergeFieldInfo
		sharedHTMLMedia *embeddedMediaShared
		sharedDocxMedia *docxMediaShared
		preparedHTML    richHTMLOpts
		classicCSS      *string
		classicHead     *string
	)
	switch format {
	case model.ExportMarkdown:
		if base.Dialect == 2 {
			baseModel = base.model()
			if base.WarnUnresolvedMerge {
				mergeFields = docmodel.ExtractMergeFields(baseModel.doc)
			}
		}
	case model.ExportDOCX:
		baseModel = base.model()
		if base.Media != nil {
			sharedDocxMedia = newDocxMediaShared()
		}
	case model.ExportHTML, model.ExportPDF, model.ExportHTMLPDF:
		sanitizedHead := SanitizeHeadHTML(headHTML)
		if base.Media != nil {
			sharedHTMLMedia = newEmbeddedMediaShared()
		}
		if base.Rich() {
			baseModel = base.model()
			var design string
			if base.HTMLCSS != nil {
				design, err = SanitizeCSS(*base.HTMLCSS)
				if err != nil {
					return nil, nil, err
				}
			}
			pageIgnored := false
			if !baseModel.legacy {
				if stripped, found := stripPageRules(design); found {
					design = stripped
					pageIgnored = true
				}
			}
			preparedHTML = richHTMLOpts{
				preDesignCSS:         &design,
				preDesignPageIgnored: pageIgnored,
				preHeadHTML:          &sanitizedHead,
				preLayoutCSS:         docmodel.CSS(baseModel.res),
				sharedMedia:          sharedHTMLMedia,
			}
		} else {
			var css string
			if base.HTMLCSS != nil {
				css, err = SanitizeCSS(*base.HTMLCSS)
				if err != nil {
					return nil, nil, err
				}
			}
			classicCSS = &css
			classicHead = &sanitizedHead
		}
	}

	renderOne := func(rctx context.Context, rec MergedRecordInput) ([]byte, []string, error) {
		if err := rctx.Err(); err != nil {
			return nil, nil, err
		}
		recDoc := base
		recDoc.MergeValues = rec.Values
		if rec.Title != "" {
			recDoc.Title = rec.Title
		}
		switch format {
		case model.ExportMarkdown:
			if base.Dialect == 2 {
				data, w := richMarkdownFromModel(recDoc, baseModel, mergeFields)
				return data, WarningStrings(w), nil
			}
			return Markdown(recDoc), nil, nil
		case model.ExportDOCX:
			data, w, err := docxFromModelWithMedia(recDoc, baseModel, nil, sharedDocxMedia)
			return data, WarningStrings(w), err
		case model.ExportHTML:
			if base.Rich() {
				data, w, err := richHTMLFromModel(recDoc, baseModel, "", modeFlow, preparedHTML)
				return data, WarningStrings(w), err
			}
			data, err := htmlWithPrepared(recDoc, "", classicCSS, classicHead, sharedHTMLMedia)
			return data, nil, err
		case model.ExportPDF, model.ExportHTMLPDF:
			if base.Rich() {
				markup, w, err := richHTMLFromModel(recDoc, baseModel, "", richPDFMode, preparedHTML)
				if err != nil {
					return nil, nil, err
				}
				data, err := renderPagedPDF(rctx, markup)
				return data, WarningStrings(w), err
			}
			markup, err := htmlWithPrepared(recDoc, "", classicCSS, classicHead, sharedHTMLMedia)
			if err != nil {
				return nil, nil, err
			}
			data, err := renderPDF(rctx, markup)
			return data, nil, err
		default:
			return RenderWithWarnings(rctx, recDoc, format, headHTML)
		}
	}

	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	usedNames := make(map[string]int, len(records))
	seenWarnings := make(map[string]bool)
	var warnings []string
	var totalBytes int64

	writeEntry := func(i int, rec MergedRecordInput, data []byte, recWarnings []string) error {
		totalBytes += int64(len(data))
		if totalBytes > maxMergedZIPBytes || int64(buf.Len()) > maxMergedZIPBytes {
			return &model.Error{
				Code:    model.ErrValidation,
				Message: fmt.Sprintf("merged ZIP archive exceeds maximum size of %d MiB", MaxMergedZIPBytes>>20),
			}
		}
		for _, w := range recWarnings {
			if !seenWarnings[w] {
				seenWarnings[w] = true
				warnings = append(warnings, w)
			}
		}
		entryName := uniqueZIPEntryName(rec.Filename, i, info.Extension, usedNames)
		header := &zip.FileHeader{
			Name:     entryName,
			Method:   zip.Deflate,
			Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		w, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		if int64(buf.Len()) > maxMergedZIPBytes {
			return &model.Error{
				Code:    model.ErrValidation,
				Message: fmt.Sprintf("merged ZIP archive exceeds maximum size of %d MiB", MaxMergedZIPBytes>>20),
			}
		}
		if onProgress != nil {
			onProgress(i+1, len(records), entryName)
		}
		return nil
	}

	isPDF := format == model.ExportPDF || format == model.ExportHTMLPDF
	if isPDF && len(records) > 1 {
		// Bounded 2-worker pipeline: utilizes warm PDF workers concurrently
		// while preserving deterministic ZIP entry order, progress callbacks,
		// and immediate cancellation on error or size cap.
		const pdfWorkers = 2
		type pdfJobResult struct {
			data     []byte
			warnings []string
			err      error
		}
		batchCtx, cancelBatch := context.WithCancel(ctx)
		defer cancelBatch()

		slots := make([]chan pdfJobResult, len(records))
		for i := range slots {
			slots[i] = make(chan pdfJobResult, 1)
		}
		jobs := make(chan int, pdfWorkers)
		var wg sync.WaitGroup
		for range pdfWorkers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					data, recWarnings, err := renderOne(batchCtx, records[idx])
					slots[idx] <- pdfJobResult{data: data, warnings: recWarnings, err: err}
				}
			}()
		}
		go func() {
			defer close(jobs)
			for i := range records {
				select {
				case jobs <- i:
				case <-batchCtx.Done():
					return
				}
			}
		}()

		var writeErr error
		for i, rec := range records {
			if err := ctx.Err(); err != nil {
				writeErr = err
				break
			}
			var res pdfJobResult
			select {
			case res = <-slots[i]:
			case <-ctx.Done():
				writeErr = ctx.Err()
			}
			if writeErr != nil {
				break
			}
			if res.err != nil {
				writeErr = res.err
				break
			}
			if err := writeEntry(i, rec, res.data, res.warnings); err != nil {
				writeErr = err
				break
			}
		}
		cancelBatch()
		wg.Wait()
		if writeErr != nil {
			_ = archive.Close()
			return nil, nil, writeErr
		}
	} else {
		for i, rec := range records {
			if err := ctx.Err(); err != nil {
				_ = archive.Close()
				return nil, nil, err
			}
			data, recWarnings, err := renderOne(ctx, rec)
			if err != nil {
				_ = archive.Close()
				return nil, nil, err
			}
			if err := writeEntry(i, rec, data, recWarnings); err != nil {
				_ = archive.Close()
				return nil, nil, err
			}
		}
	}

	if err := archive.Close(); err != nil {
		return nil, nil, err
	}
	if int64(buf.Len()) > maxMergedZIPBytes {
		return nil, nil, &model.Error{
			Code:    model.ErrValidation,
			Message: fmt.Sprintf("merged ZIP archive exceeds maximum size of %d MiB", MaxMergedZIPBytes>>20),
		}
	}
	return buf.Bytes(), warnings, nil
}

func validateMailMergeFormat(format model.ExportFormat) error {
	switch format {
	case model.ExportMarkdown, model.ExportHTML, model.ExportDOCX, model.ExportPDF, model.ExportHTMLPDF:
		return nil
	default:
		return &model.Error{Code: model.ErrValidation, Message: "mail merge supports md, html, docx, pdf, and html_pdf formats"}
	}
}

func renderMergedCombinedMarkdown(ctx context.Context, base Document, records []MergedRecordInput) ([]byte, []string, error) {
	parts := make([]string, 0, len(records))
	seenWarnings := make(map[string]bool)
	var warnings []string

	var baseModel *richModel
	var fields []docmodel.MergeFieldInfo
	if base.Dialect == 2 {
		baseModel = base.model()
		if base.WarnUnresolvedMerge {
			fields = docmodel.ExtractMergeFields(baseModel.doc)
		}
	}

	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recDoc := base
		recDoc.MergeValues = rec.Values
		if rec.Title != "" {
			recDoc.Title = rec.Title
		}
		var data []byte
		var recWarnings []string
		var err error
		if recDoc.Dialect == 2 {
			var docWarnings []docmodel.Warning
			data, docWarnings = richMarkdownFromModel(recDoc, baseModel, fields)
			recWarnings = WarningStrings(docWarnings)
		} else {
			data, recWarnings, err = RenderWithWarnings(ctx, recDoc, model.ExportMarkdown, "")
			if err != nil {
				return nil, nil, err
			}
		}
		for _, w := range recWarnings {
			if !seenWarnings[w] {
				seenWarnings[w] = true
				warnings = append(warnings, w)
			}
		}
		parts = append(parts, strings.TrimRight(string(data), "\n"))
	}

	return []byte(strings.Join(parts, "\n\n---\n\n") + "\n"), warnings, nil
}

type mergeBandPresence struct {
	header    bool
	footer    bool
	watermark bool
}

func detectBandMergeFields(fields []docmodel.MergeFieldInfo) mergeBandPresence {
	var p mergeBandPresence
	for _, f := range fields {
		for _, loc := range f.Locations {
			switch {
			case strings.HasPrefix(loc, "header:"):
				p.header = true
			case strings.HasPrefix(loc, "footer:"):
				p.footer = true
			case loc == "watermark":
				p.watermark = true
			}
		}
	}
	return p
}

func detectBandTitleFields(doc *docmodel.Document) (header, footer bool) {
	if doc == nil {
		return false, false
	}
	var hasInlines func([]*docmodel.Inline) bool
	hasInlines = func(nodes []*docmodel.Inline) bool {
		for _, n := range nodes {
			if n.Kind == docmodel.InlineField && n.Field == "title" {
				return true
			}
			if len(n.Children) > 0 && hasInlines(n.Children) {
				return true
			}
		}
		return false
	}
	var hasBlocks func([]*docmodel.Block) bool
	hasBlocks = func(blocks []*docmodel.Block) bool {
		for _, b := range blocks {
			if hasInlines(b.Inlines) {
				return true
			}
			if b.Table != nil && hasInlines(b.Table.Caption) {
				return true
			}
			if b.Image != nil && hasInlines(b.Image.Caption) {
				return true
			}
			if len(b.Children) > 0 && hasBlocks(b.Children) {
				return true
			}
		}
		return false
	}
	hasBandTitle := func(bands map[string]*docmodel.Band) bool {
		for _, band := range bands {
			if band == nil || band.None {
				continue
			}
			for _, slot := range []*docmodel.Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				if hasInlines(slot.Inlines) || hasBlocks(slot.Children) {
					return true
				}
			}
		}
		return false
	}
	return hasBandTitle(doc.Layout.Headers), hasBandTitle(doc.Layout.Footers)
}

func detectBandInternalRefs(doc *docmodel.Document) (header, footer bool) {
	if doc == nil {
		return false, false
	}
	var hasInlines func([]*docmodel.Inline) bool
	hasInlines = func(nodes []*docmodel.Inline) bool {
		for _, n := range nodes {
			switch n.Kind {
			case docmodel.InlineFootnoteRef:
				if n.Arg != "" {
					return true
				}
			case docmodel.InlineField:
				if n.Field == "pageref" && n.Arg != "" {
					if _, ok := doc.Anchors[n.Arg]; ok {
						return true
					}
				}
			case docmodel.InlineLink:
				if strings.HasPrefix(n.Href, "#") {
					if _, ok := doc.Anchors[n.Href[1:]]; ok {
						return true
					}
				}
			case docmodel.InlineSpan:
				if id, _ := n.Attrs["id"].(string); id != "" {
					return true
				}
				if c, _ := n.Attrs["comment"].(string); c != "" {
					return true
				}
			}
			if len(n.Children) > 0 && hasInlines(n.Children) {
				return true
			}
		}
		return false
	}
	var hasBlocks func([]*docmodel.Block) bool
	hasBlocks = func(blocks []*docmodel.Block) bool {
		for _, b := range blocks {
			if b.ID != "" || hasInlines(b.Inlines) {
				return true
			}
			if b.Table != nil && hasInlines(b.Table.Caption) {
				return true
			}
			if b.Image != nil && hasInlines(b.Image.Caption) {
				return true
			}
			if len(b.Children) > 0 && hasBlocks(b.Children) {
				return true
			}
		}
		return false
	}
	hasBandRef := func(bands map[string]*docmodel.Band) bool {
		for _, band := range bands {
			if band == nil || band.None {
				continue
			}
			for _, slot := range []*docmodel.Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				if hasInlines(slot.Inlines) || hasBlocks(slot.Children) {
					return true
				}
			}
		}
		return false
	}
	return hasBandRef(doc.Layout.Headers), hasBandRef(doc.Layout.Footers)
}

func recordResolvedTitle(base Document, rec MergedRecordInput) string {
	if rec.Title != "" {
		return rec.Title
	}
	if strings.Contains(base.Title, "{{") {
		resolved, _ := docmodel.ResolveMergeText(base.Title, rec.Values)
		return resolved
	}
	return base.Title
}

func combinedDocumentTitle(base Document, resolvedTitles []string) string {
	if len(resolvedTitles) == 0 {
		return base.Title
	}
	allSame := true
	for _, t := range resolvedTitles[1:] {
		if t != resolvedTitles[0] {
			allSame = false
			break
		}
	}
	if allSame && resolvedTitles[0] != "" {
		return resolvedTitles[0]
	}
	if strings.Contains(base.Title, "{{") {
		if resolvedTitles[0] != "" {
			return resolvedTitles[0]
		}
		stripped, _ := docmodel.ResolveMergeText(base.Title, map[string]string{})
		return strings.TrimSpace(stripped)
	}
	return base.Title
}

// rewriteTitleFields replaces {title} inline fields across blocks, footnotes,
// and header/footer bands with literal text for one merged record.
func rewriteTitleFields(doc *docmodel.Document, title string) {
	if doc == nil {
		return
	}
	var walkInlines func([]*docmodel.Inline)
	walkInlines = func(nodes []*docmodel.Inline) {
		for _, n := range nodes {
			if n.Kind == docmodel.InlineField && n.Field == "title" {
				n.Kind = docmodel.InlineText
				n.Field = ""
				n.Arg = ""
				n.Text = title
				n.Attrs = nil
				continue
			}
			if len(n.Children) > 0 {
				walkInlines(n.Children)
			}
		}
	}
	var walkBlocks func([]*docmodel.Block)
	walkBlocks = func(blocks []*docmodel.Block) {
		for _, b := range blocks {
			if len(b.Inlines) > 0 {
				walkInlines(b.Inlines)
			}
			if b.Table != nil && len(b.Table.Caption) > 0 {
				walkInlines(b.Table.Caption)
			}
			if b.Image != nil && len(b.Image.Caption) > 0 {
				walkInlines(b.Image.Caption)
			}
			if len(b.Children) > 0 {
				walkBlocks(b.Children)
			}
		}
	}
	walkBlocks(doc.Blocks)
	for _, note := range doc.Footnotes {
		if note != nil {
			walkBlocks(note.Blocks)
		}
	}
	for _, bands := range []map[string]*docmodel.Band{doc.Layout.Headers, doc.Layout.Footers} {
		for _, band := range bands {
			if band == nil || band.None {
				continue
			}
			for _, slot := range []*docmodel.Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				if len(slot.Inlines) > 0 {
					walkInlines(slot.Inlines)
				}
				if len(slot.Children) > 0 {
					walkBlocks(slot.Children)
				}
			}
		}
	}
}

func cloneBlockAttrs(p docmodel.Props) docmodel.Props {
	out := make(docmodel.Props, len(p)+3)
	for k, v := range p {
		out[k] = v
	}
	return out
}

func registerRecordBands(combined, merged *docmodel.Document, recBandName string, needHeader, needFooter, needWatermark bool, sectionWatermarks map[string]string) {
	if needHeader {
		if b := merged.Layout.Headers["default"]; b != nil {
			combined.Layout.Headers[recBandName] = b
		} else {
			combined.Layout.Headers[recBandName] = &docmodel.Band{None: true}
		}
		for k, b := range merged.Layout.Headers {
			if k == "default" || b == nil {
				continue
			}
			combined.Layout.Headers[recBandName+"_"+k] = b
		}
		if needWatermark && merged.Layout.Watermark != nil && sectionWatermarks != nil {
			wmText := merged.Layout.Watermark.Text
			sectionWatermarks[recBandName] = wmText
			for k := range merged.Layout.Headers {
				if k != "default" {
					sectionWatermarks[recBandName+"_"+k] = wmText
				}
			}
		}
	}
	if needFooter {
		if b := merged.Layout.Footers["default"]; b != nil {
			combined.Layout.Footers[recBandName] = b
		} else {
			combined.Layout.Footers[recBandName] = &docmodel.Band{None: true}
		}
		for k, b := range merged.Layout.Footers {
			if k == "default" || b == nil {
				continue
			}
			combined.Layout.Footers[recBandName+"_"+k] = b
		}
	}
}

func rewriteInnerSections(blocks []*docmodel.Block, recBandName string, merged, combined *docmodel.Document, needHeader, needFooter, needWatermark bool, sectionWatermarks map[string]string, htmlWatermark *string) {
	for _, b := range blocks {
		if b.Kind == docmodel.KindSection {
			attrs := cloneBlockAttrs(b.Attrs)
			if needHeader {
				if h, ok := attrs["header"].(string); ok && h != "" {
					switch {
					case h == "none":
						if needWatermark && merged.Layout.Watermark != nil && sectionWatermarks != nil {
							noneKey := recBandName + "_none"
							combined.Layout.Headers[noneKey] = &docmodel.Band{None: true}
							sectionWatermarks[noneKey] = merged.Layout.Watermark.Text
							attrs["header"] = noneKey
						}
					case h == "default":
						attrs["header"] = recBandName
					case merged.Layout.Headers[h] != nil:
						attrs["header"] = recBandName + "_" + h
					}
				} else {
					attrs["header"] = recBandName
				}
			}
			if needFooter {
				if f, ok := attrs["footer"].(string); ok && f != "" {
					switch {
					case f == "none":
						// Keep explicit "none".
					case f == "default":
						attrs["footer"] = recBandName
					case merged.Layout.Footers[f] != nil:
						attrs["footer"] = recBandName + "_" + f
					}
				} else {
					attrs["footer"] = recBandName
				}
			}
			if htmlWatermark != nil {
				attrs["watermark"] = *htmlWatermark
			}
			b.Attrs = attrs
		}
		if len(b.Children) > 0 {
			rewriteInnerSections(b.Children, recBandName, merged, combined, needHeader, needFooter, needWatermark, sectionWatermarks, htmlWatermark)
		}
	}
}

func (d Document) resolveBase() docmodel.ResolveBase {
	return docmodel.ResolveBase{
		DhivehiFont: strings.TrimSpace(d.Typography.Dhivehi),
		EnglishFont: strings.TrimSpace(d.Typography.English),
		LineHeight:  d.Typography.LineHeight,
		Fonts:       d.Fonts,
	}
}

func renderMergedCombinedHTML(ctx context.Context, base Document, records []MergedRecordInput, headHTML string, mode htmlMode) ([]byte, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// Ensure dialect-2 merge parsing even for classic documents without layout.
	if base.Dialect != 2 {
		base.Dialect = 2
	}
	m := base.model()
	fields := docmodel.ExtractMergeFields(m.doc)
	bandPresence := detectBandMergeFields(fields)
	titleHeader, titleFooter := detectBandTitleFields(m.doc)
	refHeader, refFooter := detectBandInternalRefs(m.doc)

	resolvedTitles := make([]string, len(records))
	titlesVary := strings.Contains(base.Title, "{{")
	for i, rec := range records {
		resolvedTitles[i] = recordResolvedTitle(base, rec)
		if resolvedTitles[i] != base.Title {
			titlesVary = true
		}
	}
	namespaceIDs := len(records) > 1
	needHeader := bandPresence.header || (titleHeader && titlesVary) || (namespaceIDs && refHeader)
	needFooter := bandPresence.footer || (titleFooter && titlesVary) || (namespaceIDs && refFooter)
	hasWatermarkMerge := m.doc.Layout.Watermark != nil && (bandPresence.watermark || strings.Contains(m.doc.Layout.Watermark.Text, "{{"))

	combinedDoc := *m.doc
	combinedDoc.Blocks = make([]*docmodel.Block, 0, len(records))
	combinedDoc.Footnotes = make(map[string]*docmodel.Footnote)
	combinedDoc.Anchors = make(map[string]docmodel.Anchor)
	if len(m.doc.Layout.Comments) > 0 {
		combinedDoc.Layout.Comments = make(map[string]*docmodel.Note, len(m.doc.Layout.Comments)*len(records))
	}

	if mode != modeFlow {
		if needHeader {
			combinedDoc.Layout.Headers = make(map[string]*docmodel.Band)
		}
		if needFooter {
			combinedDoc.Layout.Footers = make(map[string]*docmodel.Band)
		}
	}

	warnings := append([]docmodel.Warning(nil), m.warnings...)
	perRecordDocs := make([]*docmodel.Document, 0, len(records))
	resolvedWMs := make([]string, len(records))

	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if base.WarnUnresolvedMerge {
			warnings = append(warnings, collectUnresolvedWarnings(fields, rec.Values)...)
		}
		merged := docmodel.ApplyMergeValues(m.doc, rec.Values)
		rewriteTitleFields(merged, resolvedTitles[i])
		if namespaceIDs {
			namespaceDocumentIDs(merged, fmt.Sprintf("r%d_", i))
		}
		perRecordDocs = append(perRecordDocs, merged)
		if hasWatermarkMerge && merged.Layout.Watermark != nil {
			resolvedWMs[i] = merged.Layout.Watermark.Text
		}

		for id, note := range merged.Footnotes {
			combinedDoc.Footnotes[id] = note
		}
		for id, anchor := range merged.Anchors {
			combinedDoc.Anchors[id] = anchor
		}
		for id, comment := range merged.Layout.Comments {
			combinedDoc.Layout.Comments[id] = comment
		}
	}

	// Resolve combined watermark cleanly without emitting raw literal {{...}}.
	perRecordHTMLWM := false
	if hasWatermarkMerge {
		uniform := true
		for _, text := range resolvedWMs[1:] {
			if text != resolvedWMs[0] {
				uniform = false
				break
			}
		}
		wc := *m.doc.Layout.Watermark
		if uniform {
			wc.Text = resolvedWMs[0]
		} else {
			wc.Text = ""
			perRecordHTMLWM = true
		}
		combinedDoc.Layout.Watermark = &wc
	}

	for i, merged := range perRecordDocs {
		attrs := docmodel.Props{"break": "next", "pageStart": 1}
		recBandName := fmt.Sprintf("rec_%d", i)
		if mode != modeFlow {
			if needHeader {
				attrs["header"] = recBandName
			}
			if needFooter {
				attrs["footer"] = recBandName
			}
			registerRecordBands(&combinedDoc, merged, recBandName, needHeader, needFooter, false, nil)
		}
		var wmPtr *string
		if perRecordHTMLWM {
			wmText := resolvedWMs[i]
			attrs["watermark"] = wmText
			wmPtr = &wmText
		}
		if mode != modeFlow && (needHeader || needFooter || perRecordHTMLWM) {
			rewriteInnerSections(merged.Blocks, recBandName, merged, &combinedDoc, needHeader, needFooter, false, nil, wmPtr)
		}

		sec := &docmodel.Block{
			Kind:     docmodel.KindSection,
			Dir:      merged.Direction,
			Attrs:    attrs,
			Children: merged.Blocks,
		}
		combinedDoc.Blocks = append(combinedDoc.Blocks, sec)
	}

	var res *docmodel.Resolved
	if mode == modeFlow && (needHeader || needFooter) {
		// ApplyMergeValues preserves every block Ref and layout style, so
		// m.res already holds the resolved Normal, Styles, and per-block Props
		// for both the combined shell and every record.
		copied := *m.res
		copied.Doc = &combinedDoc
		res = &copied
	} else {
		res = docmodel.Resolve(&combinedDoc, base.resolveBase())
		warnings = append(warnings, res.Warnings...)
	}
	combinedModel := &richModel{
		doc:      &combinedDoc,
		res:      res,
		warnings: warnings,
		legacy:   m.legacy,
	}

	var bodyOverride string
	var omitBands map[string]bool
	// In continuous flow HTML (where paginate.js does not run), render per-record
	// merged headers/footers inline inside each record section. In paged modes
	// (PDF / HTML-PDF), per-record named bands in <template id="ez-pages"> let
	// paginate.js repeat headers/footers across multi-page records and fill
	// {page}/{pages}/{sectionpages} cleanly.
	if mode == modeFlow && (needHeader || needFooter) {
		omitBands = map[string]bool{
			"header": needHeader,
			"footer": needFooter,
		}
		var b strings.Builder
		dir := combinedDoc.Direction
		dirAttr := ""
		if dir == "rtl" || dir == "ltr" {
			dirAttr = ` dir="` + dir + `"`
		}
		b.WriteString(`<div class="ez-doc"` + dirAttr + ">\n")
		if !needHeader {
			staticHeader, hw := renderInlineRecordBand(res, docmodel.HTMLOptions{Title: combinedDocumentTitle(base, resolvedTitles), Date: base.Date}, "header", mode)
			warnings = append(warnings, hw...)
			b.WriteString(staticHeader)
		}
		for i := range records {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			recDoc := perRecordDocs[i]
			recResCopy := *m.res
			recResCopy.Doc = recDoc
			recRes := &recResCopy
			opts := docmodel.HTMLOptions{
				Title:     resolvedTitles[i],
				Date:      base.Date,
				Bands:     false,
				Citations: base.Citations,
			}
			secDirAttr := ""
			if recDoc.Direction == "rtl" || recDoc.Direction == "ltr" {
				secDirAttr = ` dir="` + recDoc.Direction + `"`
			}
			b.WriteString(`<section class="ez-section" data-ez-break="next" data-ez-pagestart="1"` + secDirAttr + ">\n")
			if needHeader {
				headerHTML, hw := renderInlineRecordBand(recRes, opts, "header", mode)
				warnings = append(warnings, hw...)
				b.WriteString(headerHTML)
			}
			frag, fw := docmodel.HTML(recRes, opts)
			warnings = append(warnings, fw...)
			b.WriteString(stripDocWrapper(frag))
			if needFooter {
				footerHTML, fw2 := renderInlineRecordBand(recRes, opts, "footer", mode)
				warnings = append(warnings, fw2...)
				b.WriteString(footerHTML)
			}
			b.WriteString("</section>\n")
		}
		if !needFooter {
			staticFooter, fw := renderInlineRecordBand(res, docmodel.HTMLOptions{Title: combinedDocumentTitle(base, resolvedTitles), Date: base.Date}, "footer", mode)
			warnings = append(warnings, fw...)
			b.WriteString(staticFooter)
		}
		b.WriteString("</div>\n")
		bodyOverride = b.String()
		combinedModel.warnings = warnings
	}

	// Avoid re-running merge substitution on already-merged AST.
	renderDoc := base
	renderDoc.Title = combinedDocumentTitle(base, resolvedTitles)
	renderDoc.MergeValues = nil
	renderDoc.WarnUnresolvedMerge = false
	markup, allWarnings, err := richHTMLFromModel(renderDoc, combinedModel, headHTML, mode, richHTMLOpts{
		bodyOverride:    bodyOverride,
		omitBands:       omitBands,
		chargeMediaOnce: true,
	})
	if err != nil {
		return nil, nil, err
	}
	return markup, WarningStrings(allWarnings), nil
}

// renderInlineRecordBand renders a record's default header or footer band for
// flow HTML output.
func renderInlineRecordBand(res *docmodel.Resolved, opts docmodel.HTMLOptions, kind string, mode htmlMode) (string, []docmodel.Warning) {
	bands := res.Doc.Layout.Headers
	if kind == "footer" {
		bands = res.Doc.Layout.Footers
	}
	band := bands["default"]
	if band == nil || band.None {
		return "", nil
	}
	doc := *res.Doc
	doc.Blocks = nil
	doc.Layout.Headers, doc.Layout.Footers = nil, nil
	one := map[string]*docmodel.Band{"default": band}
	if kind == "header" {
		doc.Layout.Headers = one
	} else {
		doc.Layout.Footers = one
	}
	r := *res
	r.Doc = &doc
	o := opts
	o.Bands = true
	markup, w := docmodel.HTML(&r, o)
	start := strings.Index(markup, "<"+kind)
	end := strings.LastIndex(markup, "</"+kind+">")
	if start < 0 || end < start {
		return "", w
	}
	bandMarkup := markup[start : end+len(kind)+3]
	if mode != modeFlow {
		bandMarkup = strings.Replace(bandMarkup, "<"+kind+` class="ez-`+kind+`"`, `<div class="ez-merge-band-`+kind+`"`, 1)
		bandMarkup = strings.TrimSuffix(bandMarkup, "</"+kind+">") + "</div>"
	}
	return bandMarkup + "\n", w
}

func stripDocWrapper(markup string) string {
	s := strings.TrimSpace(markup)
	if strings.HasPrefix(s, "<div ") {
		if idx := strings.Index(s, ">"); idx >= 0 {
			s = s[idx+1:]
		}
	}
	if strings.HasSuffix(s, "</div>") {
		s = s[:len(s)-len("</div>")]
	}
	return strings.TrimSpace(s) + "\n"
}

func renderMergedCombinedDOCX(ctx context.Context, base Document, records []MergedRecordInput) ([]byte, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if base.Dialect != 2 {
		base.Dialect = 2
	}
	m := base.model()
	fields := docmodel.ExtractMergeFields(m.doc)
	bandPresence := detectBandMergeFields(fields)
	titleHeader, titleFooter := detectBandTitleFields(m.doc)
	refHeader, refFooter := detectBandInternalRefs(m.doc)

	resolvedTitles := make([]string, len(records))
	titlesVary := strings.Contains(base.Title, "{{")
	for i, rec := range records {
		resolvedTitles[i] = recordResolvedTitle(base, rec)
		if resolvedTitles[i] != base.Title {
			titlesVary = true
		}
	}
	namespaceIDs := len(records) > 1
	needWatermark := m.doc.Layout.Watermark != nil && (bandPresence.watermark || strings.Contains(m.doc.Layout.Watermark.Text, "{{"))
	needHeader := bandPresence.header || needWatermark || (titleHeader && titlesVary) || (namespaceIDs && refHeader)
	needFooter := bandPresence.footer || (titleFooter && titlesVary) || (namespaceIDs && refFooter)

	combinedDoc := *m.doc
	combinedDoc.Blocks = make([]*docmodel.Block, 0, len(records))
	combinedDoc.Footnotes = make(map[string]*docmodel.Footnote)
	combinedDoc.Anchors = make(map[string]docmodel.Anchor)
	if len(m.doc.Layout.Comments) > 0 {
		combinedDoc.Layout.Comments = make(map[string]*docmodel.Note, len(m.doc.Layout.Comments)*len(records))
	}

	if needHeader {
		combinedDoc.Layout.Headers = make(map[string]*docmodel.Band)
	}
	if needFooter {
		combinedDoc.Layout.Footers = make(map[string]*docmodel.Band)
	}

	var sectionWatermarks map[string]string
	if needWatermark {
		sectionWatermarks = make(map[string]string, len(records))
	}

	warnings := append([]docmodel.Warning(nil), m.warnings...)
	firstWatermarkSet := false

	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if base.WarnUnresolvedMerge {
			warnings = append(warnings, collectUnresolvedWarnings(fields, rec.Values)...)
		}
		merged := docmodel.ApplyMergeValues(m.doc, rec.Values)
		rewriteTitleFields(merged, resolvedTitles[i])
		if namespaceIDs {
			namespaceDocumentIDs(merged, fmt.Sprintf("r%d_", i))
		}
		for id, note := range merged.Footnotes {
			combinedDoc.Footnotes[id] = note
		}
		for id, anchor := range merged.Anchors {
			combinedDoc.Anchors[id] = anchor
		}
		for id, comment := range merged.Layout.Comments {
			combinedDoc.Layout.Comments[id] = comment
		}

		if needWatermark && !firstWatermarkSet && merged.Layout.Watermark != nil {
			wc := *merged.Layout.Watermark
			combinedDoc.Layout.Watermark = &wc
			firstWatermarkSet = true
		}

		attrs := docmodel.Props{"break": "next", "pageStart": 1}
		recBandName := fmt.Sprintf("rec_%d", i)
		if needHeader {
			attrs["header"] = recBandName
		}
		if needFooter {
			attrs["footer"] = recBandName
		}
		registerRecordBands(&combinedDoc, merged, recBandName, needHeader, needFooter, needWatermark, sectionWatermarks)
		if needHeader || needFooter {
			rewriteInnerSections(merged.Blocks, recBandName, merged, &combinedDoc, needHeader, needFooter, needWatermark, sectionWatermarks, nil)
		}

		sec := &docmodel.Block{
			Kind:     docmodel.KindSection,
			Dir:      merged.Direction,
			Attrs:    attrs,
			Children: merged.Blocks,
		}
		combinedDoc.Blocks = append(combinedDoc.Blocks, sec)
	}

	res := docmodel.Resolve(&combinedDoc, base.resolveBase())
	warnings = append(warnings, res.Warnings...)
	combinedModel := &richModel{
		doc:      &combinedDoc,
		res:      res,
		warnings: warnings,
		legacy:   m.legacy,
	}

	renderDoc := base
	renderDoc.Title = combinedDocumentTitle(base, resolvedTitles)
	renderDoc.MergeValues = nil
	renderDoc.WarnUnresolvedMerge = false
	data, allWarnings, err := docxFromModel(renderDoc, combinedModel, sectionWatermarks)
	if err != nil {
		return nil, nil, err
	}
	return data, WarningStrings(allWarnings), nil
}

func collectUnresolvedWarnings(fields []docmodel.MergeFieldInfo, values map[string]string) []docmodel.Warning {
	var out []docmodel.Warning
	for _, f := range fields {
		if values == nil || (values[f.Name] == "" && f.Default == "") {
			out = append(out, docmodel.Warning{
				Code:    docmodel.WarnUnresolvedMerge,
				Message: "unresolved merge field " + f.Name,
			})
		}
	}
	return out
}

// namespaceDocumentIDs prefixes anchor IDs, footnote IDs, comment IDs, and
// internal anchor links/pagerefs in doc (including headers and footers) so
// multiple merged records never collide in one combined output.
func namespaceDocumentIDs(doc *docmodel.Document, prefix string) {
	if doc == nil || prefix == "" {
		return
	}
	anchorSet := make(map[string]bool, len(doc.Anchors))
	if len(doc.Anchors) > 0 {
		renamed := make(map[string]docmodel.Anchor, len(doc.Anchors))
		for id, a := range doc.Anchors {
			anchorSet[id] = true
			renamed[prefix+id] = a
		}
		doc.Anchors = renamed
	}

	if len(doc.Layout.Comments) > 0 {
		renamed := make(map[string]*docmodel.Note, len(doc.Layout.Comments))
		for id, c := range doc.Layout.Comments {
			if c == nil {
				continue
			}
			cc := *c
			renamed[prefix+id] = &cc
		}
		doc.Layout.Comments = renamed
	}

	var rewriteInlines func(nodes []*docmodel.Inline)
	rewriteInlines = func(nodes []*docmodel.Inline) {
		for _, n := range nodes {
			switch n.Kind {
			case docmodel.InlineFootnoteRef:
				if n.Arg != "" {
					n.Arg = prefix + n.Arg
				}
			case docmodel.InlineField:
				if n.Field == "pageref" && n.Arg != "" && anchorSet[n.Arg] {
					n.Arg = prefix + n.Arg
				}
			case docmodel.InlineLink:
				if strings.HasPrefix(n.Href, "#") && anchorSet[n.Href[1:]] {
					n.Href = "#" + prefix + n.Href[1:]
				}
			case docmodel.InlineSpan:
				id, hasID := n.Attrs["id"].(string)
				comment, hasComment := n.Attrs["comment"].(string)
				if (hasID && id != "") || (hasComment && comment != "") {
					copied := make(docmodel.Props, len(n.Attrs))
					for k, v := range n.Attrs {
						copied[k] = v
					}
					if hasID && id != "" {
						copied["id"] = prefix + id
					}
					if hasComment && comment != "" {
						copied["comment"] = prefix + comment
					}
					n.Attrs = copied
				}
			}
			if len(n.Children) > 0 {
				rewriteInlines(n.Children)
			}
		}
	}

	var rewriteBlocks func(blocks []*docmodel.Block)
	rewriteBlocks = func(blocks []*docmodel.Block) {
		for _, b := range blocks {
			if b.ID != "" {
				b.ID = prefix + b.ID
			}
			if len(b.Inlines) > 0 {
				rewriteInlines(b.Inlines)
			}
			if b.Table != nil && len(b.Table.Caption) > 0 {
				rewriteInlines(b.Table.Caption)
			}
			if b.Image != nil && len(b.Image.Caption) > 0 {
				rewriteInlines(b.Image.Caption)
			}
			if len(b.Children) > 0 {
				rewriteBlocks(b.Children)
			}
		}
	}

	rewriteBlocks(doc.Blocks)

	if len(doc.Footnotes) > 0 {
		renamed := make(map[string]*docmodel.Footnote, len(doc.Footnotes))
		for id, note := range doc.Footnotes {
			if note == nil {
				continue
			}
			nc := *note
			nc.ID = prefix + id
			rewriteBlocks(nc.Blocks)
			renamed[prefix+id] = &nc
		}
		doc.Footnotes = renamed
	}

	for _, bands := range []map[string]*docmodel.Band{doc.Layout.Headers, doc.Layout.Footers} {
		for _, band := range bands {
			if band == nil || band.None {
				continue
			}
			for _, slot := range []*docmodel.Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				if len(slot.Inlines) > 0 {
					rewriteInlines(slot.Inlines)
				}
				if len(slot.Children) > 0 {
					rewriteBlocks(slot.Children)
				}
			}
		}
	}
}

func uniqueZIPEntryName(raw string, index int, ext string, used map[string]int) string {
	clean := path.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	var b strings.Builder
	b.Grow(len(clean))
	for _, r := range clean {
		switch {
		case unicode.Is(unicode.Cf, r):
			continue
		case r == 0 || unicode.IsControl(r):
			b.WriteByte('_')
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean = b.String()
	for strings.Contains(clean, "..") {
		clean = strings.ReplaceAll(clean, "..", "_")
	}
	clean = strings.Trim(clean, ". /_")

	hasMeaningful := false
	for _, r := range clean {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || unicode.IsSymbol(r) {
			hasMeaningful = true
			break
		}
	}
	if !hasMeaningful || clean == "" || clean == "." || clean == ".." {
		clean = fmt.Sprintf("record-%03d%s", index+1, ext)
	} else {
		stem, _, _ := strings.Cut(clean, ".")
		if zipReservedWindowsNames[strings.ToUpper(strings.TrimRight(stem, " ."))] {
			clean = "_" + clean
		}
	}
	if ext != "" && !strings.EqualFold(filepath.Ext(clean), ext) {
		clean += ext
	}
	key := strings.ToLower(clean)
	if used[key] == 0 {
		used[key] = 1
		return clean
	}
	actualExt := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, actualExt)
	for n := used[key] + 1; ; n++ {
		cand := stem + "-" + strconv.Itoa(n) + actualExt
		ck := strings.ToLower(cand)
		if used[ck] == 0 {
			used[key] = n
			used[ck] = 1
			return cand
		}
	}
}
