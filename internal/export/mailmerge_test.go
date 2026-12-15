package export

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/vault"
)

func TestSingleRecordMergeAcrossFormats(t *testing.T) {
	ctx := context.Background()
	layout := map[string]any{
		"dialect": 2,
		"headers": map[string]any{
			"default": map[string]any{
				"start": "Invoice {{invoice_no | dir=ltr}}",
			},
		},
		"footers": map[string]any{
			"default": map[string]any{
				"end": "Client: {{client}}",
			},
		},
		"watermark": map[string]any{
			"text": "COPY {{invoice_no}}",
		},
	}
	body := "# Notice for {{client}}\n\n" +
		"Amount due: {{amount | currency:MVR}}.\n\n" +
		"Phone: {{phone | dir=ltr}}.\n\n" +
		"Address:\n{{address}}\n\n" +
		"Notes: {{notes | default=\"None\"}} and {{missing_field}}.\n"

	doc := Document{
		Title:               "Invoice {{invoice_no}}",
		Dialect:             2,
		Direction:           "rtl",
		ExplicitDirection:   "rtl",
		Source:              body,
		Layout:              layout,
		MergeValues:         map[string]string{"invoice_no": "INV-101", "client": "އައިޝަތު", "amount": "1500", "phone": "+960 777-1234", "address": "Line 1\nLine 2"},
		WarnUnresolvedMerge: true,
	}

	// HTML
	htmlData, htmlWarnings, err := RenderWithWarnings(ctx, doc, model.ExportHTML, "")
	if err != nil {
		t.Fatalf("HTML render: %v", err)
	}
	htmlStr := string(htmlData)
	for _, want := range []string{"<title>Invoice INV-101</title>", "އައިޝަތު", "MVR 1,500.00", `dir="ltr"`, "+960 777-1234", "Line 1<br>", "Line 2", "None", "Invoice ", "INV-101", "Client: "} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	if !strings.Contains(strings.Join(htmlWarnings, "\n"), "unresolved_merge_field") {
		t.Errorf("expected unresolved_merge_field warning in HTML, got %v", htmlWarnings)
	}

	// Markdown
	mdData, mdWarnings, err := RenderWithWarnings(ctx, doc, model.ExportMarkdown, "")
	if err != nil {
		t.Fatalf("Markdown render: %v", err)
	}
	mdStr := string(mdData)
	for _, want := range []string{`# Invoice INV\-101`, "އައިޝަތު", "MVR 1,500.00", "+960 777-1234", "None"} {
		if !strings.Contains(mdStr, want) {
			t.Errorf("Markdown missing %q in:\n%s", want, mdStr)
		}
	}
	if !strings.Contains(strings.Join(mdWarnings, "\n"), "unresolved_merge_field") {
		t.Errorf("expected unresolved_merge_field warning in Markdown, got %v", mdWarnings)
	}

	// DOCX
	docxData, docxWarnings, err := RenderWithWarnings(ctx, doc, model.ExportDOCX, "")
	if err != nil {
		t.Fatalf("DOCX render: %v", err)
	}
	parts := readZIPTextParts(t, docxData)
	docXML := parts["word/document.xml"]
	for _, want := range []string{"އައިޝަތު", "MVR 1,500.00", `w:rtl w:val="0"`, "+960 777-1234", "Line 1", "<w:br/>", "Line 2", "None"} {
		if !strings.Contains(docXML, want) {
			t.Errorf("DOCX document.xml missing %q", want)
		}
	}
	if !strings.Contains(parts["docProps/core.xml"], "Invoice INV-101") {
		t.Errorf("DOCX core.xml missing resolved title: %s", parts["docProps/core.xml"])
	}
	if !strings.Contains(parts["word/header1.xml"], "INV-101") || !strings.Contains(parts["word/header1.xml"], "COPY INV-101") {
		t.Errorf("DOCX header1.xml missing merged header/watermark: %s", parts["word/header1.xml"])
	}
	if !strings.Contains(parts["word/footer1.xml"], "އައިޝަތު") {
		t.Errorf("DOCX footer1.xml missing merged footer: %s", parts["word/footer1.xml"])
	}
	if !strings.Contains(strings.Join(docxWarnings, "\n"), "unresolved_merge_field") {
		t.Errorf("expected unresolved_merge_field warning in DOCX, got %v", docxWarnings)
	}

	// Nil MergeValues renders sample/placeholder cleanly in DOCX.
	templateDoc := doc
	templateDoc.MergeValues = nil
	templateDoc.Source = "Hello {{name | sample=\"Sample Name\"}} and {{other}}"
	tplDOCX, tplWarn, err := RenderWithWarnings(ctx, templateDoc, model.ExportDOCX, "")
	if err != nil {
		t.Fatalf("template DOCX render: %v", err)
	}
	tplXML := readZIPTextParts(t, tplDOCX)["word/document.xml"]
	if !strings.Contains(tplXML, "Sample Name") || !strings.Contains(tplXML, "{{other}}") {
		t.Errorf("template DOCX missing sample/placeholder: %s", tplXML)
	}
	if !strings.Contains(strings.Join(tplWarn, "\n"), "unresolved_merge_field") {
		t.Errorf("expected unresolved warning when MergeValues is nil and WarnUnresolvedMerge is true")
	}
}

func TestRenderMergedCombinedAndZIP(t *testing.T) {
	ctx := context.Background()
	base := Document{
		Title:   "Certificate",
		Dialect: 2,
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{"start": "Ref: {{ref}}"},
			},
			"footers": map[string]any{
				"default": map[string]any{"end": "Page {page} of {sectionpages}"},
			},
		},
		Source: "# Award for {{name}}\n\nID: {{ref | dir=ltr}}[^1]\n\n[^1]: Issued to {{name}}.\n",
	}
	records := []MergedRecordInput{
		{Filename: "01-ahmed.docx", Title: "Cert Ahmed", Values: map[string]string{"name": "Ahmed", "ref": "A-01"}},
		{Filename: "02-aishath.docx", Title: "Cert Aishath", Values: map[string]string{"name": "އައިޝަތު", "ref": "A-02"}},
	}

	// Combined Markdown
	mdBytes, _, err := RenderMergedCombined(ctx, base, records, model.ExportMarkdown, "")
	if err != nil {
		t.Fatalf("combined md: %v", err)
	}
	mdStr := string(mdBytes)
	if !strings.Contains(mdStr, "\n\n---\n\n") || !strings.Contains(mdStr, "Ahmed") || !strings.Contains(mdStr, "އައިޝަތު") {
		t.Fatalf("unexpected combined md:\n%s", mdStr)
	}

	// Combined HTML (with per-record merged headers)
	htmlBytes, _, err := RenderMergedCombined(ctx, base, records, model.ExportHTML, "")
	if err != nil {
		t.Fatalf("combined html: %v", err)
	}
	htmlStr := string(htmlBytes)
	if strings.Count(htmlStr, `data-ez-pagestart="1"`) != 2 {
		t.Fatalf("expected 2 sections with pageStart=1 in combined html")
	}
	for _, want := range []string{"Ahmed", "އައިޝަތު", "Ref: ", "A-01", "A-02"} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("combined html missing %q", want)
		}
	}

	// Combined DOCX
	docxBytes, _, err := RenderMergedCombined(ctx, base, records, model.ExportDOCX, "")
	if err != nil {
		t.Fatalf("combined docx: %v", err)
	}
	parts := readZIPTextParts(t, docxBytes)
	docXML := parts["word/document.xml"]
	if !strings.Contains(docXML, "Ahmed") || !strings.Contains(docXML, "އައިޝަތު") {
		t.Fatalf("combined docx missing merged names")
	}
	if strings.Count(docXML, `w:start="1"`) < 2 {
		t.Fatalf("combined docx should reset page numbering per record with w:start=\"1\", docXML:\n%s", docXML)
	}
	// Per-record merged headers should create 2 distinct header parts.
	if !strings.Contains(parts["word/header1.xml"], "A-01") || !strings.Contains(parts["word/header2.xml"], "A-02") {
		t.Fatalf("combined docx headers did not resolve per record: h1=%q h2=%q", parts["word/header1.xml"], parts["word/header2.xml"])
	}
	// Footnotes should both survive without ID collision.
	fnXML := parts["word/footnotes.xml"]
	if !strings.Contains(fnXML, "Issued to Ahmed.") || !strings.Contains(fnXML, "Issued to") || !strings.Contains(fnXML, "އައިޝަތު") {
		t.Fatalf("combined docx footnotes missing per-record notes: %s", fnXML)
	}

	// ZIP export with progress callback
	var progress []string
	zipBytes, _, err := RenderMergedZIP(ctx, base, records, model.ExportHTML, "", func(done, total int, filename string) {
		progress = append(progress, filename)
		if total != 2 || done < 1 || done > 2 {
			t.Errorf("unexpected progress (%d/%d)", done, total)
		}
	})
	if err != nil {
		t.Fatalf("RenderMergedZIP: %v", err)
	}
	if len(progress) != 2 {
		t.Fatalf("expected 2 progress callbacks, got %d", len(progress))
	}
	zipParts := readZIPTextParts(t, zipBytes)
	if len(zipParts) != 2 {
		t.Fatalf("expected 2 files in zip, got %d", len(zipParts))
	}
	foundAhmed, foundAishath := false, false
	for name, content := range zipParts {
		if !strings.HasSuffix(name, ".html") {
			t.Errorf("expected .html entry, got %q", name)
		}
		if strings.Contains(content, "Ahmed") {
			foundAhmed = true
		}
		if strings.Contains(content, "އައިޝަތު") {
			foundAishath = true
		}
	}
	if !foundAhmed || !foundAishath {
		t.Fatalf("zip entries missing expected merged contents")
	}

	// Cancellation check
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := RenderMergedZIP(cancelCtx, base, records, model.ExportHTML, "", nil); err == nil {
		t.Fatal("expected cancellation error")
	}
}

func TestCombinedPagedHTMLPerRecordBandsWatermarksAndTitle(t *testing.T) {
	ctx := context.Background()
	base := Document{
		Title:   "Invoice {{ref}}",
		Dialect: 2,
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{"start": "{title} — Ref {{ref}}"},
				"first":   map[string]any{"start": "Cover for {{name}}"},
				"even":    map[string]any{"end": "Even {{ref}}"},
			},
			"footers": map[string]any{
				"default": map[string]any{"start": "Client {{name}}", "end": "Page {page} of {sectionpages}"},
			},
			"watermark": map[string]any{
				"text":    "COPY {{ref}}",
				"opacity": 0.2,
			},
		},
		Source: "# {title}\n\nHello {{name}}.\n\nSee [summary](#sum) on page {pageref:sum}.\n\n## Summary {#sum}\n\nDone.\n",
	}
	records := []MergedRecordInput{
		{Filename: "r1.pdf", Title: "Invoice INV-1", Values: map[string]string{"name": "Ahmed", "ref": "INV-1"}},
		{Filename: "r2.pdf", Title: "Invoice INV-2", Values: map[string]string{"name": "Mariyam", "ref": "INV-2"}},
	}

	// Distinct per-record watermarks and multi-page headers/footers with first/even variants.
	pagedBytes, _, err := renderMergedCombinedHTML(ctx, base, records, "", modePagedScript)
	if err != nil {
		t.Fatalf("renderMergedCombinedHTML paged: %v", err)
	}
	pagedStr := string(pagedBytes)
	if strings.Contains(pagedStr, "{{ref}}") || strings.Contains(pagedStr, "{{name}}") {
		t.Fatalf("raw merge token leaked into paged combined HTML:\n%s", pagedStr)
	}
	for _, want := range []string{
		`data-ez-band="header:rec_0"`,
		`data-ez-band="header:rec_1"`,
		`data-ez-band="header:rec_0_first"`,
		`data-ez-band="header:rec_1_first"`,
		`data-ez-band="header:rec_0_even"`,
		`data-ez-band="footer:rec_0"`,
		`data-ez-band="footer:rec_1"`,
		`data-ez-header="rec_0"`,
		`data-ez-header="rec_1"`,
		`data-ez-footer="rec_0"`,
		`data-ez-footer="rec_1"`,
		`data-ez-watermark="COPY INV-1"`,
		`data-ez-watermark="COPY INV-2"`,
		`data-ez-field="page"`,
		`data-ez-field="sectionpages"`,
		"Invoice INV-1 — Ref INV-1",
		"Invoice INV-2 — Ref INV-2",
		"Cover for Ahmed",
		"Cover for Mariyam",
		`&#34;differentFirst&#34;:true`,
		`&#34;evenOdd&#34;:true`,
	} {
		if !strings.Contains(pagedStr, want) {
			t.Errorf("paged combined HTML missing %q", want)
		}
	}

	// Uniform watermark across records sets data-config watermark text directly.
	uniformRecs := []MergedRecordInput{
		{Filename: "u1.pdf", Title: "Invoice SAME", Values: map[string]string{"name": "Ahmed", "ref": "SAME"}},
		{Filename: "u2.pdf", Title: "Invoice SAME", Values: map[string]string{"name": "Mariyam", "ref": "SAME"}},
	}
	uniformBytes, _, err := renderMergedCombinedHTML(ctx, base, uniformRecs, "", modePagedScript)
	if err != nil {
		t.Fatalf("renderMergedCombinedHTML uniform watermark: %v", err)
	}
	uniformStr := string(uniformBytes)
	if strings.Contains(uniformStr, "{{ref}}") {
		t.Fatal("raw watermark token leaked in uniform watermark HTML")
	}
	if !strings.Contains(uniformStr, `COPY SAME`) {
		t.Errorf("uniform watermark HTML missing resolved watermark text")
	}
}

func TestCombinedDOCXInnerSectionsCommentsTitleAndBandRefs(t *testing.T) {
	ctx := context.Background()
	base := Document{
		Title:   "Report {{ref}}",
		Dialect: 2,
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{"start": "{title} ({{ref}}) p.{pageref:sec1}"},
			},
			"footers": map[string]any{
				"default": map[string]any{"end": "For {{name}}"},
			},
			"comments": map[string]any{
				"c1": map[string]any{"author": "Reviewer", "text": "Check amount"},
			},
		},
		Source: "# {title} {#sec1}\n\n" +
			"Intro for [{{name}}]{comment=c1}.\n\n" +
			":::section{orientation=landscape}\n" +
			"Landscape content for {{name}}.\n" +
			":::\n\n" +
			"Trailing content for {{name}}.\n",
	}
	records := []MergedRecordInput{
		{Filename: "r1.docx", Title: "Report A-01", Values: map[string]string{"name": "Ahmed", "ref": "A-01"}},
		{Filename: "r2.docx", Title: "Report A-02", Values: map[string]string{"name": "Mariyam", "ref": "A-02"}},
	}

	docxBytes, _, err := RenderMergedCombined(ctx, base, records, model.ExportDOCX, "")
	if err != nil {
		t.Fatalf("combined docx: %v", err)
	}
	parts := readZIPTextParts(t, docxBytes)
	docXML := parts["word/document.xml"]

	// Distinct OOXML comment IDs (0 and 1) with no duplicates.
	if strings.Count(docXML, `<w:commentRangeStart w:id="0"/>`) != 1 ||
		strings.Count(docXML, `<w:commentRangeStart w:id="1"/>`) != 1 ||
		strings.Count(docXML, `<w:commentRangeEnd w:id="0"/>`) != 1 ||
		strings.Count(docXML, `<w:commentRangeEnd w:id="1"/>`) != 1 {
		t.Fatalf("expected unique comment IDs 0 and 1 in document.xml:\n%s", docXML)
	}
	commentsXML := parts["word/comments.xml"]
	if !strings.Contains(commentsXML, `w:id="0"`) || !strings.Contains(commentsXML, `w:id="1"`) {
		t.Fatalf("comments.xml missing comment 0 and 1: %s", commentsXML)
	}

	// {title} resolved per record in body.
	if !strings.Contains(docXML, "Report A-01") || !strings.Contains(docXML, "Report A-02") {
		t.Fatalf("document.xml missing per-record resolved titles")
	}

	// No header or footer part may ever contain unmerged {{ref}} or {{name}},
	// even with inner :::section and trailing content after it.
	var allHeaders, allFooters string
	for name, content := range parts {
		if strings.HasPrefix(name, "word/header") {
			allHeaders += content
			if strings.Contains(content, "{{") {
				t.Errorf("unmerged token leaked into %s: %s", name, content)
			}
		}
		if strings.HasPrefix(name, "word/footer") {
			allFooters += content
			if strings.Contains(content, "{{") {
				t.Errorf("unmerged token leaked into %s: %s", name, content)
			}
		}
	}
	if !strings.Contains(allHeaders, "Report A-01") || !strings.Contains(allHeaders, "Report A-02") {
		t.Errorf("headers missing per-record resolved titles: %s", allHeaders)
	}
	if !strings.Contains(allHeaders, "ez_r0_sec1") || !strings.Contains(allHeaders, "ez_r1_sec1") {
		t.Errorf("headers missing namespaced pageref bookmarks: %s", allHeaders)
	}
	if !strings.Contains(allFooters, "Ahmed") || !strings.Contains(allFooters, "Mariyam") {
		t.Errorf("footers missing per-record merged values: %s", allFooters)
	}
}

func TestRenderMergedZIPSizeCapAndEntrySanitization(t *testing.T) {
	ctx := context.Background()
	base := Document{
		Title:   "Note",
		Dialect: 2,
		Source:  "Hello {{name}} " + strings.Repeat("x", 200) + "\n",
	}

	// Entry name sanitization for control chars, bidi override, traversal, and Windows reserved names.
	used := map[string]int{}
	e1 := uniqueZIPEntryName("..\\..\\CON.html", 0, ".html", used)
	e2 := uniqueZIPEntryName("inv\x00\n\u202e01.html", 1, ".html", used)
	e3 := uniqueZIPEntryName("...", 2, ".html", used)
	if strings.HasPrefix(strings.ToUpper(e1), "CON.") || !strings.HasSuffix(e1, ".html") {
		t.Errorf("Windows reserved ZIP entry not neutralized: %q", e1)
	}
	if strings.ContainsAny(e2, "\x00\n") || strings.ContainsRune(e2, '\u202e') {
		t.Errorf("control/bidi chars survived in ZIP entry: %q", e2)
	}
	if e3 != "record-003.html" {
		t.Errorf("dot-only ZIP entry = %q, want record-003.html", e3)
	}

	// Enforce maxMergedZIPBytes cap cleanly.
	prevCap := maxMergedZIPBytes
	maxMergedZIPBytes = 256
	t.Cleanup(func() { maxMergedZIPBytes = prevCap })

	records := []MergedRecordInput{
		{Filename: "a.md", Values: map[string]string{"name": "One"}},
		{Filename: "b.md", Values: map[string]string{"name": "Two"}},
	}
	_, _, err := RenderMergedZIP(ctx, base, records, model.ExportMarkdown, "", nil)
	if !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error when ZIP exceeds size cap, got %v", err)
	}
}

func TestCombinedHTMLRepeatedVaultLogoChargedOnce(t *testing.T) {
	disk, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	logo := testPNG(t, 40, 20)
	if err := disk.Write("logo.png", logo, true); err != nil {
		t.Fatal(err)
	}

	// Verify chargeOnce mode charges unique path only once across many calls.
	m := &embeddedMedia{disk: disk, remaining: len(logo) + 10, chargeOnce: true}
	kind, ok := vault.MediaPath("logo.png")
	if !ok {
		t.Fatal("logo.png not valid media")
	}
	for i := range 20 {
		if uri := m.image("logo.png", kind); !strings.HasPrefix(uri, "data:image/png;base64,") {
			t.Fatalf("call %d dropped repeated logo unexpectedly", i)
		}
	}
	if m.remaining != 10 {
		t.Fatalf("chargeOnce remaining = %d, want 10", m.remaining)
	}

	// Also verify end-to-end combined HTML embeds the logo on every record.
	base := Document{
		Title:   "Letter",
		Dialect: 2,
		Media:   disk,
		Source:  "![Logo](logo.png)\n\nDear {{name}}.\n",
	}
	records := make([]MergedRecordInput, 5)
	for i := range records {
		records[i] = MergedRecordInput{Filename: "r.html", Values: map[string]string{"name": "User"}}
	}
	htmlBytes, _, err := RenderMergedCombined(context.Background(), base, records, model.ExportHTML, "")
	if err != nil {
		t.Fatalf("RenderMergedCombined html with logo: %v", err)
	}
	if got := strings.Count(string(htmlBytes), `src="data:image/png;base64,`); got != 5 {
		t.Fatalf("expected 5 embedded logos in combined HTML, got %d", got)
	}
}

func readZIPTextParts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	out := make(map[string]string, len(r.File))
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = string(b)
	}
	return out
}
