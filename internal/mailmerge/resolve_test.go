package mailmerge

import (
	"reflect"
	"strings"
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

	// Values are canonical unformatted strings (ISO dates, raw numbers, scaled
	// percentages) and empty/unmapped fields are omitted so each token
	// occurrence in docmodel/DOCX applies its own format and default fallback.
	want := map[string]string{
		"client_name": "Aminath",
		"total":       "12500.5",
		"usd_total":   "12500.5",
		"qty_fmt":     "12500.5",
		"discount":    "12.5%",
		"issued_dv":   "2026-01-15",
		"issued_long": "2026-01-15",
		"issued_iso":  "2026-01-15",
		"iso_dv":      "2026-03-05",
	}
	for k, wv := range want {
		if vals[k] != wv {
			t.Errorf("values[%q] = %q, want %q", k, vals[k], wv)
		}
	}
	for _, emptyKey := range []string{"notes", "unmapped_with_default", "missing_col"} {
		if got, exists := vals[emptyKey]; exists || got != "" {
			t.Errorf("values[%q] = %q (exists=%v), want absent/empty", emptyKey, got, exists)
		}
	}
	if !reflect.DeepEqual(missing, []string{"missing_col"}) {
		t.Fatalf("missing = %#v, want [missing_col]", missing)
	}
}

func TestResolveTypedValuesMultiOccurrenceFormatsAndDefaults(t *testing.T) {
	two := 2
	wb := &spreadsheets.Workbook{
		Sheets: []*spreadsheets.Sheet{
			{
				Name: "Data",
				Cells: map[string]string{
					"A1": "Issued",
					"B1": "Amount",
					"C1": "Notes",
					"A2": "46037",   // 2026-01-15
					"B2": "12500.5", // styled as MVR in sheet
					"C2": "",
				},
				Styles: map[string]spreadsheets.Style{
					"A2": {Format: "date"},
					"B2": {Format: "currency", Currency: "MVR", Decimals: &two},
				},
			},
		},
	}

	ds, err := LoadWorkbook(wb, LoadOptions{})
	if err != nil {
		t.Fatalf("LoadWorkbook: %v", err)
	}

	body := "DV: {{issued | date:dv}} / ISO: {{issued | date:iso}} / Long: {{issued | date:long}}\n\n" +
		"MVR: {{amount | currency:MVR}} / USD: {{amount | currency:USD}} / Num: {{amount | number:0}}\n\n" +
		"N1: {{notes | default=\"First\"}} / N2: {{notes | default=\"Second\"}}\n"
	doc := docmodel.Parse(body, docmodel.Layout{Dialect: 2}, docmodel.Options{})
	fields := docmodel.ExtractMergeFields(doc)
	vals, missing := ResolveTypedValues(ds.Records[0], fields, nil)
	if len(missing) != 0 {
		t.Fatalf("unexpected missing: %v", missing)
	}

	res := docmodel.Resolve(doc, docmodel.ResolveBase{})
	rendered, warns := docmodel.HTML(res, docmodel.HTMLOptions{MergeValues: vals, WarnUnresolvedMerge: true})
	if len(warns) != 0 {
		t.Fatalf("unexpected HTML warnings: %+v", warns)
	}
	for _, want := range []string{
		"15 <span class=\"ez-th\" lang=\"dv\">ޖަނަވަރީ</span> 2026",
		"2026-01-15",
		"15 January 2026",
		"MVR 12,500.50",
		"$12,500.50",
		"12,501",
		"First",
		"Second",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered HTML missing %q:\n%s", want, rendered)
		}
	}
}
