package mailmerge

import (
	"reflect"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/spreadsheets"
)

func TestLoadWorkbookDefaultFormatterUsesSpreadsheetStyles(t *testing.T) {
	two := 2
	one := 1
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "Data",
				Cells: map[string]string{
					"A1": "Name",
					"B1": "Salary",
					"C1": "TaxRate",
					"D1": "HireDate",
					"A2": "އަހުމަދު",
					"B2": "15250.5",
					"C2": "0.15",
					"D2": "46037", // 2026-01-15
				},
				Styles: map[string]spreadsheets.Style{
					"B2": {Format: "currency", Currency: "MVR", Decimals: &two},
					"C2": {Format: "percent", Decimals: &one},
					"D2": {Format: "date"},
				},
			},
		},
	}

	ds, err := LoadWorkbook(wb, LoadOptions{})
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}
	if len(ds.Records) != 1 {
		t.Fatalf("len(Records) = %d, want 1", len(ds.Records))
	}
	r := ds.Records[0]
	if r.Values["Salary"] != "MVR 15,250.50" {
		t.Fatalf("Salary = %q, want MVR 15,250.50", r.Values["Salary"])
	}
	if r.Values["TaxRate"] != "15.0%" {
		t.Fatalf("TaxRate = %q, want 15.0%%", r.Values["TaxRate"])
	}
	if r.Values["HireDate"] != "2026-01-15" {
		t.Fatalf("HireDate = %q, want 2026-01-15", r.Values["HireDate"])
	}
}

func TestResolveTypedValues(t *testing.T) {
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "Invoices",
				Cells: map[string]string{
					"A1": "Client Name",
					"B1": "Amount",
					"C1": "Discount",
					"D1": "Issued",
					"E1": "ISO Date",
					"F1": "Notes",

					"A2": "Aminath",
					"B2": "12500.5",
					"C2": "0.125",
					"D2": "46037", // Excel serial 2026-01-15
					"E2": "2026-03-05",
					"F2": "",
				},
			},
		},
	}

	ds, err := LoadWorkbook(wb, LoadOptions{})
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}

	fields := []docmodel.MergeFieldInfo{
		{Name: "client_name"},
		{Name: "total", Format: "currency:MVR"},
		{Name: "usd_total", Format: "currency:USD"},
		{Name: "qty_fmt", Format: "number:2"},
		{Name: "discount", Format: "percent:1"},
		{Name: "issued_dv", Format: "date:dv"},
		{Name: "issued_long", Format: "date:long"},
		{Name: "issued_iso", Format: "date:iso"},
		{Name: "iso_dv", Format: "date:dv"},
		{Name: "notes", Default: "N/A"},
		{Name: "unmapped_with_default", Default: "Fallback"},
		{Name: "missing_col"},
	}

	mapping := map[string]string{
		"total":       "Amount",
		"usd_total":   "Amount",
		"qty_fmt":     "Amount",
		"issued_dv":   "Issued",
		"issued_long": "Issued",
		"issued_iso":  "Issued",
		"iso_dv":      "ISO Date",
	}

	vals, missing := ResolveTypedValues(ds.Records[0], fields, mapping)

	want := map[string]string{
		"client_name":           "Aminath",
		"total":                 "MVR 12,500.50",
		"usd_total":             "$12,500.50",
		"qty_fmt":               "12,500.50",
		"discount":              "12.5%",
		"issued_dv":             "15 ޖަނަވަރީ 2026",
		"issued_long":           "15 January 2026",
		"issued_iso":            "2026-01-15",
		"iso_dv":                "5 މާރިޗު 2026",
		"notes":                 "N/A",
		"unmapped_with_default": "Fallback",
		"missing_col":           "",
	}
	for k, wv := range want {
		if vals[k] != wv {
			t.Errorf("values[%q] = %q, want %q", k, vals[k], wv)
		}
	}
	if !reflect.DeepEqual(missing, []string{"missing_col"}) {
		t.Fatalf("missing = %#v, want [missing_col]", missing)
	}
}
