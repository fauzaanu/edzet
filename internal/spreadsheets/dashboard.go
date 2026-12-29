package spreadsheets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	DashboardSchema               = 1
	StorySchema                   = 1
	MaxDashboardsPerSheet         = 32
	MaxStoriesPerSheet            = 32
	MaxDashboardPanels            = 32
	MaxDashboardControls          = 32
	MaxCrossFilterLinks           = 64
	MaxCrossFilterEdges           = 256
	MaxStorySteps                 = 64
	MaxDashboardResponseBytes     = 224 << 10
	MaxDashboardTablePageSize     = 100
	DefaultDashboardTablePageSize = 25
	maxControlDistinctValues      = 256
	maxPanelBrushValues           = 32
)

// DashboardSpec is a portable, versioned dashboard definition persisted on a sheet.
// Generated evaluations and session selections never overwrite saved defaults.
type DashboardSpec struct {
	Schema      int                `json:"schema" yaml:"schema"`
	ID          string             `json:"id" yaml:"id"`
	Title       string             `json:"title,omitempty" yaml:"title,omitempty"`
	Description string             `json:"description,omitempty" yaml:"description,omitempty"`
	Panels      []DashboardPanel   `json:"panels" yaml:"panels"`
	Controls    []DashboardControl `json:"controls,omitempty" yaml:"controls,omitempty"`
	Links       []CrossFilterLink  `json:"links,omitempty" yaml:"links,omitempty"`
	Defaults    SelectionState     `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	Extra       map[string]any     `json:"extra,omitempty" yaml:",inline"`
}

// GaugeThreshold defines one ordered threshold band on a gauge tile.
type GaugeThreshold struct {
	Label string  `json:"label,omitempty" yaml:"label,omitempty"`
	Value float64 `json:"value" yaml:"value"`
	Color string  `json:"color,omitempty" yaml:"color,omitempty"`
}

// DashboardPanel describes one positioned panel in a dashboard grid.
type DashboardPanel struct {
	ID            string           `json:"id" yaml:"id"`
	Kind          string           `json:"kind" yaml:"kind"` // chart, analysis, scorecard, gauge, table
	Title         string           `json:"title,omitempty" yaml:"title,omitempty"`
	ChartID       string           `json:"chartId,omitempty" yaml:"chartId,omitempty"`
	AnalysisID    string           `json:"analysisId,omitempty" yaml:"analysisId,omitempty"`
	Range         string           `json:"range,omitempty" yaml:"range,omitempty"`
	SourceSheet   string           `json:"sourceSheet,omitempty" yaml:"sourceSheet,omitempty"`
	Headers       string           `json:"headers,omitempty" yaml:"headers,omitempty"`
	Aggregate     string           `json:"aggregate,omitempty" yaml:"aggregate,omitempty"` // sum, avg, min, max, count, latest
	ValueField    string           `json:"valueField,omitempty" yaml:"valueField,omitempty"`
	BaselineField string           `json:"baselineField,omitempty" yaml:"baselineField,omitempty"`
	Target        *float64         `json:"target,omitempty" yaml:"target,omitempty"`
	Min           *float64         `json:"min,omitempty" yaml:"min,omitempty"`
	Max           *float64         `json:"max,omitempty" yaml:"max,omitempty"`
	Thresholds    []GaugeThreshold `json:"thresholds,omitempty" yaml:"thresholds,omitempty"`
	Columns       []string         `json:"columns,omitempty" yaml:"columns,omitempty"`
	SortField     string           `json:"sortField,omitempty" yaml:"sortField,omitempty"`
	SortDir       string           `json:"sortDir,omitempty" yaml:"sortDir,omitempty"`
	Page          int              `json:"page,omitempty" yaml:"page,omitempty"`
	PageSize      int              `json:"pageSize,omitempty" yaml:"pageSize,omitempty"`
	Col           int              `json:"col" yaml:"col"`
	Row           int              `json:"row" yaml:"row"`
	ColSpan       int              `json:"colSpan" yaml:"colSpan"`
	RowSpan       int              `json:"rowSpan" yaml:"rowSpan"`
	RefitModels   bool             `json:"refitModels,omitempty" yaml:"refitModels,omitempty"`
}

// DashboardControl is an interactive slicer, date timeline, numeric range, or measure picker.
type DashboardControl struct {
	ID             string   `json:"id" yaml:"id"`
	Kind           string   `json:"kind" yaml:"kind"` // slicer, timeline, range, measure
	Label          string   `json:"label,omitempty" yaml:"label,omitempty"`
	Range          string   `json:"range,omitempty" yaml:"range,omitempty"`
	Field          string   `json:"field" yaml:"field"`
	TargetPanelIDs []string `json:"targetPanelIds,omitempty" yaml:"targetPanelIds,omitempty"`
	MultiSelect    bool     `json:"multiSelect,omitempty" yaml:"multiSelect,omitempty"`
	Private        bool     `json:"private,omitempty" yaml:"private,omitempty"`
}

// CrossFilterLink propagates brush/entity selections from a source panel to targets.
type CrossFilterLink struct {
	ID             string   `json:"id" yaml:"id"`
	SourcePanelID  string   `json:"sourcePanelId" yaml:"sourcePanelId"`
	TargetPanelIDs []string `json:"targetPanelIds" yaml:"targetPanelIds"`
	Field          string   `json:"field" yaml:"field"`
	Direction      string   `json:"direction,omitempty" yaml:"direction,omitempty"` // oneWay (default) or bidirectional
}

// TypedFilterValue preserves exact spreadsheet scalar types for slicer/brush matching.
type TypedFilterValue struct {
	Kind string   `json:"kind" yaml:"kind"` // text, number, bool, empty
	Text string   `json:"text,omitempty" yaml:"text,omitempty"`
	Num  *float64 `json:"num,omitempty" yaml:"num,omitempty"`
	Bool *bool    `json:"bool,omitempty" yaml:"bool,omitempty"`
}

// TimelineSelection bounds UTC spreadsheet date serials [StartSerial, EndSerial].
type TimelineSelection struct {
	StartSerial *float64 `json:"startSerial,omitempty" yaml:"startSerial,omitempty"`
	EndSerial   *float64 `json:"endSerial,omitempty" yaml:"endSerial,omitempty"`
	StartDate   string   `json:"startDate,omitempty" yaml:"startDate,omitempty"`
	EndDate     string   `json:"endDate,omitempty" yaml:"endDate,omitempty"`
}

// NumericRangeSelection bounds numeric values [Min, Max].
type NumericRangeSelection struct {
	Min *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max *float64 `json:"max,omitempty" yaml:"max,omitempty"`
}

// PanelBrushSelection captures brushed values, stable entity IDs, or source row numbers.
type PanelBrushSelection struct {
	Field     string             `json:"field,omitempty" yaml:"field,omitempty"`
	Values    []TypedFilterValue `json:"values,omitempty" yaml:"values,omitempty"`
	EntityIDs []string           `json:"entityIds,omitempty" yaml:"entityIds,omitempty"`
	RowRefs   []int              `json:"rowRefs,omitempty" yaml:"rowRefs,omitempty"`
}

// PanelSortOverride applies session-level table sorting and pagination.
type PanelSortOverride struct {
	Field    string `json:"field,omitempty" yaml:"field,omitempty"`
	Dir      string `json:"dir,omitempty" yaml:"dir,omitempty"`
	Page     int    `json:"page,omitempty" yaml:"page,omitempty"`
	PageSize int    `json:"pageSize,omitempty" yaml:"pageSize,omitempty"`
}

// SelectionState represents typed interactive filter/brush/sort state.
// Set Reset=true to clear session overrides and restore saved DashboardSpec.Defaults.
type SelectionState struct {
	Reset     bool                             `json:"reset,omitempty" yaml:"reset,omitempty"`
	Slicers   map[string][]TypedFilterValue    `json:"slicers,omitempty" yaml:"slicers,omitempty"`
	Timelines map[string]TimelineSelection     `json:"timelines,omitempty" yaml:"timelines,omitempty"`
	Ranges    map[string]NumericRangeSelection `json:"ranges,omitempty" yaml:"ranges,omitempty"`
	Measures  map[string]string                `json:"measures,omitempty" yaml:"measures,omitempty"`
	Brushes   map[string]PanelBrushSelection   `json:"brushes,omitempty" yaml:"brushes,omitempty"`
	Sort      map[string]PanelSortOverride     `json:"sort,omitempty" yaml:"sort,omitempty"`
}

// MapCameraStep saves a deterministic map camera state for a story step.
type MapCameraStep struct {
	Projection string  `json:"projection,omitempty" yaml:"projection,omitempty"`
	CenterLon  float64 `json:"centerLon" yaml:"centerLon"`
	CenterLat  float64 `json:"centerLat" yaml:"centerLat"`
	Zoom       float64 `json:"zoom" yaml:"zoom"`
}

// StoryStep is one ordered view delta in a narrative story.
type StoryStep struct {
	ID             string         `json:"id" yaml:"id"`
	Title          string         `json:"title,omitempty" yaml:"title,omitempty"`
	Caption        string         `json:"caption,omitempty" yaml:"caption,omitempty"`
	AltText        string         `json:"altText,omitempty" yaml:"altText,omitempty"`
	DashboardID    string         `json:"dashboardId,omitempty" yaml:"dashboardId,omitempty"`
	TargetChartIDs []string       `json:"targetChartIds,omitempty" yaml:"targetChartIds,omitempty"`
	Selection      SelectionState `json:"selection,omitempty" yaml:"selection,omitempty"`
	Camera         *MapCameraStep `json:"camera,omitempty" yaml:"camera,omitempty"`
	HighlightIDs   []string       `json:"highlightIds,omitempty" yaml:"highlightIds,omitempty"`
	DurationMs     int            `json:"durationMs,omitempty" yaml:"durationMs,omitempty"`
	ReducedMotion  bool           `json:"reducedMotion,omitempty" yaml:"reducedMotion,omitempty"`
}

// StorySpec is an ordered sequence of views, captions, highlights, and camera states.
type StorySpec struct {
	Schema      int            `json:"schema" yaml:"schema"`
	ID          string         `json:"id" yaml:"id"`
	Title       string         `json:"title,omitempty" yaml:"title,omitempty"`
	Description string         `json:"description,omitempty" yaml:"description,omitempty"`
	Steps       []StoryStep    `json:"steps" yaml:"steps"`
	Extra       map[string]any `json:"extra,omitempty" yaml:",inline"`
}

// --- Clones ---

func cloneFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (v TypedFilterValue) Clone() TypedFilterValue {
	return TypedFilterValue{
		Kind: v.Kind,
		Text: v.Text,
		Num:  cloneFloatPtr(v.Num),
		Bool: cloneBoolPtr(v.Bool),
	}
}

func (s SelectionState) Clone() SelectionState {
	out := SelectionState{Reset: s.Reset}
	if len(s.Slicers) > 0 {
		out.Slicers = make(map[string][]TypedFilterValue, len(s.Slicers))
		for k, vals := range s.Slicers {
			copied := make([]TypedFilterValue, len(vals))
			for i, v := range vals {
				copied[i] = v.Clone()
			}
			out.Slicers[k] = copied
		}
	}
	if len(s.Timelines) > 0 {
		out.Timelines = make(map[string]TimelineSelection, len(s.Timelines))
		for k, tl := range s.Timelines {
			out.Timelines[k] = TimelineSelection{
				StartSerial: cloneFloatPtr(tl.StartSerial),
				EndSerial:   cloneFloatPtr(tl.EndSerial),
				StartDate:   tl.StartDate,
				EndDate:     tl.EndDate,
			}
		}
	}
	if len(s.Ranges) > 0 {
		out.Ranges = make(map[string]NumericRangeSelection, len(s.Ranges))
		for k, r := range s.Ranges {
			out.Ranges[k] = NumericRangeSelection{
				Min: cloneFloatPtr(r.Min),
				Max: cloneFloatPtr(r.Max),
			}
		}
	}
	if len(s.Measures) > 0 {
		out.Measures = maps.Clone(s.Measures)
	}
	if len(s.Brushes) > 0 {
		out.Brushes = make(map[string]PanelBrushSelection, len(s.Brushes))
		for k, b := range s.Brushes {
			copiedVals := make([]TypedFilterValue, len(b.Values))
			for i, v := range b.Values {
				copiedVals[i] = v.Clone()
			}
			out.Brushes[k] = PanelBrushSelection{
				Field:     b.Field,
				Values:    copiedVals,
				EntityIDs: slices.Clone(b.EntityIDs),
				RowRefs:   slices.Clone(b.RowRefs),
			}
		}
	}
	if len(s.Sort) > 0 {
		out.Sort = maps.Clone(s.Sort)
	}
	return out
}

func (p DashboardPanel) Clone() DashboardPanel {
	out := p
	out.Target = cloneFloatPtr(p.Target)
	out.Min = cloneFloatPtr(p.Min)
	out.Max = cloneFloatPtr(p.Max)
	out.Thresholds = slices.Clone(p.Thresholds)
	out.Columns = slices.Clone(p.Columns)
	return out
}

func (c DashboardControl) Clone() DashboardControl {
	out := c
	out.TargetPanelIDs = slices.Clone(c.TargetPanelIDs)
	return out
}

func (l CrossFilterLink) Clone() CrossFilterLink {
	out := l
	out.TargetPanelIDs = slices.Clone(l.TargetPanelIDs)
	return out
}

func (d DashboardSpec) Clone() DashboardSpec {
	out := d
	out.Panels = make([]DashboardPanel, len(d.Panels))
	for i, p := range d.Panels {
		out.Panels[i] = p.Clone()
	}
	if len(d.Controls) > 0 {
		out.Controls = make([]DashboardControl, len(d.Controls))
		for i, c := range d.Controls {
			out.Controls[i] = c.Clone()
		}
	}
	if len(d.Links) > 0 {
		out.Links = make([]CrossFilterLink, len(d.Links))
		for i, l := range d.Links {
			out.Links[i] = l.Clone()
		}
	}
	out.Defaults = d.Defaults.Clone()
	out.Extra = maps.Clone(d.Extra)
	return out
}

func (s StoryStep) Clone() StoryStep {
	out := s
	out.TargetChartIDs = slices.Clone(s.TargetChartIDs)
	out.Selection = s.Selection.Clone()
	if s.Camera != nil {
		cam := *s.Camera
		out.Camera = &cam
	}
	out.HighlightIDs = slices.Clone(s.HighlightIDs)
	return out
}

func (s StorySpec) Clone() StorySpec {
	out := s
	out.Steps = make([]StoryStep, len(s.Steps))
	for i, st := range s.Steps {
		out.Steps[i] = st.Clone()
	}
	out.Extra = maps.Clone(s.Extra)
	return out
}

// --- Validation & Feedback-Loop Prevention ---

// CheckDashboardVersions verifies that every saved dashboard and story uses a
// supported schema version so unsupported newer files stay read-only.
func (w *Workbook) CheckDashboardVersions() error {
	if w == nil {
		return nil
	}
	for _, s := range w.Sheets {
		if s == nil {
			continue
		}
		for _, d := range s.Dashboards {
			if d.Schema != DashboardSchema {
				return fmt.Errorf("dashboard %q uses unsupported schema %d. Open read-only or upgrade Edzet", d.ID, d.Schema)
			}
		}
		for _, st := range s.Stories {
			if st.Schema != StorySchema {
				return fmt.Errorf("story %q uses unsupported schema %d. Open read-only or upgrade Edzet", st.ID, st.Schema)
			}
		}
	}
	return nil
}

func validateExtraNoConflict(v any, extra map[string]any, kind string) error {
	if len(extra) == 0 {
		return nil
	}
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("yaml")
		if key, _, _ := strings.Cut(tag, ","); key != "" {
			if _, exists := extra[key]; exists {
				return fmt.Errorf("%s extra conflicts with %q", kind, key)
			}
		}
	}
	return nil
}

func validateShortID(id, label string) error {
	if strings.TrimSpace(id) == "" || len(id) > 128 || !utf8.ValidString(id) {
		return fmt.Errorf("%s must contain 1 to 128 UTF-8 bytes", label)
	}
	return nil
}

func validateTextField(v, label string) error {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > MaxCellText {
		return fmt.Errorf("%s must be valid UTF-8 up to %d characters", label, MaxCellText)
	}
	return nil
}

// ValidateDashboard validates a DashboardSpec including schema, panel bindings,
// controls, and strict cross-filter feedback-loop cycle detection.
func ValidateDashboard(spec DashboardSpec, sheet *Sheet) error {
	if err := validateExtraNoConflict(spec, spec.Extra, "dashboard"); err != nil {
		return err
	}
	if spec.Schema != DashboardSchema {
		return fmt.Errorf("dashboard %q uses unsupported schema %d", spec.ID, spec.Schema)
	}
	if err := validateShortID(spec.ID, "dashboard.id"); err != nil {
		return err
	}
	if err := validateTextField(spec.Title, "dashboard.title"); err != nil {
		return err
	}
	if err := validateTextField(spec.Description, "dashboard.description"); err != nil {
		return err
	}
	if len(spec.Panels) == 0 || len(spec.Panels) > MaxDashboardPanels {
		return fmt.Errorf("dashboard %q must define 1 to %d panels", spec.ID, MaxDashboardPanels)
	}
	if len(spec.Controls) > MaxDashboardControls {
		return fmt.Errorf("dashboard %q supports at most %d controls", spec.ID, MaxDashboardControls)
	}
	if len(spec.Links) > MaxCrossFilterLinks {
		return fmt.Errorf("dashboard %q supports at most %d cross-filter links", spec.ID, MaxCrossFilterLinks)
	}

	chartIDs := map[string]bool{}
	analysisIDs := map[string]bool{}
	if sheet != nil {
		for _, c := range sheet.Charts {
			chartIDs[c.ID] = true
		}
		for _, a := range sheet.Analyses {
			analysisIDs[a.ID] = true
		}
	}

	panelIDs := make(map[string]bool, len(spec.Panels))
	for i, p := range spec.Panels {
		if err := validateShortID(p.ID, fmt.Sprintf("panels[%d].id", i)); err != nil {
			return err
		}
		if panelIDs[p.ID] {
			return fmt.Errorf("duplicate panel id %q", p.ID)
		}
		panelIDs[p.ID] = true
		if err := validateTextField(p.Title, fmt.Sprintf("panels[%d].title", i)); err != nil {
			return err
		}
		if p.Col < 0 || p.Row < 0 || p.ColSpan < 1 || p.RowSpan < 1 {
			return fmt.Errorf("panel %q grid geometry requires col>=0, row>=0, colSpan>=1, rowSpan>=1", p.ID)
		}
		switch p.Headers {
		case "", "auto", "first", "none":
		default:
			return fmt.Errorf("panel %q headers must be auto, first or none", p.ID)
		}
		switch p.Aggregate {
		case "", "sum", "avg", "min", "max", "count", "latest":
		default:
			return fmt.Errorf("panel %q aggregate %q is not supported", p.ID, p.Aggregate)
		}
		switch p.SortDir {
		case "", "asc", "desc":
		default:
			return fmt.Errorf("panel %q sortDir must be asc or desc", p.ID)
		}
		if p.Page < 0 || p.PageSize < 0 || p.PageSize > MaxDashboardTablePageSize {
			return fmt.Errorf("panel %q page must be nonnegative and pageSize at most %d", p.ID, MaxDashboardTablePageSize)
		}
		if p.SourceSheet != "" {
			if err := (&Workbook{}).ValidateSheetName(p.SourceSheet, -1); err != nil {
				return fmt.Errorf("panel %q sourceSheet: %w", p.ID, err)
			}
		}
		switch p.Kind {
		case "chart":
			if strings.TrimSpace(p.ChartID) == "" {
				return fmt.Errorf("chart panel %q requires chartId", p.ID)
			}
			if sheet != nil && !chartIDs[p.ChartID] {
				return fmt.Errorf("chart panel %q references unknown chartId %q", p.ID, p.ChartID)
			}
			if p.AnalysisID != "" && sheet != nil && !analysisIDs[p.AnalysisID] {
				return fmt.Errorf("chart panel %q references unknown pivot analysisId %q", p.ID, p.AnalysisID)
			}
		case "analysis":
			if strings.TrimSpace(p.AnalysisID) == "" {
				return fmt.Errorf("analysis panel %q requires analysisId", p.ID)
			}
			if sheet != nil && !analysisIDs[p.AnalysisID] {
				return fmt.Errorf("analysis panel %q references unknown analysisId %q", p.ID, p.AnalysisID)
			}
		case "scorecard":
			if strings.TrimSpace(p.Range) == "" {
				return fmt.Errorf("scorecard panel %q requires range", p.ID)
			}
			if _, err := ParseRange(p.Range); err != nil {
				return fmt.Errorf("scorecard panel %q range: %w", p.ID, err)
			}
			if strings.TrimSpace(p.ValueField) == "" {
				return fmt.Errorf("scorecard panel %q requires valueField", p.ID)
			}
		case "gauge":
			if strings.TrimSpace(p.Range) == "" {
				return fmt.Errorf("gauge panel %q requires range", p.ID)
			}
			if _, err := ParseRange(p.Range); err != nil {
				return fmt.Errorf("gauge panel %q range: %w", p.ID, err)
			}
			if strings.TrimSpace(p.ValueField) == "" {
				return fmt.Errorf("gauge panel %q requires valueField", p.ID)
			}
			lo, hi := 0.0, 100.0
			if p.Min != nil {
				lo = *p.Min
			}
			if p.Max != nil {
				hi = *p.Max
			}
			if math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) || !(lo < hi) {
				return fmt.Errorf("gauge panel %q requires finite min < max", p.ID)
			}
			for j, th := range p.Thresholds {
				if math.IsNaN(th.Value) || math.IsInf(th.Value, 0) {
					return fmt.Errorf("gauge panel %q thresholds[%d] must be finite", p.ID, j)
				}
			}
		case "table":
			if strings.TrimSpace(p.Range) == "" {
				return fmt.Errorf("table panel %q requires range", p.ID)
			}
			if _, err := ParseRange(p.Range); err != nil {
				return fmt.Errorf("table panel %q range: %w", p.ID, err)
			}
		default:
			return fmt.Errorf("panel %q has unsupported kind %q (must be chart, analysis, scorecard, gauge or table)", p.ID, p.Kind)
		}
	}

	controlIDs := make(map[string]DashboardControl, len(spec.Controls))
	for i, c := range spec.Controls {
		if err := validateShortID(c.ID, fmt.Sprintf("controls[%d].id", i)); err != nil {
			return err
		}
		if _, dup := controlIDs[c.ID]; dup {
			return fmt.Errorf("duplicate control id %q", c.ID)
		}
		controlIDs[c.ID] = c
		if err := validateTextField(c.Label, fmt.Sprintf("controls[%d].label", i)); err != nil {
			return err
		}
		switch c.Kind {
		case "slicer", "timeline", "range", "measure":
		default:
			return fmt.Errorf("control %q has unsupported kind %q (must be slicer, timeline, range or measure)", c.ID, c.Kind)
		}
		if strings.TrimSpace(c.Field) == "" {
			return fmt.Errorf("control %q requires field", c.ID)
		}
		if c.Range != "" {
			if _, err := ParseRange(c.Range); err != nil {
				return fmt.Errorf("control %q range: %w", c.ID, err)
			}
		}
		for _, target := range c.TargetPanelIDs {
			if !panelIDs[target] {
				return fmt.Errorf("control %q targets unknown panel %q", c.ID, target)
			}
		}
	}

	if err := validateCrossFilterLinks(spec.Links, panelIDs); err != nil {
		return err
	}
	if err := validateSelectionState(spec.Defaults, controlIDs, panelIDs, true); err != nil {
		return fmt.Errorf("dashboard %q defaults: %w", spec.ID, err)
	}
	return nil
}

type crossFilterEdge struct {
	edgeID int
	from   string
	to     string
}

// validateCrossFilterLinks strictly prevents cross-filter feedback loops:
// rejects self-loops, opposing/duplicate pairs, and any directed cycle across
// oneWay and bidirectional links, returning an actionable error with the cycle path.
func validateCrossFilterLinks(links []CrossFilterLink, panelIDs map[string]bool) error {
	seenIDs := make(map[string]bool, len(links))
	adj := make(map[string][]crossFilterEdge, len(panelIDs))
	var edges []crossFilterEdge
	edgeCounter := 0

	for i, link := range links {
		if err := validateShortID(link.ID, fmt.Sprintf("links[%d].id", i)); err != nil {
			return err
		}
		if seenIDs[link.ID] {
			return fmt.Errorf("duplicate cross-filter link id %q", link.ID)
		}
		seenIDs[link.ID] = true
		if !panelIDs[link.SourcePanelID] {
			return fmt.Errorf("link %q sourcePanelId %q is not a panel in this dashboard", link.ID, link.SourcePanelID)
		}
		if len(link.TargetPanelIDs) == 0 {
			return fmt.Errorf("link %q requires at least one targetPanelId", link.ID)
		}
		if strings.TrimSpace(link.Field) == "" {
			return fmt.Errorf("link %q requires field", link.ID)
		}
		dir := link.Direction
		if dir == "" {
			dir = "oneWay"
		}
		if dir != "oneWay" && dir != "bidirectional" {
			return fmt.Errorf("link %q direction must be oneWay or bidirectional", link.ID)
		}
		seenTarget := map[string]bool{}
		for _, target := range link.TargetPanelIDs {
			if !panelIDs[target] {
				return fmt.Errorf("link %q targetPanelId %q is not a panel in this dashboard", link.ID, target)
			}
			if target == link.SourcePanelID {
				return fmt.Errorf("cross-filter feedback loop detected: %s -> %s (self-loop in link %q)", link.SourcePanelID, target, link.ID)
			}
			if seenTarget[target] {
				return fmt.Errorf("link %q duplicates targetPanelId %q", link.ID, target)
			}
			seenTarget[target] = true

			edgeCounter++
			if len(edges)+2 > MaxCrossFilterEdges {
				return fmt.Errorf("dashboard exceeds %d cross-filter edges", MaxCrossFilterEdges)
			}
			fwd := crossFilterEdge{edgeID: edgeCounter, from: link.SourcePanelID, to: target}
			adj[fwd.from] = append(adj[fwd.from], fwd)
			edges = append(edges, fwd)
			if dir == "bidirectional" {
				rev := crossFilterEdge{edgeID: edgeCounter, from: target, to: link.SourcePanelID}
				adj[rev.from] = append(adj[rev.from], rev)
				edges = append(edges, rev)
			}
		}
	}

	// Exact polynomial-time cycle check for mixed oneWay + bidirectional links:
	// A feedback cycle exists iff for some directed edge (u -> v, edgeID),
	// u is reachable from v without traversing edgeID again.
	for _, e := range edges {
		if path := findDirectedPathExcludingEdge(adj, e.to, e.from, e.edgeID); len(path) > 0 {
			cycle := append([]string{e.from}, path...)
			return fmt.Errorf("cross-filter feedback loop detected: %s", strings.Join(cycle, " -> "))
		}
	}
	return nil
}

func findDirectedPathExcludingEdge(adj map[string][]crossFilterEdge, start, goal string, excludedEdgeID int) []string {
	type step struct {
		node string
	}
	parent := map[string]string{start: ""}
	queue := []step{{node: start}}
	for len(queue) > 0 {
		cur := queue[0].node
		queue = queue[1:]
		for _, edge := range adj[cur] {
			if edge.edgeID == excludedEdgeID {
				continue
			}
			if edge.to == goal {
				// Reconstruct start -> ... -> cur -> goal
				rev := []string{goal, cur}
				for p := parent[cur]; p != ""; p = parent[p] {
					rev = append(rev, p)
				}
				slices.Reverse(rev)
				return rev
			}
			if _, seen := parent[edge.to]; !seen {
				parent[edge.to] = cur
				queue = append(queue, step{node: edge.to})
			}
		}
	}
	return nil
}

func validateSelectionState(sel SelectionState, controls map[string]DashboardControl, panels map[string]bool, isDefaults bool) error {
	for id, vals := range sel.Slicers {
		ctrl, ok := controls[id]
		if !ok || ctrl.Kind != "slicer" {
			return fmt.Errorf("slicer selection references unknown slicer %q", id)
		}
		if !ctrl.MultiSelect && len(vals) > 1 {
			return fmt.Errorf("slicer %q does not allow multi-select (%d values provided)", id, len(vals))
		}
		for i, v := range vals {
			if err := validateTypedFilterValue(v); err != nil {
				return fmt.Errorf("slicer %q values[%d]: %w", id, i, err)
			}
		}
	}
	for id, tl := range sel.Timelines {
		ctrl, ok := controls[id]
		if !ok || ctrl.Kind != "timeline" {
			return fmt.Errorf("timeline selection references unknown timeline %q", id)
		}
		if _, _, err := resolveTimelineBounds(tl); err != nil {
			return fmt.Errorf("timeline %q: %w", id, err)
		}
	}
	for id, rng := range sel.Ranges {
		ctrl, ok := controls[id]
		if !ok || ctrl.Kind != "range" {
			return fmt.Errorf("range selection references unknown range control %q", id)
		}
		if rng.Min != nil && (math.IsNaN(*rng.Min) || math.IsInf(*rng.Min, 0)) {
			return fmt.Errorf("range %q min must be finite", id)
		}
		if rng.Max != nil && (math.IsNaN(*rng.Max) || math.IsInf(*rng.Max, 0)) {
			return fmt.Errorf("range %q max must be finite", id)
		}
		if rng.Min != nil && rng.Max != nil && *rng.Min > *rng.Max {
			return fmt.Errorf("range %q min must be <= max", id)
		}
	}
	for id := range sel.Measures {
		ctrl, ok := controls[id]
		if !ok || ctrl.Kind != "measure" {
			return fmt.Errorf("measure selection references unknown measure control %q", id)
		}
	}
	for panelID, brush := range sel.Brushes {
		if !panels[panelID] {
			return fmt.Errorf("brush selection references unknown panel %q", panelID)
		}
		for i, v := range brush.Values {
			if err := validateTypedFilterValue(v); err != nil {
				return fmt.Errorf("brush %q values[%d]: %w", panelID, i, err)
			}
		}
	}
	for panelID, sortOvr := range sel.Sort {
		if !panels[panelID] {
			return fmt.Errorf("sort override references unknown panel %q", panelID)
		}
		if sortOvr.Dir != "" && sortOvr.Dir != "asc" && sortOvr.Dir != "desc" {
			return fmt.Errorf("sort override for %q dir must be asc or desc", panelID)
		}
		if sortOvr.Page < 0 || sortOvr.PageSize < 0 || sortOvr.PageSize > MaxDashboardTablePageSize {
			return fmt.Errorf("sort override for %q page/pageSize out of bounds", panelID)
		}
	}
	if isDefaults && sel.Reset {
		return fmt.Errorf("defaults cannot set reset=true")
	}
	return nil
}

func validateTypedFilterValue(v TypedFilterValue) error {
	switch v.Kind {
	case "text":
		return validateTextField(v.Text, "filter text")
	case "number":
		if v.Num == nil || math.IsNaN(*v.Num) || math.IsInf(*v.Num, 0) {
			return fmt.Errorf("numeric filter value requires a finite num")
		}
		return nil
	case "bool":
		if v.Bool == nil {
			return fmt.Errorf("boolean filter value requires bool")
		}
		return nil
	case "empty":
		return nil
	default:
		return fmt.Errorf("filter value kind must be text, number, bool or empty")
	}
}

func resolveTimelineBounds(tl TimelineSelection) (start, end *float64, err error) {
	if tl.StartSerial != nil {
		if math.IsNaN(*tl.StartSerial) || math.IsInf(*tl.StartSerial, 0) {
			return nil, nil, fmt.Errorf("startSerial must be finite")
		}
		start = cloneFloatPtr(tl.StartSerial)
	} else if strings.TrimSpace(tl.StartDate) != "" {
		s, ok := parseISODateSerial(tl.StartDate)
		if !ok {
			return nil, nil, fmt.Errorf("startDate %q must be an ISO date YYYY-MM-DD", tl.StartDate)
		}
		start = &s
	}
	if tl.EndSerial != nil {
		if math.IsNaN(*tl.EndSerial) || math.IsInf(*tl.EndSerial, 0) {
			return nil, nil, fmt.Errorf("endSerial must be finite")
		}
		end = cloneFloatPtr(tl.EndSerial)
	} else if strings.TrimSpace(tl.EndDate) != "" {
		e, ok := parseISODateSerial(tl.EndDate)
		if !ok {
			return nil, nil, fmt.Errorf("endDate %q must be an ISO date YYYY-MM-DD", tl.EndDate)
		}
		end = &e
	}
	if start != nil && end != nil && *start > *end {
		return nil, nil, fmt.Errorf("timeline start must be <= end")
	}
	return start, end, nil
}

func parseISODateSerial(s string) (float64, bool) {
	match := isoDateInput.FindStringSubmatch(strings.TrimSpace(s))
	if match == nil {
		return 0, false
	}
	return DateSerial(match[1], match[2], match[3])
}

// ValidateStory checks a StorySpec and its references on sheet.
func ValidateStory(story StorySpec, sheet *Sheet) error {
	if err := validateExtraNoConflict(story, story.Extra, "story"); err != nil {
		return err
	}
	if story.Schema != StorySchema {
		return fmt.Errorf("story %q uses unsupported schema %d", story.ID, story.Schema)
	}
	if err := validateShortID(story.ID, "story.id"); err != nil {
		return err
	}
	if err := validateTextField(story.Title, "story.title"); err != nil {
		return err
	}
	if err := validateTextField(story.Description, "story.description"); err != nil {
		return err
	}
	if len(story.Steps) == 0 || len(story.Steps) > MaxStorySteps {
		return fmt.Errorf("story %q must have 1 to %d steps", story.ID, MaxStorySteps)
	}
	dashboards := map[string]DashboardSpec{}
	charts := map[string]bool{}
	if sheet != nil {
		for _, d := range sheet.Dashboards {
			dashboards[d.ID] = d
		}
		for _, c := range sheet.Charts {
			charts[c.ID] = true
		}
	}
	seenSteps := make(map[string]bool, len(story.Steps))
	for i, step := range story.Steps {
		if err := validateShortID(step.ID, fmt.Sprintf("steps[%d].id", i)); err != nil {
			return err
		}
		if seenSteps[step.ID] {
			return fmt.Errorf("story %q has duplicate step id %q", story.ID, step.ID)
		}
		seenSteps[step.ID] = true
		if err := validateTextField(step.Title, fmt.Sprintf("steps[%d].title", i)); err != nil {
			return err
		}
		if err := validateTextField(step.Caption, fmt.Sprintf("steps[%d].caption", i)); err != nil {
			return err
		}
		if err := validateTextField(step.AltText, fmt.Sprintf("steps[%d].altText", i)); err != nil {
			return err
		}
		if step.DashboardID == "" && len(step.TargetChartIDs) == 0 {
			return fmt.Errorf("story %q step %q requires dashboardId or at least one targetChartId", story.ID, step.ID)
		}
		if step.DurationMs < 0 || step.DurationMs > 600000 {
			return fmt.Errorf("story %q step %q durationMs must be between 0 and 600000", story.ID, step.ID)
		}
		if step.Camera != nil {
			if math.IsNaN(step.Camera.CenterLon) || math.IsInf(step.Camera.CenterLon, 0) || step.Camera.CenterLon < -180 || step.Camera.CenterLon > 180 {
				return fmt.Errorf("story %q step %q camera.centerLon must be in [-180, 180]", story.ID, step.ID)
			}
			if math.IsNaN(step.Camera.CenterLat) || math.IsInf(step.Camera.CenterLat, 0) || step.Camera.CenterLat < -90 || step.Camera.CenterLat > 90 {
				return fmt.Errorf("story %q step %q camera.centerLat must be in [-90, 90]", story.ID, step.ID)
			}
			if math.IsNaN(step.Camera.Zoom) || math.IsInf(step.Camera.Zoom, 0) || step.Camera.Zoom < 0 || step.Camera.Zoom > 32 {
				return fmt.Errorf("story %q step %q camera.zoom must be in [0, 32]", story.ID, step.ID)
			}
		}
		if sheet != nil {
			if step.DashboardID != "" {
				if _, ok := dashboards[step.DashboardID]; !ok {
					return fmt.Errorf("story %q step %q references unknown dashboardId %q", story.ID, step.ID, step.DashboardID)
				}
			}
			for _, cid := range step.TargetChartIDs {
				if !charts[cid] {
					return fmt.Errorf("story %q step %q references unknown targetChartId %q", story.ID, step.ID, cid)
				}
			}
		}
	}
	return nil
}

func validateSheetDashboards(sheet *Sheet) error {
	if len(sheet.Dashboards) > MaxDashboardsPerSheet {
		return fmt.Errorf("at most %d saved dashboards per sheet", MaxDashboardsPerSheet)
	}
	seen := map[string]bool{}
	for _, d := range sheet.Dashboards {
		if seen[d.ID] {
			return fmt.Errorf("duplicate dashboard ID %q", d.ID)
		}
		seen[d.ID] = true
		if err := ValidateDashboard(d, sheet); err != nil {
			return err
		}
	}
	return nil
}

func validateSheetStories(sheet *Sheet) error {
	if len(sheet.Stories) > MaxStoriesPerSheet {
		return fmt.Errorf("at most %d saved stories per sheet", MaxStoriesPerSheet)
	}
	seen := map[string]bool{}
	for _, s := range sheet.Stories {
		if seen[s.ID] {
			return fmt.Errorf("duplicate story ID %q", s.ID)
		}
		seen[s.ID] = true
		if err := ValidateStory(s, sheet); err != nil {
			return err
		}
	}
	return nil
}

// --- Evaluation Result Types ---

type DashboardEvaluation struct {
	DashboardID              string                  `json:"dashboardId"`
	Title                    string                  `json:"title,omitempty"`
	Sheet                    string                  `json:"sheet"`
	Fingerprint              string                  `json:"fingerprint"`
	UsingDefaults            bool                    `json:"usingDefaults"`
	EffectiveSelection       SelectionState          `json:"effectiveSelection"`
	SessionPrivateControlIDs []string                `json:"sessionPrivateControlIds,omitempty"`
	Controls                 []DashboardControlState `json:"controls,omitempty"`
	Panels                   []DashboardPanelResult  `json:"panels"`
	Warnings                 []string                `json:"warnings,omitempty"`
}

type DashboardControlState struct {
	ID                 string             `json:"id"`
	Kind               string             `json:"kind"`
	Label              string             `json:"label,omitempty"`
	Field              string             `json:"field"`
	Private            bool               `json:"private,omitempty"`
	HasSessionOverride bool               `json:"hasSessionOverride,omitempty"`
	DistinctValues     []TypedFilterValue `json:"distinctValues,omitempty"`
	MinValue           *float64           `json:"minValue,omitempty"`
	MaxValue           *float64           `json:"maxValue,omitempty"`
	MinDate            string             `json:"minDate,omitempty"`
	MaxDate            string             `json:"maxDate,omitempty"`
}

type DashboardPanelResult struct {
	PanelID            string           `json:"panelId"`
	Kind               string           `json:"kind"`
	Title              string           `json:"title,omitempty"`
	TotalRows          int              `json:"totalRows"`
	MatchedRows        int              `json:"matchedRows"`
	FilteredOutRows    int              `json:"filteredOutRows"`
	FiltersApplied     bool             `json:"filtersApplied"`
	RefitModels        bool             `json:"refitModels"`
	RefitApplied       bool             `json:"refitApplied"`
	FilteredSourceRows []int              `json:"filteredSourceRows,omitempty"`
	BrushField         string             `json:"brushField,omitempty"`
	BrushValues        []TypedFilterValue `json:"brushValues,omitempty"`
	Chart              *ChartPreview      `json:"chart,omitempty"`
	Analysis           *AnalysisSummary `json:"analysis,omitempty"`
	Scorecard          *ScorecardResult `json:"scorecard,omitempty"`
	Gauge              *GaugeResult     `json:"gauge,omitempty"`
	Table              *TableResult     `json:"table,omitempty"`
	Warnings           []string         `json:"warnings,omitempty"`
}

type AnalysisSummary struct {
	AnalysisID string          `json:"analysisId"`
	Method     string          `json:"method"`
	Profile    AnalysisProfile `json:"profile"`
	Results    []AnalysisRow   `json:"results"`
	Total      int             `json:"total"`
	Warnings   []string        `json:"warnings,omitempty"`
}

type ScorecardResult struct {
	ValueField    string   `json:"valueField"`
	BaselineField string   `json:"baselineField,omitempty"`
	Aggregate     string   `json:"aggregate"`
	Value         *float64 `json:"value,omitempty"`
	Baseline      *float64 `json:"baseline,omitempty"`
	Delta         *float64 `json:"delta,omitempty"`
	PercentDelta  *float64 `json:"percentDelta,omitempty"`
	ZeroBaseline  bool     `json:"zeroBaseline,omitempty"`
	Count         int      `json:"count"`
	Missing       int      `json:"missing"`
	Status        string   `json:"status"` // ok, missing
}

type GaugeResult struct {
	ValueField    string   `json:"valueField"`
	Aggregate     string   `json:"aggregate"`
	Value         *float64 `json:"value,omitempty"`
	Min           float64  `json:"min"`
	Max           float64  `json:"max"`
	Target        *float64 `json:"target,omitempty"`
	Normalized    *float64 `json:"normalized,omitempty"`
	ClampedRatio  *float64 `json:"clampedRatio,omitempty"`
	ThresholdBand string   `json:"thresholdBand,omitempty"`
	ThresholdHex  string   `json:"thresholdHex,omitempty"`
	Count         int      `json:"count"`
	Missing       int      `json:"missing"`
	Status        string   `json:"status"` // ok, over_limit, under_limit, missing
}

type TableColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"` // number, text, boolean, empty, mixed
}

type TableCell struct {
	Display string   `json:"display"`
	Kind    string   `json:"kind"`
	Num     *float64 `json:"num,omitempty"`
	Bool    *bool    `json:"bool,omitempty"`
}

type TableRow struct {
	SourceRow int         `json:"sourceRow"`
	Cells     []TableCell `json:"cells"`
}

type TableResult struct {
	Columns    []TableColumn `json:"columns"`
	Rows       []TableRow    `json:"rows"`
	TotalRows  int           `json:"totalRows"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
	SortField  string        `json:"sortField,omitempty"`
	SortDir    string        `json:"sortDir,omitempty"`
}

type StoryStepEvaluation struct {
	Index        int                     `json:"index"`
	StepID       string                  `json:"stepId"`
	Title        string                  `json:"title,omitempty"`
	Caption      string                  `json:"caption,omitempty"`
	AltText      string                  `json:"altText,omitempty"`
	HighlightIDs []string                `json:"highlightIds,omitempty"`
	Camera       *MapCameraStep          `json:"camera,omitempty"`
	DurationMs   int                     `json:"durationMs,omitempty"`
	Reduced      bool                    `json:"reducedMotion,omitempty"`
	Dashboard    *DashboardEvaluation    `json:"dashboard,omitempty"`
	Charts       map[string]*ChartPreview `json:"charts,omitempty"`
}

type StoryEvaluation struct {
	StoryID string                `json:"storyId"`
	Title   string                `json:"title,omitempty"`
	Sheet   string                `json:"sheet"`
	Steps   []StoryStepEvaluation `json:"steps"`
}

// --- Evaluation Engine ---

type rowPredicate struct {
	sourceKind    string
	sourceID      string
	sourceSheet   string
	field         string
	controlRange  string
	allowedValues []TypedFilterValue
	dateStart     *float64
	dateEnd       *float64
	numMin        *float64
	numMax        *float64
	entityIDs     []string
	rowRefs       []int
}

func resolveEffectiveSelection(spec DashboardSpec, active SelectionState) (effective SelectionState, usingDefaults bool, privateOverrides []string) {
	effective = spec.Defaults.Clone()
	if active.Reset {
		return effective, true, nil
	}
	overridden := map[string]bool{}
	if len(active.Slicers) > 0 {
		if effective.Slicers == nil {
			effective.Slicers = map[string][]TypedFilterValue{}
		}
		for k, v := range active.Slicers {
			copied := make([]TypedFilterValue, len(v))
			for i, item := range v {
				copied[i] = item.Clone()
			}
			effective.Slicers[k] = copied
			overridden[k] = true
		}
	}
	if len(active.Timelines) > 0 {
		if effective.Timelines == nil {
			effective.Timelines = map[string]TimelineSelection{}
		}
		for k, v := range active.Timelines {
			effective.Timelines[k] = TimelineSelection{
				StartSerial: cloneFloatPtr(v.StartSerial),
				EndSerial:   cloneFloatPtr(v.EndSerial),
				StartDate:   v.StartDate,
				EndDate:     v.EndDate,
			}
			overridden[k] = true
		}
	}
	if len(active.Ranges) > 0 {
		if effective.Ranges == nil {
			effective.Ranges = map[string]NumericRangeSelection{}
		}
		for k, v := range active.Ranges {
			effective.Ranges[k] = NumericRangeSelection{
				Min: cloneFloatPtr(v.Min),
				Max: cloneFloatPtr(v.Max),
			}
			overridden[k] = true
		}
	}
	if len(active.Measures) > 0 {
		if effective.Measures == nil {
			effective.Measures = map[string]string{}
		}
		for k, v := range active.Measures {
			effective.Measures[k] = v
			overridden[k] = true
		}
	}
	if len(active.Brushes) > 0 {
		if effective.Brushes == nil {
			effective.Brushes = map[string]PanelBrushSelection{}
		}
		for k, b := range active.Brushes {
			copiedVals := make([]TypedFilterValue, len(b.Values))
			for i, item := range b.Values {
				copiedVals[i] = item.Clone()
			}
			effective.Brushes[k] = PanelBrushSelection{
				Field:     b.Field,
				Values:    copiedVals,
				EntityIDs: slices.Clone(b.EntityIDs),
				RowRefs:   slices.Clone(b.RowRefs),
			}
		}
	}
	if len(active.Sort) > 0 {
		if effective.Sort == nil {
			effective.Sort = map[string]PanelSortOverride{}
		}
		for k, v := range active.Sort {
			effective.Sort[k] = v
		}
	}
	for _, c := range spec.Controls {
		if c.Private && overridden[c.ID] {
			privateOverrides = append(privateOverrides, c.ID)
		}
	}
	hasSessionChanges := len(active.Slicers) > 0 || len(active.Timelines) > 0 || len(active.Ranges) > 0 || len(active.Measures) > 0 || len(active.Brushes) > 0 || len(active.Sort) > 0
	return effective, !hasSessionChanges, privateOverrides
}

// EvaluateDashboard evaluates every panel and control in spec against an
// immutable workbook snapshot. It never mutates any cell, formula, or saved default.
func EvaluateDashboard(ctx context.Context, wb *Workbook, sheet *Sheet, spec DashboardSpec, activeSelection SelectionState) (*DashboardEvaluation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wb == nil || sheet == nil {
		return nil, fmt.Errorf("dashboard evaluation requires a workbook and sheet")
	}
	owner, ownerIdx := wb.Sheet(sheet.Name)
	if owner != sheet {
		return nil, fmt.Errorf("dashboard sheet does not belong to this workbook")
	}
	if err := ValidateDashboard(spec, sheet); err != nil {
		return nil, err
	}
	controlByID := make(map[string]DashboardControl, len(spec.Controls))
	for _, c := range spec.Controls {
		controlByID[c.ID] = c
	}
	panelIDs := make(map[string]bool, len(spec.Panels))
	for _, p := range spec.Panels {
		panelIDs[p.ID] = true
	}
	if !activeSelection.Reset {
		if err := validateSelectionState(activeSelection, controlByID, panelIDs, false); err != nil {
			return nil, err
		}
	}

	effective, usingDefaults, privateIDs := resolveEffectiveSelection(spec, activeSelection)
	eval := NewEvaluator(wb)

	// Collect predicates and measure overrides per panel.
	predicatesByPanel := make(map[string][]rowPredicate, len(spec.Panels))
	measureOverrideByPanel := make(map[string]string)

	allPanelIDs := make([]string, len(spec.Panels))
	panelSheetName := make(map[string]string, len(spec.Panels))
	chartSourceSheet := make(map[string]string, len(sheet.Charts))
	for _, ch := range sheet.Charts {
		if strings.TrimSpace(ch.SourceSheet) != "" {
			chartSourceSheet[ch.ID] = ch.SourceSheet
		} else {
			chartSourceSheet[ch.ID] = sheet.Name
		}
	}
	for i, p := range spec.Panels {
		allPanelIDs[i] = p.ID
		switch {
		case strings.TrimSpace(p.SourceSheet) != "":
			panelSheetName[p.ID] = p.SourceSheet
		case p.Kind == "chart" && p.ChartID != "" && chartSourceSheet[p.ChartID] != "":
			panelSheetName[p.ID] = chartSourceSheet[p.ChartID]
		default:
			panelSheetName[p.ID] = sheet.Name
		}
	}

	for _, c := range spec.Controls {
		targets := c.TargetPanelIDs
		if len(targets) == 0 {
			targets = allPanelIDs
		}
		switch c.Kind {
		case "slicer":
			vals, ok := effective.Slicers[c.ID]
			if !ok || len(vals) == 0 {
				continue
			}
			pred := rowPredicate{
				sourceKind:    "slicer",
				sourceID:      c.ID,
				sourceSheet:   sheet.Name,
				field:         c.Field,
				controlRange:  c.Range,
				allowedValues: vals,
			}
			for _, pid := range targets {
				predicatesByPanel[pid] = append(predicatesByPanel[pid], pred)
			}
		case "timeline":
			tl, ok := effective.Timelines[c.ID]
			if !ok {
				continue
			}
			start, end, err := resolveTimelineBounds(tl)
			if err != nil {
				return nil, fmt.Errorf("timeline %q: %w", c.ID, err)
			}
			if start == nil && end == nil {
				continue
			}
			pred := rowPredicate{
				sourceKind:   "timeline",
				sourceID:     c.ID,
				sourceSheet:  sheet.Name,
				field:        c.Field,
				controlRange: c.Range,
				dateStart:    start,
				dateEnd:      end,
			}
			for _, pid := range targets {
				predicatesByPanel[pid] = append(predicatesByPanel[pid], pred)
			}
		case "range":
			rng, ok := effective.Ranges[c.ID]
			if !ok || (rng.Min == nil && rng.Max == nil) {
				continue
			}
			pred := rowPredicate{
				sourceKind:   "range",
				sourceID:     c.ID,
				sourceSheet:  sheet.Name,
				field:        c.Field,
				controlRange: c.Range,
				numMin:       rng.Min,
				numMax:       rng.Max,
			}
			for _, pid := range targets {
				predicatesByPanel[pid] = append(predicatesByPanel[pid], pred)
			}
		case "measure":
			if m, ok := effective.Measures[c.ID]; ok && strings.TrimSpace(m) != "" {
				for _, pid := range targets {
					measureOverrideByPanel[pid] = m
				}
			}
		}
	}

	// Propagate cross-filter brushes without feedback loops (strictly BFS from explicit brush sources).
	if len(effective.Brushes) > 0 && len(spec.Links) > 0 {
		brushPanels := make([]string, 0, len(effective.Brushes))
		for srcPanel := range effective.Brushes {
			brushPanels = append(brushPanels, srcPanel)
		}
		slices.Sort(brushPanels)
		for _, srcPanel := range brushPanels {
			brush := effective.Brushes[srcPanel]
			if len(brush.Values) == 0 && len(brush.EntityIDs) == 0 && len(brush.RowRefs) == 0 {
				continue
			}
			brushSheet := panelSheetName[srcPanel]
			if brushSheet == "" {
				brushSheet = sheet.Name
			}
			visited := map[string]bool{srcPanel: true}
			type hop struct {
				panelID string
				field   string
			}
			queue := []hop{{panelID: srcPanel, field: brush.Field}}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				for _, link := range spec.Links {
					var nextTargets []string
					if link.SourcePanelID == cur.panelID {
						nextTargets = link.TargetPanelIDs
					} else if link.Direction == "bidirectional" && slices.Contains(link.TargetPanelIDs, cur.panelID) {
						nextTargets = []string{link.SourcePanelID}
					}
					for _, next := range nextTargets {
						if visited[next] {
							continue
						}
						visited[next] = true
						field := cur.field
						if link.Field != "" {
							field = link.Field
						}
						predicatesByPanel[next] = append(predicatesByPanel[next], rowPredicate{
							sourceKind:    "crossFilter",
							sourceID:      link.ID,
							sourceSheet:   brushSheet,
							field:         field,
							allowedValues: brush.Values,
							entityIDs:     brush.EntityIDs,
							rowRefs:       brush.RowRefs,
						})
						queue = append(queue, hop{panelID: next, field: field})
					}
				}
			}
		}
	}

	// Build control states (distinct options & bounds).
	privateSet := map[string]bool{}
	for _, id := range privateIDs {
		privateSet[id] = true
	}
	controlStates := make([]DashboardControlState, 0, len(spec.Controls))
	for _, c := range spec.Controls {
		cs := evaluateControlState(ctx, eval, sheet, ownerIdx, c, privateSet[c.ID])
		controlStates = append(controlStates, cs)
	}

	// Evaluate every panel.
	results := make([]DashboardPanelResult, 0, len(spec.Panels))
	h := sha256.New()
	chartHashText(h, sheet.Name)
	chartHashText(h, spec.ID)
	if selBytes, err := json.Marshal(effective); err == nil {
		h.Write(selBytes)
	}

	panelBrushField := make(map[string]string, len(spec.Panels))
	for _, link := range spec.Links {
		if link.Field == "" {
			continue
		}
		if _, exists := panelBrushField[link.SourcePanelID]; !exists {
			panelBrushField[link.SourcePanelID] = link.Field
		}
		if link.Direction == "bidirectional" {
			for _, target := range link.TargetPanelIDs {
				if _, exists := panelBrushField[target]; !exists {
					panelBrushField[target] = link.Field
				}
			}
		}
	}

	for _, panel := range spec.Panels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		preds := predicatesByPanel[panel.ID]
		measureOverride := measureOverrideByPanel[panel.ID]
		sortOvr, hasSortOvr := effective.Sort[panel.ID]
		res, err := evaluateDashboardPanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, measureOverride, sortOvr, hasSortOvr, panelBrushField[panel.ID])
		if err != nil {
			return nil, fmt.Errorf("panel %q: %w", panel.ID, err)
		}
		if b, err := json.Marshal(res); err == nil {
			h.Write(b)
		}
		results = append(results, res)
	}

	out := &DashboardEvaluation{
		DashboardID:              spec.ID,
		Title:                    spec.Title,
		Sheet:                    sheet.Name,
		Fingerprint:              hex.EncodeToString(h.Sum(nil)),
		UsingDefaults:            usingDefaults,
		EffectiveSelection:       effective,
		SessionPrivateControlIDs: privateIDs,
		Controls:                 controlStates,
		Panels:                   results,
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxDashboardResponseBytes {
		return nil, fmt.Errorf("dashboard evaluation exceeds %d KiB page budget (%d bytes); reduce table pageSize or panel count", MaxDashboardResponseBytes>>10, len(encoded))
	}
	return out, nil
}

func evaluateControlState(ctx context.Context, eval *Evaluator, sheet *Sheet, sheetIdx int, ctrl DashboardControl, hasOverride bool) DashboardControlState {
	cs := DashboardControlState{
		ID:                 ctrl.ID,
		Kind:               ctrl.Kind,
		Label:              ctrl.Label,
		Field:              ctrl.Field,
		Private:            ctrl.Private,
		HasSessionOverride: hasOverride,
	}
	if ctrl.Range == "" {
		return cs
	}
	r, err := ParseRange(ctrl.Range)
	if err != nil {
		return cs
	}
	firstRow, header := detectTableHeader(eval, sheet, sheetIdx, r, "auto")
	colIdx, ok := resolveFieldColumn(eval, sheet, sheetIdx, r, header, ctrl.Field)
	if !ok {
		return cs
	}
	seen := map[string]bool{}
	var minV, maxV *float64
	for row := firstRow; row <= r.End.Row; row++ {
		if (row-firstRow)%256 == 0 && ctx.Err() != nil {
			break
		}
		v := readEvaluatedCell(eval, sheet, sheetIdx, Cell{Row: row, Col: colIdx})
		switch ctrl.Kind {
		case "slicer":
			if len(cs.DistinctValues) >= maxControlDistinctValues {
				continue
			}
			tv, key := valueToTypedFilter(v)
			if key != "" && !seen[key] {
				seen[key] = true
				cs.DistinctValues = append(cs.DistinctValues, tv)
			}
		case "timeline":
			if serial, ok := valueAsDateSerial(v); ok {
				if minV == nil || serial < *minV {
					s := serial
					minV = &s
				}
				if maxV == nil || serial > *maxV {
					s := serial
					maxV = &s
				}
			}
		case "range":
			if v.Kind == KindNumber && !math.IsNaN(v.Num) && !math.IsInf(v.Num, 0) {
				if minV == nil || v.Num < *minV {
					n := v.Num
					minV = &n
				}
				if maxV == nil || v.Num > *maxV {
					n := v.Num
					maxV = &n
				}
			}
		}
	}
	cs.MinValue = minV
	cs.MaxValue = maxV
	if ctrl.Kind == "timeline" {
		if minV != nil {
			cs.MinDate = SerialDate(*minV)
		}
		if maxV != nil {
			cs.MaxDate = SerialDate(*maxV)
		}
	}
	return cs
}

func readEvaluatedCell(eval *Evaluator, sheet *Sheet, sheetIdx int, cell Cell) Value {
	raw := sheet.Cells[cell.String()]
	if IsFormula(raw) {
		return eval.Value(sheetIdx, cell)
	}
	return ParseInput(raw)
}

func detectTableHeader(eval *Evaluator, sheet *Sheet, sheetIdx int, r Range, mode string) (firstDataRow int, hasHeader bool) {
	first := r.Start.Row
	switch mode {
	case "first":
		if r.Rows() > 1 {
			return first + 1, true
		}
		return first + 1, true
	case "none":
		return first, false
	default: // auto
		if r.Rows() <= 1 {
			return first, false
		}
		for col := r.Start.Col; col <= r.End.Col; col++ {
			v := readEvaluatedCell(eval, sheet, sheetIdx, Cell{Row: first, Col: col})
			if v.Kind != KindText || strings.TrimSpace(v.Text) == "" {
				return first, false
			}
		}
		return first + 1, true
	}
}

// resolveFieldColumn resolves either an uppercase column letter ("B") or a
// case-insensitive header text match within r (or the control range).
func resolveFieldColumn(eval *Evaluator, sheet *Sheet, sheetIdx int, r Range, hasHeader bool, field string) (int, bool) {
	field = strings.TrimSpace(field)
	if field == "" {
		return -1, false
	}
	if col := ColumnIndex(field); col >= 0 && ColumnName(col) == field {
		return col, true
	}
	if hasHeader {
		for col := r.Start.Col; col <= r.End.Col; col++ {
			v := readEvaluatedCell(eval, sheet, sheetIdx, Cell{Row: r.Start.Row, Col: col})
			if v.Kind == KindText && strings.EqualFold(strings.TrimSpace(v.Text), field) {
				return col, true
			}
		}
	}
	return -1, false
}

func valueToTypedFilter(v Value) (TypedFilterValue, string) {
	switch v.Kind {
	case KindText:
		return TypedFilterValue{Kind: "text", Text: v.Text}, "text:" + v.Text
	case KindNumber:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			return TypedFilterValue{}, ""
		}
		n := round15(v.Num)
		return TypedFilterValue{Kind: "number", Num: &n}, "number:" + strconv.FormatFloat(n, 'g', -1, 64)
	case KindBool:
		b := v.Bool
		return TypedFilterValue{Kind: "bool", Bool: &b}, "bool:" + strconv.FormatBool(b)
	case KindEmpty:
		return TypedFilterValue{Kind: "empty"}, "empty:"
	default:
		return TypedFilterValue{}, ""
	}
}

func matchesTypedFilter(v Value, tf TypedFilterValue) bool {
	switch tf.Kind {
	case "text":
		return v.Kind == KindText && v.Text == tf.Text
	case "number":
		return v.Kind == KindNumber && tf.Num != nil && round15(v.Num) == round15(*tf.Num)
	case "bool":
		return v.Kind == KindBool && tf.Bool != nil && v.Bool == *tf.Bool
	case "empty":
		return v.Kind == KindEmpty
	default:
		return false
	}
}

func valueAsDateSerial(v Value) (float64, bool) {
	if v.Kind == KindNumber && !math.IsNaN(v.Num) && !math.IsInf(v.Num, 0) {
		return v.Num, true
	}
	if v.Kind == KindText {
		return parseISODateSerial(v.Text)
	}
	return 0, false
}

func filterSheetRows(ctx context.Context, eval *Evaluator, sheet *Sheet, sheetIdx int, r Range, firstDataRow int, hasHeader bool, preds []rowPredicate) ([]int, int, error) {
	total := max(0, r.End.Row-firstDataRow+1)
	if len(preds) == 0 {
		matched := make([]int, total)
		for i := range matched {
			matched[i] = firstDataRow + i
		}
		return matched, total, nil
	}
	// Pre-resolve column index for each predicate.
	type resolvedPred struct {
		pred   rowPredicate
		colIdx int
		rowSet map[int]bool
	}
	resolved := make([]resolvedPred, 0, len(preds))
	for _, p := range preds {
		sameSheet := p.sourceSheet == "" || strings.EqualFold(p.sourceSheet, sheet.Name)
		colIdx, ok := resolveFieldColumn(eval, sheet, sheetIdx, r, hasHeader, p.field)
		if !ok && p.controlRange != "" && sameSheet {
			if cr, err := ParseRange(p.controlRange); err == nil {
				_, cHeader := detectTableHeader(eval, sheet, sheetIdx, cr, "auto")
				colIdx, ok = resolveFieldColumn(eval, sheet, sheetIdx, cr, cHeader, p.field)
			}
		}
		if !ok && (!sameSheet || len(p.rowRefs) == 0) {
			// If a predicate targets a field not present in this panel's range, skip cleanly only if range doesn't overlap; otherwise match nothing.
			colIdx = -1
		}
		var rowSet map[int]bool
		if len(p.rowRefs) > 0 && sameSheet {
			rowSet = make(map[int]bool, len(p.rowRefs))
			for _, rr := range p.rowRefs {
				rowSet[rr] = true
			}
		}
		resolved = append(resolved, resolvedPred{pred: p, colIdx: colIdx, rowSet: rowSet})
	}

	matched := make([]int, 0, total)
	for row := firstDataRow; row <= r.End.Row; row++ {
		if (row-firstDataRow)%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
		}
		pass := true
		for _, rp := range resolved {
			if rp.rowSet != nil && !rp.rowSet[row+1] {
				pass = false
				break
			}
			if rp.colIdx < 0 {
				if len(rp.pred.allowedValues) > 0 || rp.pred.dateStart != nil || rp.pred.dateEnd != nil || rp.pred.numMin != nil || rp.pred.numMax != nil || len(rp.pred.entityIDs) > 0 {
					pass = false
					break
				}
				continue
			}
			v := readEvaluatedCell(eval, sheet, sheetIdx, Cell{Row: row, Col: rp.colIdx})
			if len(rp.pred.allowedValues) > 0 {
				hit := false
				for _, av := range rp.pred.allowedValues {
					if matchesTypedFilter(v, av) {
						hit = true
						break
					}
				}
				if !hit {
					pass = false
					break
				}
			}
			if len(rp.pred.entityIDs) > 0 {
				if !slices.Contains(rp.pred.entityIDs, v.String()) {
					pass = false
					break
				}
			}
			if rp.pred.dateStart != nil || rp.pred.dateEnd != nil {
				serial, ok := valueAsDateSerial(v)
				if !ok {
					pass = false
					break
				}
				if rp.pred.dateStart != nil && serial < *rp.pred.dateStart {
					pass = false
					break
				}
				if rp.pred.dateEnd != nil && serial > *rp.pred.dateEnd {
					pass = false
					break
				}
			}
			if rp.pred.numMin != nil || rp.pred.numMax != nil {
				if v.Kind != KindNumber || math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
					pass = false
					break
				}
				if rp.pred.numMin != nil && v.Num < *rp.pred.numMin {
					pass = false
					break
				}
				if rp.pred.numMax != nil && v.Num > *rp.pred.numMax {
					pass = false
					break
				}
			}
		}
		if pass {
			matched = append(matched, row)
		}
	}
	return matched, total, nil
}

// formatLiteralCell serializes an evaluated Value into a safe non-formula cell string
// for transient filtered sheets (never re-evaluating formulas on shifted rows).
func formatLiteralCell(v Value) string {
	switch v.Kind {
	case KindEmpty:
		return ""
	case KindNumber:
		return strconv.FormatFloat(v.Num, 'g', 17, 64)
	case KindBool:
		if v.Bool {
			return "TRUE"
		}
		return "FALSE"
	case KindError:
		return v.Text
	case KindText:
		// Prefix with apostrophe if raw text could be misparsed as formula, number, bool, or error.
		if strings.HasPrefix(v.Text, "=") || strings.HasPrefix(v.Text, "'") {
			return "'" + v.Text
		}
		if parsed := ParseInput(v.Text); parsed.Kind != KindText {
			return "'" + v.Text
		}
		return v.Text
	default:
		return ""
	}
}

func buildTransientFilteredWorkbook(eval *Evaluator, srcSheet *Sheet, srcIdx int, r Range, cols []int, hasHeader bool, matchedRows []int) (*Workbook, *Sheet, int) {
	ts := NewSheet(srcSheet.Name, srcSheet.RTL)
	destRow := r.Start.Row
	if hasHeader {
		for _, col := range cols {
			v := readEvaluatedCell(eval, srcSheet, srcIdx, Cell{Row: r.Start.Row, Col: col})
			if lit := formatLiteralCell(v); lit != "" {
				ts.Cells[Cell{Row: destRow, Col: col}.String()] = lit
			}
		}
		destRow++
	}
	for _, srcRow := range matchedRows {
		for _, col := range cols {
			v := readEvaluatedCell(eval, srcSheet, srcIdx, Cell{Row: srcRow, Col: col})
			if lit := formatLiteralCell(v); lit != "" {
				ts.Cells[Cell{Row: destRow, Col: col}.String()] = lit
			}
		}
		destRow++
	}
	lastRow := destRow - 1
	twb := &Workbook{Active: 0, Sheets: []*Sheet{ts}}
	return twb, ts, lastRow
}

func rewriteRangeEndRow(rangeExpr string, startRow, newEndRow int) string {
	parts := strings.Split(rangeExpr, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		pr, err := ParseRange(strings.TrimSpace(part))
		if err != nil {
			out = append(out, strings.TrimSpace(part))
			continue
		}
		pr.Start.Row = startRow
		pr.End.Row = newEndRow
		out = append(out, pr.String())
	}
	return strings.Join(out, ",")
}

func evaluateDashboardPanel(
	ctx context.Context,
	wb *Workbook,
	sheet *Sheet,
	ownerIdx int,
	eval *Evaluator,
	panel DashboardPanel,
	preds []rowPredicate,
	measureOverride string,
	sortOvr PanelSortOverride,
	hasSortOvr bool,
	brushField string,
) (DashboardPanelResult, error) {
	res := DashboardPanelResult{
		PanelID:        panel.ID,
		Kind:           panel.Kind,
		Title:          panel.Title,
		FiltersApplied: len(preds) > 0,
		RefitModels:    panel.RefitModels,
	}

	switch panel.Kind {
	case "chart":
		return evaluateChartPanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, brushField, res)
	case "analysis":
		return evaluateAnalysisPanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, res)
	case "scorecard":
		return evaluateScorecardPanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, measureOverride, res)
	case "gauge":
		return evaluateGaugePanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, measureOverride, res)
	case "table":
		return evaluateTablePanel(ctx, wb, sheet, ownerIdx, eval, panel, preds, sortOvr, hasSortOvr, res)
	default:
		return res, fmt.Errorf("unsupported panel kind %q", panel.Kind)
	}
}

func resolvePanelSourceSheet(wb *Workbook, owner *Sheet, ownerIdx int, sourceSheetName string) (*Sheet, int, error) {
	if strings.TrimSpace(sourceSheetName) == "" {
		return owner, ownerIdx, nil
	}
	s, idx := wb.Sheet(sourceSheetName)
	if s == nil {
		return nil, -1, fmt.Errorf("sourceSheet %q not found", sourceSheetName)
	}
	return s, idx, nil
}

func collectPanelBrushValues(ctx context.Context, eval *Evaluator, srcSheet *Sheet, srcIdx int, r Range, headersMode, brushField string) []TypedFilterValue {
	if strings.TrimSpace(brushField) == "" {
		return nil
	}
	firstDataRow, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, headersMode)
	colIdx, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, brushField)
	if !ok {
		return nil
	}
	seen := make(map[string]bool)
	values := make([]TypedFilterValue, 0, 8)
	for row := firstDataRow; row <= r.End.Row && len(values) < maxPanelBrushValues; row++ {
		if (row-firstDataRow)%256 == 0 && ctx.Err() != nil {
			break
		}
		v := readEvaluatedCell(eval, srcSheet, srcIdx, Cell{Row: row, Col: colIdx})
		tv, key := valueToTypedFilter(v)
		if key != "" && !seen[key] {
			seen[key] = true
			values = append(values, tv)
		}
	}
	return values
}

func evaluateChartPanel(ctx context.Context, wb *Workbook, sheet *Sheet, ownerIdx int, eval *Evaluator, panel DashboardPanel, preds []rowPredicate, brushField string, res DashboardPanelResult) (DashboardPanelResult, error) {
	idx := slices.IndexFunc(sheet.Charts, func(c Chart) bool { return c.ID == panel.ChartID })
	if idx < 0 {
		return res, fmt.Errorf("chart %q not found", panel.ChartID)
	}
	chart := sheet.Charts[idx]
	if res.Title == "" {
		res.Title = chart.Title
	}

	// Pivot-backed chart: bind typed pivot output to any compatible chart mark (including XY!).
	if panel.AnalysisID != "" {
		aIdx := slices.IndexFunc(sheet.Analyses, func(a AnalysisSpec) bool { return a.ID == panel.AnalysisID })
		if aIdx < 0 {
			return res, fmt.Errorf("pivot analysis %q not found", panel.AnalysisID)
		}
		aSpec := sheet.Analyses[aIdx]
		if aSpec.Method != "pivot" {
			return res, fmt.Errorf("chart panel %q analysisId %q must be a pivot analysis", panel.ID, panel.AnalysisID)
		}
		if brushField != "" {
			if normSpec, pr, _, vErr := validateAnalysis(aSpec); vErr == nil {
				if vals := collectPanelBrushValues(ctx, eval, sheet, ownerIdx, pr, normSpec.Headers, brushField); len(vals) > 0 {
					res.BrushField = brushField
					res.BrushValues = vals
				}
			}
		}
		aRes, err := evaluateAnalysisPanel(ctx, wb, sheet, ownerIdx, eval, DashboardPanel{
			ID:         panel.ID + ":pivot",
			Kind:       "analysis",
			AnalysisID: panel.AnalysisID,
		}, preds, DashboardPanelResult{PanelID: panel.ID, Kind: "analysis", FiltersApplied: len(preds) > 0})
		if err != nil {
			return res, err
		}
		res.TotalRows = aRes.TotalRows
		res.MatchedRows = aRes.MatchedRows
		res.FilteredOutRows = aRes.FilteredOutRows
		res.FilteredSourceRows = aRes.FilteredSourceRows

		preview, err := previewPivotBackedChart(ctx, chart, aSpec, aRes.Analysis)
		if err != nil {
			return res, err
		}
		res.Chart = preview
		return res, nil
	}

	srcSheet, srcIdx, err := resolvePanelSourceSheet(wb, sheet, ownerIdx, chart.SourceSheet)
	if err != nil {
		return res, err
	}
	r, cols, _, err := chart.chartLayout()
	if err != nil {
		return res, err
	}
	if chart.Extend {
		r, _, err = extendChartRange(ctx, srcSheet, r, cols, chart.Orientation == "rows")
		if err != nil {
			return res, err
		}
	}
	if brushField != "" && chart.Orientation != "rows" {
		if vals := collectPanelBrushValues(ctx, eval, srcSheet, srcIdx, r, chart.Headers, brushField); len(vals) > 0 {
			res.BrushField = brushField
			res.BrushValues = vals
		}
	}
	if len(preds) == 0 || chart.Orientation == "rows" {
		if len(preds) > 0 && chart.Orientation == "rows" {
			res.FiltersApplied = false
			res.Warnings = append(res.Warnings, "Row-oriented charts do not support dashboard row filtering; showing unfiltered data.")
		}
		preview, err := PreviewChartContext(ctx, wb, sheet, chart)
		if err != nil {
			return res, err
		}
		res.TotalRows = preview.Rows
		res.MatchedRows = preview.Rows
		res.Chart = preview.ProfileOnly()
		return res, nil
	}

	firstDataRow, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, chart.Headers)
	matchedRows, totalRows, err := filterSheetRows(ctx, eval, srcSheet, srcIdx, r, firstDataRow, hasHeader, preds)
	if err != nil {
		return res, err
	}
	res.TotalRows = totalRows
	res.MatchedRows = len(matchedRows)
	res.FilteredOutRows = totalRows - len(matchedRows)
	res.FilteredSourceRows = make([]int, len(matchedRows))
	for i, mr := range matchedRows {
		res.FilteredSourceRows[i] = mr + 1
	}

	if len(matchedRows) == 0 {
		res.Chart = &ChartPreview{
			Range:    chart.Range,
			Rows:     0,
			Included: 0,
			Excluded: map[string]int{},
			Summary:  fmt.Sprintf("%s · 0 of %d rows matched active filters", chart.Range, totalRows),
			Warnings: []string{"No rows match the active filters."},
		}
		res.Warnings = append(res.Warnings, "No rows match the active filters.")
		return res, nil
	}

	// Build transient filtered workbook containing header + matched rows with evaluated scalar values.
	twb, ts, lastRow := buildTransientFilteredWorkbook(eval, srcSheet, srcIdx, r, cols, hasHeader, matchedRows)
	filteredChart := chart
	filteredChart.SourceSheet = ""
	filteredChart.Extend = false
	filteredChart.Range = rewriteRangeEndRow(chart.Range, r.Start.Row, lastRow)
	if hasHeader {
		filteredChart.Headers = "first"
	} else {
		filteredChart.Headers = "none"
	}
	if chart.Graph != nil && strings.TrimSpace(chart.Graph.NodeRange) != "" {
		gCopy := *chart.Graph
		nodeSheet, nodeIdx, nErr := resolvePanelSourceSheet(wb, srcSheet, srcIdx, chart.Graph.NodeSheet)
		if nErr == nil && nodeSheet != nil {
			if nr, rErr := ParseRange(chart.Graph.NodeRange); rErr == nil {
				nsName := "__nodes"
				if nodeSheet != srcSheet && nodeSheet.Name != ts.Name {
					nsName = nodeSheet.Name
				}
				ns := NewSheet(nsName, nodeSheet.RTL)
				for row := nr.Start.Row; row <= nr.End.Row; row++ {
					for col := nr.Start.Col; col <= nr.End.Col; col++ {
						v := readEvaluatedCell(eval, nodeSheet, nodeIdx, Cell{Row: row, Col: col})
						if lit := formatLiteralCell(v); lit != "" {
							ns.Cells[Cell{Row: row, Col: col}.String()] = lit
						}
					}
				}
				twb.Sheets = append(twb.Sheets, ns)
				gCopy.NodeSheet = ns.Name
			}
		}
		filteredChart.Graph = &gCopy
	}
	if len(chart.Subtotals) > 0 {
		rowMap := make(map[int]int, len(matchedRows))
		destRow := r.Start.Row
		if hasHeader {
			destRow++
		}
		for _, srcRow := range matchedRows {
			rowMap[srcRow] = destRow
			destRow++
		}
		remapped := make([]string, 0, len(chart.Subtotals))
		for _, ref := range chart.Subtotals {
			if c, cErr := ParseCell(ref); cErr == nil {
				if newRow, ok := rowMap[c.Row]; ok {
					remapped = append(remapped, Cell{Row: newRow, Col: c.Col}.String())
				}
			}
		}
		filteredChart.Subtotals = remapped
	}

	preview, err := PreviewChartContext(ctx, twb, ts, filteredChart)
	if err != nil {
		return res, err
	}
	res.Chart = preview.ProfileOnly()
	return res, nil
}

func previewPivotBackedChart(ctx context.Context, chart Chart, pivotSpec AnalysisSpec, summary *AnalysisSummary) (*ChartPreview, error) {
	if summary == nil || len(summary.Results) == 0 {
		return &ChartPreview{
			Range:    pivotSpec.Range,
			Rows:     0,
			Included: 0,
			Excluded: map[string]int{},
			Summary:  "Pivot returned 0 rows for active filters",
			Warnings: []string{"No rows match the active filters."},
		}, nil
	}

	// Group pivot rows by group key, collecting each (field, metric, column) series value.
	var groupOrder []string
	groupIndex := map[string]int{}
	var seriesOrder []string
	seriesIndex := map[string]int{}
	grid := map[[2]int]float64{}

	for _, row := range summary.Results {
		if row.Estimate == nil || row.Status == "total" {
			continue
		}
		gKey := strings.Join(row.Group, " / ")
		if gKey == "" {
			gKey = "All"
		}
		gi, ok := groupIndex[gKey]
		if !ok {
			gi = len(groupOrder)
			groupIndex[gKey] = gi
			groupOrder = append(groupOrder, gKey)
		}
		sParts := []string{row.Field}
		if row.Metric != "" {
			sParts = append(sParts, row.Metric)
		}
		if len(row.Column) > 0 {
			sParts = append(sParts, strings.Join(row.Column, "/"))
		}
		sKey := strings.Join(sParts, " ")
		si, ok := seriesIndex[sKey]
		if !ok {
			si = len(seriesOrder)
			seriesIndex[sKey] = si
			seriesOrder = append(seriesOrder, sKey)
		}
		grid[[2]int{gi, si}] = *row.Estimate
	}

	if len(groupOrder) == 0 || len(seriesOrder) == 0 {
		return &ChartPreview{
			Range:    pivotSpec.Range,
			Rows:     0,
			Included: 0,
			Excluded: map[string]int{},
			Summary:  "Pivot produced no numeric estimates",
			Warnings: []string{"Pivot produced no numeric estimates."},
		}, nil
	}

	ts := NewSheet("PivotView", false)
	twb := &Workbook{Active: 0, Sheets: []*Sheet{ts}}

	transientChart := chart
	transientChart.SourceSheet = ""
	transientChart.Extend = false
	transientChart.Headers = "first"

	if xyChart(chart.Type) {
		// For XY scatter/bubble charts backed by pivot output: each series column is a numeric coordinate.
		if len(seriesOrder) < 2 {
			return nil, fmt.Errorf("pivot-backed %s chart requires at least 2 numeric pivot series", chart.Type)
		}
		for si, sName := range seriesOrder {
			ts.Cells[Cell{Row: 0, Col: si}.String()] = sName
		}
		for gi := range groupOrder {
			for si := range seriesOrder {
				if val, ok := grid[[2]int{gi, si}]; ok {
					ts.Cells[Cell{Row: gi + 1, Col: si}.String()] = strconv.FormatFloat(val, 'g', 17, 64)
				}
			}
		}
		transientChart.Series = nil
		endCol := len(seriesOrder) - 1
		if chart.Type == "bubble" && endCol > 2 {
			endCol = 2
		}
		transientChart.Range = Range{Start: Cell{0, 0}, End: Cell{len(groupOrder), endCol}}.String()
	} else {
		ts.Cells["A1"] = "Group"
		for si, sName := range seriesOrder {
			ts.Cells[Cell{Row: 0, Col: si + 1}.String()] = sName
		}
		for gi, gName := range groupOrder {
			ts.Cells[Cell{Row: gi + 1, Col: 0}.String()] = formatLiteralCell(Text(gName))
			for si := range seriesOrder {
				if val, ok := grid[[2]int{gi, si}]; ok {
					ts.Cells[Cell{Row: gi + 1, Col: si + 1}.String()] = strconv.FormatFloat(val, 'g', 17, 64)
				}
			}
		}
		transientChart.Series = nil
		transientChart.Range = Range{Start: Cell{0, 0}, End: Cell{len(groupOrder), len(seriesOrder)}}.String()
	}

	preview, err := PreviewChartContext(ctx, twb, ts, transientChart)
	if err != nil {
		return nil, err
	}
	return preview.ProfileOnly(), nil
}

func evaluateAnalysisPanel(ctx context.Context, wb *Workbook, sheet *Sheet, ownerIdx int, eval *Evaluator, panel DashboardPanel, preds []rowPredicate, res DashboardPanelResult) (DashboardPanelResult, error) {
	idx := slices.IndexFunc(sheet.Analyses, func(a AnalysisSpec) bool { return a.ID == panel.AnalysisID })
	if idx < 0 {
		return res, fmt.Errorf("analysis %q not found", panel.AnalysisID)
	}
	spec := sheet.Analyses[idx]
	normSpec, r, fields, err := validateAnalysis(spec)
	if err != nil {
		return res, err
	}
	firstDataRow, hasHeader := detectTableHeader(eval, sheet, ownerIdx, r, normSpec.Headers)
	matchedRows, totalRows, err := filterSheetRows(ctx, eval, sheet, ownerIdx, r, firstDataRow, hasHeader, preds)
	if err != nil {
		return res, err
	}
	res.TotalRows = totalRows
	res.MatchedRows = len(matchedRows)
	res.FilteredOutRows = totalRows - len(matchedRows)
	res.FilteredSourceRows = make([]int, len(matchedRows))
	matchedRowSet := make(map[int]bool, len(matchedRows))
	for i, mr := range matchedRows {
		res.FilteredSourceRows[i] = mr + 1
		matchedRowSet[mr+1] = true
	}

	filtersActive := len(preds) > 0
	shouldRecomputeFiltered := filtersActive && (normSpec.Method == "pivot" || panel.RefitModels)

	if !filtersActive {
		out, err := RunAnalysis(ctx, wb, sheet, normSpec)
		if err != nil {
			return res, err
		}
		res.Analysis = &AnalysisSummary{
			AnalysisID: spec.ID,
			Method:     normSpec.Method,
			Profile:    out.Profile,
			Results:    out.Results,
			Total:      len(out.Results),
			Warnings:   out.Warnings,
		}
		return res, nil
	}

	if shouldRecomputeFiltered {
		if len(matchedRows) == 0 {
			warn := "No rows match the active filters."
			if normSpec.Method != "pivot" {
				warn = "No rows match the active filters; model not refit."
			}
			res.Warnings = append(res.Warnings, warn)
			res.Analysis = &AnalysisSummary{
				AnalysisID: spec.ID,
				Method:     normSpec.Method,
				Results:    []AnalysisRow{},
				Total:      0,
				Warnings:   []string{warn},
			}
			return res, nil
		}
		twb, ts, lastRow := buildTransientFilteredWorkbook(eval, sheet, ownerIdx, r, fields, hasHeader, matchedRows)
		filteredSpec := normSpec.clone()
		filteredSpec.Range = Range{Start: Cell{Row: r.Start.Row, Col: r.Start.Col}, End: Cell{Row: lastRow, Col: r.End.Col}}.String()
		if hasHeader {
			filteredSpec.Headers = "first"
		} else {
			filteredSpec.Headers = "none"
		}
		out, err := RunAnalysis(ctx, twb, ts, filteredSpec)
		if err != nil {
			return res, err
		}
		if normSpec.Method != "pivot" {
			res.RefitApplied = true
		}
		res.Analysis = &AnalysisSummary{
			AnalysisID: spec.ID,
			Method:     normSpec.Method,
			Profile:    out.Profile,
			Results:    out.Results,
			Total:      len(out.Results),
			Warnings:   out.Warnings,
		}
		return res, nil
	}

	// RefitModels == false for statistical/model analysis: keep full-population fit intact and filter displayed rows only.
	out, err := RunAnalysis(ctx, wb, sheet, normSpec)
	if err != nil {
		return res, err
	}
	res.RefitApplied = false
	note := "Model fit retained on full population (refitModels=false); displayed rows filtered."
	res.Warnings = append(res.Warnings, note)

	displayed := out.Results
	if len(normSpec.Groups) > 0 {
		filtered := make([]AnalysisRow, 0, len(out.Results))
		for _, row := range out.Results {
			if len(row.sourceRows) == 0 {
				filtered = append(filtered, row)
				continue
			}
			for _, sr := range row.sourceRows {
				if matchedRowSet[sr] {
					filtered = append(filtered, row)
					break
				}
			}
		}
		displayed = filtered
	}
	warnings := append(slices.Clone(out.Warnings), note)
	res.Analysis = &AnalysisSummary{
		AnalysisID: spec.ID,
		Method:     normSpec.Method,
		Profile:    out.Profile,
		Results:    displayed,
		Total:      len(displayed),
		Warnings:   warnings,
	}
	return res, nil
}

func aggregateField(eval *Evaluator, sheet *Sheet, sheetIdx int, colIdx int, rows []int, agg string) (val *float64, count int, missing int) {
	if agg == "" {
		agg = "sum"
	}
	var sum, minV, maxV, last float64
	for _, r := range rows {
		v := readEvaluatedCell(eval, sheet, sheetIdx, Cell{Row: r, Col: colIdx})
		if v.Kind != KindNumber || math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			missing++
			continue
		}
		if count == 0 {
			minV, maxV = v.Num, v.Num
		} else {
			minV = min(minV, v.Num)
			maxV = max(maxV, v.Num)
		}
		sum += v.Num
		last = v.Num
		count++
	}
	if agg == "count" {
		c := float64(count)
		return &c, count, missing
	}
	if count == 0 {
		return nil, 0, missing
	}
	var out float64
	switch agg {
	case "avg":
		out = sum / float64(count)
	case "min":
		out = minV
	case "max":
		out = maxV
	case "latest":
		out = last
	default: // sum
		out = sum
	}
	if math.IsNaN(out) || math.IsInf(out, 0) {
		return nil, count, missing
	}
	out = round15(out)
	return &out, count, missing
}

func evaluateScorecardPanel(ctx context.Context, wb *Workbook, sheet *Sheet, ownerIdx int, eval *Evaluator, panel DashboardPanel, preds []rowPredicate, measureOverride string, res DashboardPanelResult) (DashboardPanelResult, error) {
	srcSheet, srcIdx, err := resolvePanelSourceSheet(wb, sheet, ownerIdx, panel.SourceSheet)
	if err != nil {
		return res, err
	}
	r, err := ParseRange(panel.Range)
	if err != nil {
		return res, err
	}
	firstDataRow, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, panel.Headers)
	matchedRows, totalRows, err := filterSheetRows(ctx, eval, srcSheet, srcIdx, r, firstDataRow, hasHeader, preds)
	if err != nil {
		return res, err
	}
	res.TotalRows = totalRows
	res.MatchedRows = len(matchedRows)
	res.FilteredOutRows = totalRows - len(matchedRows)

	valueField := panel.ValueField
	if measureOverride != "" {
		valueField = measureOverride
	}
	valCol, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, valueField)
	if !ok {
		return res, fmt.Errorf("scorecard valueField %q not found in %s", valueField, panel.Range)
	}
	agg := panel.Aggregate
	if agg == "" {
		agg = "sum"
	}
	val, count, missing := aggregateField(eval, srcSheet, srcIdx, valCol, matchedRows, agg)

	sc := &ScorecardResult{
		ValueField:    valueField,
		BaselineField: panel.BaselineField,
		Aggregate:     agg,
		Value:         val,
		Count:         count,
		Missing:       missing,
		Status:        "ok",
	}
	if val == nil {
		sc.Status = "missing"
	}

	var baseline *float64
	if panel.BaselineField != "" {
		baseCol, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, panel.BaselineField)
		if !ok {
			return res, fmt.Errorf("scorecard baselineField %q not found in %s", panel.BaselineField, panel.Range)
		}
		baseline, _, _ = aggregateField(eval, srcSheet, srcIdx, baseCol, matchedRows, agg)
	} else if panel.Target != nil {
		baseline = cloneFloatPtr(panel.Target)
	}
	sc.Baseline = baseline

	if val != nil && baseline != nil {
		d := round15(*val - *baseline)
		sc.Delta = &d
		if *baseline == 0 {
			sc.ZeroBaseline = true
			res.Warnings = append(res.Warnings, "Baseline is zero; percentage change is undefined.")
		} else {
			pct := round15(((*val - *baseline) / math.Abs(*baseline)) * 100)
			if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
				sc.PercentDelta = &pct
			}
		}
	}

	res.Scorecard = sc
	return res, nil
}

func evaluateGaugePanel(ctx context.Context, wb *Workbook, sheet *Sheet, ownerIdx int, eval *Evaluator, panel DashboardPanel, preds []rowPredicate, measureOverride string, res DashboardPanelResult) (DashboardPanelResult, error) {
	srcSheet, srcIdx, err := resolvePanelSourceSheet(wb, sheet, ownerIdx, panel.SourceSheet)
	if err != nil {
		return res, err
	}
	r, err := ParseRange(panel.Range)
	if err != nil {
		return res, err
	}
	firstDataRow, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, panel.Headers)
	matchedRows, totalRows, err := filterSheetRows(ctx, eval, srcSheet, srcIdx, r, firstDataRow, hasHeader, preds)
	if err != nil {
		return res, err
	}
	res.TotalRows = totalRows
	res.MatchedRows = len(matchedRows)
	res.FilteredOutRows = totalRows - len(matchedRows)

	valueField := panel.ValueField
	if measureOverride != "" {
		valueField = measureOverride
	}
	valCol, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, valueField)
	if !ok {
		return res, fmt.Errorf("gauge valueField %q not found in %s", valueField, panel.Range)
	}
	agg := panel.Aggregate
	if agg == "" {
		agg = "sum"
	}
	val, count, missing := aggregateField(eval, srcSheet, srcIdx, valCol, matchedRows, agg)

	lo, hi := 0.0, 100.0
	if panel.Min != nil {
		lo = *panel.Min
	}
	if panel.Max != nil {
		hi = *panel.Max
	}

	g := &GaugeResult{
		ValueField: valueField,
		Aggregate:  agg,
		Value:      val,
		Min:        lo,
		Max:        hi,
		Target:     cloneFloatPtr(panel.Target),
		Count:      count,
		Missing:    missing,
	}

	if val == nil {
		g.Status = "missing"
		res.Warnings = append(res.Warnings, "Gauge has no numeric observations; status is missing.")
	} else {
		norm := round15((*val - lo) / (hi - lo))
		clamped := max(0.0, min(1.0, norm))
		g.Normalized = &norm
		g.ClampedRatio = &clamped
		switch {
		case *val > hi:
			g.Status = "over_limit"
			res.Warnings = append(res.Warnings, fmt.Sprintf("Gauge value %s exceeds maximum %s.", NumberText(*val), NumberText(hi)))
		case *val < lo:
			g.Status = "under_limit"
			res.Warnings = append(res.Warnings, fmt.Sprintf("Gauge value %s is below minimum %s.", NumberText(*val), NumberText(lo)))
		default:
			g.Status = "ok"
		}
		if len(panel.Thresholds) > 0 {
			sorted := slices.Clone(panel.Thresholds)
			slices.SortStableFunc(sorted, func(a, b GaugeThreshold) int {
				return cmpFloat(a.Value, b.Value)
			})
			for _, th := range sorted {
				if *val >= th.Value {
					g.ThresholdBand = th.Label
					g.ThresholdHex = th.Color
				}
			}
		}
	}

	res.Gauge = g
	return res, nil
}

func evaluateTablePanel(ctx context.Context, wb *Workbook, sheet *Sheet, ownerIdx int, eval *Evaluator, panel DashboardPanel, preds []rowPredicate, sortOvr PanelSortOverride, hasSortOvr bool, res DashboardPanelResult) (DashboardPanelResult, error) {
	srcSheet, srcIdx, err := resolvePanelSourceSheet(wb, sheet, ownerIdx, panel.SourceSheet)
	if err != nil {
		return res, err
	}
	r, err := ParseRange(panel.Range)
	if err != nil {
		return res, err
	}
	firstDataRow, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, panel.Headers)
	matchedRows, totalRows, err := filterSheetRows(ctx, eval, srcSheet, srcIdx, r, firstDataRow, hasHeader, preds)
	if err != nil {
		return res, err
	}
	res.TotalRows = totalRows
	res.MatchedRows = len(matchedRows)
	res.FilteredOutRows = totalRows - len(matchedRows)

	// Resolve visible columns (strip unselected/hidden columns).
	var colIndices []int
	if len(panel.Columns) > 0 {
		for _, field := range panel.Columns {
			ci, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, field)
			if !ok {
				return res, fmt.Errorf("table column %q not found in %s", field, panel.Range)
			}
			colIndices = append(colIndices, ci)
		}
	} else {
		for col := r.Start.Col; col <= r.End.Col; col++ {
			colIndices = append(colIndices, col)
		}
	}

	columns := make([]TableColumn, len(colIndices))
	colTypes := make([]map[string]int, len(colIndices))
	for i, ci := range colIndices {
		key := ColumnName(ci)
		label := key
		if hasHeader {
			hv := readEvaluatedCell(eval, srcSheet, srcIdx, Cell{Row: r.Start.Row, Col: ci})
			if strings.TrimSpace(hv.String()) != "" {
				label = hv.String()
			}
		}
		columns[i] = TableColumn{Key: key, Label: label}
		colTypes[i] = map[string]int{}
	}

	type rawRow struct {
		sourceRow int
		vals      []Value
	}
	allRows := make([]rawRow, len(matchedRows))
	for ri, sr := range matchedRows {
		vals := make([]Value, len(colIndices))
		for ci, col := range colIndices {
			v := readEvaluatedCell(eval, srcSheet, srcIdx, Cell{Row: sr, Col: col})
			vals[ci] = v
			switch v.Kind {
			case KindNumber:
				colTypes[ci]["number"]++
			case KindText:
				colTypes[ci]["text"]++
			case KindBool:
				colTypes[ci]["boolean"]++
			}
		}
		allRows[ri] = rawRow{sourceRow: sr + 1, vals: vals}
	}
	for i := range columns {
		switch len(colTypes[i]) {
		case 0:
			columns[i].Type = "empty"
		case 1:
			for k := range colTypes[i] {
				columns[i].Type = k
			}
		default:
			columns[i].Type = "mixed"
		}
	}

	sortField := panel.SortField
	sortDir := panel.SortDir
	page := panel.Page
	pageSize := panel.PageSize
	if hasSortOvr {
		if sortOvr.Field != "" {
			sortField = sortOvr.Field
		}
		if sortOvr.Dir != "" {
			sortDir = sortOvr.Dir
		}
		if sortOvr.Page >= 0 {
			page = sortOvr.Page
		}
		if sortOvr.PageSize > 0 {
			pageSize = sortOvr.PageSize
		}
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	if pageSize <= 0 {
		pageSize = DefaultDashboardTablePageSize
	}
	if pageSize > MaxDashboardTablePageSize {
		pageSize = MaxDashboardTablePageSize
	}

	if sortField != "" {
		sortCol := -1
		for i, col := range columns {
			if strings.EqualFold(col.Key, sortField) || strings.EqualFold(col.Label, sortField) {
				sortCol = i
				break
			}
		}
		if sortCol >= 0 {
			slices.SortStableFunc(allRows, func(a, b rawRow) int {
				va, vb := a.vals[sortCol], b.vals[sortCol]
				aMiss := va.Kind == KindEmpty || va.Kind == KindError
				bMiss := vb.Kind == KindEmpty || vb.Kind == KindError
				if aMiss != bMiss {
					if aMiss {
						return 1
					}
					return -1
				}
				c := compareValues(va, vb)
				if sortDir == "desc" {
					c = -c
				}
				return c
			})
		}
	}

	totalPages := 0
	if len(allRows) > 0 {
		totalPages = (len(allRows) + pageSize - 1) / pageSize
	}
	start := page * pageSize
	if start > len(allRows) {
		start = len(allRows)
	}
	end := min(len(allRows), start+pageSize)

	paged := make([]TableRow, 0, end-start)
	for _, rr := range allRows[start:end] {
		cells := make([]TableCell, len(rr.vals))
		for i, v := range rr.vals {
			tc := TableCell{Display: v.String()}
			switch v.Kind {
			case KindNumber:
				n := v.Num
				tc.Kind = "number"
				tc.Num = &n
			case KindText:
				tc.Kind = "text"
			case KindBool:
				b := v.Bool
				tc.Kind = "boolean"
				tc.Bool = &b
			case KindError:
				tc.Kind = "error"
			default:
				tc.Kind = "empty"
			}
			cells[i] = tc
		}
		paged = append(paged, TableRow{SourceRow: rr.sourceRow, Cells: cells})
	}

	res.Table = &TableResult{
		Columns:    columns,
		Rows:       paged,
		TotalRows:  len(allRows),
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		SortField:  sortField,
		SortDir:    sortDir,
	}
	return res, nil
}

// EvaluateStory evaluates every step of a StorySpec deterministically without
// mutating the workbook, supporting dashboard selections, map cameras, and highlights.
func EvaluateStory(ctx context.Context, wb *Workbook, sheet *Sheet, story StorySpec) (*StoryEvaluation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wb == nil || sheet == nil {
		return nil, fmt.Errorf("story evaluation requires a workbook and sheet")
	}
	if err := ValidateStory(story, sheet); err != nil {
		return nil, err
	}
	dashByID := make(map[string]DashboardSpec, len(sheet.Dashboards))
	for _, d := range sheet.Dashboards {
		dashByID[d.ID] = d
	}
	chartByID := make(map[string]Chart, len(sheet.Charts))
	for _, c := range sheet.Charts {
		chartByID[c.ID] = c
	}

	out := &StoryEvaluation{
		StoryID: story.ID,
		Title:   story.Title,
		Sheet:   sheet.Name,
		Steps:   make([]StoryStepEvaluation, 0, len(story.Steps)),
	}
	for i, step := range story.Steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		se := StoryStepEvaluation{
			Index:        i,
			StepID:       step.ID,
			Title:        step.Title,
			Caption:      step.Caption,
			AltText:      step.AltText,
			HighlightIDs: slices.Clone(step.HighlightIDs),
			DurationMs:   step.DurationMs,
			Reduced:      step.ReducedMotion,
		}
		if step.Camera != nil {
			cam := *step.Camera
			se.Camera = &cam
		}
		if step.DashboardID != "" {
			dash := dashByID[step.DashboardID]
			ev, err := EvaluateDashboard(ctx, wb, sheet, dash, step.Selection)
			if err != nil {
				return nil, fmt.Errorf("step %q dashboard %q: %w", step.ID, step.DashboardID, err)
			}
			se.Dashboard = ev
		}
		if len(step.TargetChartIDs) > 0 {
			se.Charts = make(map[string]*ChartPreview, len(step.TargetChartIDs))
			for _, cid := range step.TargetChartIDs {
				ch := chartByID[cid]
				if step.Camera != nil && ch.Map != nil {
					m := ch.Map.Clone()
					if step.Camera.Projection != "" {
						m.Projection = step.Camera.Projection
					}
					m.CenterLon = step.Camera.CenterLon
					m.CenterLat = step.Camera.CenterLat
					m.Zoom = step.Camera.Zoom
					ch.Map = m
				}
				p, err := PreviewChartContext(ctx, wb, sheet, ch)
				if err != nil {
					return nil, fmt.Errorf("step %q chart %q: %w", step.ID, cid, err)
				}
				se.Charts[cid] = p.ProfileOnly()
			}
		}
		out.Steps = append(out.Steps, se)
	}
	return out, nil
}
