package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

// ChartTarget uses the workbook's active sheet when Sheet is omitted.
// Background controls main-view following only. It never relaxes access.
type ChartTarget struct {
	ID         string `json:"id" jsonschema:"Spreadsheet document ID"`
	Sheet      string `json:"sheet,omitempty" jsonschema:"Sheet name, defaults to the active sheet"`
	Background bool   `json:"background,omitempty" jsonschema:"Leave the current workspace view in place"`
}

type ChartRef struct {
	ChartTarget
	ChartID string `json:"chartId"`
}

type ChartListRequest struct {
	Capabilities bool   `json:"capabilities,omitempty" jsonschema:"Include supported native chart marks, roles and editing options"`
	AllSheets    bool   `json:"allSheets,omitempty" jsonschema:"List charts across all sheets in the workbook when sheet is omitted"`
	ChartID      string `json:"chartId,omitempty" jsonschema:"Optional chart ID to highlight in live desktop view"`
	ChartTarget
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`
}

type ChartList struct {
	AnalysisIDs     []string                       `json:"analysisIds,omitempty"`
	RegistryVersion int                            `json:"registryVersion,omitempty"`
	Capabilities    []spreadsheets.ChartCapability `json:"capabilities,omitempty"`
	ID              string                         `json:"id"`
	Sheet           string                         `json:"sheet"`
	Version         int                            `json:"version"`
	Charts          []spreadsheets.Chart           `json:"charts"`
	WorkbookCharts  []SpreadsheetChartInfo         `json:"workbookCharts,omitempty"`
	NextOffset      *int                           `json:"nextOffset,omitempty"`
}

type ChartDetail struct {
	ID       string             `json:"id"`
	Sheet    string             `json:"sheet"`
	Version  int                `json:"version"`
	Chart    spreadsheets.Chart `json:"chart"`
	Position int                `json:"position"`
}

type ChartProfileRequest struct {
	Type         string                            `json:"type,omitempty" jsonschema:"Use histogram, pareto or box for numeric distributions, network, sankey, alluvial or chord for graph tables, treemap or sunburst for hierarchy tables, or geomap, markermap or arcmap for offline maps"`
	Distribution *spreadsheets.DistributionOptions `json:"distribution,omitempty"`
	Graph        *spreadsheets.GraphOptions        `json:"graph,omitempty" jsonschema:"Graph role bindings and layout options when type is network, sankey, alluvial or chord"`
	Hierarchy    *spreadsheets.HierarchyOptions    `json:"hierarchy,omitempty" jsonschema:"Hierarchy role bindings and layout options when type is treemap or sunburst"`
	Map          *spreadsheets.MapOptions          `json:"map,omitempty" jsonschema:"Offline map options and role bindings when type is geomap, markermap or arcmap"`
	MarkIndex    *int                              `json:"markIndex,omitempty" jsonschema:"Zero-based bin or box index for source cell references"`
	Offset       int                               `json:"offset,omitempty"`
	Version      int                               `json:"version,omitempty"`
	Extend       bool                              `json:"extend,omitempty" jsonschema:"Include contiguous appended records until the first fully empty record"`
	Orientation  string                            `json:"orientation,omitempty" jsonschema:"columns or rows"`
	ChartTarget
	Range   string `json:"range" jsonschema:"Local A1 range, e.g. A1:C20"`
	Headers string `json:"headers,omitempty" jsonschema:"auto, first or none"`
}

type ChartProfile struct {
	SourceCells []string                   `json:"sourceCells,omitempty"`
	SourceCount int                        `json:"sourceCount,omitempty"`
	ID          string                     `json:"id"`
	Sheet       string                     `json:"sheet"`
	Version     int                        `json:"version"`
	Profile     *spreadsheets.ChartPreview `json:"profile"`
}

func (w *Workspace) chartSource(ctx context.Context, target ChartTarget) (model.Document, *spreadsheets.Workbook, *spreadsheets.Sheet, error) {
	doc, wb, err := w.spreadsheet(ctx, target.ID)
	if err != nil {
		return model.Document{}, nil, nil, err
	}
	if grant, ok := ai.GrantOptionsFromContext(ctx); ok && grant.ProjectID != "" && grant.ProjectID != doc.ProjectID {
		return model.Document{}, nil, nil, invalid("spreadsheet is outside this run's project")
	}
	if _, err := w.SidebarFolder(ctx, doc.ProjectID); err != nil {
		if allowed, fallbackErr := w.UnboundProject(ctx, doc.ProjectID); fallbackErr != nil || !allowed {
			return model.Document{}, nil, nil, err
		}
	}
	sheet, _, err := wb.SheetOrActive(target.Sheet)
	if err != nil {
		return model.Document{}, nil, nil, invalid("%s", err)
	}
	return doc, wb, sheet, nil
}

func chartIndex(sheet *spreadsheets.Sheet, id string) int {
	return slices.IndexFunc(sheet.Charts, func(c spreadsheets.Chart) bool { return c.ID == id })
}

func (w *Workspace) ListCharts(ctx context.Context, request ChartListRequest) (ChartList, error) {
	if request.Offset < 0 || request.Limit < 0 || request.Limit > 100 {
		return ChartList{}, invalid("offset must be nonnegative and limit must be 1 to 100")
	}
	doc, wb, sheet, err := w.chartSource(ctx, request.ChartTarget)
	if err != nil {
		return ChartList{}, err
	}
	if request.Limit == 0 {
		request.Limit = 50
	}
	type listedChart struct {
		sheetName string
		chart     spreadsheets.Chart
	}
	allSheets := request.AllSheets && strings.TrimSpace(request.Sheet) == ""
	var items []listedChart
	out := ChartList{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version, Charts: []spreadsheets.Chart{}}
	if allSheets {
		out.Sheet = ""
		for _, sh := range wb.Sheets {
			if sh == nil {
				continue
			}
			for _, ch := range sh.Charts {
				items = append(items, listedChart{sheetName: sh.Name, chart: ch})
			}
		}
	} else {
		for _, ch := range sheet.Charts {
			items = append(items, listedChart{sheetName: sheet.Name, chart: ch})
		}
		for _, a := range sheet.Analyses {
			out.AnalysisIDs = append(out.AnalysisIDs, a.ID)
		}
	}
	start := min(request.Offset, len(items))
	end := min(start+request.Limit, len(items))
	size := 0
	if request.Capabilities {
		out.RegistryVersion = spreadsheets.ChartRegistryVersion
		out.Capabilities = spreadsheets.ChartCapabilities()
		raw, err := json.Marshal(out)
		if err != nil {
			return ChartList{}, err
		}
		size = len(raw)
	}
	for i := start; i < end; i++ {
		data, err := json.Marshal(items[i].chart)
		if err != nil {
			return ChartList{}, err
		}
		var info SpreadsheetChartInfo
		infoLen := 0
		if allSheets {
			info = SpreadsheetChartInfo{
				ID:        items[i].chart.ID,
				SheetName: items[i].sheetName,
				Type:      items[i].chart.Type,
				Range:     items[i].chart.Range,
				Title:     items[i].chart.Title,
			}
			infoData, err := json.Marshal(info)
			if err != nil {
				return ChartList{}, err
			}
			infoLen = len(infoData)
		}
		if size+len(data)+infoLen > maxChartResponse {
			if i == start {
				return ChartList{}, invalid("chart metadata is too large to list")
			}
			end = i
			break
		}
		size += len(data) + infoLen
		out.Charts = append(out.Charts, items[i].chart)
		if allSheets {
			out.WorkbookCharts = append(out.WorkbookCharts, info)
		}
	}
	if end < len(items) {
		out.NextOffset = &end
	}
	return out, nil
}

func (w *Workspace) GetChart(ctx context.Context, ref ChartRef) (ChartDetail, error) {
	doc, _, sheet, err := w.chartSource(ctx, ref.ChartTarget)
	if err != nil {
		return ChartDetail{}, err
	}
	i := chartIndex(sheet, ref.ChartID)
	if i < 0 {
		return ChartDetail{}, invalid("chartId was not found in this sheet")
	}
	out := ChartDetail{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version, Chart: sheet.Charts[i], Position: i}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return ChartDetail{}, invalid("chart metadata is too large to return")
	}
	return out, nil
}

func (w *Workspace) ProfileRange(ctx context.Context, in ChartProfileRequest) (ChartProfile, error) {
	doc, wb, sheet, err := w.chartSource(ctx, in.ChartTarget)
	if err != nil {
		return ChartProfile{}, err
	}
	if in.Version != 0 && in.Version != doc.Version {
		return ChartProfile{}, chartConflict()
	}
	if in.Type == "" {
		in.Type = "column"
	}
	if in.Type != "column" && !spreadsheets.DistributionChart(in.Type) && !spreadsheets.GraphChart(in.Type) && !spreadsheets.HierarchyChart(in.Type) && !spreadsheets.MapChart(in.Type) {
		return ChartProfile{}, invalid("use histogram, pareto or box for distribution profiles, network, sankey, alluvial or chord for graph profiles, treemap or sunburst for hierarchy profiles, or geomap, markermap or arcmap for map profiles")
	}
	if in.Offset != 0 && in.MarkIndex == nil {
		return ChartProfile{}, invalid("offset requires markIndex")
	}
	if in.MarkIndex != nil && !spreadsheets.DistributionChart(in.Type) {
		return ChartProfile{}, invalid("markIndex requires histogram, pareto or box")
	}
	spec := spreadsheets.Chart{ID: "profile", Schema: spreadsheets.ChartSchema, Type: in.Type, Distribution: in.Distribution, Graph: in.Graph, Hierarchy: in.Hierarchy, Map: in.Map, Range: in.Range, Extend: in.Extend, Headers: in.Headers, Orientation: in.Orientation}
	if err := spreadsheets.ValidateChart(spec); err != nil {
		return ChartProfile{}, invalid("%s", err)
	}
	preview, err := spreadsheets.PreviewChartContext(w.withMapAssetLoader(ctx, doc.ProjectID), wb, sheet, spec)
	if err != nil {
		return ChartProfile{}, invalid("%s", err)
	}
	out := ChartProfile{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version, Profile: preview.ProfileOnly()}
	if in.MarkIndex != nil {
		out.SourceCells, out.SourceCount, err = preview.DistributionRefs(*in.MarkIndex, in.Offset, 200)
		if err != nil {
			return ChartProfile{}, invalid("%s", err)
		}
	}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return ChartProfile{}, invalid("profile is too large, choose a narrower range")
	}
	return out, nil
}

func (w *Workspace) RenderChart(ctx context.Context, ref ChartRef) (SpreadsheetFile, error) {
	doc, wb, sheet, err := w.chartSource(ctx, ref.ChartTarget)
	if err != nil {
		return SpreadsheetFile{}, err
	}
	i := chartIndex(sheet, ref.ChartID)
	if i < 0 {
		return SpreadsheetFile{}, invalid("chartId was not found in this sheet")
	}
	spec := sheet.Charts[i]
	if err := spreadsheets.ValidateChart(spec); err != nil {
		return SpreadsheetFile{}, invalid("%s", err)
	}
	preview, err := spreadsheets.PreviewChartContext(w.withMapAssetLoader(ctx, doc.ProjectID), wb, sheet, spec)
	if err != nil {
		return SpreadsheetFile{}, invalid("%s", err)
	}
	data, err := spreadsheets.ChartSVG(spec, preview)
	if err != nil {
		return SpreadsheetFile{}, invalid("%s", err)
	}
	return SpreadsheetFile{Filename: suggestedName(doc.Title) + " - chart.svg", MediaType: "image/svg+xml", Data: data}, nil
}

type ChartExportRequest struct {
	ChartRef
	Format string `json:"format,omitempty" jsonschema:"svg (default), png (2x), or pdf (one page). PNG and PDF use a local headless browser."`
}

// Only renderer-generated markup reaches the local image encoder. Callers
// cannot provide HTML, external resources or browser options.
func (w *Workspace) RenderChartFile(ctx context.Context, req ChartExportRequest) (SpreadsheetFile, error) {
	switch req.Format {
	case "", "svg":
		return w.RenderChart(ctx, req.ChartRef)
	case "pdf", "png":
	default:
		return SpreadsheetFile{}, invalid("chart format must be svg, png or pdf")
	}
	file, err := w.RenderChart(ctx, req.ChartRef)
	if err != nil {
		return SpreadsheetFile{}, err
	}
	file.Data, err = convert.RenderChartImage(ctx, file.Data, req.Format)
	if err != nil {
		return SpreadsheetFile{}, err
	}
	file.Filename = strings.TrimSuffix(file.Filename, ".svg") + "." + req.Format
	file.MediaType = "image/png"
	if req.Format == "pdf" {
		file.MediaType = "application/pdf"
	}
	return file, nil
}

func (s *Exports) ExportChart(ctx context.Context, req ChartExportRequest, destination string) (model.ExportResult, error) {
	file, err := s.workspace.RenderChartFile(ctx, req)
	if err != nil {
		return model.ExportResult{}, err
	}
	return s.exportSpreadsheetFile(file, destination)
}
