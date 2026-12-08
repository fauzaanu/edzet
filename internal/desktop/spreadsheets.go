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
}

func NewSpreadsheetService(gate *CoreGate, workspace *app.Workspace) *SpreadsheetService {
	return &SpreadsheetService{core: core{gate}, workspace: workspace}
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
