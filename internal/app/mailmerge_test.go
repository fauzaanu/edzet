package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/export"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func mailMergeTestEnv(t *testing.T) (*Workspace, *Exports, model.OpenFolder, string) {
	t.Helper()
	ctx := t.Context()
	appDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vaultDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, appDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	return w, NewExports(w, appDir), opened, appDir
}

func TestMailMergeInspectConfigureAndPreview(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, exports, opened, _ := mailMergeTestEnv(t)

	// Create a template document with merge fields in body and header.
	tpl, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Salary Letter",
		Direction: model.DirectionRTL,
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{"start": "Ref {{emp_id | dir=ltr}}"},
			},
		},
		Body: "Dear {{employee_name}},\n\nSalary: {{salary | currency:MVR}}.\nEffective: {{effective_date | date:dv}}.\nNote: {{note | default=\"Standard\"}}.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create a vault spreadsheet with styled cells and formulas.
	wbDoc, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{
		ProjectID: opened.Workspace.ID,
		Title:     "Staff Roster",
		SheetName: "Staff",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.WriteRange(ctx, WriteRangeRequest{
		ID:      wbDoc.ID,
		Version: wbDoc.Version,
		Sheet:   "Staff",
		Range:   "A1",
		Values: [][]string{
			{"Emp ID", "Employee Name", "Salary", "Effective Date", "Department"},
			{"EMP-01", "އަހުމަދު", "15000", "2026-01-15", "Engineering"},
			{"EMP-02", "Aminath", "18500.5", "2026-02-01", "Finance"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Inspect without source yet returns discovered fields only.
	inspNoSrc, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: tpl.ID})
	if err != nil {
		t.Fatalf("InspectMailMerge(no source): %v", err)
	}
	if len(inspNoSrc.Fields) != 5 {
		t.Fatalf("expected 5 fields, got %d: %+v", len(inspNoSrc.Fields), inspNoSrc.Fields)
	}
	if inspNoSrc.SavedConfig != nil {
		t.Fatalf("expected nil SavedConfig initially, got %+v", inspNoSrc.SavedConfig)
	}

	// Configure meta.merge persisted in frontmatter.
	_, err = w.ConfigureMailMerge(ctx, ConfigureMailMergeRequest{
		DocumentID: tpl.ID,
		Version:    tpl.Version,
		Config: mailmerge.Config{
			SourceKind:      mailmerge.SourceSpreadsheet,
			SpreadsheetID:   wbDoc.ID,
			Sheet:           "Staff",
			FilenamePattern: "{{emp_id}}_{{employee_name}}",
			OutputMode:      mailmerge.OutputZIP,
			OnMissing:       mailmerge.MissingWarn,
		},
	})
	if err != nil {
		t.Fatalf("ConfigureMailMerge: %v", err)
	}

	// Inspect now automatically loads the saved spreadsheet source!
	insp, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: tpl.ID})
	if err != nil {
		t.Fatalf("InspectMailMerge(saved source): %v", err)
	}
	if insp.SavedConfig == nil || insp.SavedConfig.SpreadsheetID != wbDoc.ID {
		t.Fatalf("SavedConfig not round-tripped: %+v", insp.SavedConfig)
	}
	if insp.RecordCount != 2 || insp.Sheet != "Staff" {
		t.Fatalf("unexpected dataset summary: records=%d sheet=%q", insp.RecordCount, insp.Sheet)
	}
	if len(insp.SampleRecords) != 2 {
		t.Fatalf("expected 2 sample records, got %d", len(insp.SampleRecords))
	}
	if len(insp.UnusedHeaders) != 1 || insp.UnusedHeaders[0] != "Department" {
		t.Fatalf("UnusedHeaders = %#v, want [Department]", insp.UnusedHeaders)
	}

	// Preview record 0 (uses saved source fallback, typed formatting, and filename).
	prev, err := exports.PreviewMailMergeRecord(ctx, PreviewMailMergeRequest{
		DocumentID:  tpl.ID,
		RecordIndex: 0,
		Format:      model.ExportDOCX,
	})
	if err != nil {
		t.Fatalf("PreviewMailMergeRecord: %v", err)
	}
	if prev.RowNumber != 2 || prev.RecordCount != 2 {
		t.Fatalf("preview row/count = (%d, %d)", prev.RowNumber, prev.RecordCount)
	}
	if prev.Values["salary"] != "15000" {
		t.Fatalf("preview salary = %q, want canonical 15000", prev.Values["salary"])
	}
	if prev.Values["effective_date"] != "2026-01-15" {
		t.Fatalf("preview effective_date = %q, want canonical 2026-01-15", prev.Values["effective_date"])
	}
	if prev.Values["note"] != "" {
		t.Fatalf("preview note = %q, want empty (default handled by docmodel per occurrence)", prev.Values["note"])
	}
	if len(prev.Missing) != 0 {
		t.Fatalf("expected no missing fields (note has default), got %v", prev.Missing)
	}
	if prev.Filename != "EMP-01_އަހުމަދު.docx" {
		t.Fatalf("preview filename = %q", prev.Filename)
	}
	for _, want := range []string{"EMP-01", "އަހުމަދު", "MVR 15,000.00", "ޖަނަވަރީ", "2026", "Standard"} {
		if !strings.Contains(prev.HTML, want) {
			t.Errorf("preview HTML missing %q", want)
		}
	}

	// Presentations and spreadsheets are refused cleanly.
	if _, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: wbDoc.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for spreadsheet template, got %v", err)
	}
	pres, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentPresentation,
		Title:     "Deck",
		Body:      "# Slide 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: pres.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for presentation template, got %v", err)
	}
}

func TestConvertToMergeFieldsSnapshotHeadersAndSpreadsheet(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, opened, _ := mailMergeTestEnv(t)

	// Start with a dialect-1 classic document (empty layout) to verify auto-upgrade & snapshot!
	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Official Notice",
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{"start": "Ref: REF-2026-001"},
			},
		},
		Body: "To: Ahmed Ali\n\nTotal due: 5000.\n\n```\nAhmed Ali in code should stay\n```\n\nSigned for Ahmed Ali.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := w.ConvertToMergeFields(ctx, ConvertToMergeFieldsRequest{
		DocumentID: doc.ID,
		Version:    doc.Version,
		Conversions: []MergeFieldConversion{
			{Match: "Ahmed Ali", Field: "recipient", PreserveSample: true},
			{Match: "5000", Field: "amount", Format: "currency:MVR", PreserveSample: true},
			{Match: "REF-2026-001", Field: "ref_no", Dir: "ltr", PreserveSample: true},
		},
		CreateSpreadsheet: true,
		SpreadsheetTitle:  "Notice Recipients",
		SheetName:         "Recipients",
	})
	if err != nil {
		t.Fatalf("ConvertToMergeFields: %v", err)
	}
	if res.RevisionID == "" {
		t.Fatal("expected pre-conversion snapshot RevisionID")
	}
	if res.ConvertedCount != 4 { // 2 body occurrences of Ahmed Ali (code skipped) + 1 amount + 1 header ref
		t.Fatalf("ConvertedCount = %d, want 4", res.ConvertedCount)
	}
	if res.SpreadsheetID == "" || res.SpreadsheetTitle != "Notice Recipients" {
		t.Fatalf("unexpected created spreadsheet: id=%q title=%q", res.SpreadsheetID, res.SpreadsheetTitle)
	}

	updated, err := w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated.Body, "Ahmed Ali in code should stay") {
		t.Fatalf("code fence text was erroneously modified:\n%s", updated.Body)
	}
	if !strings.Contains(updated.Body, `{{recipient | sample="Ahmed Ali"}}`) {
		t.Fatalf("expected recipient merge token in body:\n%s", updated.Body)
	}
	if !strings.Contains(updated.Body, `{{amount | currency:MVR | sample="5000"}}`) {
		t.Fatalf("expected amount merge token in body:\n%s", updated.Body)
	}

	// Verify created spreadsheet has headers in Row 1 and original matched phrases in Row 2.
	wbDoc, err := w.GetWorkbook(ctx, res.SpreadsheetID)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := mailmerge.LoadWorkbook(wbDoc.Workbook, mailmerge.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Headers) != 3 || len(ds.Records) != 1 {
		t.Fatalf("created sheet headers=%v records=%d", ds.Headers, len(ds.Records))
	}
	if ds.Records[0].Values["recipient"] != "Ahmed Ali" || ds.Records[0].Values["ref_no"] != "REF-2026-001" {
		t.Fatalf("unexpected row 2 values: %+v", ds.Records[0].Values)
	}

	// Verify saved meta.merge points to the new spreadsheet.
	insp, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: doc.ID})
	if err != nil {
		t.Fatal(err)
	}
	if insp.SavedConfig == nil || insp.SavedConfig.SpreadsheetID != res.SpreadsheetID {
		t.Fatalf("expected saved meta.merge spreadsheetId %q, got %+v", res.SpreadsheetID, insp.SavedConfig)
	}
}

func TestExportMailMergeHeadlessAndDesktopDialogs(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, exports, opened, appDir := mailMergeTestEnv(t)

	tpl, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Invoice",
		Body:      "# Invoice {{no}}\n\nCustomer: {{name}}\nTotal: {{total | currency:MVR}}\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	csvData := "no,name,total\nINV-1,Ahmed,1000\nINV-2,,2000\nINV-3,Mariyam,3000\n"
	extSource := MailMergeSource{
		Filename:   "customers.csv",
		DataBase64: base64.StdEncoding.EncodeToString([]byte(csvData)),
	}

	// 1. onMissing = error fails immediately on row 3 (INV-2 missing name).
	if _, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputCombined,
		Source:     extSource,
		OnMissing:  mailmerge.MissingError,
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for onMissing=error, got %v", err)
	}

	// 2. Headless combined DOCX with onMissing = skip_row writes safely inside workspace exports/.
	combRes, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID:  tpl.ID,
		Format:      model.ExportDOCX,
		OutputMode:  mailmerge.OutputCombined,
		Source:      extSource,
		OnMissing:   mailmerge.MissingSkipRow,
		Destination: "batch.docx",
	})
	if err != nil {
		t.Fatalf("ExportMailMerge combined: %v", err)
	}
	if combRes.RecordCount != 2 || combRes.SkippedCount != 1 || combRes.Path != "batch.docx" {
		t.Fatalf("unexpected combined result: %+v", combRes)
	}
	if _, err := os.Stat(filepath.Join(appDir, "exports", "batch.docx")); err != nil {
		t.Fatalf("expected exported file in workspace exports/: %v", err)
	}

	// 3. Headless traversal and folder mode are rejected.
	if _, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID:  tpl.ID,
		Format:      model.ExportHTML,
		OutputMode:  mailmerge.OutputCombined,
		Source:      extSource,
		Destination: "../escape.html",
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
	if _, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputFolder,
		Source:     extSource,
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected headless folder mode rejection, got %v", err)
	}

	// 4. Headless ZIP export produces a valid zip archive in exports/.
	zipRes, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID:      tpl.ID,
		Format:          model.ExportMarkdown,
		OutputMode:      mailmerge.OutputZIP,
		Source:          extSource,
		FilenamePattern: "{{no}}_{{name}}",
		OnMissing:       mailmerge.MissingSkipRow,
		Destination:     "invoices.zip",
	})
	if err != nil {
		t.Fatalf("ExportMailMerge zip: %v", err)
	}
	zipBytes, err := os.ReadFile(filepath.Join(appDir, "exports", "invoices.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 files in zip, got %d", len(zr.File))
	}
	if zipRes.MediaType != "application/zip" {
		t.Fatalf("zip MediaType = %q", zipRes.MediaType)
	}

	// 5. Desktop folder export writes each sanitized file inside selected folder with progress.
	outDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var progressCount int
	folderRes, err := exports.ExportMailMergeWithDialogs(ctx, MailMergeExportRequest{
		DocumentID:      tpl.ID,
		Format:          model.ExportHTML,
		OutputMode:      mailmerge.OutputFolder,
		Source:          extSource,
		FilenamePattern: "{{no}}-{{name}}",
		OnMissing:       mailmerge.MissingSkipRow,
	}, nil, func(_ context.Context, title string) (string, error) {
		return outDir, nil
	}, func(done, total int, label string) {
		progressCount++
	})
	if err != nil {
		t.Fatalf("ExportMailMergeWithDialogs folder: %v", err)
	}
	if folderRes.RecordCount != 2 || len(folderRes.Files) != 2 || progressCount != 2 {
		t.Fatalf("unexpected folder result: %+v progress=%d", folderRes, progressCount)
	}
	for _, f := range folderRes.Files {
		b, err := os.ReadFile(filepath.Join(outDir, f))
		if err != nil {
			t.Fatalf("missing folder output %s: %v", f, err)
		}
		if !strings.Contains(string(b), "MVR") {
			t.Errorf("folder output %s missing formatted amount", f)
		}
	}

	// 6. Desktop cancellation returns Cancelled=true without error.
	cancelRes, err := exports.ExportMailMergeWithDialogs(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputCombined,
		Source:     extSource,
	}, func(context.Context, string, export.FormatInfo) (string, error) {
		return "", nil
	}, nil, nil)
	if err != nil || !cancelRes.Cancelled {
		t.Fatalf("expected cancelled result, got %+v err=%v", cancelRes, err)
	}

	// 7. RequireHTMLDesign is enforced for ExportHTMLPDF.
	w.SetHTMLDesign(func() bool { return false })
	if _, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportHTMLPDF,
		OutputMode: mailmerge.OutputCombined,
		Source:     extSource,
	}); err == nil {
		t.Fatal("expected html_pdf to fail when HTML Design plugin is off")
	}

	// Verify spreadsheets package import used cleanly (XLSX external source).
	var xlsxBuf bytes.Buffer
	wb := spreadsheets.NewWorkbook("Sheet1", false)
	wb.Sheets[0].Cells = map[string]string{"A1": "no", "B1": "name", "C1": "total", "A2": "INV-9", "B2": "Zaid", "C2": "450"}
	if err := spreadsheets.WriteXLSX(&xlsxBuf, wb); err != nil {
		t.Fatal(err)
	}
	xlsxRes, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportMarkdown,
		OutputMode: mailmerge.OutputCombined,
		Source: MailMergeSource{
			Filename:   "batch.xlsx",
			DataBase64: base64.StdEncoding.EncodeToString(xlsxBuf.Bytes()),
		},
		Destination: "xlsx-merged.md",
	})
	if err != nil {
		t.Fatalf("XLSX external merge: %v", err)
	}
	if xlsxRes.RecordCount != 1 {
		t.Fatalf("expected 1 record, got %d", xlsxRes.RecordCount)
	}
	mdFile, err := os.ReadFile(filepath.Join(appDir, "exports", "xlsx-merged.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mdFile), "Zaid") || !strings.Contains(string(mdFile), "MVR 450.00") {
		t.Fatalf("unexpected xlsx merged md:\n%s", string(mdFile))
	}
	_ = io.EOF
}

func TestMailMergeDialect1Document(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, exports, opened, _ := mailMergeTestEnv(t)

	// Explicitly dialect-1 document (classic Markdown with {{field}} tokens).
	d1, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Classic Letter",
		Layout:    map[string]any{"dialect": 1},
		Body:      "Dear {{name}},\n\nBalance: {{amount | currency:MVR}}.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	csvData := "name,amount\nAhmed,1200\n,500\n"
	src := MailMergeSource{
		Filename:   "rows.csv",
		DataBase64: base64.StdEncoding.EncodeToString([]byte(csvData)),
	}

	// Inspect must discover merge fields even on a dialect-1 document.
	insp, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{
		DocumentID: d1.ID,
		Source:     &src,
	})
	if err != nil {
		t.Fatalf("InspectMailMerge dialect-1: %v", err)
	}
	if len(insp.Fields) != 2 {
		t.Fatalf("expected 2 fields in dialect-1 doc, got %+v", insp.Fields)
	}

	// Preview must substitute fields instead of wiping them.
	prev, err := exports.PreviewMailMergeRecord(ctx, PreviewMailMergeRequest{
		DocumentID:  d1.ID,
		Source:      src,
		RecordIndex: 0,
	})
	if err != nil {
		t.Fatalf("PreviewMailMergeRecord dialect-1: %v", err)
	}
	if !strings.Contains(prev.HTML, "Ahmed") || !strings.Contains(prev.HTML, "MVR 1,200.00") {
		t.Fatalf("dialect-1 preview did not resolve fields:\n%s", prev.HTML)
	}

	// onMissing=error must catch row 3 missing name on dialect-1 document.
	if _, err := exports.ExportMailMerge(ctx, MailMergeExportRequest{
		DocumentID: d1.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputCombined,
		Source:     src,
		OnMissing:  mailmerge.MissingError,
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error on missing field in dialect-1 doc, got %v", err)
	}
}

func TestConvertToMergeFieldsFormulaSafetyLongestFirstAndSyntaxSkipping(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, opened, _ := mailMergeTestEnv(t)

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Conversion Safety",
		Layout:    map[string]any{"dialect": 2},
		Body: "Hello Ahmed Ali and Ahmed.\n\n" +
			"Keep {{existing | default=\"a}}b\" | sample=\"Ahmed\"}}, `Ahmed`, [Styled]{color=#333 index=\"Ahmed\"}.\n\n" +
			"Formula text: =SUM(1,2) and 'quoted.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := w.ConvertToMergeFields(ctx, ConvertToMergeFieldsRequest{
		DocumentID: doc.ID,
		Version:    doc.Version,
		Conversions: []MergeFieldConversion{
			// Shorter "Ahmed" deliberately placed before longer "Ahmed Ali".
			{Match: "Ahmed", Field: "first_name", PreserveSample: true},
			{Match: "Ahmed Ali", Field: "full_name", PreserveSample: true},
			{Match: "=SUM(1,2)", Field: "=formula_hdr", PreserveSample: true},
			{Match: "'quoted", Field: "quoted_col", PreserveSample: true},
		},
		CreateSpreadsheet: true,
	})
	if err != nil {
		t.Fatalf("ConvertToMergeFields: %v", err)
	}

	updated, err := w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Longest match first: "Ahmed Ali" becomes {{full_name...}}, standalone "Ahmed" becomes {{first_name...}}.
	if !strings.Contains(updated.Body, `Hello {{full_name | sample="Ahmed Ali"}} and {{first_name | sample="Ahmed"}}.`) {
		t.Fatalf("longest-match-first failed:\n%s", updated.Body)
	}
	// Existing token (with "}}" in quotes), inline code, and {...} attr list must be untouched.
	if !strings.Contains(updated.Body, `Keep {{existing | default="a}}b" | sample="Ahmed"}}, `+"`Ahmed`"+`, [Styled]{color=#333 index="Ahmed"}.`) {
		t.Fatalf("syntax-skipping corrupted existing syntax:\n%s", updated.Body)
	}

	// Seeded spreadsheet must escape leading '=' and '\'' to prevent formula injection.
	wbDoc, err := w.GetWorkbook(ctx, res.SpreadsheetID)
	if err != nil {
		t.Fatal(err)
	}
	sheet := wbDoc.Workbook.Sheets[0]
	foundEscapedFormula := false
	foundEscapedHeader := false
	foundEscapedQuote := false
	for _, raw := range sheet.Cells {
		if raw == "'=SUM(1,2)" {
			foundEscapedFormula = true
		}
		if raw == "'=formula_hdr" {
			foundEscapedHeader = true
		}
		if raw == "''quoted" {
			foundEscapedQuote = true
		}
	}
	if !foundEscapedFormula || !foundEscapedHeader || !foundEscapedQuote {
		t.Fatalf("seeded spreadsheet did not escape formula/quote cells: %#v", sheet.Cells)
	}
	ds, err := mailmerge.LoadWorkbook(wbDoc.Workbook, mailmerge.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if ds.Records[0].Values["=formula_hdr"] != "=SUM(1,2)" {
		t.Fatalf("escaped formula cell evaluated as %q instead of literal =SUM(1,2)", ds.Records[0].Values["=formula_hdr"])
	}
	if ds.Records[0].Values["quoted_col"] != "'quoted" {
		t.Fatalf("escaped quote cell evaluated as %q instead of literal 'quoted", ds.Records[0].Values["quoted_col"])
	}
}

func TestOutputFolderNoClobberSymlinkRejectionAndMidBatchCleanup(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, exports, opened, _ := mailMergeTestEnv(t)

	tpl, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Letter",
		Layout:    map[string]any{"dialect": 2},
		Body:      "Hello {{name}}!\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	csvData := "name\nAhmed\nMariyam\n"
	src := MailMergeSource{
		Filename:   "names.csv",
		DataBase64: base64.StdEncoding.EncodeToString([]byte(csvData)),
	}

	outDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	existingFile := filepath.Join(outDir, "Ahmed.html")
	if err := os.WriteFile(existingFile, []byte("PRE-EXISTING CONTENT"), 0600); err != nil {
		t.Fatal(err)
	}

	res, err := exports.ExportMailMergeWithDialogs(ctx, MailMergeExportRequest{
		DocumentID:      tpl.ID,
		Format:          model.ExportHTML,
		OutputMode:      mailmerge.OutputFolder,
		Source:          src,
		FilenamePattern: "{{name}}",
	}, nil, func(context.Context, string) (string, error) {
		return outDir, nil
	}, nil)
	if err != nil {
		t.Fatalf("ExportMailMergeWithDialogs folder: %v", err)
	}
	// Pre-existing file must stay untouched; new file deduplicated to Ahmed-2.html.
	orig, err := os.ReadFile(existingFile)
	if err != nil || string(orig) != "PRE-EXISTING CONTENT" {
		t.Fatalf("pre-existing file was clobbered: %q err=%v", string(orig), err)
	}
	if len(res.Files) != 2 || res.Files[0] != "Ahmed-2.html" || res.Files[1] != "Mariyam.html" {
		t.Fatalf("unexpected deduplicated files: %v", res.Files)
	}

	// Symlink output folder must be rejected by os.Lstat.
	linkParent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(linkParent, "linked-out")
	if err := os.Symlink(outDir, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := exports.ExportMailMergeWithDialogs(ctx, MailMergeExportRequest{
		DocumentID: tpl.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputFolder,
		Source:     src,
	}, nil, func(context.Context, string) (string, error) {
		return linkPath, nil
	}, nil); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for symlink folder, got %v", err)
	}

	// Mid-batch cancellation cleans up newly written files without touching pre-existing ones.
	cancelDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	keepPath := filepath.Join(cancelDir, "keep.txt")
	if err := os.WriteFile(keepPath, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	batchCtx, cancel := context.WithCancel(ctx)
	_, err = exports.ExportMailMergeWithDialogs(batchCtx, MailMergeExportRequest{
		DocumentID:      tpl.ID,
		Format:          model.ExportHTML,
		OutputMode:      mailmerge.OutputFolder,
		Source:          src,
		FilenamePattern: "{{name}}",
	}, nil, func(context.Context, string) (string, error) {
		return cancelDir, nil
	}, func(done, total int, label string) {
		if done == 1 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	entries, err := os.ReadDir(cancelDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Fatalf("mid-batch cancel left partial files behind: %+v", entries)
	}
}

func TestSavedMappingIsolationAcrossSources(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, exports, opened, _ := mailMergeTestEnv(t)

	tpl, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Notice",
		Layout:    map[string]any{"dialect": 2},
		Body:      "Client: {{client}}\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	sheetA, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{
		ProjectID: opened.Workspace.ID,
		Title:     "Sheet A",
		SheetName: "Tab1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.WriteRange(ctx, WriteRangeRequest{
		ID:      sheetA.ID,
		Version: sheetA.Version,
		Sheet:   "Tab1",
		Range:   "A1",
		Values:  [][]string{{"OldCol", "ID"}, {"Alice", "A-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sheetB, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{
		ProjectID: opened.Workspace.ID,
		Title:     "Sheet B",
		SheetName: "Tab1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.WriteRange(ctx, WriteRangeRequest{
		ID:      sheetB.ID,
		Version: sheetB.Version,
		Sheet:   "Tab1",
		Range:   "A1",
		Values:  [][]string{{"Client"}, {"Bob"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Save config bound to sheetA with explicit mapping client -> OldCol and pattern {{ID}}.
	_, err = w.ConfigureMailMerge(ctx, ConfigureMailMergeRequest{
		DocumentID: tpl.ID,
		Config: mailmerge.Config{
			SourceKind:      mailmerge.SourceSpreadsheet,
			SpreadsheetID:   sheetA.ID,
			Sheet:           "Tab1",
			Mapping:         map[string]string{"client": "OldCol"},
			FilenamePattern: "saved-{{ID}}",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Matching source (sheetA) inherits saved mapping and filename pattern.
	prevA, err := exports.PreviewMailMergeRecord(ctx, PreviewMailMergeRequest{
		DocumentID: tpl.ID,
		Source:     MailMergeSource{SpreadsheetID: sheetA.ID, Sheet: "Tab1"},
		Format:     model.ExportHTML,
	})
	if err != nil {
		t.Fatalf("preview sheetA: %v", err)
	}
	if !strings.Contains(prevA.HTML, "Alice") || prevA.Filename != "saved-A-1.html" {
		t.Fatalf("sheetA did not inherit saved config: filename=%q html=%s", prevA.Filename, prevA.HTML)
	}

	// Switching to sheetB must NOT inherit sheetA's stale OldCol mapping or saved-{{ID}} pattern.
	inspB, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{
		DocumentID: tpl.ID,
		Source:     &MailMergeSource{SpreadsheetID: sheetB.ID},
	})
	if err != nil {
		t.Fatalf("inspect sheetB: %v", err)
	}
	if len(inspB.Mappings) != 1 || inspB.Mappings[0].Column != "Client" || inspB.Mappings[0].Status != mailmerge.MappingMatched {
		t.Fatalf("sheetB inherited stale mapping instead of auto-matching Client: %+v", inspB.Mappings)
	}
	prevB, err := exports.PreviewMailMergeRecord(ctx, PreviewMailMergeRequest{
		DocumentID: tpl.ID,
		Source:     MailMergeSource{SpreadsheetID: sheetB.ID},
		Format:     model.ExportHTML,
	})
	if err != nil {
		t.Fatalf("preview sheetB: %v", err)
	}
	if !strings.Contains(prevB.HTML, "Bob") || strings.HasPrefix(prevB.Filename, "saved-") {
		t.Fatalf("sheetB inherited stale saved config: filename=%q html=%s", prevB.Filename, prevB.HTML)
	}

	// Switching to an external CSV must also NOT inherit sheetA's mapping or pattern.
	extSrc := MailMergeSource{
		Filename:   "ext.csv",
		DataBase64: base64.StdEncoding.EncodeToString([]byte("Client\nCarol\n")),
	}
	prevExt, err := exports.PreviewMailMergeRecord(ctx, PreviewMailMergeRequest{
		DocumentID: tpl.ID,
		Source:     extSrc,
		Format:     model.ExportHTML,
	})
	if err != nil {
		t.Fatalf("preview external: %v", err)
	}
	if !strings.Contains(prevExt.HTML, "Carol") || strings.HasPrefix(prevExt.Filename, "saved-") {
		t.Fatalf("external source inherited stale saved config: filename=%q html=%s", prevExt.Filename, prevExt.HTML)
	}
}
