package export

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"edzet/internal/model"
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
