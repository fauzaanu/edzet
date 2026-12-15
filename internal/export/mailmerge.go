package export

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"edzet/internal/docmodel"
	"edzet/internal/model"
)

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

	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	usedNames := make(map[string]int, len(records))
	seenWarnings := make(map[string]bool)
	var warnings []string

	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			_ = archive.Close()
			return nil, nil, err
		}
		recDoc := base
		recDoc.MergeValues = rec.Values
		if rec.Title != "" {
			recDoc.Title = rec.Title
		}
		data, recWarnings, err := RenderWithWarnings(ctx, recDoc, format, headHTML)
		if err != nil {
			_ = archive.Close()
			return nil, nil, err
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
			_ = archive.Close()
			return nil, nil, err
		}
		if _, err := w.Write(data); err != nil {
			_ = archive.Close()
			return nil, nil, err
		}
		if onProgress != nil {
			onProgress(i+1, len(records), entryName)
		}
	}

	if err := archive.Close(); err != nil {
		return nil, nil, err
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
			data, docWarnings = richMarkdown(recDoc)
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

	combinedDoc := *m.doc
	combinedDoc.Blocks = make([]*docmodel.Block, 0, len(records))
	combinedDoc.Footnotes = make(map[string]*docmodel.Footnote)
	combinedDoc.Anchors = make(map[string]docmodel.Anchor)

	warnings := append([]docmodel.Warning(nil), m.warnings...)
	perRecordDocs := make([]*docmodel.Document, 0, len(records))
	namespaceIDs := len(records) > 1

	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if base.WarnUnresolvedMerge {
			warnings = append(warnings, collectUnresolvedWarnings(fields, rec.Values)...)
		}
		merged := docmodel.ApplyMergeValues(m.doc, rec.Values)
		if namespaceIDs {
			namespaceDocumentIDs(merged, fmt.Sprintf("r%d_", i))
		}
		perRecordDocs = append(perRecordDocs, merged)

		for id, note := range merged.Footnotes {
			combinedDoc.Footnotes[id] = note
		}
		for id, anchor := range merged.Anchors {
			combinedDoc.Anchors[id] = anchor
		}
		sec := &docmodel.Block{
			Kind:     docmodel.KindSection,
			Dir:      merged.Direction,
			Attrs:    docmodel.Props{"break": "next", "pageStart": 1},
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

	var bodyOverride string
	var omitBands map[string]bool
	if bandPresence.header || bandPresence.footer {
		omitBands = map[string]bool{
			"header": bandPresence.header,
			"footer": bandPresence.footer,
		}
		var b strings.Builder
		dir := combinedDoc.Direction
		dirAttr := ""
		if dir == "rtl" || dir == "ltr" {
			dirAttr = ` dir="` + dir + `"`
		}
		b.WriteString(`<div class="ez-doc"` + dirAttr + ">\n")
		for i, rec := range records {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			recDoc := perRecordDocs[i]
			recRes := docmodel.Resolve(recDoc, base.resolveBase())
			title := base.Title
			if rec.Title != "" {
				title = rec.Title
			} else if strings.Contains(title, "{{") {
				title, _ = docmodel.ResolveMergeText(title, rec.Values)
			}
			opts := docmodel.HTMLOptions{
				Title: title,
				Date:  base.Date,
				Bands: false,
			}
			secDirAttr := ""
			if recDoc.Direction == "rtl" || recDoc.Direction == "ltr" {
				secDirAttr = ` dir="` + recDoc.Direction + `"`
			}
			b.WriteString(`<section class="ez-section" data-ez-break="next" data-ez-pagestart="1"` + secDirAttr + ">\n")
			if bandPresence.header {
				headerHTML, hw := renderInlineRecordBand(recRes, opts, "header", mode)
				warnings = append(warnings, hw...)
				b.WriteString(headerHTML)
			}
			frag, fw := docmodel.HTML(recRes, opts)
			warnings = append(warnings, fw...)
			b.WriteString(stripDocWrapper(frag))
			if bandPresence.footer {
				footerHTML, fw2 := renderInlineRecordBand(recRes, opts, "footer", mode)
				warnings = append(warnings, fw2...)
				b.WriteString(footerHTML)
			}
			b.WriteString("</section>\n")
		}
		b.WriteString("</div>\n")
		bodyOverride = b.String()
		combinedModel.warnings = warnings
	}

	// Avoid re-running merge substitution on already-merged AST.
	renderDoc := base
	renderDoc.MergeValues = nil
	renderDoc.WarnUnresolvedMerge = false
	markup, allWarnings, err := richHTMLFromModel(renderDoc, combinedModel, headHTML, mode, bodyOverride, omitBands)
	if err != nil {
		return nil, nil, err
	}
	return markup, WarningStrings(allWarnings), nil
}

// renderInlineRecordBand renders a record's default header or footer band so
// per-record merged headers/footers survive both flow HTML and paginate.js.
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
		// paginate.js strips <header class="ez-header"> and <footer class="ez-footer">
		// in flatten(); converting to a styled div keeps per-record merged bands intact.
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

	combinedDoc := *m.doc
	combinedDoc.Blocks = make([]*docmodel.Block, 0, len(records))
	combinedDoc.Footnotes = make(map[string]*docmodel.Footnote)
	combinedDoc.Anchors = make(map[string]docmodel.Anchor)

	if bandPresence.header || bandPresence.watermark {
		combinedDoc.Layout.Headers = make(map[string]*docmodel.Band)
		for k, v := range m.doc.Layout.Headers {
			combinedDoc.Layout.Headers[k] = v
		}
	}
	if bandPresence.footer {
		combinedDoc.Layout.Footers = make(map[string]*docmodel.Band)
		for k, v := range m.doc.Layout.Footers {
			combinedDoc.Layout.Footers[k] = v
		}
	}

	var sectionWatermarks map[string]string
	if bandPresence.watermark {
		sectionWatermarks = make(map[string]string, len(records))
	}

	warnings := append([]docmodel.Warning(nil), m.warnings...)
	namespaceIDs := len(records) > 1

	for i, rec := range records {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if base.WarnUnresolvedMerge {
			warnings = append(warnings, collectUnresolvedWarnings(fields, rec.Values)...)
		}
		merged := docmodel.ApplyMergeValues(m.doc, rec.Values)
		if namespaceIDs {
			namespaceDocumentIDs(merged, fmt.Sprintf("r%d_", i))
		}
		for id, note := range merged.Footnotes {
			combinedDoc.Footnotes[id] = note
		}
		for id, anchor := range merged.Anchors {
			combinedDoc.Anchors[id] = anchor
		}

		attrs := docmodel.Props{"break": "next", "pageStart": 1}
		recBandName := fmt.Sprintf("rec_%d", i)
		if bandPresence.header || bandPresence.watermark {
			attrs["header"] = recBandName
			if b := merged.Layout.Headers["default"]; b != nil {
				combinedDoc.Layout.Headers[recBandName] = b
			} else {
				combinedDoc.Layout.Headers[recBandName] = &docmodel.Band{None: true}
			}
			for _, variant := range []string{"first", "even"} {
				if b := merged.Layout.Headers[variant]; b != nil {
					combinedDoc.Layout.Headers[recBandName+"_"+variant] = b
				}
			}
			if bandPresence.watermark && merged.Layout.Watermark != nil {
				sectionWatermarks[recBandName] = merged.Layout.Watermark.Text
			}
		}
		if bandPresence.footer {
			attrs["footer"] = recBandName
			if b := merged.Layout.Footers["default"]; b != nil {
				combinedDoc.Layout.Footers[recBandName] = b
			} else {
				combinedDoc.Layout.Footers[recBandName] = &docmodel.Band{None: true}
			}
			for _, variant := range []string{"first", "even"} {
				if b := merged.Layout.Footers[variant]; b != nil {
					combinedDoc.Layout.Footers[recBandName+"_"+variant] = b
				}
			}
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

// namespaceDocumentIDs prefixes anchor IDs, footnote IDs, and internal anchor
// links/pagerefs in doc so multiple merged records never collide in one output.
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
				if id, ok := n.Attrs["id"].(string); ok && id != "" {
					copied := make(docmodel.Props, len(n.Attrs))
					for k, v := range n.Attrs {
						copied[k] = v
					}
					copied["id"] = prefix + id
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
}

func uniqueZIPEntryName(raw string, index int, ext string, used map[string]int) string {
	clean := filepath.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	clean = strings.Trim(clean, ". /")
	if clean == "" || clean == "." || clean == ".." {
		clean = fmt.Sprintf("record-%03d%s", index+1, ext)
	}
	if ext != "" && !strings.EqualFold(filepath.Ext(clean), ext) {
		clean += ext
	}
	key := strings.ToLower(clean)
	if used[key] == 0 {
		used[key] = 1
		return clean
	}
	stem := strings.TrimSuffix(clean, filepath.Ext(clean))
	actualExt := filepath.Ext(clean)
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
