package desktop

import (
	"context"
	"encoding/base64"
	"strings"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

// SpreadsheetService is the desktop's spreadsheet binding. Workbooks travel
// as method results only; workspace:changed events stay lightweight.
type SpreadsheetService struct {
	core
	workspace *app.Workspace
	chartJobs *app.ChartJobs
}

func NewSpreadsheetService(gate *CoreGate, workspace *app.Workspace) *SpreadsheetService {
	return &SpreadsheetService{core: core{gate}, workspace: workspace, chartJobs: app.NewChartJobs(workspace)}
}

func (s *SpreadsheetService) ListSpreadsheets(ctx context.Context, projectID string) ([]app.SpreadsheetSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListSpreadsheets(ctx, projectID)
}

func (s *SpreadsheetService) CreateSpreadsheet(ctx context.Context, request app.CreateSpreadsheetRequest) (app.WorkbookDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookDocument{}, err
	}
	return s.workspace.CreateSpreadsheet(ctx, request)
}

func (s *SpreadsheetService) GetWorkbook(ctx context.Context, id string) (app.WorkbookDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookDocument{}, err
	}
	return s.workspace.GetWorkbook(ctx, id)
}

// SaveWorkbook stores the whole workbook at the expected version and returns
// only the new version.
func (s *SpreadsheetService) SaveWorkbook(ctx context.Context, id string, version int, workbook *spreadsheets.Workbook) (app.WorkbookSaved, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookSaved{}, err
	}
	return s.workspace.SaveWorkbook(ctx, id, version, workbook)
}

func (s *SpreadsheetService) ReadRange(ctx context.Context, id, sheet, ref string, maxCells int) (app.RangeResult, error) {
	if err := s.check(ctx); err != nil {
		return app.RangeResult{}, err
	}
	return s.workspace.ReadRange(ctx, id, sheet, ref, maxCells)
}

// SpreadsheetExport is an exported file for the native save dialog
// (ExportService.SaveCustomExport).
type SpreadsheetExport struct {
	Filename   string `json:"filename"`
	MediaType  string `json:"mediaType"`
	DataBase64 string `json:"dataBase64"`
}

func (s *SpreadsheetService) ExportSpreadsheet(ctx context.Context, id, format, sheet string) (SpreadsheetExport, error) {
	if err := s.check(ctx); err != nil {
		return SpreadsheetExport{}, err
	}
	file, err := s.workspace.RenderSpreadsheet(ctx, id, format, sheet)
	if err != nil {
		return SpreadsheetExport{}, err
	}
	return spreadsheetExport(file)
}

func spreadsheetExport(file app.SpreadsheetFile) (SpreadsheetExport, error) {
	if len(file.Data) > app.MaxCustomExport {
		return SpreadsheetExport{}, &model.Error{Code: model.ErrValidation, Message: "export exceeds 16 MiB"}
	}
	return SpreadsheetExport{Filename: file.Filename, MediaType: file.MediaType, DataBase64: base64.StdEncoding.EncodeToString(file.Data)}, nil
}

// ImportSpreadsheet creates a spreadsheet from CSV, TSV or XLSX bytes the
// user picked or dropped in the webview.
func (s *SpreadsheetService) ImportSpreadsheet(ctx context.Context, folderID, filename, dataBase64 string) (app.WorkbookDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookDocument{}, err
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(app.MaxSpreadsheetImport) {
		return app.WorkbookDocument{}, &model.Error{Code: model.ErrValidation, Message: "the file exceeds 32 MiB"}
	}
	data, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(dataBase64))
	if err != nil {
		return app.WorkbookDocument{}, &model.Error{Code: model.ErrValidation, Message: "file data must be standard base64"}
	}
	return s.workspace.ImportSpreadsheet(ctx, folderID, filename, data)
}

func (s *SpreadsheetService) ListCharts(ctx context.Context, request app.ChartListRequest) (app.ChartList, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartList{}, err
	}
	return s.workspace.ListCharts(ctx, request)
}

func (s *SpreadsheetService) GetChart(ctx context.Context, request app.ChartRef) (app.ChartDetail, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartDetail{}, err
	}
	return s.workspace.GetChart(ctx, request)
}

func (s *SpreadsheetService) ProfileRange(ctx context.Context, request app.ChartProfileRequest) (app.ChartProfile, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartProfile{}, err
	}
	return s.workspace.ProfileRange(ctx, request)
}

func (s *SpreadsheetService) PreviewChart(ctx context.Context, request app.ChartPreviewRequest) (app.ChartPlan, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartPlan{}, err
	}
	return s.workspace.PreviewChart(ctx, request)
}

func (s *SpreadsheetService) ApplyChartChanges(ctx context.Context, request app.ChartApplyRequest) (app.ChartApplied, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartApplied{}, err
	}
	return s.workspace.ApplyChartChanges(ctx, request)
}

func (s *SpreadsheetService) ExportChart(ctx context.Context, request app.ChartExportRequest) (SpreadsheetExport, error) {
	if err := s.check(ctx); err != nil {
		return SpreadsheetExport{}, err
	}
	file, err := s.workspace.RenderChartFile(ctx, request)
	if err != nil {
		return SpreadsheetExport{}, err
	}
	return spreadsheetExport(file)
}

func (s *SpreadsheetService) GetScriptRuntimeStatus(ctx context.Context) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.GetScriptRuntimeStatus(ctx)
}

func (s *SpreadsheetService) InstallScriptRuntime(ctx context.Context, runtimeID string) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.InstallScriptRuntime(ctx, runtimeID)
}

func (s *SpreadsheetService) RemoveScriptRuntime(ctx context.Context, runtimeID string) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.RemoveScriptRuntime(ctx, runtimeID)
}

func (s *SpreadsheetService) InstallScriptLibrary(ctx context.Context, runtimeID, libraryID string) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.InstallScriptLibrary(ctx, runtimeID, libraryID)
}

func (s *SpreadsheetService) InstallCustomScriptLibrary(ctx context.Context, runtimeID, packageSpec string, approved bool) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.InstallCustomScriptLibrary(ctx, runtimeID, packageSpec, approved)
}

func (s *SpreadsheetService) RemoveScriptLibrary(ctx context.Context, runtimeID, libraryID string) (spreadsheets.ScriptRuntimeStatus, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ScriptRuntimeStatus{}, err
	}
	return s.workspace.RemoveScriptLibrary(ctx, runtimeID, libraryID)
}

func (s *SpreadsheetService) GetWorkbookScriptTrust(ctx context.Context, docID string) (app.WorkbookScriptTrust, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookScriptTrust{}, err
	}
	return s.workspace.GetWorkbookScriptTrust(ctx, docID)
}

func (s *SpreadsheetService) SetWorkbookScriptTrust(ctx context.Context, docID string, trusted bool) (app.WorkbookScriptTrust, error) {
	if err := s.check(ctx); err != nil {
		return app.WorkbookScriptTrust{}, err
	}
	return s.workspace.SetWorkbookScriptTrust(ctx, docID, trusted)
}

func (s *SpreadsheetService) EvaluateWorkbookScripts(ctx context.Context, docID string, workbook *spreadsheets.Workbook) (app.EvaluateWorkbookScriptsResult, error) {
	if err := s.check(ctx); err != nil {
		return app.EvaluateWorkbookScriptsResult{}, err
	}
	return s.workspace.EvaluateWorkbookScripts(ctx, docID, workbook)
}
