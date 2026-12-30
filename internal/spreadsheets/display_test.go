package spreadsheets

import (
	"math"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestCurrencySymbol(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want string
	}{
		{"", "MVR "},
		{"   ", "MVR "},
		{"MVR", "MVR "},
		{"mvr", "MVR "},
		{" MVR ", "MVR "},
		{"USD", "$"},
		{"usd", "$"},
		{" USD ", "$"},
		{"EUR", "EUR "},
		{"GBP", "GBP "},
		{"£", "£ "},
		{"Rf", "Rf "},
		{"€", "€ "},
	}
	for _, tc := range tests {
		if got := CurrencySymbol(tc.in); got != tc.want {
			t.Errorf("CurrencySymbol(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatValueNonNumbers(t *testing.T) {
	t.Parallel()
	currencyStyle := Style{Format: "currency", Currency: "MVR"}
	dateStyle := Style{Format: "date"}

	tests := []struct {
		name  string
		val   Value
		style Style
		want  string
	}{
		{"empty general", Value{}, Style{}, ""},
		{"empty styled", Value{}, currencyStyle, ""},
		{"text general", Text("hello"), Style{}, "hello"},
		{"text thaana", Text("ދިވެހި"), currencyStyle, "ދިވެހި"},
		{"error div0", Error(ErrDiv0), currencyStyle, "#DIV/0!"},
		{"error value", Error(ErrValue), dateStyle, "#VALUE!"},
		{"bool true", Bool(true), currencyStyle, "TRUE"},
		{"bool false", Bool(false), dateStyle, "FALSE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatValue(tc.val, tc.style); got != tc.want {
				t.Errorf("FormatValue(%+v, %+v) = %q, want %q", tc.val, tc.style, got, tc.want)
			}
		})
	}
}

func TestFormatValueNumbers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		num   float64
		style Style
		want  string
	}{
		// General / empty format (matches format.ts: ignores style.Decimals).
		{"empty format int", 1500, Style{}, "1500"},
		{"general format decimal", 1234.5, Style{Format: "general"}, "1234.5"},
		{"general ignores decimals", 12.345, Style{Format: "general", Decimals: intPtr(1)}, "12.345"},
		{"general float noise", 0.1 + 0.2, Style{Format: "general"}, "0.3"},
		{"general negative zero", math.Copysign(0, -1), Style{}, "0"},
		{"unknown format fallback", 42.5, Style{Format: "custom"}, "42.5"},

		// Number format with grouping and decimals.
		{"number default 2 decimals", 1500, Style{Format: "number"}, "1,500.00"},
		{"number thousands grouping", 1234567.89, Style{Format: "number"}, "1,234,567.89"},
		{"number 3 digits no comma", 999.5, Style{Format: "number"}, "999.50"},
		{"number 6 digits", 123456, Style{Format: "number", Decimals: intPtr(0)}, "123,456"},
		{"number 9 digits", 1000000000, Style{Format: "number", Decimals: intPtr(0)}, "1,000,000,000"},
		{"number negative", -1500.5, Style{Format: "number"}, "-1,500.50"},
		{"number negative rounds to zero", -0.001, Style{Format: "number", Decimals: intPtr(2)}, "0.00"},
		{"number zero", 0, Style{Format: "number"}, "0.00"},
		{"number zero 0 decimals", 0, Style{Format: "number", Decimals: intPtr(0)}, "0"},
		{"number decimals clamped low", 12.6, Style{Format: "number", Decimals: intPtr(-3)}, "13"},
		{"number decimals clamped high", 1.5, Style{Format: "number", Decimals: intPtr(15)}, "1.5000000000"},

		// Half-away-from-zero rounding matching JS Number.prototype.toFixed.
		{"round half up 0.5", 0.5, Style{Format: "number", Decimals: intPtr(0)}, "1"},
		{"round half up 2.5", 2.5, Style{Format: "number", Decimals: intPtr(0)}, "3"},
		{"round half up 1.25", 1.25, Style{Format: "number", Decimals: intPtr(1)}, "1.3"},
		{"round half up 0.125", 0.125, Style{Format: "number", Decimals: intPtr(2)}, "0.13"},
		{"round half up 12.345", 12.345, Style{Format: "number", Decimals: intPtr(2)}, "12.35"},
		{"round exact ieee 1.005", 1.005, Style{Format: "number", Decimals: intPtr(2)}, "1.00"},
		{"round negative half away", -2.5, Style{Format: "number", Decimals: intPtr(0)}, "-3"},
		{"round carry across integer", 999.999, Style{Format: "number", Decimals: intPtr(2)}, "1,000.00"},

		// Percent format (matches format.ts: default 2 decimals, no thousands commas).
		{"percent default", 0.125, Style{Format: "percent"}, "12.50%"},
		{"percent 1 decimal", 0.125, Style{Format: "percent", Decimals: intPtr(1)}, "12.5%"},
		{"percent 0 decimals", 0.125, Style{Format: "percent", Decimals: intPtr(0)}, "13%"},
		{"percent negative", -0.25, Style{Format: "percent", Decimals: intPtr(1)}, "-25.0%"},
		{"percent negative rounds to zero", -0.00001, Style{Format: "percent", Decimals: intPtr(2)}, "0.00%"},
		{"percent large no commas", 12.345, Style{Format: "percent", Decimals: intPtr(2)}, "1234.50%"},
		{"percent zero", 0, Style{Format: "percent"}, "0.00%"},
		{"percent float addition", 0.1 + 0.2, Style{Format: "percent", Decimals: intPtr(2)}, "30.00%"},

		// Currency format: MVR (default), USD, custom symbols, negatives.
		{"currency default MVR", 1500, Style{Format: "currency"}, "MVR 1,500.00"},
		{"currency explicit MVR", 1500, Style{Format: "currency", Currency: "MVR"}, "MVR 1,500.00"},
		{"currency lowercase mvr", 1500.5, Style{Format: "currency", Currency: "mvr"}, "MVR 1,500.50"},
		{"currency negative MVR", -1500, Style{Format: "currency", Currency: "MVR"}, "-MVR 1,500.00"},
		{"currency negative MVR rounds to zero", -0.001, Style{Format: "currency", Currency: "MVR"}, "MVR 0.00"},
		{"currency MVR 0 decimals", 1500, Style{Format: "currency", Currency: "MVR", Decimals: intPtr(0)}, "MVR 1,500"},
		{"currency USD", 1500, Style{Format: "currency", Currency: "USD"}, "$1,500.00"},
		{"currency lowercase usd", 1234567.89, Style{Format: "currency", Currency: "usd"}, "$1,234,567.89"},
		{"currency negative USD", -1500, Style{Format: "currency", Currency: "USD"}, "-$1,500.00"},
		{"currency negative USD rounds to zero", -0.004, Style{Format: "currency", Currency: "USD"}, "$0.00"},
		{"currency custom EUR", 1500, Style{Format: "currency", Currency: "EUR"}, "EUR 1,500.00"},
		{"currency negative custom EUR", -1500, Style{Format: "currency", Currency: "EUR"}, "-EUR 1,500.00"},
		{"currency custom symbol pound", 99.5, Style{Format: "currency", Currency: "£"}, "£ 99.50"},
		{"currency custom symbol Rf", -250, Style{Format: "currency", Currency: "Rf", Decimals: intPtr(0)}, "-Rf 250"},

		// Date format (Excel serial bounds: 1 <= n < 2958466).
		{"date 2025-01-01", 45658, Style{Format: "date"}, "2025-01-01"},
		{"date fractional time truncated", 45658.75, Style{Format: "date"}, "2025-01-01"},
		{"date lower bound 1", 1, Style{Format: "date"}, "1900-01-01"},
		{"date 1900-02-28", 59, Style{Format: "date"}, "1900-02-28"},
		{"date 1900-02-29 leap bug", 60, Style{Format: "date"}, "1900-02-29"},
		{"date 1900-03-01", 61, Style{Format: "date"}, "1900-03-01"},
		{"date upper bound 2958465", 2958465, Style{Format: "date"}, "9999-12-31"},
		{"date below lower bound 0", 0, Style{Format: "date"}, "0"},
		{"date negative", -5, Style{Format: "date"}, "-5"},
		{"date at exclusive upper bound", 2958466, Style{Format: "date"}, "2958466"},

		// Non-finite numbers do not panic.
		{"nan general", math.NaN(), Style{}, "NaN"},
		{"pos inf currency", math.Inf(1), Style{Format: "currency", Currency: "USD"}, "+Inf"},
		{"neg inf date", math.Inf(-1), Style{Format: "date"}, "-Inf"},
		{"percent overflow", 1e308, Style{Format: "percent"}, "+Inf%"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatValue(Number(tc.num), tc.style); got != tc.want {
				t.Errorf("FormatValue(Number(%v), %+v) = %q, want %q", tc.num, tc.style, got, tc.want)
			}
		})
	}
}

func TestFormatCell(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Invoices", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{
		"A1": "1000",
		"A2": "500",
		"A3": "=SUM(A1:A2)",
		"B1": "=-A3",
		"B2": "=A2/A3",
		"B3": "=B4+14",
		"B4": "2025-03-01",
		"C1": "=1/0",
		"C2": "=A1>A2",
		"C3": "=A1<A2",
		"D1": `="Paid"`,
		"D2": "=D3",
		"D3": "=D2",
	}
	sheet.Styles = map[string]Style{
		"A3": {Format: "currency", Currency: "MVR"},
		"B1": {Format: "currency", Currency: "USD"},
		"B2": {Format: "percent", Decimals: intPtr(1)},
		"B3": {Format: "date"},
		"B4": {Format: "date"},
		"C1": {Format: "currency", Currency: "MVR"},
		"C2": {Format: "number"},
	}
	e := NewEvaluator(wb)

	tests := []struct {
		ref  string
		want string
	}{
		{"A1", "1000"},
		{"A3", "MVR 1,500.00"},
		{"B1", "-$1,500.00"},
		{"B2", "33.3%"},
		{"B3", "2025-03-15"},
		{"B4", "2025-03-01"},
		{"C1", "#DIV/0!"},
		{"C2", "TRUE"},
		{"C3", "FALSE"},
		{"D1", "Paid"},
		{"D2", "#CYCLE!"},
		{"E1", ""}, // empty cell
	}
	for _, tc := range tests {
		cell, err := ParseCell(tc.ref)
		if err != nil {
			t.Fatalf("ParseCell(%q): %v", tc.ref, err)
		}
		if got := FormatCell(e, 0, cell); got != tc.want {
			t.Errorf("FormatCell(sheet=0, %s) = %q, want %q", tc.ref, got, tc.want)
		}
	}

	// Safety / bounds checks must not panic and must return "".
	if got := FormatCell(nil, 0, Cell{0, 0}); got != "" {
		t.Errorf("nil evaluator = %q, want empty", got)
	}
	if got := FormatCell(&Evaluator{}, 0, Cell{0, 0}); got != "" {
		t.Errorf("nil workbook = %q, want empty", got)
	}
	if got := FormatCell(e, -1, Cell{0, 0}); got != "" {
		t.Errorf("negative sheet = %q, want empty", got)
	}
	if got := FormatCell(e, 5, Cell{0, 0}); got != "" {
		t.Errorf("out-of-range sheet = %q, want empty", got)
	}
	if got := FormatCell(e, 0, Cell{-1, 0}); got != "" {
		t.Errorf("negative row = %q, want empty", got)
	}
	if got := FormatCell(e, 0, Cell{0, -1}); got != "" {
		t.Errorf("negative col = %q, want empty", got)
	}
	if got := FormatCell(e, 0, Cell{MaxRows, 0}); got != "" {
		t.Errorf("overflow row = %q, want empty", got)
	}
	if got := FormatCell(e, 0, Cell{0, MaxColumns}); got != "" {
		t.Errorf("overflow col = %q, want empty", got)
	}

	// Nil sheet entry and nil Styles map.
	wbWithNil := &Workbook{Sheets: []*Sheet{nil, {Name: "Bare", Cells: map[string]string{"A1": "42"}}}}
	eNil := NewEvaluator(wbWithNil)
	if got := FormatCell(eNil, 0, Cell{0, 0}); got != "" {
		t.Errorf("nil sheet entry = %q, want empty", got)
	}
	if got := FormatCell(eNil, 1, Cell{0, 0}); got != "42" {
		t.Errorf("nil Styles map cell = %q, want 42", got)
	}
}

func TestFormatNumberWithSpec(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		num    float64
		spec   string
		want   string
		wantOK bool
	}{
		{"currency MVR", 1500, "currency:MVR", "MVR 1,500.00", true},
		{"currency USD", 1500, "currency:USD", "$1,500.00", true},
		{"currency negative USD", -1500.5, "currency:USD", "-$1,500.50", true},
		{"currency negative MVR", -1500, "currency:MVR", "-MVR 1,500.00", true},
		{"currency default", 250, "currency", "MVR 250.00", true},
		{"currency custom EUR", 1500, "currency:EUR", "EUR 1,500.00", true},
		{"currency custom preserves case", 1500, "currency:Rf", "Rf 1,500.00", true},
		{"currency with decimals", 1500, "currency:MVR:0", "MVR 1,500", true},
		{"currency USD with decimals", -99.9, "currency:USD:0", "-$100", true},
		{"number default", 1500, "number", "1,500.00", true},
		{"number:0", 1500.6, "number:0", "1,501", true},
		{"number:2", 1500, "number:2", "1,500.00", true},
		{"number:4", 3.14159, "number:4", "3.1416", true},
		{"number:12 clamped to 10", 1.5, "number:12", "1.5000000000", true},
		{"percent default", 0.125, "percent", "12.50%", true},
		{"percent:0", 0.125, "percent:0", "13%", true},
		{"percent:1", 0.125, "percent:1", "12.5%", true},
		{"percent negative", -0.05, "percent:1", "-5.0%", true},
		{"date:iso", 45658, "date:iso", "2025-01-01", true},
		{"date bare", 45658, "date", "2025-01-01", true},
		{"date:ISO uppercase", 45658, "date:ISO", "2025-01-01", true},
		{"general", 1234.5, "general", "1234.5", true},
		{"case insensitive & trimmed", 1500, "  CURRENCY:usd  ", "$1,500.00", true},

		// Invalid or non-numeric specs return ("", false).
		{"empty", 100, "", "", false},
		{"whitespace", 100, "   ", "", false},
		{"unknown text transform", 100, "upper", "", false},
		{"unknown spec", 100, "foobar", "", false},
		{"number missing decimals", 100, "number:", "", false},
		{"number negative decimals", 100, "number:-1", "", false},
		{"number non-digit decimals", 100, "number:abc", "", false},
		{"number plus decimals", 100, "number:+2", "", false},
		{"percent float decimals", 0.5, "percent:1.5", "", false},
		{"currency empty arg", 100, "currency:", "", false},
		{"currency bad decimals", 100, "currency:MVR:bad", "", false},
		{"date unknown subformat", 45658, "date:us", "", false},
		{"date empty subformat", 45658, "date:", "", false},
		{"general with arg", 100, "general:2", "", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FormatNumberWithSpec(tc.num, tc.spec)
			if ok != tc.wantOK || got != tc.want {
				t.Errorf("FormatNumberWithSpec(%v, %q) = (%q, %v), want (%q, %v)",
					tc.num, tc.spec, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
