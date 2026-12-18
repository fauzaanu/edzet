package mailmerge

import (
	"fmt"
	"reflect"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/spreadsheets"
)

func TestFieldResolverMatchesResolveTypedValues(t *testing.T) {
	headers := []string{"Full Name", "Amount_Due", "Due Date", "Rate", "Extra"}
	fields := []docmodel.MergeFieldInfo{
		{Name: "full_name"},
		{Name: "amount", Format: "currency:MVR"},
		{Name: "due_date", Format: "date:iso"},
		{Name: "rate", Format: "percent:1"},
		{Name: "missing_col"},
		{Name: "with_default", Default: "N/A"},
	}
	mapping := map[string]string{
		"amount": "Amount_Due",
	}
	records := []Record{
		{
			Index:  2,
			Values: map[string]string{"Full Name": "Amina", "Amount_Due": "1500", "Due Date": "2026-05-01", "Rate": "0.125", "Extra": "x"},
			RawValues: map[string]spreadsheets.Value{
				"Amount_Due": {Kind: spreadsheets.KindNumber, Num: 1500},
				"Due Date":   {Kind: spreadsheets.KindNumber, Num: 46143},
				"Rate":       {Kind: spreadsheets.KindNumber, Num: 0.125},
			},
			Styles: map[string]spreadsheets.Style{
				"Due Date": {Format: "date"},
			},
		},
		{
			Index:  3,
			Values: map[string]string{"Full Name": "", "Amount_Due": "0", "Due Date": "", "Rate": "", "Extra": ""},
		},
	}

	compiled := CompileFieldResolver(headers, fields, mapping)
	for _, rec := range records {
		gotVals, gotMissing := compiled.Resolve(rec)
		wantVals, wantMissing := ResolveTypedValues(rec, fields, mapping)
		if !reflect.DeepEqual(gotVals, wantVals) || !reflect.DeepEqual(gotMissing, wantMissing) {
			t.Fatalf("row %d mismatch:\ngot  vals=%v missing=%v\nwant vals=%v missing=%v", rec.Index, gotVals, gotMissing, wantVals, wantMissing)
		}
	}
}

func TestWarningSet(t *testing.T) {
	var ws WarningSet
	ws.Add("row 1: missing")
	ws.Add("")
	ws.Add("row 1: missing")
	ws.AddAll("row 2: empty", "row 1: missing", "row 3: skip")
	want := []string{"row 1: missing", "row 2: empty", "row 3: skip"}
	if !reflect.DeepEqual(ws.List(), want) {
		t.Fatalf("WarningSet = %v, want %v", ws.List(), want)
	}
}

func BenchmarkMailMergeResolve1000Rows(b *testing.B) {
	headers := make([]string, 20)
	for i := range headers {
		headers[i] = fmt.Sprintf("Column Header %02d", i)
	}
	fields := make([]docmodel.MergeFieldInfo, 15)
	for i := range fields {
		fields[i] = docmodel.MergeFieldInfo{Name: fmt.Sprintf("column_header_%02d", i)}
	}
	records := make([]Record, 1000)
	for r := range records {
		vals := make(map[string]string, len(headers))
		for c, h := range headers {
			if (r+c)%17 != 0 {
				vals[h] = fmt.Sprintf("val-%d-%d", r, c)
			}
		}
		records[r] = Record{Index: r + 2, Values: vals}
	}

	b.Run("ResolveTypedValues_PerRecord", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var ws WarningSet
			for _, rec := range records {
				_, miss := ResolveTypedValues(rec, fields, nil)
				for _, m := range miss {
					ws.Add(fmt.Sprintf("row %d: %s", rec.Index, m))
				}
			}
		}
	})

	b.Run("CompileFieldResolver_Hoisted", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			resolver := CompileFieldResolver(headers, fields, nil)
			var ws WarningSet
			for _, rec := range records {
				_, miss := resolver.Resolve(rec)
				for _, m := range miss {
					ws.Add(fmt.Sprintf("row %d: %s", rec.Index, m))
				}
			}
		}
	})
}
