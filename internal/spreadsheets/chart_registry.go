package spreadsheets

//go:generate go run ./chartgen

// ChartRegistryVersion tracks native bindings. External platform
// comparisons stay in the coverage ledger until tested independently.
const ChartRegistryVersion = 1

type ChartOptions struct {
	RowSeries   bool     `json:"rowSeries"`
	Stacking    []string `json:"stacking,omitempty"`
	Elapsed     bool     `json:"elapsed"`
	ValueScale  bool     `json:"valueScale"`
	PointColors bool     `json:"pointColors"`
	Disjoint    bool     `json:"disjoint"`
}

type ChartCapability struct {
	Options ChartOptions `json:"options"`
	Value   string       `json:"value"`
	Label   string       `json:"label"`
	Family  string       `json:"family"`
	Variant string       `json:"variant"`
	Roles   []string     `json:"roles"`
}

func StageChart(kind string) bool { return kind == "waterfall" || kind == "funnel" }

func DistributionChart(kind string) bool {
	return kind == "histogram" || kind == "pareto" || kind == "box"
}

func GraphChart(kind string) bool {
	return kind == "network" || kind == "sankey" || kind == "alluvial" || kind == "chord"
}

func MapChart(kind string) bool {
	return kind == "geomap" || kind == "markermap" || kind == "arcmap"
}

func HierarchyChart(kind string) bool {
	return kind == "treemap" || kind == "sunburst"
}

func ChartCapabilities() []ChartCapability {
	entries := []ChartCapability{
		{ChartOptions{}, "column", "Column", "comparison", "grouped", []string{"category?", "value+"}},
		{ChartOptions{}, "line", "Line", "series", "categorical", []string{"category?", "value+"}},
		{ChartOptions{}, "pie", "Pie", "composition", "single", []string{"category?", "weight"}},
		{ChartOptions{}, "combo", "Combo", "mixed", "dual-axis", []string{"category?", "value+"}},
		{ChartOptions{}, "horizontal", "Bar", "comparison", "horizontal", []string{"category?", "value+"}},
		{ChartOptions{}, "area", "Area", "series", "area", []string{"category?", "value+"}},
		{ChartOptions{}, "step", "Stepped area", "series", "stepped", []string{"category?", "value+"}},
		{ChartOptions{}, "doughnut", "Doughnut", "composition", "ring", []string{"category?", "weight"}},
		{ChartOptions{}, "scatter", "Scatter", "xy", "points", []string{"x", "y"}},
		{ChartOptions{}, "radar", "Radar", "multivariate", "spokes", []string{"category", "value+"}},
		{ChartOptions{}, "stock", "Stock", "markets", "ohlc", []string{"category", "volume?", "open?", "high", "low", "close"}},
		{ChartOptions{}, "waterfall", "Waterfall", "contributions", "running", []string{"category?", "change"}},
		{ChartOptions{}, "funnel", "Funnel", "stages", "ordered", []string{"category?", "level"}},
		{ChartOptions{}, "histogram", "Histogram", "distribution", "frequency", []string{"value"}},
		{ChartOptions{}, "pareto", "Pareto", "distribution", "cumulative", []string{"value"}},
		{ChartOptions{}, "box", "Box and whisker", "distribution", "quartiles", []string{"value+"}},
		{ChartOptions{}, "bubble", "Bubble", "xy", "area", []string{"x", "y", "size"}},
		{ChartOptions{}, "network", "Network", "graph", "network", []string{"source", "target", "weight?"}},
		{ChartOptions{}, "sankey", "Sankey", "graph", "flow", []string{"source", "target", "weight"}},
		{ChartOptions{}, "alluvial", "Alluvial", "graph", "stages", []string{"stage+", "weight"}},
		{ChartOptions{}, "chord", "Chord", "graph", "chord", []string{"source", "target", "weight"}},
		{ChartOptions{}, "geomap", "Projection map", "map", "choropleth", []string{"key", "value?"}},
		{ChartOptions{}, "markermap", "Marker map", "map", "markers", []string{"lat", "lon", "value?", "label?"}},
		{ChartOptions{}, "arcmap", "Arc map", "map", "arcs", []string{"fromLat", "fromLon", "toLat", "toLon", "weight?"}},
		{ChartOptions{}, "treemap", "Treemap", "hierarchy", "treemap", []string{"id", "parent?", "value", "label?"}},
		{ChartOptions{}, "sunburst", "Sunburst", "hierarchy", "sunburst", []string{"id", "parent?", "value", "label?"}},
	}
	for i, item := range entries {
		opts := &entries[i].Options
		opts.Disjoint = !xyChart(item.Value)
		opts.RowSeries = opts.Disjoint && item.Value != "combo" && !DistributionChart(item.Value) && !StageChart(item.Value) && !GraphChart(item.Value) && !MapChart(item.Value) && !HierarchyChart(item.Value) && item.Value != "stock" && item.Value != "radar"
		switch item.Value {
		case "line", "column", "horizontal", "area", "step":
			opts.Stacking = []string{"grouped", "stacked", "percent"}
		case "combo":
			opts.Stacking = []string{"grouped", "stacked"}
		}
		opts.Elapsed = item.Value == "line" || item.Value == "area" || item.Value == "step"
		opts.ValueScale = item.Value == "line" || item.Value == "column" || item.Value == "horizontal" || item.Value == "area"
		opts.PointColors = item.Value == "column" || item.Value == "horizontal" || item.Value == "pie" || item.Value == "doughnut"
	}
	return entries
}

func supportedChartType(kind string) bool {
	for _, item := range ChartCapabilities() {
		if item.Value == kind {
			return true
		}
	}
	return false
}
