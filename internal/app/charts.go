package app

import (
	"context"
	"encoding/json"
	"slices"

	"edzet/internal/ai"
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
	ChartTarget
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`
}

type ChartList struct {
	ID         string               `json:"id"`
	Sheet      string               `json:"sheet"`
	Version    int                  `json:"version"`
	Charts     []spreadsheets.Chart `json:"charts"`
	NextOffset *int                 `json:"nextOffset,omitempty"`
}

type ChartDetail struct {
	ID       string             `json:"id"`
	Sheet    string             `json:"sheet"`
	Version  int                `json:"version"`
	Chart    spreadsheets.Chart `json:"chart"`
	Position int                `json:"position"`
}

type ChartProfileRequest struct {
	ChartTarget
	Range   string `json:"range" jsonschema:"Local A1 range, e.g. A1:C20"`
	Headers string `json:"headers,omitempty" jsonschema:"auto, first or none"`
}

type ChartProfile struct {
	ID      string                     `json:"id"`
	Sheet   string                     `json:"sheet"`
	Version int                        `json:"version"`
	Profile *spreadsheets.ChartPreview `json:"profile"`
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
	doc, _, sheet, err := w.chartSource(ctx, request.ChartTarget)
	if err != nil {
		return ChartList{}, err
	}
	if request.Limit == 0 {
		request.Limit = 50
	}
	start := min(request.Offset, len(sheet.Charts))
	end := min(start+request.Limit, len(sheet.Charts))
	out := ChartList{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version, Charts: []spreadsheets.Chart{}}
	size := 0
	for i := start; i < end; i++ {
		data, err := json.Marshal(sheet.Charts[i])
		if err != nil {
			return ChartList{}, err
		}
		if size+len(data) > maxChartResponse {
			if i == start {
				return ChartList{}, invalid("chart metadata is too large to list")
			}
			end = i
			break
		}
		size += len(data)
		out.Charts = append(out.Charts, sheet.Charts[i])
	}
	if end < len(sheet.Charts) {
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
	spec := spreadsheets.Chart{ID: "profile", Schema: spreadsheets.ChartSchema, Type: "column", Range: in.Range, Headers: in.Headers}
	if err := spreadsheets.ValidateChart(spec); err != nil {
		return ChartProfile{}, invalid("%s", err)
	}
	preview, err := spreadsheets.PreviewChart(wb, sheet, spec)
	if err != nil {
		return ChartProfile{}, invalid("%s", err)
	}
	out := ChartProfile{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version, Profile: preview.ProfileOnly()}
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
	preview, err := spreadsheets.PreviewChart(wb, sheet, spec)
	if err != nil {
		return SpreadsheetFile{}, invalid("%s", err)
	}
	data, err := spreadsheets.ChartSVG(spec, preview)
	if err != nil {
		return SpreadsheetFile{}, invalid("%s", err)
	}
	return SpreadsheetFile{Filename: suggestedName(doc.Title) + " - chart.svg", MediaType: "image/svg+xml", Data: data}, nil
}

func (s *Exports) ExportChart(ctx context.Context, ref ChartRef, destination string) (model.ExportResult, error) {
	file, err := s.workspace.RenderChart(ctx, ref)
	if err != nil {
		return model.ExportResult{}, err
	}
	return s.exportSpreadsheetFile(file, destination)
}
