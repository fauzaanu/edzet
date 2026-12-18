package mcp

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSpreadsheetTools(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)
	dataDir := t.TempDir()
	session := stdioFull(t, dataDir)
	decode := func(target any, name string, args map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		if err := json.Unmarshal(successful(t, session, name, string(raw)), target); err != nil {
			t.Fatal(err)
		}
	}
	failure := func(name string, args map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		result := call(t, session, name, string(raw))
		if !result.IsError {
			t.Fatalf("%s %s should fail", name, raw)
		}
		return result.Content[0].(*sdk.TextContent).Text
	}

	var created sheetList
	decode(&created, "create_spreadsheet", map[string]any{"title": "Grades", "sheetName": "ކްލާސް", "rtl": true})
	if len(created.Sheets) != 1 || !created.Sheets[0].RTL || created.Sheets[0].Name != "ކްލާސް" {
		t.Fatalf("created = %+v", created)
	}
	raw, err := os.ReadFile(filepath.Join(vaultDir, "Grades.edzet"))
	if err != nil || !strings.Contains(string(raw), "kind: spreadsheet") {
		t.Fatalf("vault file: %v\n%s", err, raw)
	}

	rows := make([][]string, 0, 61)
	rows = append(rows, []string{"name", "score"})
	for i := 0; i < 60; i++ {
		rows = append(rows, []string{"student", "=ROW_FREE"})
	}
	if msg := failure("write_range", map[string]any{"id": created.ID, "version": created.Version, "range": "A1", "values": [][]string{{"=SUM("}}}); !strings.Contains(msg, "invalid formula") {
		t.Fatalf("bad formula error = %s", msg)
	}
	for i := range rows[1:] {
		rows[i+1][1] = itoaTest(i + 1)
	}
	rows = append(rows, []string{"Average", "=AVERAGE(B2:B61)"})
	var written app.WriteRangeResult
	decode(&written, "write_range", map[string]any{"id": created.ID, "version": created.Version, "range": "A1", "values": rows})
	if written.Version != created.Version+1 || len(written.Changes) != 124 {
		t.Fatalf("written version %d, %d changes", written.Version, len(written.Changes))
	}
	last := written.Changes[len(written.Changes)-1]
	if last.Ref != "B62" || last.Before != "" || last.After != "=AVERAGE(B2:B61)" || last.Value != "30.5" {
		t.Fatalf("last change = %+v", last)
	}

	// A stale version is a conflict and changes nothing.
	msg := failure("write_range", map[string]any{"id": created.ID, "version": created.Version, "range": "B2", "values": [][]string{{"0"}}})
	if !strings.Contains(msg, string(model.ErrConflict)) {
		t.Fatalf("stale write error = %s", msg)
	}
	var updated app.WriteRangeResult
	decode(&updated, "write_range", map[string]any{"id": created.ID, "version": written.Version, "sheet": "ކްލާސް", "range": "B2", "values": [][]string{{"100"}}})
	if len(updated.Changes) != 1 || updated.Changes[0].Before != "1" || updated.Changes[0].After != "100" {
		t.Fatalf("before/after = %+v", updated.Changes)
	}

	// Reads are capped and report truncation.
	var read app.RangeResult
	decode(&read, "read_range", map[string]any{"id": created.ID, "range": "A1:B62", "maxCells": 20})
	if !read.Truncated || len(read.Rows) != 10 || read.Range != "A1:B10" || read.Version != updated.Version {
		t.Fatalf("capped read = %+v", read)
	}
	decode(&read, "read_range", map[string]any{"id": created.ID, "range": "B62"})
	if read.Cells[0].Formula != "=AVERAGE(B2:B61)" || read.Cells[0].Display != "32.15" {
		t.Fatalf("formula read = %+v", read.Cells)
	}
	failure("read_range", map[string]any{"id": created.ID, "sheet": "Missing", "range": "A1"})

	var sheets app.SheetsResult
	decode(&sheets, "add_sheet", map[string]any{"id": created.ID, "version": updated.Version, "name": "Summary"})
	decode(&written, "write_range", map[string]any{"id": created.ID, "version": sheets.Version, "range": "Summary!A1", "values": [][]string{{"='ކްލާސް'!B62"}}})
	decode(&sheets, "rename_sheet", map[string]any{"id": created.ID, "version": written.Version, "sheet": "ކްލާސް", "name": "Class 7"})
	decode(&read, "read_range", map[string]any{"id": created.ID, "range": "Summary!A1"})
	if read.Cells[0].Formula != "='Class 7'!B62" || read.Cells[0].Display != "32.15" {
		t.Fatalf("renamed reference = %+v", read.Cells)
	}
	decode(&sheets, "set_sheet_rtl", map[string]any{"id": created.ID, "version": sheets.Version, "sheet": "Summary", "rtl": true})
	if !sheets.Sheets[1].RTL {
		t.Fatal("set_sheet_rtl did not apply")
	}
	decode(&sheets, "delete_sheet", map[string]any{"id": created.ID, "version": sheets.Version, "sheet": "Summary"})
	var listed sheetList
	decode(&listed, "list_sheets", map[string]any{"id": created.ID})
	if len(listed.Sheets) != 1 || listed.Version != sheets.Version || listed.Sheets[0].UsedRange != "A1:B62" {
		t.Fatalf("sheets = %+v", listed)
	}

	var exported model.ExportResult
	decode(&exported, "export_spreadsheet", map[string]any{"id": created.ID, "format": "csv"})
	if exported.Encoding != "utf-8" || !strings.HasPrefix(exported.Content, "name,score\r\nstudent,100\r\n") {
		t.Fatalf("csv export = %+v", exported)
	}
	decode(&exported, "export_spreadsheet", map[string]any{"id": created.ID, "format": "xlsx", "destination": "grades.xlsx"})
	data, err := os.ReadFile(filepath.Join(dataDir, "exports", "grades.xlsx"))
	if err != nil || !strings.HasPrefix(string(data), "PK") {
		t.Fatalf("xlsx export file: %v", err)
	}
	failure("export_spreadsheet", map[string]any{"id": created.ID, "format": "xlsx", "destination": "../escape.xlsx"})

	var imported sheetList
	decode(&imported, "import_spreadsheet", map[string]any{"filename": "Copy.xlsx", "dataBase64": base64.StdEncoding.EncodeToString(data)})
	if len(imported.Sheets) != 1 || imported.Sheets[0].Name != "Class 7" || !imported.Sheets[0].RTL {
		t.Fatalf("imported = %+v", imported)
	}
	var list page[app.SpreadsheetSummary]
	decode(&list, "list_spreadsheets", map[string]any{})
	if len(list.Items) != 2 {
		t.Fatalf("list = %+v", list)
	}
	var note model.Document
	decode(&note, "create_document", map[string]any{"projectId": list.Items[0].ProjectID, "kind": "note", "title": "Plain"})
	if msg := failure("read_range", map[string]any{"id": note.ID, "range": "A1"}); !strings.Contains(msg, "not a spreadsheet") {
		t.Fatalf("note read = %s", msg)
	}
}

// TestSpreadsheetToolsInSearchModeAndReadOnly checks Search Mode parity and
// that read-only runs see only the read tools.
func TestSpreadsheetToolsInSearchModeAndReadOnly(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	session := stdio(t, t.TempDir())
	var found searchToolsResult
	if err := json.Unmarshal(successful(t, session, "search_tools", `{"category":"spreadsheets"}`), &found); err != nil {
		t.Fatal(err)
	}
	if found.TotalTools != 24 || len(found.Tools)+len(found.Omitted) != 24 {
		t.Fatalf("spreadsheet tools in search mode = %d", len(found.Tools))
	}
	created := successful(t, session, "call_tool", `{"name":"edzet_create_spreadsheet","arguments":{"title":"Search mode"}}`)
	var sheet sheetList
	if err := json.Unmarshal(created, &sheet); err != nil || sheet.ID == "" {
		t.Fatalf("created through call_tool = %s %v", created, err)
	}

	w, exports, _ := testWorkspace(t, t.TempDir())
	cat := buildCatalog(w, exports, nil, nil, nil, true)
	var names []string
	for _, entry := range cat.entries {
		if entry.category == "spreadsheets" {
			names = append(names, strings.TrimPrefix(entry.name, "edzet_"))
		}
	}
	if strings.Join(names, " ") != "list_spreadsheets list_sheets read_range list_charts get_chart profile_range run_analysis get_analysis preview_chart list_dashboards evaluate_dashboard preview_dashboard" {
		t.Fatalf("read-only spreadsheet tools = %v", names)
	}
}

func itoaTest(n int) string {
	data, _ := json.Marshal(n)
	return string(data)
}
