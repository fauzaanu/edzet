package mcp

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
)

func TestMailMergeSearchDiscoveryAndBudget(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)

	// Verify Hybrid Search Mode discovers mail merge tools across natural queries
	// and keeps every response under searchResultBudget (10 KB).
	queries := []struct {
		args string
		want []string
	}{
		{
			args: `{"query":"mail merge"}`,
			want: []string{"edzet_convert_to_merge_fields", "edzet_inspect_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"},
		},
		{
			args: `{"query":"merge"}`,
			want: []string{"edzet_convert_to_merge_fields", "edzet_inspect_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"},
		},
		{
			args: `{"query":"merge field"}`,
			want: []string{"edzet_convert_to_merge_fields", "edzet_inspect_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"},
		},
		{
			args: `{"query":"dynamic element"}`,
			want: []string{"edzet_convert_to_merge_fields", "edzet_inspect_merge_fields"},
		},
		{
			args: `{"query":"template"}`,
			want: []string{"edzet_convert_to_merge_fields", "edzet_inspect_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"},
		},
		{
			args: `{"category":"exports"}`,
			want: []string{"edzet_export_document", "edzet_inspect_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"},
		},
		{
			args: `{"category":"documents"}`,
			want: []string{"edzet_convert_to_merge_fields"},
		},
	}

	for _, tc := range queries {
		raw := successful(t, s, "search_tools", tc.args)
		if len(raw) > searchResultBudget {
			t.Fatalf("search_tools %s returned %d bytes, over %d byte budget", tc.args, len(raw), searchResultBudget)
		}
		got := found(t, s, tc.args)
		for _, want := range tc.want {
			if !slices.Contains(got, want) {
				t.Fatalf("search_tools %s did not return %s; got %v", tc.args, want, got)
			}
		}
	}

	// Verify readOnly metadata on the 4 mail merge tools.
	var res searchToolsResult
	if err := json.Unmarshal(successful(t, s, "search_tools", `{"query":"mail merge"}`), &res); err != nil {
		t.Fatal(err)
	}
	byName := map[string]discoveredTool{}
	for _, item := range res.Tools {
		byName[item.Name] = item
	}
	if !byName["edzet_inspect_merge_fields"].ReadOnly {
		t.Fatalf("edzet_inspect_merge_fields must have ReadOnly=true")
	}
	for _, writeTool := range []string{"edzet_convert_to_merge_fields", "edzet_configure_merge", "edzet_export_mail_merge"} {
		if item, ok := byName[writeTool]; !ok || item.ReadOnly {
			t.Fatalf("%s must be present with ReadOnly=false; got %+v", writeTool, item)
		}
	}
}

func TestMailMergeReadOnlyGrants(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	rw := overHTTP(t, loop.URL, loop.Token)
	doc := newDoc(t, rw, `{"title":"RO Template","body":"Hello {{recipient_name}}."}`)

	access, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	ro := overHTTP(t, access.URL, access.Token)
	roFull := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))

	// edzet_inspect_merge_fields is allowed in read-only mode (full mode, search, and execution).
	if roFull["edzet_inspect_merge_fields"] == "" {
		t.Fatal("read-only full catalog lacks edzet_inspect_merge_fields")
	}
	if !slices.Contains(found(t, ro, `{"category":"exports"}`), "edzet_inspect_merge_fields") {
		t.Fatal("read-only search_tools(exports) lacks edzet_inspect_merge_fields")
	}
	insp := dispatched[app.MailMergeInspection](t, ro, "inspect_merge_fields", `{"documentId":"`+doc.ID+`"}`)
	if insp.DocumentID != doc.ID || len(insp.Fields) != 1 || insp.Fields[0].Name != "recipient_name" {
		t.Fatalf("read-only inspect_merge_fields = %+v", insp)
	}

	// Mutating mail-merge tools are excluded from full/search catalogs and denied via call_tool.
	for name, args := range map[string]string{
		"convert_to_merge_fields": `{"documentId":"` + doc.ID + `","conversions":[{"match":"Hello","field":"greeting"}]}`,
		"configure_merge":         `{"documentId":"` + doc.ID + `","config":{"outputMode":"zip"}}`,
		"export_mail_merge":       `{"documentId":"` + doc.ID + `","format":"md"}`,
	} {
		if roFull["edzet_"+name] != "" {
			t.Fatalf("read-only full catalog unexpectedly lists edzet_%s", name)
		}
		if slices.Contains(found(t, ro, `{"query":"merge"}`), "edzet_"+name) {
			t.Fatalf("read-only search unexpectedly returned edzet_%s", name)
		}
		if text := errorText(t, dispatch(t, ro, name, args)); !strings.Contains(text, "read-only") {
			t.Fatalf("read-only call_tool(%s) error = %s, want read-only denial", name, text)
		}
	}
}

func TestMailMergeBlockEditAndSyntaxTopic(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)

	// 1. edzet_get_document_syntax supports topic: "merge".
	mergeSyntax := dispatched[syntaxResult](t, s, "get_document_syntax", `{"topic":"merge"}`)
	if !slices.Contains(mergeSyntax.Topics, "merge") {
		t.Fatalf("syntax topics = %v, missing merge", mergeSyntax.Topics)
	}
	for _, want := range []string{"make_merge_field", "{{name}}", "currency:MVR", "date:dv", "dir=ltr"} {
		if !strings.Contains(mergeSyntax.Syntax, want) {
			t.Fatalf("merge syntax missing %q:\n%s", want, mergeSyntax.Syntax)
		}
	}

	// 2. edzet_edit_document_blocks supports make_merge_field.
	doc := newDoc(t, s, `{"title":"Block Merge","body":"First amount 25000 and second amount 25000."}`)
	blocks := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+doc.ID+`"}`)
	if len(blocks.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks.Blocks))
	}
	ref := blocks.Blocks[0].Ref
	ops := `[{"op":"make_merge_field","ref":"` + ref + `","match":"25000","occurrence":2,"field":"bonus","attrs":{"format":"currency:MVR","dir":"ltr","sample":"25000"}}]`
	editRes := decode[editResult](t, successful(t, s, "edit_document_blocks", `{`+versioned(doc.ID, doc.Version)+`,"operations":`+ops+`}`))
	if editRes.Document.Version <= doc.Version {
		t.Fatalf("edit_document_blocks did not advance version: %+v", editRes)
	}
	updated := getDoc(t, s, doc.ID)
	wantBody := `First amount 25000 and second amount {{bonus | currency:MVR | dir=ltr | sample="25000"}}.`
	if strings.TrimSpace(updated.Body) != wantBody {
		t.Fatalf("body = %q, want %q", updated.Body, wantBody)
	}

	insp := dispatched[app.MailMergeInspection](t, s, "inspect_merge_fields", `{"documentId":"`+doc.ID+`"}`)
	if len(insp.Fields) != 1 || insp.Fields[0].Name != "bonus" || insp.Fields[0].Format != "currency:MVR" || insp.Fields[0].Dir != "ltr" {
		t.Fatalf("inspect after make_merge_field = %+v", insp.Fields)
	}
}

func TestMailMergeEndToEndWorkflow(t *testing.T) {
	t.Parallel()
	loop, _, _, _, dataDir := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)

	// 1. Create a formal Dhivehi/bilingual letter document via edzet_create_document.
	createArgs, err := json.Marshal(map[string]any{
		"title":     "Salary Revision Letter",
		"preset":    "letter-dv",
		"direction": "rtl",
		"layout": map[string]any{
			"dialect": 2,
			"headers": map[string]any{
				"default": map[string]any{
					"start": "ނަންބަރު: GOV/2026/001",
				},
			},
		},
		"body": "# މުސާރަ ބަދަލުކުރި ކަމުގެ ލިޔުން\n\n" +
			"މުވައްޒަފުގެ ނަން: އަހުމަދު ޢަލީ\n\n" +
			"ތާރީޚު: 2026-01-15\n\n" +
			"އައު މުސާރަ: 15000\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := newDoc(t, s, string(createArgs))
	if doc.ID == "" {
		t.Fatal("create_document returned empty ID")
	}

	// 2. Convert literal phrases into dynamic merge fields + starter spreadsheet.
	convArgs, err := json.Marshal(map[string]any{
		"documentId": doc.ID,
		"version":    doc.Version,
		"conversions": []map[string]any{
			{"match": "އަހުމަދު ޢަލީ", "field": "recipient_name", "preserveSample": true},
			{"match": "GOV/2026/001", "field": "ref_no", "dir": "ltr", "preserveSample": true},
			{"match": "2026-01-15", "field": "issue_date", "format": "date:dv", "preserveSample": true},
			{"match": "15000", "field": "salary", "format": "currency:MVR", "preserveSample": true},
		},
		"createSpreadsheet": true,
		"spreadsheetTitle":  "Salary Letters Data",
		"sheetName":         "Staff",
		"rtl":               true,
	})
	if err != nil {
		t.Fatal(err)
	}
	convRes := dispatched[app.ConvertToMergeFieldsResult](t, s, "convert_to_merge_fields", string(convArgs))
	if convRes.ConvertedCount != 4 {
		t.Fatalf("ConvertedCount = %d, want 4", convRes.ConvertedCount)
	}
	if convRes.RevisionID == "" {
		t.Fatal("expected pre-conversion snapshot revisionId")
	}
	if convRes.SpreadsheetID == "" || convRes.SpreadsheetTitle != "Salary Letters Data" {
		t.Fatalf("unexpected spreadsheet result: %+v", convRes)
	}
	if len(convRes.Fields) != 4 {
		t.Fatalf("expected 4 extracted fields, got %d: %+v", len(convRes.Fields), convRes.Fields)
	}

	// 3. Read Row 1 headers and append 2 more rows to that spreadsheet via edzet_write_range.
	sheets := decode[sheetList](t, successful(t, s, "list_sheets", `{"id":"`+convRes.SpreadsheetID+`"}`))
	headerRange := decode[app.RangeResult](t, successful(t, s, "read_range", `{"id":"`+convRes.SpreadsheetID+`","sheet":"Staff","range":"A1:D2"}`))
	if len(headerRange.Rows) < 2 {
		t.Fatalf("expected at least 2 seeded rows, got %+v", headerRange.Rows)
	}
	headers := headerRange.Rows[0]
	buildRow := func(vals map[string]string) []string {
		row := make([]string, len(headers))
		for i, h := range headers {
			row[i] = vals[h]
		}
		return row
	}
	appendRows := [][]string{
		buildRow(map[string]string{
			"recipient_name": "އާމިނަތު މުޙައްމަދު",
			"ref_no":         "GOV/2026/002",
			"issue_date":     "2026-02-01",
			"salary":         "18500.5",
		}),
		buildRow(map[string]string{
			"recipient_name": "ޙަސަން: އިބްރާހީމް",
			"ref_no":         "GOV/2026/003",
			"issue_date":     "2026-03-10",
			"salary":         "22000",
		}),
	}
	writeArgs, err := json.Marshal(map[string]any{
		"id":      convRes.SpreadsheetID,
		"version": sheets.Version,
		"sheet":   "Staff",
		"range":   "A3",
		"values":  appendRows,
	})
	if err != nil {
		t.Fatal(err)
	}
	successful(t, s, "write_range", string(writeArgs))

	// 4. Call edzet_inspect_merge_fields (using saved meta.merge source) and verify all fields matched & recordCount == 3.
	insp := dispatched[app.MailMergeInspection](t, s, "inspect_merge_fields", `{"documentId":"`+doc.ID+`"}`)
	if insp.RecordCount != 3 {
		t.Fatalf("RecordCount = %d, want 3 (insp=%+v)", insp.RecordCount, insp)
	}
	if len(insp.Mappings) != 4 {
		t.Fatalf("expected 4 field mappings, got %d: %+v", len(insp.Mappings), insp.Mappings)
	}
	for _, m := range insp.Mappings {
		if m.Status != mailmerge.MappingMatched {
			t.Fatalf("field %q status = %q, want %q", m.Field, m.Status, mailmerge.MappingMatched)
		}
	}

	// 5. Call edzet_configure_merge to customize filenamePattern and outputMode.
	latest := getDoc(t, s, doc.ID)
	cfgArgs, err := json.Marshal(map[string]any{
		"documentId": doc.ID,
		"version":    latest.Version,
		"config": map[string]any{
			"sourceKind":      mailmerge.SourceSpreadsheet,
			"spreadsheetId":   convRes.SpreadsheetID,
			"sheet":           "Staff",
			"headerRow":       1,
			"filenamePattern": "{{ref_no}}_{{recipient_name}}",
			"outputMode":      mailmerge.OutputZIP,
			"onMissing":       mailmerge.MissingError,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfgRes := dispatched[configureMergeResult](t, s, "configure_merge", string(cfgArgs))
	if cfgRes.ID != doc.ID || cfgRes.Config.FilenamePattern != "{{ref_no}}_{{recipient_name}}" || cfgRes.Config.OutputMode != mailmerge.OutputZIP {
		t.Fatalf("configure_merge = %+v", cfgRes)
	}
	// Verify stale version conflict check.
	wantError(t, dispatch(t, s, "configure_merge", `{"documentId":"`+doc.ID+`","version":999,"config":{"outputMode":"combined"}}`), model.ErrConflict)

	// 6a. Export DOCX (combined) into workspace exports/, omitting source to verify meta.merge fallback.
	docxRes := dispatched[app.MailMergeExportResult](t, s, "export_mail_merge", `{
		"documentId": "`+doc.ID+`",
		"format": "docx",
		"outputMode": "combined",
		"destination": "salary-combined.docx"
	}`)
	if docxRes.RecordCount != 3 || docxRes.SkippedCount != 0 || docxRes.Path != "salary-combined.docx" {
		t.Fatalf("docx export = %+v", docxRes)
	}
	docxXML := readZipEntryText(t, filepath.Join(dataDir, "exports", "salary-combined.docx"), "word/document.xml")
	for _, want := range []string{
		"އަހުމަދު ޢަލީ", "އާމިނަތު މުޙައްމަދު", "ޙަސަން: އިބްރާހީމް",
		"MVR 15,000.00", "MVR 18,500.50", "MVR 22,000.00",
		"ޖަނަވަރީ", "ފެބްރުއަރީ", "މާރިޗު", "2026",
	} {
		if !strings.Contains(docxXML, want) {
			t.Errorf("combined DOCX missing %q", want)
		}
	}
	if strings.Contains(docxXML, "{{") {
		t.Errorf("combined DOCX still contains unresolved merge token")
	}

	// 6b. Export HTML (zip, using saved outputMode + filenamePattern from configure_merge).
	htmlZipRes := dispatched[app.MailMergeExportResult](t, s, "export_mail_merge", `{
		"documentId": "`+doc.ID+`",
		"format": "html",
		"destination": "salary-batch.zip"
	}`)
	if htmlZipRes.OutputMode != mailmerge.OutputZIP || htmlZipRes.RecordCount != 3 || len(htmlZipRes.Files) != 3 {
		t.Fatalf("html zip export = %+v", htmlZipRes)
	}
	zr, err := zip.OpenReader(filepath.Join(dataDir, "exports", "salary-batch.zip"))
	if err != nil {
		t.Fatalf("open html zip: %v", err)
	}
	defer zr.Close()
	if len(zr.File) != 3 {
		t.Fatalf("expected 3 ZIP entries, got %d", len(zr.File))
	}
	var allHTML strings.Builder
	for _, f := range zr.File {
		// Filenames must be sanitized: no slashes, colons, or traversal segments.
		if strings.ContainsAny(f.Name, `/\:`) || strings.Contains(f.Name, "..") || !strings.HasSuffix(f.Name, ".html") {
			t.Fatalf("unsanitized ZIP entry filename: %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if strings.Contains(text, "{{") {
			t.Errorf("HTML ZIP entry %q contains unresolved merge token", f.Name)
		}
		allHTML.WriteString(text)
	}
	combinedHTML := allHTML.String()
	for _, want := range []string{
		"އަހުމަދު ޢަލީ", "އާމިނަތު މުޙައްމަދު", "ޙަސަން: އިބްރާހީމް",
		"GOV/2026/001", "GOV/2026/002", "GOV/2026/003",
		`dir="ltr"`,
		"MVR 15,000.00", "MVR 18,500.50", "MVR 22,000.00",
		"ޖަނަވަރީ", "ފެބްރުއަރީ", "މާރިޗު", "2026",
	} {
		if !strings.Contains(combinedHTML, want) {
			t.Errorf("HTML ZIP entries missing %q", want)
		}
	}

	// 6c. Export Markdown (combined) into workspace exports/.
	mdRes := dispatched[app.MailMergeExportResult](t, s, "export_mail_merge", `{
		"documentId": "`+doc.ID+`",
		"format": "md",
		"outputMode": "combined",
		"destination": "salary-combined.md"
	}`)
	if mdRes.RecordCount != 3 || mdRes.Path != "salary-combined.md" {
		t.Fatalf("md export = %+v", mdRes)
	}
	mdBytes, err := os.ReadFile(filepath.Join(dataDir, "exports", "salary-combined.md"))
	if err != nil {
		t.Fatalf("read combined md: %v", err)
	}
	mdText := string(mdBytes)
	for _, want := range []string{
		"އަހުމަދު ޢަލީ", "އާމިނަތު މުޙައްމަދު", "ޙަސަން: އިބްރާހީމް",
		"MVR 15,000.00", "MVR 18,500.50", "MVR 22,000.00",
		"15 ޖަނަވަރީ 2026", "1 ފެބްރުއަރީ 2026", "10 މާރިޗު 2026",
	} {
		if !strings.Contains(mdText, want) {
			t.Errorf("combined Markdown missing %q:\n%s", want, mdText)
		}
	}
	if strings.Contains(mdText, "{{") {
		t.Errorf("combined Markdown still contains unresolved merge token:\n%s", mdText)
	}

	// 6d. Safety checks: reject path traversal and desktop-only folder mode.
	wantError(t, dispatch(t, s, "export_mail_merge", `{"documentId":"`+doc.ID+`","format":"md","outputMode":"combined","destination":"../escape.md"}`), model.ErrValidation)
	wantError(t, dispatch(t, s, "export_mail_merge", `{"documentId":"`+doc.ID+`","format":"md","outputMode":"folder"}`), model.ErrValidation)
}

func readZipEntryText(t *testing.T, zipPath, entryName string) string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == entryName {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open entry %s: %v", entryName, err)
			}
			defer rc.Close()
			raw, err := io.ReadAll(rc)
			if err != nil {
				t.Fatalf("read entry %s: %v", entryName, err)
			}
			return string(raw)
		}
	}
	t.Fatalf("zip %s missing entry %s", zipPath, entryName)
	return ""
}
