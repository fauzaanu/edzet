package mailmerge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"edzet/internal/spreadsheets"
)

func TestConfigNormalizeAndValidate(t *testing.T) {
	if FrontmatterNamespace != "merge" {
		t.Fatalf("FrontmatterNamespace = %q, want %q", FrontmatterNamespace, "merge")
	}
	if MaxRecords != 1000 {
		t.Fatalf("MaxRecords = %d, want 1000", MaxRecords)
	}

	raw := Config{
		SpreadsheetID:   "  doc-123  ",
		Sheet:           "  Invoices  ",
		FilenamePattern: "  {{InvoiceNo}}_{{Client}}  ",
		OutputMode:      " ZIP ",
		OnMissing:       " SKIP_ROW ",
		FilterColumn:    " Status ",
		FilterValue:     " Paid ",
		GroupBy:         " InvoiceNo ",
		Mapping: map[string]string{
			" client_name ": " Client ",
			"   ":           "ignored",
		},
	}

	norm := NormalizeConfig(raw)
	if norm.SourceKind != SourceSpreadsheet {
		t.Fatalf("SourceKind = %q, want %q", norm.SourceKind, SourceSpreadsheet)
	}
	if norm.SpreadsheetID != "doc-123" || norm.Sheet != "Invoices" {
		t.Fatalf("unexpected trimmed strings: %+v", norm)
	}
	if norm.HeaderRow != 1 {
		t.Fatalf("HeaderRow = %d, want 1", norm.HeaderRow)
	}
	if norm.OutputMode != OutputZIP || norm.OnMissing != MissingSkipRow {
		t.Fatalf("enums = (%q, %q), want (%q, %q)", norm.OutputMode, norm.OnMissing, OutputZIP, MissingSkipRow)
	}
	if len(norm.Mapping) != 1 || norm.Mapping["client_name"] != "Client" {
		t.Fatalf("Mapping = %#v", norm.Mapping)
	}
	// Mutating norm.Mapping must not mutate raw.Mapping.
	norm.Mapping["client_name"] = "Other"
	if raw.Mapping[" client_name "] != " Client " {
		t.Fatal("NormalizeConfig aliased Mapping map")
	}

	if err := ValidateConfig(norm); err != nil {
		t.Fatalf("ValidateConfig(norm) unexpected error: %v", err)
	}

	// Default zero Config is valid and normalizes to defaults.
	def := NormalizeConfig(Config{})
	if def.HeaderRow != 1 || def.OutputMode != OutputCombined || def.OnMissing != MissingWarn {
		t.Fatalf("defaults = %+v", def)
	}
	if err := ValidateConfig(def); err != nil {
		t.Fatalf("ValidateConfig(default) unexpected error: %v", err)
	}

	// JSON round-trip and YAML tag presence check.
	encoded, err := json.Marshal(norm)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded Config
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(decoded, norm) {
		t.Fatalf("JSON round-trip mismatch:\ngot:  %+v\nwant: %+v", decoded, norm)
	}

	cfgType := reflect.TypeOf(Config{})
	for i := 0; i < cfgType.NumField(); i++ {
		f := cfgType.Field(i)
		if f.Tag.Get("json") == "" || f.Tag.Get("yaml") == "" {
			t.Errorf("Config.%s missing json or yaml struct tag", f.Name)
		}
	}

	// Invalid configs.
	badCases := []struct {
		name string
		cfg  Config
	}{
		{"invalid sourceKind", Config{SourceKind: "database"}},
		{"spreadsheet without id", Config{SourceKind: SourceSpreadsheet}},
		{"invalid outputMode", Config{OutputMode: "tarball"}},
		{"invalid onMissing", Config{OnMissing: "explode"}},
		{"negative headerRow", Config{HeaderRow: -1}},
		{"headerRow exceeds max", Config{HeaderRow: spreadsheets.MaxRows + 1}},
		{"negative rowStart", Config{RowStart: -1}},
		{"negative rowEnd", Config{RowEnd: -2}},
		{"rowStart <= headerRow", Config{HeaderRow: 3, RowStart: 3}},
		{"rowEnd <= headerRow", Config{HeaderRow: 3, RowEnd: 2}},
		{"rowEnd < rowStart", Config{HeaderRow: 1, RowStart: 5, RowEnd: 4}},
		{"filterValue without filterColumn", Config{FilterValue: "Paid"}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateConfig(tc.cfg); err == nil {
				t.Fatalf("expected validation error for %+v", tc.cfg)
			}
		})
	}
}

func TestLoadWorkbookFormulasErrorsAndFormatting(t *testing.T) {
	two := 2
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "Billing",
				Cells: map[string]string{
					"A1": "InvoiceNo",
					"B1": "Client",
					"C1": "Qty",
					"D1": "UnitPrice",
					"E1": "Total",
					"F1": "Ratio",

					"A2": "INV-001",
					"B2": "Ahmed",
					"C2": "3",
					"D2": "250",
					"E2": "=C2*D2",
					"F2": "=E2/C2",

					// Row 3 is completely blank (should be skipped).

					"A4": "INV-002",
					"B4": "އައިޝަތު",
					"C4": "0",
					"D4": "100",
					"E4": "=C4*D4",
					"F4": "=D4/C4", // #DIV/0!

					// Row 5 has only whitespace text (should be skipped).
					"A5": "   ",

					"A6": "INV-003",
					"B6": "Maryam",
					"C6": "2",
					"D6": "50",
					"E6": "=NO_SUCH_SHEET!A1", // #REF!
					"F6": "=10",
				},
				Styles: map[string]spreadsheets.Style{
					"E2": {Format: "currency", Currency: "MVR", Decimals: &two},
					"E4": {Format: "currency", Currency: "MVR", Decimals: &two},
				},
			},
			{
				Name:  "Summary",
				Cells: map[string]string{"A1": "Total"},
			},
		},
	}

	customFmt := func(v spreadsheets.Value, st spreadsheets.Style) string {
		if v.Kind == spreadsheets.KindNumber && st.Format == "currency" && st.Currency != "" {
			return fmt.Sprintf("%s %.2f", st.Currency, v.Num)
		}
		return v.String()
	}

	ds, err := LoadWorkbook(wb, LoadOptions{
		Sheet:     "Billing",
		Formatter: customFmt,
	})
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}

	if ds.Sheet != "Billing" {
		t.Fatalf("Sheet = %q, want Billing", ds.Sheet)
	}
	if !reflect.DeepEqual(ds.Sheets, []string{"Billing", "Summary"}) {
		t.Fatalf("Sheets = %#v", ds.Sheets)
	}
	if ds.TotalRows != 3 || len(ds.Records) != 3 || ds.Truncated {
		t.Fatalf("TotalRows=%d len(Records)=%d Truncated=%v", ds.TotalRows, len(ds.Records), ds.Truncated)
	}

	// Row 2
	r0 := ds.Records[0]
	if r0.Index != 0 || r0.RowNumber != 2 {
		t.Fatalf("r0 index/row = (%d, %d)", r0.Index, r0.RowNumber)
	}
	if r0.Values["Total"] != "MVR 750.00" {
		t.Fatalf("r0 Total = %q, want MVR 750.00", r0.Values["Total"])
	}
	if r0.RawValues["Total"].Kind != spreadsheets.KindNumber || r0.RawValues["Total"].Num != 750 {
		t.Fatalf("r0 RawValues[Total] = %+v", r0.RawValues["Total"])
	}
	if r0.Styles["Total"].Currency != "MVR" {
		t.Fatalf("r0 Styles[Total] = %+v", r0.Styles["Total"])
	}

	// Row 4 (formula error #DIV/0! surfaced as warning, Thaana preserved)
	r1 := ds.Records[1]
	if r1.Index != 1 || r1.RowNumber != 4 {
		t.Fatalf("r1 index/row = (%d, %d)", r1.Index, r1.RowNumber)
	}
	if r1.Values["Client"] != "އައިޝަތު" {
		t.Fatalf("r1 Client = %q", r1.Values["Client"])
	}
	if r1.Values["Total"] != "MVR 0.00" {
		t.Fatalf("r1 Total = %q, want MVR 0.00", r1.Values["Total"])
	}
	if r1.Values["Ratio"] != "#DIV/0!" || r1.RawValues["Ratio"].Kind != spreadsheets.KindError {
		t.Fatalf("r1 Ratio = %q (%+v)", r1.Values["Ratio"], r1.RawValues["Ratio"])
	}

	// Row 6 (#REF!)
	r2 := ds.Records[2]
	if r2.RowNumber != 6 || r2.Values["Total"] != "#REF!" {
		t.Fatalf("r2 = %+v", r2)
	}

	// Verify warnings mention both #DIV/0! and #REF!
	joinedWarnings := strings.Join(ds.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "#DIV/0!") || !strings.Contains(joinedWarnings, "#REF!") {
		t.Fatalf("expected #DIV/0! and #REF! warnings, got: %v", ds.Warnings)
	}
}

func TestLoadWorkbookHeadersDisambiguationFallbackAndRanges(t *testing.T) {
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "Data",
				Cells: map[string]string{
					// Row 1 is a title banner; real headers are on Row 2.
					"A1": "Monthly Report",

					"A2": "Name",
					"B2": "Amount",
					"C2": "Amount", // duplicate header -> Amount_2
					"D2": "",       // empty header WITH data -> ColD
					"E2": "   ",    // whitespace header WITHOUT data -> skipped
					"F2": "amount", // case-insensitive duplicate -> amount_2

					"A3": "Row3",
					"B3": "10",
					"C3": "20",
					"D3": "note3",
					"F3": "30",

					"A4": "Row4",
					"B4": "40",
					"C4": "50",
					"D4": "note4",
					"F4": "60",

					"A5": "Row5",
					"B5": "70",
					"C5": "80",
					"D5": "note5",
					"F5": "90",
				},
			},
		},
	}

	ds, err := LoadWorkbook(wb, LoadOptions{
		HeaderRow: 2,
		RowStart:  3,
		RowEnd:    4,
	})
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}

	wantHeaders := []string{"Name", "Amount", "Amount_2", "ColD", "amount_3"}
	// Note: "amount" collides case-insensitively with "Amount" and "Amount_2", so it becomes "amount_3".
	if !reflect.DeepEqual(ds.Headers, wantHeaders) {
		t.Fatalf("Headers = %#v, want %#v", ds.Headers, wantHeaders)
	}
	if len(ds.Warnings) != 2 {
		t.Fatalf("expected 2 duplicate header warnings, got %v", ds.Warnings)
	}
	if ds.TotalRows != 2 || len(ds.Records) != 2 {
		t.Fatalf("TotalRows=%d len(Records)=%d, want 2", ds.TotalRows, len(ds.Records))
	}
	if ds.Records[0].RowNumber != 3 || ds.Records[0].Values["ColD"] != "note3" {
		t.Fatalf("record 0 = %+v", ds.Records[0])
	}
	if ds.Records[1].RowNumber != 4 || ds.Records[1].Values["amount_3"] != "60" {
		t.Fatalf("record 1 = %+v", ds.Records[1])
	}
}

func TestLoadWorkbookFilterTruncateAndGroupBy(t *testing.T) {
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "GSTInvoices",
				Cells: map[string]string{
					"A1": "InvoiceNo", "B1": "Client", "C1": "Status", "D1": "Item", "E1": "Amount",
					"A2": "INV-101", "B2": "Ocean Co", "C2": "Issued", "D2": "Consulting", "E2": "1000",
					"A3": "INV-101", "B3": "Ocean Co", "C3": "Issued", "D3": "Hosting", "E3": "500",
					"A4": "INV-102", "B4": "Draft Corp", "C4": "Draft", "D4": "Design", "E4": "800",
					"A5": "INV-103", "B5": "Atoll Traders", "C5": "issued", "D5": "Supplies", "E5": "250",
					// Non-contiguous extra line item for INV-101
					"A6": "INV-101", "B6": "Ocean Co", "C6": "Issued", "D6": "GST 8%", "E6": "120",
					"A7": "INV-104", "B7": "Coral Ltd", "C7": "Issued", "D7": "Audit", "E7": "900",
				},
			},
		},
	}

	// Filter + GroupBy
	ds, err := LoadWorkbook(wb, LoadOptions{
		FilterColumn: "status", // case-insensitive header lookup
		FilterValue:  "Issued",
		GroupBy:      "invoice_no", // normalized header lookup
	})
	if err != nil {
		t.Fatalf("LoadWorkbook grouped: %v", err)
	}
	if ds.TotalRows != 6 {
		t.Fatalf("TotalRows = %d, want 6 (all non-empty rows before filter)", ds.TotalRows)
	}
	if ds.Truncated {
		t.Fatal("unexpected truncation")
	}
	if len(ds.Records) != 3 {
		t.Fatalf("len(Records) = %d, want 3 invoices", len(ds.Records))
	}

	// INV-101 should have 3 grouped line items in appearance order.
	inv101 := ds.Records[0]
	if inv101.Index != 0 || inv101.RowNumber != 2 || inv101.Values["InvoiceNo"] != "INV-101" {
		t.Fatalf("inv101 = %+v", inv101)
	}
	if len(inv101.Items) != 3 {
		t.Fatalf("inv101 items = %d, want 3", len(inv101.Items))
	}
	if inv101.Items[0]["Item"] != "Consulting" || inv101.Items[1]["Item"] != "Hosting" || inv101.Items[2]["Item"] != "GST 8%" {
		t.Fatalf("inv101 items = %#v", inv101.Items)
	}
	if ds.Records[1].Values["InvoiceNo"] != "INV-103" || len(ds.Records[1].Items) != 1 {
		t.Fatalf("inv103 = %+v", ds.Records[1])
	}
	if ds.Records[2].Values["InvoiceNo"] != "INV-104" || len(ds.Records[2].Items) != 1 {
		t.Fatalf("inv104 = %+v", ds.Records[2])
	}

	// Truncation with GroupBy: MaxRecords = 2 still attaches row 6 (INV-101) to existing group,
	// while truncating new group INV-104.
	dsTrunc, err := LoadWorkbook(wb, LoadOptions{
		FilterColumn: "Status",
		FilterValue:  "Issued",
		GroupBy:      "InvoiceNo",
		MaxRecords:   2,
	})
	if err != nil {
		t.Fatalf("LoadWorkbook truncated: %v", err)
	}
	if !dsTrunc.Truncated || len(dsTrunc.Records) != 2 || dsTrunc.TotalRows != 6 {
		t.Fatalf("truncated=%v len=%d total=%d", dsTrunc.Truncated, len(dsTrunc.Records), dsTrunc.TotalRows)
	}
	if len(dsTrunc.Records[0].Items) != 3 {
		t.Fatalf("existing group INV-101 should still collect all 3 items, got %d", len(dsTrunc.Records[0].Items))
	}

	// Missing filter / groupBy columns error clearly.
	if _, err := LoadWorkbook(wb, LoadOptions{FilterColumn: "NoSuchCol", FilterValue: "x"}); err == nil {
		t.Fatal("expected error for missing filter column")
	}
	if _, err := LoadWorkbook(wb, LoadOptions{GroupBy: "NoSuchCol"}); err == nil {
		t.Fatal("expected error for missing groupBy column")
	}
	if _, err := LoadWorkbook(wb, LoadOptions{Sheet: "NoSuchSheet"}); err == nil {
		t.Fatal("expected error for missing sheet")
	}
	if _, err := LoadWorkbook(nil, LoadOptions{}); err == nil {
		t.Fatal("expected error for nil workbook")
	}

	// Non-grouped truncation stops scanning remaining rows immediately.
	manyCells := map[string]string{"A1": "ID"}
	for r := 2; r <= 51; r++ {
		manyCells[fmt.Sprintf("A%d", r)] = fmt.Sprintf("R-%d", r)
	}
	manyWB := &spreadsheets.Workbook{Sheets: []*spreadsheets.Sheet{{Name: "Data", Cells: manyCells}}}
	flatTrunc, err := LoadWorkbook(manyWB, LoadOptions{MaxRecords: 3})
	if err != nil {
		t.Fatalf("LoadWorkbook flat truncated: %v", err)
	}
	if !flatTrunc.Truncated || len(flatTrunc.Records) != 3 {
		t.Fatalf("flatTrunc = truncated:%v len:%d", flatTrunc.Truncated, len(flatTrunc.Records))
	}
	if flatTrunc.TotalRows != 4 {
		t.Fatalf("expected early stop at TotalRows=4 (3 records + 1 overflow check), got %d", flatTrunc.TotalRows)
	}

	// Grouped records enforce MaxGroupItems per group.
	grpCells := map[string]string{"A1": "Group", "B1": "Item"}
	for r := 2; r <= MaxGroupItems+6; r++ {
		grpCells[fmt.Sprintf("A%d", r)] = "G1"
		grpCells[fmt.Sprintf("B%d", r)] = fmt.Sprintf("item-%d", r)
	}
	grpWB := &spreadsheets.Workbook{Sheets: []*spreadsheets.Sheet{{Name: "Data", Cells: grpCells}}}
	grpDS, err := LoadWorkbook(grpWB, LoadOptions{GroupBy: "Group"})
	if err != nil {
		t.Fatalf("LoadWorkbook group cap: %v", err)
	}
	if !grpDS.Truncated || len(grpDS.Records) != 1 || len(grpDS.Records[0].Items) != MaxGroupItems {
		t.Fatalf("group cap: truncated=%v records=%d items=%d", grpDS.Truncated, len(grpDS.Records), len(grpDS.Records[0].Items))
	}
	if !strings.Contains(strings.Join(grpDS.Warnings, "\n"), "exceeded") {
		t.Fatalf("expected group item cap warning, got %v", grpDS.Warnings)
	}
}

func TestLoadExternalBytesXLSXCSVAndTSV(t *testing.T) {
	// 1. XLSX round-trip via spreadsheets.WriteXLSX
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "ދިވެހި",
				RTL:  true,
				Cells: map[string]string{
					"A1": "ނަން",
					"B1": "މުސާރަ",
					"C1": "ޖުމްލަ",
					"A2": "މުޙައްމަދު",
					"B2": "15000",
					"C2": "=B2*1.08",
				},
			},
		},
	}
	var xlsxBuf bytes.Buffer
	if err := spreadsheets.WriteXLSX(&xlsxBuf, wb); err != nil {
		t.Fatalf("WriteXLSX: %v", err)
	}
	xlsxDS, err := LoadExternalBytes("payroll.xlsx", xlsxBuf.Bytes(), LoadOptions{})
	if err != nil {
		t.Fatalf("LoadExternalBytes xlsx: %v", err)
	}
	if xlsxDS.Sheet != "ދިވެހި" || len(xlsxDS.Records) != 1 {
		t.Fatalf("xlsxDS = %+v", xlsxDS)
	}
	if xlsxDS.Records[0].Values["ނަން"] != "މުޙައްމަދު" || xlsxDS.Records[0].Values["ޖުމްލަ"] != "16200" {
		t.Fatalf("xlsx record = %#v", xlsxDS.Records[0].Values)
	}

	// 2. CSV with UTF-8 BOM + Thaana + quoted comma + formula-like text kept as text
	csvData := "\xef\xbb\xbfނަން,Address,Note\r\n" +
		"\"އަޙްމަދު, ޢަލީ\",\"Male', Maldives\",=1+1\r\n" +
		"\r\n" +
		"ފާޠިމަތު,Addu,OK\r\n"
	csvDS, err := LoadExternalBytes("/tmp/recipients.csv", []byte(csvData), LoadOptions{})
	if err != nil {
		t.Fatalf("LoadExternalBytes csv: %v", err)
	}
	if csvDS.Sheet != "recipients" {
		t.Fatalf("csv sheet = %q, want recipients", csvDS.Sheet)
	}
	if !reflect.DeepEqual(csvDS.Headers, []string{"ނަން", "Address", "Note"}) {
		t.Fatalf("csv headers = %#v", csvDS.Headers)
	}
	if len(csvDS.Records) != 2 || csvDS.TotalRows != 2 {
		t.Fatalf("csv records = %d, total = %d", len(csvDS.Records), csvDS.TotalRows)
	}
	if csvDS.Records[0].Values["ނަން"] != "އަޙްމަދު, ޢަލީ" {
		t.Fatalf("csv Thaana value = %q", csvDS.Records[0].Values["ނަން"])
	}
	if csvDS.Records[0].Values["Note"] != "=1+1" {
		t.Fatalf("csv formula-like cell should stay literal text, got %q", csvDS.Records[0].Values["Note"])
	}
	if csvDS.Records[1].RowNumber != 4 {
		t.Fatalf("csv row 2 rowNumber = %d, want 4 (blank row 3 skipped)", csvDS.Records[1].RowNumber)
	}

	// 3. TSV
	tsvData := "ID\tRecipient Name\tމަޤާމު\n001\tHassan\tޑިރެކްޓަރ\n"
	tsvDS, err := LoadExternalBytes("staff.TSV", []byte(tsvData), LoadOptions{})
	if err != nil {
		t.Fatalf("LoadExternalBytes tsv: %v", err)
	}
	if len(tsvDS.Records) != 1 || tsvDS.Records[0].Values["މަޤާމު"] != "ޑިރެކްޓަރ" {
		t.Fatalf("tsvDS = %+v", tsvDS)
	}

	// 4. Error cases
	if _, err := LoadExternalBytes("empty.csv", nil, LoadOptions{}); err == nil {
		t.Fatal("expected error for empty data")
	}
	if _, err := LoadExternalBytes("noext", []byte("a,b\n1,2\n"), LoadOptions{}); err == nil {
		t.Fatal("expected error for missing extension")
	}
	if _, err := LoadExternalBytes("data.json", []byte("{}"), LoadOptions{}); err == nil {
		t.Fatal("expected error for unsupported format")
	}
	if _, err := LoadExternalBytes("bad.xlsx", []byte("not a zip"), LoadOptions{}); err == nil {
		t.Fatal("expected error for corrupt xlsx")
	}
}

func TestAutoMapAndResolveRecordValues(t *testing.T) {
	headers := []string{
		"InvoiceNo",
		"Recipient Name",
		"ID No.",
		"Total MVR",
		"ނަން",
		"ފުރިހަމަ ނަން",
		"ނިން",
		"UnusedCol",
	}
	fields := []string{
		"InvoiceNo",      // exact -> matched
		"recipient_name", // normalized -> matched ("Recipient Name")
		"id_no",          // normalized -> matched ("ID No.")
		"amount",         // explicit override -> mapped ("Total MVR")
		"ނަން",           // Thaana exact -> matched ("ނަން", not "ނިން")
		"ފުރިހަމަ_ނަން",  // Thaana normalized -> matched ("ފުރިހަމަ ނަން")
		"missing_field",  // unmapped
		"broken_override",
	}
	explicit := map[string]string{
		"amount":          "total mvr", // case-insensitive explicit match to canonical "Total MVR"
		"broken_override": "DeletedColumn",
	}

	statuses, unused := AutoMap(fields, headers, explicit)
	if len(statuses) != len(fields) {
		t.Fatalf("len(statuses) = %d, want %d", len(statuses), len(fields))
	}

	want := []FieldMappingStatus{
		{Field: "InvoiceNo", Column: "InvoiceNo", Status: MappingMatched},
		{Field: "recipient_name", Column: "Recipient Name", Status: MappingMatched},
		{Field: "id_no", Column: "ID No.", Status: MappingMatched},
		{Field: "amount", Column: "Total MVR", Status: MappingMapped},
		{Field: "ނަން", Column: "ނަން", Status: MappingMatched},
		{Field: "ފުރިހަމަ_ނަން", Column: "ފުރިހަމަ ނަން", Status: MappingMatched},
		{Field: "missing_field", Column: "", Status: MappingUnmapped},
		{Field: "broken_override", Column: "", Status: MappingUnmapped},
	}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatalf("AutoMap statuses:\ngot:  %+v\nwant: %+v", statuses, want)
	}
	if !reflect.DeepEqual(unused, []string{"ނިން", "UnusedCol"}) {
		t.Fatalf("unused = %#v, want [ނިން UnusedCol]", unused)
	}

	rec := Record{
		Index:     0,
		RowNumber: 2,
		Values: map[string]string{
			"InvoiceNo":      "INV-99",
			"Recipient Name": "Zainab",
			"ID No.":         "A123456",
			"Total MVR":      "450.00",
			"ނަން":           "ޒައިނަބު",
			"BlankCol":       "   ",
		},
	}

	resolved, missing := ResolveRecordValues(rec, []string{
		"InvoiceNo",
		"recipient_name",
		"amount",
		"ނަން",
		"BlankCol",
		"unknown",
		"explicitly_blank",
	}, map[string]string{
		"amount":           "Total MVR",
		"explicitly_blank": "",
	})

	if resolved["InvoiceNo"] != "INV-99" ||
		resolved["recipient_name"] != "Zainab" ||
		resolved["amount"] != "450.00" ||
		resolved["ނަން"] != "ޒައިނަބު" ||
		resolved["unknown"] != "" {
		t.Fatalf("resolved = %#v", resolved)
	}
	wantMissing := []string{"BlankCol", "unknown", "explicitly_blank"}
	if !reflect.DeepEqual(missing, wantMissing) {
		t.Fatalf("missing = %#v, want %#v", missing, wantMissing)
	}
}

func TestRenderFilenameSanitizationUnicodeAndCollisions(t *testing.T) {
	// 1. Standard substitution with case-insensitive lookup & dedup of extension.
	got := RenderFilename(
		"{{invoiceno}}_{{ClientName}}.pdf",
		map[string]string{"InvoiceNo": "INV-001", "ClientName": "Ahmed Ali"},
		"invoice", 0, "pdf", nil,
	)
	if got != "INV-001_Ahmed Ali.pdf" {
		t.Fatalf("got %q, want %q", got, "INV-001_Ahmed Ali.pdf")
	}

	// 2. Path traversal attempts must not contain '/', '\', or '..'.
	traversalCases := []struct {
		pattern string
		values  map[string]string
		want    string
	}{
		{"{{Path}}", map[string]string{"Path": "../../etc/passwd"}, "etc_passwd.pdf"},
		{"{{Path}}", map[string]string{"Path": `..\..\Windows\System32`}, "Windows_System32.pdf"},
		{"{{Path}}", map[string]string{"Path": "../../../"}, "invoice-001.pdf"},
		{"{{Path}}", map[string]string{"Path": "..."}, "invoice-001.pdf"},
		{"{{Path}}", map[string]string{"Path": "  ..hidden..  "}, "hidden.pdf"},
	}
	for _, tc := range traversalCases {
		name := RenderFilename(tc.pattern, tc.values, "invoice", 0, ".pdf", nil)
		if name != tc.want {
			t.Errorf("traversal %q => %q, want %q", tc.values["Path"], name, tc.want)
		}
		if strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
			t.Errorf("unsafe traversal output %q", name)
		}
	}

	// 3. Forbidden chars, control chars, null bytes.
	dirty := "A/B\\C:D*E?F\"G<H>I|J\x00K\nL\tM"
	clean := RenderFilename("{{X}}", map[string]string{"X": dirty}, "doc", 0, ".pdf", nil)
	if strings.ContainsAny(clean, `/\:*?"<>|`+"\x00\n\t") {
		t.Fatalf("forbidden characters survived: %q", clean)
	}
	if clean != "A_B_C_D_E_F_G_H_I_J_K_L_M.pdf" {
		t.Fatalf("clean = %q", clean)
	}

	// 4. Windows reserved names (bare, lowercase, with dot suffix, and in fallback).
	for _, res := range []string{"CON", "con", "PRN", "AUX", "NUL", "COM1", "COM9", "LPT1", "LPT9", "CON.txt"} {
		name := RenderFilename("{{X}}", map[string]string{"X": res}, "doc", 0, ".pdf", nil)
		stem := strings.ToUpper(strings.Split(name, ".")[0])
		if windowsReservedNames[stem] {
			t.Errorf("Windows reserved name %q was not neutralized: %q", res, name)
		}
		if !strings.HasSuffix(name, ".pdf") {
			t.Errorf("missing .pdf extension on %q", name)
		}
	}

	// 5. Thaana filenames & UTF-8 rune-safe truncation.
	thaana := RenderFilename("{{Title}}-{{No}}", map[string]string{"Title": "އިންވޮއިސް", "No": "001"}, "doc", 0, ".pdf", nil)
	if thaana != "އިންވޮއިސް-001.pdf" {
		t.Fatalf("thaana = %q", thaana)
	}

	longThaana := strings.Repeat("ދިވެހި", 40) // 240 runes, 480 bytes
	truncThaana := RenderFilename("{{X}}", map[string]string{"X": longThaana}, "doc", 0, ".pdf", nil)
	if !utf8.ValidString(truncThaana) {
		t.Fatalf("truncated Thaana filename is not valid UTF-8: %q", truncThaana)
	}
	baseThaana := strings.TrimSuffix(truncThaana, ".pdf")
	if !strings.HasPrefix(baseThaana, "ދިވެހި") {
		t.Fatalf("expected truncated Thaana prefix, got %q", baseThaana)
	}
	if utf8.RuneCountInString(baseThaana) != MaxFilenameRunes {
		t.Fatalf("truncated Thaana runes = %d, want %d", utf8.RuneCountInString(baseThaana), MaxFilenameRunes)
	}
	if len(baseThaana) > maxFilenameBytes {
		t.Fatalf("truncated Thaana bytes = %d > %d", len(baseThaana), maxFilenameBytes)
	}

	// 4-byte emoji truncation must preserve emoji, stay valid UTF-8, and stay under byte cap.
	longEmoji := strings.Repeat("🎉", 100) // 100 runes, 400 bytes
	truncEmoji := RenderFilename("{{X}}", map[string]string{"X": longEmoji}, "doc", 0, ".pdf", nil)
	if !utf8.ValidString(truncEmoji) {
		t.Fatal("truncated emoji filename is not valid UTF-8")
	}
	baseEmoji := strings.TrimSuffix(truncEmoji, ".pdf")
	if !strings.HasPrefix(baseEmoji, "🎉") {
		t.Fatalf("expected truncated emoji prefix, got %q", baseEmoji)
	}
	if len(baseEmoji) != maxFilenameBytes || utf8.RuneCountInString(baseEmoji) != maxFilenameBytes/4 {
		t.Fatalf("truncated emoji = %d bytes / %d runes, want %d bytes / %d runes",
			len(baseEmoji), utf8.RuneCountInString(baseEmoji), maxFilenameBytes, maxFilenameBytes/4)
	}

	// 6. Fallback numbering when empty pattern or all placeholders empty.
	fb := RenderFilename("", nil, "letter", 4, ".pdf", nil)
	if fb != "letter-005.pdf" {
		t.Fatalf("fallback = %q, want letter-005.pdf", fb)
	}
	fbMissing := RenderFilename("{{Missing}}", map[string]string{}, "", 0, ".docx", nil)
	if fbMissing != "document-001.docx" {
		t.Fatalf("fallback default = %q, want document-001.docx", fbMissing)
	}

	// 7. Collision deduplication (including case-insensitive and pre-existing -2).
	used := map[string]int{}
	f1 := RenderFilename("{{N}}", map[string]string{"N": "Report"}, "doc", 0, ".pdf", used)
	f2 := RenderFilename("{{N}}", map[string]string{"N": "Report-2"}, "doc", 1, ".pdf", used)
	f3 := RenderFilename("{{N}}", map[string]string{"N": "Report"}, "doc", 2, ".pdf", used)
	f4 := RenderFilename("{{N}}", map[string]string{"N": "REPORT"}, "doc", 3, ".pdf", used)

	gotNames := []string{f1, f2, f3, f4}
	wantNames := []string{"Report.pdf", "Report-2.pdf", "Report-3.pdf", "REPORT-4.pdf"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("collisions:\ngot:  %#v\nwant: %#v", gotNames, wantNames)
	}

	// 8. Unicode Cf bidi-override characters (e.g. U+202E RLO) are stripped.
	bidiName := RenderFilename("{{X}}", map[string]string{"X": "invoice\u202efdp.exe"}, "doc", 0, ".pdf", nil)
	if strings.ContainsRune(bidiName, '\u202e') || bidiName != "invoicefdp.exe.pdf" {
		t.Fatalf("bidi override survived sanitization: %q", bidiName)
	}
	onlyCf := RenderFilename("{{X}}", map[string]string{"X": "\u202e\u200f\u2066"}, "doc", 0, ".\u202epdf", nil)
	if onlyCf != "doc-001.pdf" {
		t.Fatalf("Cf-only filename = %q, want doc-001.pdf", onlyCf)
	}
}
