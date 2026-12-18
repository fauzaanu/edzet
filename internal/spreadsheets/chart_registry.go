package spreadsheets

//go:generate go run ./chartgen

// ChartCapability describes implemented native bindings. External platform
// comparisons stay in the coverage ledger until tested independently.
type ChartCapability struct {
	Value   string   `json:"value"`
	Label   string   `json:"label"`
	Family  string   `json:"family"`
	Variant string   `json:"variant"`
	Roles   []string `json:"roles"`
}

func ChartCapabilities() []ChartCapability {
	return []ChartCapability{
		{"column", "Column", "comparison", "grouped", []string{"category?", "value+"}},
		{"line", "Line", "series", "categorical", []string{"category?", "value+"}},
		{"pie", "Pie", "composition", "single", []string{"category?", "weight"}},
		{"combo", "Combo", "mixed", "dual-axis", []string{"category?", "value+"}},
		{"horizontal", "Bar", "comparison", "horizontal", []string{"category?", "value+"}},
		{"area", "Area", "series", "area", []string{"category?", "value+"}},
		{"step", "Stepped area", "series", "stepped", []string{"category?", "value+"}},
		{"doughnut", "Doughnut", "composition", "ring", []string{"category?", "weight"}},
		{"scatter", "Scatter", "xy", "points", []string{"x", "y"}},
		{"bubble", "Bubble", "xy", "area", []string{"x", "y", "size"}},
	}
}

func supportedChartType(kind string) bool {
	for _, item := range ChartCapabilities() {
		if item.Value == kind {
			return true
		}
	}
	return false
}
