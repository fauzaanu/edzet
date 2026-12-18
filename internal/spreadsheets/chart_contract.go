package spreadsheets

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const ChartSchema = 2

// Upgrade in memory only. The legacy flag lets the inspector describe changed
// extraction semantics until the user has reviewed and saved the chart.
func migrateCharts(sheet *Sheet) {
	for i := range sheet.Charts {
		c := &sheet.Charts[i]
		if c.Schema != 0 && c.Schema != 1 {
			continue
		}
		if c.Type == "bar" {
			c.Type = "column"
		}
		c.Schema = ChartSchema
		c.Legacy = true
	}
}

func chartVersion(c Chart) error {
	if c.Schema < 0 || c.Schema > ChartSchema {
		return fmt.Errorf("chart %q uses unsupported schema %d. Open read-only or upgrade Edzet", c.ID, c.Schema)
	}
	return nil
}

// CheckChartVersions also runs against the saved revision. A client unaware
// of a newer chart cannot bypass the guard by omitting it from a replacement.
func (w *Workbook) CheckChartVersions() error {
	for _, s := range w.Sheets {
		if s == nil {
			continue
		}
		if err := checkSheetVersions(s.Analyses, s.Charts, s.Dashboards, s.Stories); err != nil {
			return err
		}
	}
	return nil
}

// CheckChartVersions checks chart, analysis, dashboard, and story versions from
// frontmatter metadata without decoding cell bodies.
func (m Meta) CheckChartVersions() error {
	for _, s := range m.Sheets {
		if err := checkSheetVersions(s.Analyses, s.Charts, s.Dashboards, s.Stories); err != nil {
			return err
		}
	}
	return nil
}

func checkSheetVersions(analyses []AnalysisSpec, charts []Chart, dashboards []DashboardSpec, stories []StorySpec) error {
	for _, a := range analyses {
		if a.Schema != AnalysisSchema || (a.Engine != "" && a.Engine != AnalysisEngine) {
			return fmt.Errorf("unsupported analysis schema %d or engine %q", a.Schema, a.Engine)
		}
	}
	for _, c := range charts {
		if err := chartVersion(c); err != nil {
			return err
		}
	}
	for _, d := range dashboards {
		if d.Schema < 0 || d.Schema > DashboardSchema {
			return fmt.Errorf("dashboard %q uses unsupported schema %d. Open read-only or upgrade Edzet", d.ID, d.Schema)
		}
	}
	for _, st := range stories {
		if st.Schema < 0 || st.Schema > StorySchema {
			return fmt.Errorf("story %q uses unsupported schema %d. Open read-only or upgrade Edzet", st.ID, st.Schema)
		}
	}
	return nil
}

func selectedColumn(columns []int, col int) bool {
	return columns == nil || slices.Contains(columns, col)
}
func ValidateChart(c Chart) error {
	if err := chartVersion(c); err != nil {
		return err
	}
	if strings.TrimSpace(c.ID) == "" || len(c.ID) > 256 || !utf8.ValidString(c.ID) {
		return fmt.Errorf("chart.id must contain 1 to 256 UTF-8 bytes")
	}
	if !supportedChartType(c.Type) && !(c.Type == "bar" && c.Schema < ChartSchema) {
		return fmt.Errorf("unsupported chart.type %q", c.Type)
	}
	if err := c.validateOrientation(); err != nil {
		return err
	}
	switch c.Headers {
	case "", "auto", "first", "none":
	default:
		return fmt.Errorf("chart.headers must be auto, first or none")
	}
	for _, v := range []string{c.Title, c.Description, c.PrimaryTitle, c.SecondaryTitle} {
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > MaxCellText {
			return fmt.Errorf("chart title and description must be valid UTF-8 up to %d characters", MaxCellText)
		}
	}
	for k := range c.Extra {
		switch k {
		case "hierarchy", "map", "graph", "radar", "market", "subtotals", "distribution", "extend", "id", "type", "range", "title", "schema", "headers", "description", "legacy", "primaryTitle", "secondaryTitle", "series", "stacking", "spacing", "hideMarkers", "theme", "points", "scale", "sourceSheet", "orientation":
			return fmt.Errorf("chart extension conflicts with %q", k)
		}
	}
	// A valid large rectangle must survive load and save even if it exceeds
	// the interactive rendering budget. Only enumerate disjoint bindings here.
	r, err := ParseRange(c.Range)
	var columns []int
	if strings.Contains(c.Range, ",") {
		r, columns, err = parseChartSource(c.Range)
	}
	if err != nil {
		return fmt.Errorf("chart.range: %w", err)
	}
	if xyChart(c.Type) && strings.Contains(c.Range, ",") {
		return fmt.Errorf("XY charts use one rectangle with explicit X and Y columns")
	}
	for _, s := range c.Series {
		if !selectedColumn(columns, ColumnIndex(s.Column)) {
			return fmt.Errorf("series column %q is outside the chart binding", s.Column)
		}
	}
	if c.SourceSheet != "" {
		if err := (&Workbook{}).ValidateSheetName(c.SourceSheet, -1); err != nil {
			return fmt.Errorf("chart.sourceSheet: %w", err)
		}
	}
	if c.HideMarkers && c.Type != "line" {
		return fmt.Errorf("hideMarkers requires a line chart")
	}
	if c.Spacing != "" {
		if c.Type != "line" && c.Type != "area" && c.Type != "step" {
			return fmt.Errorf("spacing requires a line or area chart")
		}
		if c.Spacing != "category" && c.Spacing != "elapsed" {
			return fmt.Errorf("spacing must be category or elapsed")
		}
		if c.Spacing == "elapsed" && c.Orientation == "rows" && r.Rows() < 2 {
			return fmt.Errorf("elapsed spacing requires a date row and a value row")
		}
		if c.Spacing == "elapsed" && c.Orientation != "rows" && r.Cols() < 2 {
			return fmt.Errorf("elapsed spacing requires a date column and a value column")
		}
	}
	if c.Stacking != "" {
		switch c.Type {
		case "combo":
			if c.Stacking == "percent" {
				return fmt.Errorf("combo charts support stacked areas or grouped marks")
			}
		case "horizontal", "column", "area", "step", "line":
		default:
			return fmt.Errorf("chart.stacking is unavailable for %s", c.Type)
		}
		switch c.Stacking {
		case "grouped", "stacked", "percent":
		default:
			return fmt.Errorf("chart.stacking must be grouped, stacked or percent")
		}
	}
	if err := c.Scale.Validate(c.Type, c.Stacking); err != nil {
		return err
	}
	if err := c.validateStyle(r, columns); err != nil {
		return err
	}
	if c.Type == "radar" {
		n := r.Cols()
		if columns != nil {
			n = len(columns)
		}
		if n < 2 || n > MaxRadarSeries+1 {
			return fmt.Errorf("radar needs a leading label column and 1 to %d values", MaxRadarSeries)
		}
		switch c.Radar {
		case "", "plain", "markers", "filled":
		default:
			return fmt.Errorf("radar must be plain, markers or filled")
		}
	} else if c.Radar != "" {
		return fmt.Errorf("radar style requires a radar chart")
	}
	if err := c.validateGraph(); err != nil {
		return err
	}
	if err := c.validateHierarchy(); err != nil {
		return err
	}
	if err := c.validateMap(); err != nil {
		return err
	}
	if err := c.validateMarket(); err != nil {
		return err
	}
	if len(c.Subtotals) != 0 && c.Type != "waterfall" {
		return fmt.Errorf("subtotals require a waterfall")
	}
	if StageChart(c.Type) {
		n := r.Cols()
		if columns != nil {
			n = len(columns)
		}
		if n > 2 {
			return fmt.Errorf("stages require a single value column and optional preceding category")
		}
		if len(c.Subtotals) > MaxChartStages {
			return fmt.Errorf("select at most %d subtotals", MaxChartStages)
		}
		seen := map[string]bool{}
		for _, ref := range c.Subtotals {
			cell, err := ParseCell(ref)
			if err != nil || cell.String() != ref || seen[ref] || cell.Col != r.End.Col || cell.Row < r.Start.Row || !c.Extend && cell.Row > r.End.Row {
				return fmt.Errorf("use distinct subtotal cells from the value column")
			}
			seen[ref] = true
		}
	}
	if err := c.validateDistribution(); err != nil {
		return err
	}
	return validateSeries(c, r)
}

func validateSheetCharts(sheet *Sheet) error {
	ids := map[string]bool{}
	for i, c := range sheet.Charts {
		if ids[c.ID] {
			return fmt.Errorf("duplicate chart.id %q", c.ID)
		}
		ids[c.ID] = true
		// Deleting all source cells leaves a repairable card, never a new binding.
		if c.Range == "#REF!" {
			c.Range = "A1:B1"
			if c.Type == "stock" {
				c.Range = "A1:D2"
				c.Market = &MarketOptions{High: "B", Low: "C", Close: "D"}
			}
			if GraphChart(c.Type) {
				c.Range = "A1:C2"
				if c.Type == "alluvial" {
					c.Graph = &GraphOptions{Stages: []string{"A", "B"}, Weight: "C"}
				} else {
					c.Graph = &GraphOptions{Source: "A", Target: "B", Weight: "C"}
				}
			}
			if HierarchyChart(c.Type) {
				c.Range = "A1:C2"
				c.Hierarchy = &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}
			}
			if MapChart(c.Type) {
				switch c.Type {
				case "geomap":
					c.Range = "A1:B2"
					c.Map = &MapOptions{Preset: DefaultMapPreset, Key: "A", Value: "B"}
				case "markermap":
					c.Range = "A1:B2"
					c.Map = &MapOptions{Preset: DefaultMapPreset, Lat: "A", Lon: "B"}
				case "arcmap":
					c.Range = "A1:D2"
					c.Map = &MapOptions{Preset: DefaultMapPreset, FromLat: "A", FromLon: "B", ToLat: "C", ToLon: "D"}
				}
			}
			if DistributionChart(c.Type) {
				c.Range = "A1:A2"
			}
			if c.Orientation == "rows" {
				c.Range = "A1:A2"
			}
			if xyChart(c.Type) {
				c.Range = "A1:C1"
			}
			c.Series = nil
			c.Subtotals = nil
			if c.Type == "combo" {
				c.Stacking = ""
			}
			c.Points = nil
		}
		if err := ValidateChart(c); err != nil {
			return fmt.Errorf("charts[%d]: %w", i, err)
		}
	}
	return nil
}
