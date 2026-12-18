package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

// Keep a response below one 256 KiB bridge page, leaving room for envelopes.
const maxChartResponse = 224 << 10

// MapPatch mirrors spreadsheets.MapOptions with pointer camera fields so partial
// map patches preserve saved centerLon, centerLat, zoom, and tolerance unless
// explicitly supplied.
type MapPatch struct {
	Preset         string   `json:"preset,omitempty"`
	AssetPath      string   `json:"assetPath,omitempty"`
	AssetHash      string   `json:"assetHash,omitempty"`
	DatasetVersion string   `json:"datasetVersion,omitempty"`
	Attribution    string   `json:"attribution,omitempty"`
	License        string   `json:"license,omitempty"`
	Source         string   `json:"source,omitempty"`
	IDProperty     string   `json:"idProperty,omitempty"`
	NameProperty   string   `json:"nameProperty,omitempty"`
	Key            string   `json:"key,omitempty"`
	Value          string   `json:"value,omitempty"`
	Category       string   `json:"category,omitempty"`
	Label          string   `json:"label,omitempty"`
	Lat            string   `json:"lat,omitempty"`
	Lon            string   `json:"lon,omitempty"`
	Size           string   `json:"size,omitempty"`
	FromKey        string   `json:"fromKey,omitempty"`
	ToKey          string   `json:"toKey,omitempty"`
	FromLat        string   `json:"fromLat,omitempty"`
	FromLon        string   `json:"fromLon,omitempty"`
	ToLat          string   `json:"toLat,omitempty"`
	ToLon          string   `json:"toLon,omitempty"`
	Weight         string   `json:"weight,omitempty"`
	Directed       bool     `json:"directed,omitempty"`
	Projection     string   `json:"projection,omitempty"`
	CenterLon      *float64 `json:"centerLon,omitempty"`
	CenterLat      *float64 `json:"centerLat,omitempty"`
	Zoom           *float64 `json:"zoom,omitempty"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	Tolerance      *float64 `json:"tolerance,omitempty"`
	ScaleMode      string   `json:"scaleMode,omitempty"`
	ClusterRadius  float64  `json:"clusterRadius,omitempty"`
}

func (m *MapPatch) toOptions() *spreadsheets.MapOptions {
	if m == nil {
		return nil
	}
	out := &spreadsheets.MapOptions{
		Preset:         m.Preset,
		AssetPath:      m.AssetPath,
		AssetHash:      m.AssetHash,
		DatasetVersion: m.DatasetVersion,
		Attribution:    m.Attribution,
		License:        m.License,
		Source:         m.Source,
		IDProperty:     m.IDProperty,
		NameProperty:   m.NameProperty,
		Key:            m.Key,
		Value:          m.Value,
		Category:       m.Category,
		Label:          m.Label,
		Lat:            m.Lat,
		Lon:            m.Lon,
		Size:           m.Size,
		FromKey:        m.FromKey,
		ToKey:          m.ToKey,
		FromLat:        m.FromLat,
		FromLon:        m.FromLon,
		ToLat:          m.ToLat,
		ToLon:          m.ToLon,
		Weight:         m.Weight,
		Directed:       m.Directed,
		Projection:     m.Projection,
		Width:          m.Width,
		Height:         m.Height,
		ScaleMode:      m.ScaleMode,
		ClusterRadius:  m.ClusterRadius,
	}
	if m.CenterLon != nil {
		out.CenterLon = *m.CenterLon
	}
	if m.CenterLat != nil {
		out.CenterLat = *m.CenterLat
	}
	if m.Zoom != nil {
		out.Zoom = *m.Zoom
	}
	if m.Tolerance != nil {
		out.Tolerance = *m.Tolerance
	}
	return out
}

func (m *MapPatch) hasBindingOrSource() bool {
	if m == nil {
		return false
	}
	return m.toOptions().HasBindingOrSource()
}

// ChartChange never accepts arbitrary object merges. Pointer fields distinguish
// leaving a property alone from explicitly clearing its value.
type ChartChange struct {
	Hierarchy      *spreadsheets.HierarchyOptions    `json:"hierarchy,omitempty" jsonschema:"Hierarchy role bindings and layout options for treemap and sunburst charts: id, value, optional parent or pathSep, optional label, sort (source, descending, ascending) and drill-down rootId."`
	Map            *MapPatch                         `json:"map,omitempty" jsonschema:"Offline map options, geometry source (preset or project-relative assetPath), role bindings (geomap: key and optional value/category/label; markermap: lat+lon or key plus optional value/category/label/size; arcmap: fromLat+fromLon+toLat+toLon or fromKey+toKey plus optional weight/category/label/directed), and persisted camera (projection, centerLon, centerLat, zoom, width, height, tolerance, scaleMode, clusterRadius)."`
	Graph          *spreadsheets.GraphOptions        `json:"graph,omitempty" jsonschema:"Graph role bindings and layout options. Network, sankey and chord bind source, target and weight (optional for network) plus optional nodeRange, nodeSheet, nodeId and nodeLabel; network also accepts layout (force, radial, packed), seed, iterations and directed; chord accepts directed. Alluvial binds 2 to 64 ordered stages and weight."`
	Radar          *string                           `json:"radar,omitempty" jsonschema:"Radar style plain, markers or filled. Incomplete series remain unfilled."`
	Market         *spreadsheets.MarketOptions       `json:"market,omitempty" jsonschema:"Map stock high, low and close plus optional open and volume to uppercase field letters. The first field labels observations. Candles require open."`
	Subtotals      *[]string                         `json:"subtotals,omitempty" jsonschema:"Replace the waterfall subtotal value cell references. The values must agree with accumulated changes. Empty array clears."`
	Distribution   *spreadsheets.DistributionOptions `json:"distribution,omitempty" jsonschema:"Histogram or Pareto bins, width, edges, binning (width or frequency), underflow and overflow. Box quartiles inclusive or exclusive, showMean, meanLine and hideOutliers. Empty object resets."`
	Extend         *bool                             `json:"extend,omitempty" jsonschema:"Grow beyond the selected range until the first completely empty record. Formulas count as occupied."`
	Orientation    *string                           `json:"orientation,omitempty" jsonschema:"columns (default) or rows. Rows require one rectangle with series in rows and observations in columns."`
	SourceSheet    *string                           `json:"sourceSheet,omitempty" jsonschema:"Source sheet in the same workbook. Empty resets to the chart owner."`
	Scale          *spreadsheets.ChartScale          `json:"scale,omitempty" jsonschema:"Replace value axis settings. Send an empty object to restore automatic limits and formatting."`
	Theme          *string                           `json:"theme,omitempty" jsonschema:"classic, ocean or ember palette. Empty restores the default."`
	Points         *[]spreadsheets.ChartPoint        `json:"points,omitempty" jsonschema:"Replace point colors keyed by value column and unique category. An empty list resets all."`
	Spacing        *string                           `json:"spacing,omitempty" jsonschema:"category or elapsed, using ascending dates in the first column for lines and areas"`
	HideMarkers    *bool                             `json:"hideMarkers,omitempty" jsonschema:"Hide connected line markers while retaining isolated values"`
	Stacking       *string                           `json:"stacking,omitempty" jsonschema:"grouped, stacked or percent. Stack signs separately. Combo stacks only area series on each axis and does not accept percent."`
	PrimaryTitle   *string                           `json:"primaryTitle,omitempty"`
	SecondaryTitle *string                           `json:"secondaryTitle,omitempty"`
	Series         []SeriesPatch                     `json:"series,omitempty" jsonschema:"Patch only named combo columns. Omitted fields keep their values."`
	Op             string                            `json:"op" jsonschema:"create, patch, bind, clone, reorder or delete"`
	ChartID        string                            `json:"chartId" jsonschema:"Target ID. For create or clone supply a new unique ID"`
	SourceID       string                            `json:"sourceId,omitempty" jsonschema:"Existing chart ID for clone"`
	Position       *int                              `json:"position,omitempty" jsonschema:"Zero-based destination for reorder, create or clone"`
	Type           *string                           `json:"type,omitempty" jsonschema:"Native chart type from the capability registry"`
	Range          *string                           `json:"range,omitempty" jsonschema:"Local A1 range or ascending spans with the same rows such as A1:A10,C1:D10"`
	Headers        *string                           `json:"headers,omitempty" jsonschema:"auto, first or none"`
	Title          *string                           `json:"title,omitempty"`
	Description    *string                           `json:"description,omitempty" jsonschema:"Accessible short description"`
}

type ChartPreviewRequest struct {
	ChartTarget
	Version  int              `json:"version" jsonschema:"Expected spreadsheet document version"`
	Changes  []ChartChange    `json:"changes,omitempty" jsonschema:"Chart operations in order. At most sixteen total changes."`
	Analyses []AnalysisChange `json:"analyses,omitempty" jsonschema:"Save, replace or delete recipes after previewing with run_analysis"`
}

type ChartApplyRequest struct {
	ChartPreviewRequest
	PreviewHash    string `json:"previewHash" jsonschema:"From preview_chart for these exact changes"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"Unique request key. Reuse only for an identical retry"`
}

type ChartDelta struct {
	Op      string                     `json:"op"`
	ChartID string                     `json:"chartId"`
	Before  *spreadsheets.Chart        `json:"before,omitempty"`
	After   *spreadsheets.Chart        `json:"after,omitempty"`
	From    *int                       `json:"from,omitempty"`
	To      *int                       `json:"to,omitempty"`
	Profile *spreadsheets.ChartPreview `json:"profile,omitempty"`
}

type ChartPlan struct {
	Analyses       []AnalysisDelta `json:"analyses,omitempty"`
	ID             string          `json:"id"`
	Sheet          string          `json:"sheet"`
	Version        int             `json:"version"`
	Changes        []ChartDelta    `json:"changes"`
	PreviewHash    string          `json:"previewHash"`
	EstimatedCells int             `json:"estimatedCells"`
}

// Both preview and commit work on a fresh private workbook. Never mutate a
// live sheet while validation or source extraction can still fail.
func planChartChanges(ctx context.Context, doc model.Document, wb *spreadsheets.Workbook, sheet *spreadsheets.Sheet, in ChartPreviewRequest) (ChartPlan, error) {
	if in.Version != doc.Version {
		return ChartPlan{}, chartConflict()
	}
	if n := len(in.Changes) + len(in.Analyses); n < 1 || n > 16 {
		return ChartPlan{}, invalid("provide 1 to 16 changes")
	}
	if err := wb.CheckChartVersions(); err != nil {
		return ChartPlan{}, invalid("%s", err)
	}
	initial := slices.Clone(sheet.Charts)
	initialAnalyses := slices.Clone(sheet.Analyses)
	out := ChartPlan{Changes: []ChartDelta{}, ID: doc.ID, Sheet: sheet.Name, Version: doc.Version}
	if err := planAnalysisChanges(ctx, wb, sheet, in, &out); err != nil {
		return ChartPlan{}, err
	}
	encodedPlan, err := json.Marshal(out)
	if err != nil || len(encodedPlan) > maxChartResponse {
		return ChartPlan{}, invalid("reduce the number or size of analysis recipes")
	}
	size := len(encodedPlan)
	for i, change := range in.Changes {
		if err := ctx.Err(); err != nil {
			return ChartPlan{}, err
		}
		delta, err := change.apply(sheet)
		if err != nil {
			return ChartPlan{}, invalid("changes[%d]: %s", i, err)
		}
		if delta.After != nil && change.Op != "reorder" {
			delta.Profile, err = spreadsheets.PreviewChartContext(ctx, wb, sheet, *delta.After)
			if err != nil {
				return ChartPlan{}, invalid("changes[%d]: %s", i, err)
			}
			if (delta.After.Type == "pie" || delta.After.Type == "doughnut") && delta.Profile.Included > 1024 {
				return ChartPlan{}, invalid("changes[%d]: select at most 1024 pie weights", i)
			}
			delta.Profile = delta.Profile.ProfileOnly()
			out.EstimatedCells += delta.Profile.Cells
		}
		encoded, err := json.Marshal(delta)
		if err != nil {
			return ChartPlan{}, err
		}
		size += len(encoded)
		if size > maxChartResponse {
			return ChartPlan{}, invalid("chart preview is too large, use fewer changes or a narrower range")
		}
		out.Changes = append(out.Changes, delta)
	}
	if reflect.DeepEqual(initialAnalyses, sheet.Analyses) && (reflect.DeepEqual(initial, sheet.Charts) || len(initial) == 0 && len(sheet.Charts) == 0) {
		return ChartPlan{}, invalid("the batch makes no chart changes")
	}
	// The normalized plan includes source fingerprints, diagnostics, identities
	// and order. Bind the exact operations too, even if two normalize alike.
	data, err := json.Marshal(struct {
		Plan     ChartPlan
		Changes  []ChartChange
		Analyses []AnalysisChange `json:"analyses,omitempty"`
	}{out, in.Changes, in.Analyses})
	if err != nil {
		return ChartPlan{}, err
	}
	out.PreviewHash = fmt.Sprintf("%x", sha256.Sum256(data))
	return out, nil
}

func chartConflict() error {
	return &model.Error{Code: model.ErrConflict, Message: "the spreadsheet or chart preview changed, read the latest version and preview again"}
}

func (w *Workspace) PreviewChart(ctx context.Context, request ChartPreviewRequest) (ChartPlan, error) {
	doc, wb, sheet, err := w.chartSource(ctx, request.ChartTarget)
	if err != nil {
		return ChartPlan{}, err
	}
	return planChartChanges(w.withMapAssetLoader(ctx, doc.ProjectID), doc, wb, sheet, request)
}

func (change ChartChange) apply(sheet *spreadsheets.Sheet) (ChartDelta, error) {
	delta := ChartDelta{Op: change.Op, ChartID: change.ChartID}
	idx := chartIndex(sheet, change.ChartID)
	add := change.Op == "create" || change.Op == "clone"
	if add && idx >= 0 {
		return delta, fmt.Errorf("chartId is already in use")
	}
	if !add && idx < 0 {
		return delta, fmt.Errorf("chartId was not found in this sheet")
	}
	if change.Op != "clone" && change.SourceID != "" {
		return delta, fmt.Errorf("sourceId is only valid for clone")
	}
	if !add && change.Op != "reorder" && change.Position != nil {
		return delta, fmt.Errorf("position needs a reorder operation")
	}
	pos := idx
	var chart spreadsheets.Chart
	if add {
		chart = spreadsheets.Chart{Schema: spreadsheets.ChartSchema, Headers: "auto"}
		if change.Op == "clone" {
			source := chartIndex(sheet, change.SourceID)
			if source < 0 {
				return delta, fmt.Errorf("sourceId was not found")
			}
			chart = sheet.Charts[source]
		}
		chart.ID = change.ChartID
		pos = len(sheet.Charts)
	} else {
		before := sheet.Charts[idx]
		delta.Before = &before
		delta.From = &idx
		chart = before
	}
	if change.Position != nil {
		pos = *change.Position
		if pos < 0 || pos > len(sheet.Charts) || !add && pos == len(sheet.Charts) {
			return delta, fmt.Errorf("position is outside the chart list")
		}
	}
	if (change.Op == "delete" || change.Op == "reorder" || change.Op == "bind") && (change.Hierarchy != nil || change.Map != nil || change.Graph != nil || change.Radar != nil || change.Market != nil || change.Subtotals != nil || change.Distribution != nil || change.Scale != nil || change.Theme != nil || change.Points != nil || change.Spacing != nil || change.HideMarkers != nil || change.Stacking != nil || change.PrimaryTitle != nil || change.SecondaryTitle != nil || len(change.Series) > 0) {
		return delta, fmt.Errorf("%s cannot change series properties", change.Op)
	}
	switch change.Op {
	case "reorder", "delete":
		if change.Extend != nil || change.Orientation != nil || change.SourceSheet != nil || change.Type != nil || change.Title != nil || change.Description != nil || change.Range != nil || change.Headers != nil {
			return delta, fmt.Errorf("%s cannot change chart properties", change.Op)
		}
		if change.Op == "reorder" && change.Position == nil {
			return delta, fmt.Errorf("reorder requires position")
		}
		sheet.Charts = slices.Delete(sheet.Charts, idx, idx+1)
		if change.Op == "delete" {
			return delta, nil
		}
	case "create", "patch", "clone", "bind":
		if change.Op == "bind" && (change.Range == nil || change.Type != nil || change.Title != nil || change.Description != nil) {
			return delta, fmt.Errorf("bind requires range and accepts only extend, orientation, sourceSheet and headers alongside it")
		}
		if change.Type != nil && chart.Type != *change.Type {
			chart.Type = *change.Type
			chart.Hierarchy = nil
			chart.Map = nil
			chart.Graph = nil
			chart.Distribution = nil
			chart.Radar = ""
			chart.Market = nil
			chart.Subtotals = nil
			if spreadsheets.DistributionChart(chart.Type) || spreadsheets.StageChart(chart.Type) || spreadsheets.GraphChart(chart.Type) || spreadsheets.MapChart(chart.Type) || spreadsheets.HierarchyChart(chart.Type) || chart.Type == "stock" || chart.Type == "radar" {
				chart.Stacking = ""
				chart.Orientation = ""
			}
			if chart.Scale.Validate(chart.Type, chart.Stacking) != nil {
				chart.Scale = nil
			}
			switch chart.Type {
			case "column", "horizontal", "pie", "doughnut":
			default:
				chart.Points = nil
			}
			if chart.Type != "line" {
				chart.HideMarkers = false
			}
			if chart.Type != "line" && chart.Type != "area" && chart.Type != "step" {
				chart.Spacing = ""
			}
			if chart.Type == "pie" || chart.Type == "doughnut" || chart.Type == "combo" || chart.Type == "scatter" || chart.Type == "bubble" {
				chart.Stacking = ""
			}
			chart.Series = nil
			if chart.Type != "combo" && chart.Type != "scatter" && chart.Type != "bubble" {
				chart.PrimaryTitle = ""
				chart.SecondaryTitle = ""
			}
		}
		if change.Map != nil {
			if change.Op == "patch" && chart.Map != nil && !change.Map.hasBindingOrSource() {
				merged := chart.Map.Clone()
				if change.Map.Projection != "" {
					merged.Projection = change.Map.Projection
				}
				if change.Map.CenterLon != nil {
					merged.CenterLon = *change.Map.CenterLon
				}
				if change.Map.CenterLat != nil {
					merged.CenterLat = *change.Map.CenterLat
				}
				if change.Map.Zoom != nil {
					merged.Zoom = *change.Map.Zoom
				}
				if change.Map.Tolerance != nil {
					merged.Tolerance = *change.Map.Tolerance
				}
				if change.Map.Width != 0 {
					merged.Width = change.Map.Width
				}
				if change.Map.Height != 0 {
					merged.Height = change.Map.Height
				}
				if change.Map.ScaleMode != "" {
					merged.ScaleMode = change.Map.ScaleMode
				}
				if change.Map.ClusterRadius != 0 {
					merged.ClusterRadius = change.Map.ClusterRadius
				}
				if change.Map.Attribution != "" {
					merged.Attribution = change.Map.Attribution
				}
				if change.Map.Source != "" {
					merged.Source = change.Map.Source
				}
				if change.Map.License != "" {
					merged.License = change.Map.License
				}
				if change.Map.DatasetVersion != "" {
					merged.DatasetVersion = change.Map.DatasetVersion
				}
				chart.Map = merged
			} else {
				chart.Map = change.Map.toOptions()
			}
		}
		if change.Hierarchy != nil {
			chart.Hierarchy = change.Hierarchy.Clone()
		}
		if change.Graph != nil {
			chart.Graph = change.Graph.Clone()
		}
		if change.Radar != nil {
			chart.Radar = *change.Radar
		}
		if change.Market != nil {
			m := *change.Market
			chart.Market = &m
		}
		if change.Subtotals != nil {
			chart.Subtotals = slices.Clone(*change.Subtotals)
		}
		if change.Distribution != nil {
			chart.Distribution = change.Distribution.Clone()
		}
		if change.Scale != nil {
			chart.Scale = change.Scale.Clone()
			if *change.Scale == (spreadsheets.ChartScale{}) {
				chart.Scale = nil
			}
		}
		if change.Theme != nil {
			chart.Theme = *change.Theme
		}
		if change.Points != nil {
			chart.Points = slices.Clone(*change.Points)
		}
		if change.Spacing != nil {
			chart.Spacing = *change.Spacing
		}
		if change.HideMarkers != nil {
			chart.HideMarkers = *change.HideMarkers
		}
		if change.Stacking != nil {
			chart.Stacking = *change.Stacking
		}
		if change.Extend != nil {
			chart.Extend = *change.Extend
		}
		if change.Orientation != nil {
			chart.Orientation = *change.Orientation
		}
		if change.SourceSheet != nil {
			chart.SourceSheet = *change.SourceSheet
		}
		if change.Range != nil {
			chart.Range = *change.Range
		}
		if change.Title != nil {
			chart.Title = *change.Title
		}
		if change.Description != nil {
			chart.Description = *change.Description
		}
		if change.Headers != nil {
			chart.Headers = *change.Headers
		}
		if change.PrimaryTitle != nil {
			chart.PrimaryTitle = *change.PrimaryTitle
		}
		if change.SecondaryTitle != nil {
			chart.SecondaryTitle = *change.SecondaryTitle
		}
		if err := patchSeries(&chart, change.Series); err != nil {
			return delta, err
		}
		chart.Legacy = false
		if err := spreadsheets.ValidateChart(chart); err != nil {
			return delta, err
		}
		if !add {
			sheet.Charts[idx] = chart
		}
	default:
		return delta, fmt.Errorf("unsupported op %q", change.Op)
	}
	if add || change.Op == "reorder" {
		sheet.Charts = slices.Insert(sheet.Charts, pos, chart)
	}
	delta.After = &chart
	delta.To = &pos
	return delta, nil
}

type SeriesPatch struct {
	XColumn     *string  `json:"xColumn,omitempty" jsonschema:"X column for scatter or bubble"`
	SizeColumn  *string  `json:"sizeColumn,omitempty" jsonschema:"Nonnegative bubble area column"`
	HideMarkers *bool    `json:"hideMarkers,omitempty"`
	Column      string   `json:"column" jsonschema:"Absolute source column letters such as C"`
	Mark        *string  `json:"mark,omitempty" jsonschema:"column, line or area for combo. points, straight or smooth for XY"`
	Axis        *string  `json:"axis,omitempty" jsonschema:"primary or secondary"`
	Color       *string  `json:"color,omitempty" jsonschema:"Hex color or empty for inherited"`
	Trend       *bool    `json:"trend,omitempty" jsonschema:"Linear fit on category positions"`
	Error       *float64 `json:"error,omitempty" jsonschema:"Constant absolute error on each side, zero to disable"`
	Reset       bool     `json:"reset,omitempty"`
}

func patchSeries(c *spreadsheets.Chart, patches []SeriesPatch) error {
	if len(patches) == 0 {
		return nil
	}
	if len(patches) > spreadsheets.MaxChartSeries || (c.Type != "combo" && c.Type != "scatter" && c.Type != "bubble") {
		return fmt.Errorf("series requires a combo, scatter or bubble chart with up to %d series", spreadsheets.MaxChartSeries)
	}
	c.Series = slices.Clone(c.Series)
	seen := map[string]bool{}
	for _, p := range patches {
		if seen[p.Column] {
			return fmt.Errorf("duplicate series patch for %s", p.Column)
		}
		seen[p.Column] = true
		i := slices.IndexFunc(c.Series, func(s spreadsheets.ChartSeries) bool { return s.Column == p.Column })
		if p.Reset {
			if i < 0 || p.XColumn != nil || p.SizeColumn != nil || p.HideMarkers != nil || p.Mark != nil || p.Axis != nil || p.Color != nil || p.Trend != nil || p.Error != nil {
				return fmt.Errorf("reset requires an existing override and no other series properties")
			}
			c.Series = slices.Delete(c.Series, i, i+1)
			continue
		}
		if i < 0 {
			i = len(c.Series)
			c.Series = append(c.Series, spreadsheets.ChartSeries{Column: p.Column})
		}
		s := &c.Series[i]
		if p.XColumn != nil {
			s.XColumn = *p.XColumn
		}
		if p.SizeColumn != nil {
			s.SizeColumn = *p.SizeColumn
		}
		if p.HideMarkers != nil {
			s.HideMarkers = *p.HideMarkers
		}
		if p.Mark != nil {
			s.Mark = *p.Mark
		}
		if p.Axis != nil {
			s.Axis = *p.Axis
		}
		if p.Color != nil {
			s.Color = *p.Color
		}
		if p.Trend != nil {
			s.Trend = *p.Trend
		}
		if p.Error != nil {
			s.Error = *p.Error
		}
	}
	return nil
}
