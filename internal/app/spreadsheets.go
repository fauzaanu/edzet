package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/vault"
)

// Spreadsheets are documents of kind "spreadsheet". The database keeps the
// stored workbook text as the body; the vault file carries the workbook
// metadata in its "workbook" frontmatter key and the cells as its body.
// Every change goes through CreateDocument or UpdateDocument, so versions,
// conflict checks, vault sync and the lightweight workspace:changed event
// work as they do for any document. Events never carry cell data.

// MaxSpreadsheetBytes bounds one stored workbook.
const MaxSpreadsheetBytes = 32 << 20

// workbookFromFile joins a spreadsheet file's frontmatter and body into the
// stored workbook text.
func workbookFromFile(file vault.File) (string, error) {
	var meta spreadsheets.Meta
	if _, err := file.Decode(spreadsheets.FrontmatterKey, &meta); err != nil {
		return "", err
	}
	return spreadsheets.JoinStored(meta, file.Body)
}

// workbookToFile splits stored workbook text into frontmatter and body.
func workbookToFile(file *vault.File, stored string) error {
	meta, body := spreadsheets.SplitStored(stored)
	if err := file.Set(spreadsheets.FrontmatterKey, meta); err != nil {
		return err
	}
	file.Body = body
	return nil
}

// SpreadsheetSummary lists a spreadsheet without its cells.
type SpreadsheetSummary struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"projectId"`
	FolderID  *string  `json:"folderId"`
	Title     string   `json:"title"`
	Version   int      `json:"version"`
	UpdatedAt string   `json:"updatedAt"`
	Sheets    []string `json:"sheets"`
}

// WorkbookDocument is an open spreadsheet: document fields and its workbook.
type WorkbookDocument struct {
	ID        string                 `json:"id"`
	ProjectID string                 `json:"projectId"`
	FolderID  *string                `json:"folderId"`
	Title     string                 `json:"title"`
	Version   int                    `json:"version"`
	UpdatedAt string                 `json:"updatedAt"`
	Workbook  *spreadsheets.Workbook `json:"workbook"`
}

// WorkbookSaved is the result of a save: the new version only, so a large
// sheet never travels back.
type WorkbookSaved struct {
	ID        string `json:"id"`
	Version   int    `json:"version"`
	UpdatedAt string `json:"updatedAt"`
}

// CreateSpreadsheetRequest creates an empty workbook in the vault root or a
// folder.
type CreateSpreadsheetRequest struct {
	ProjectID string  `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open vault"`
	FolderID  *string `json:"folderId,omitempty"`
	Title     string  `json:"title"`
	SheetName string  `json:"sheetName,omitempty"`
	RTL       bool    `json:"rtl,omitempty"`
}

func notSpreadsheet() error {
	return invalid("the document is not a spreadsheet")
}

func (w *Workspace) spreadsheet(ctx context.Context, id string) (model.Document, *spreadsheets.Workbook, error) {
	if strings.TrimSpace(id) == "" {
		return model.Document{}, nil, invalid("spreadsheet id is required")
	}
	doc, err := w.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, nil, err
	}
	if doc.Kind != model.DocumentSpreadsheet {
		return model.Document{}, nil, notSpreadsheet()
	}
	return doc, spreadsheets.FromStored(doc.Body), nil
}

func workbookDocument(doc model.Document, wb *spreadsheets.Workbook) WorkbookDocument {
	return WorkbookDocument{ID: doc.ID, ProjectID: doc.ProjectID, FolderID: doc.FolderID, Title: doc.Title,
		Version: doc.Version, UpdatedAt: doc.UpdatedAt, Workbook: wb}
}

func storedWorkbook(wb *spreadsheets.Workbook) (string, error) {
	stored, err := spreadsheets.StoredValidated(wb)
	if err != nil {
		return "", invalid("%s", err)
	}
	if len(stored) > MaxSpreadsheetBytes {
		return "", invalid("the workbook exceeds 32 MiB")
	}
	return stored, nil
}

// ListSpreadsheets lists the spreadsheets of a project, root first and then
// by folder, in sidebar order. An empty project is the open vault.
func (w *Workspace) ListSpreadsheets(ctx context.Context, projectID string) ([]SpreadsheetSummary, error) {
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return nil, err
		}
		projectID = opened.Workspace.ID
	}
	docs, err := w.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	result := []SpreadsheetSummary{}
	for _, doc := range docs {
		if doc.Kind != model.DocumentSpreadsheet {
			continue
		}
		meta, _ := spreadsheets.SplitStored(doc.Body)
		names := make([]string, 0, len(meta.Sheets))
		for _, sheet := range meta.Sheets {
			names = append(names, sheet.Name)
		}
		result = append(result, SpreadsheetSummary{ID: doc.ID, ProjectID: doc.ProjectID, FolderID: doc.FolderID,
			Title: doc.Title, Version: doc.Version, UpdatedAt: doc.UpdatedAt, Sheets: names})
	}
	return result, nil
}

// CreateSpreadsheet creates a workbook with one empty sheet.
func (w *Workspace) CreateSpreadsheet(ctx context.Context, request CreateSpreadsheetRequest) (WorkbookDocument, error) {
	wb := spreadsheets.NewWorkbook(request.SheetName, request.RTL)
	if err := wb.ValidateSheetName(wb.Sheets[0].Name, 0); err != nil {
		return WorkbookDocument{}, invalid("%s", err)
	}
	return w.createWorkbook(ctx, request.ProjectID, request.FolderID, request.Title, wb)
}

func (w *Workspace) createWorkbook(ctx context.Context, projectID string, folderID *string, title string, wb *spreadsheets.Workbook) (WorkbookDocument, error) {
	if projectID == "" {
		opened, err := w.GetOpenFolder(ctx)
		if err != nil {
			return WorkbookDocument{}, err
		}
		projectID = opened.Workspace.ID
	}
	if strings.TrimSpace(title) == "" {
		title = "Untitled spreadsheet"
	}
	stored, err := storedWorkbook(wb)
	if err != nil {
		return WorkbookDocument{}, err
	}
	siblings, err := w.ListDocuments(ctx, projectID, folderID)
	if err != nil {
		return WorkbookDocument{}, err
	}
	position := 0
	for _, sibling := range siblings {
		position = max(position, sibling.Position+1)
	}
	direction := model.DirectionAuto
	if wb.Sheets[0].RTL {
		direction = model.DirectionRTL
	}
	doc, err := w.CreateDocument(ctx, model.Document{ProjectID: projectID, FolderID: folderID, Kind: model.DocumentSpreadsheet,
		Title: title, Body: stored, Direction: direction, Position: position})
	if err != nil {
		return WorkbookDocument{}, err
	}
	return workbookDocument(doc, wb), nil
}

// GetWorkbook opens a spreadsheet with all of its cells.
func (w *Workspace) GetWorkbook(ctx context.Context, id string) (WorkbookDocument, error) {
	doc, wb, err := w.spreadsheet(ctx, id)
	if err != nil {
		return WorkbookDocument{}, err
	}
	return workbookDocument(doc, wb), nil
}

// SaveWorkbook replaces a workbook at the expected version. Metadata keys
// Edzet does not know are carried over from the saved workbook, matched by
// sheet name, so other tools' settings survive the desktop's saves.
func (w *Workspace) SaveWorkbook(ctx context.Context, id string, version int, wb *spreadsheets.Workbook) (WorkbookSaved, error) {
	if wb == nil {
		return WorkbookSaved{}, invalid("workbook is required")
	}
	if strings.TrimSpace(id) == "" {
		return WorkbookSaved{}, invalid("spreadsheet id is required")
	}
	doc, err := w.GetDocument(ctx, id)
	if err != nil {
		return WorkbookSaved{}, err
	}
	if doc.Kind != model.DocumentSpreadsheet {
		return WorkbookSaved{}, notSpreadsheet()
	}
	if doc.Version != version {
		return WorkbookSaved{}, &model.Error{Code: model.ErrConflict, Message: "the spreadsheet changed since it was opened"}
	}
	meta, _ := spreadsheets.SplitStored(doc.Body)
	if wb.Extra == nil {
		wb.Extra = meta.Extra
	}
	for _, sheet := range wb.Sheets {
		if sheet != nil && sheet.Extra == nil {
			for _, saved := range meta.Sheets {
				if strings.EqualFold(saved.Name, sheet.Name) {
					sheet.Extra = saved.Extra
					break
				}
			}
		}
	}
	return w.storeWorkbook(ctx, doc, version, wb)
}

func (w *Workspace) storeWorkbook(ctx context.Context, doc model.Document, version int, wb *spreadsheets.Workbook) (WorkbookSaved, error) {
	stored, err := storedWorkbook(wb)
	if err != nil {
		return WorkbookSaved{}, err
	}
	doc.Body = stored
	updated, err := w.UpdateDocument(ctx, doc, version)
	if err != nil {
		return WorkbookSaved{}, err
	}
	return WorkbookSaved{ID: updated.ID, Version: updated.Version, UpdatedAt: updated.UpdatedAt}, nil
}

// ListSheets lists a spreadsheet's sheets.
func (w *Workspace) ListSheets(ctx context.Context, id string) ([]spreadsheets.SheetInfo, int, error) {
	doc, wb, err := w.spreadsheet(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return wb.SheetInfos(), doc.Version, nil
}

// SpreadsheetChartInfo summarizes one chart inside a spreadsheet workbook.
type SpreadsheetChartInfo struct {
	ID        string `json:"id"`
	SheetName string `json:"sheetName"`
	Type      string `json:"type"`
	Range     string `json:"range"`
	Title     string `json:"title,omitempty"`
}

// ListCharts lists all charts across a spreadsheet's sheets (or one sheet when
// sheetName is non-empty), along with the workbook version.
func (w *Workspace) ListCharts(ctx context.Context, id, sheetName string) ([]SpreadsheetChartInfo, int, error) {
	doc, wb, err := w.spreadsheet(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	filter := strings.TrimSpace(sheetName)
	charts := make([]SpreadsheetChartInfo, 0)
	for _, sheet := range wb.Sheets {
		if sheet == nil {
			continue
		}
		if filter != "" && !strings.EqualFold(sheet.Name, filter) {
			continue
		}
		for _, ch := range sheet.Charts {
			charts = append(charts, SpreadsheetChartInfo{
				ID:        ch.ID,
				SheetName: sheet.Name,
				Type:      ch.Type,
				Range:     ch.Range,
				Title:     ch.Title,
			})
		}
	}
	return charts, doc.Version, nil
}

// RangeResult is a range read with the version it was read at.
type RangeResult struct {
	spreadsheets.RangeRead
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// ReadRange reads evaluated values and raw formulas of a range.
func (w *Workspace) ReadRange(ctx context.Context, id, sheet, ref string, maxCells int) (RangeResult, error) {
	doc, wb, err := w.spreadsheet(ctx, id)
	if err != nil {
		return RangeResult{}, err
	}
	read, err := spreadsheets.ReadRange(wb, sheet, ref, maxCells)
	if err != nil {
		return RangeResult{}, invalid("%s", err)
	}
	return RangeResult{RangeRead: read, ID: doc.ID, Version: doc.Version}, nil
}

// WriteRangeRequest writes rows of raw input from the top-left cell of Range.
type WriteRangeRequest struct {
	ID      string     `json:"id"`
	Version int        `json:"version"`
	Sheet   string     `json:"sheet,omitempty"`
	Range   string     `json:"range"`
	Values  [][]string `json:"values"`
}

// WrittenCell is a changed cell: raw input before and after, and the value it
// shows after the write.
type WrittenCell struct {
	spreadsheets.CellChange
	Value string `json:"value"`
}

// WriteRangeResult reports a write with the new version.
type WriteRangeResult struct {
	ID      string        `json:"id"`
	Version int           `json:"version"`
	Sheet   string        `json:"sheet"`
	Changes []WrittenCell `json:"changes"`
}

// WriteRange writes cells at the expected version. A stale version is a
// conflict, so a write never overwrites edits it did not see.
func (w *Workspace) WriteRange(ctx context.Context, request WriteRangeRequest) (WriteRangeResult, error) {
	doc, wb, err := w.spreadsheet(ctx, request.ID)
	if err != nil {
		return WriteRangeResult{}, err
	}
	if doc.Version != request.Version {
		return WriteRangeResult{}, &model.Error{Code: model.ErrConflict, Message: "the spreadsheet changed: read it again and retry at the new version"}
	}
	index, changes, err := spreadsheets.WriteRange(wb, request.Sheet, request.Range, request.Values)
	if err != nil {
		return WriteRangeResult{}, invalid("%s", err)
	}
	result := WriteRangeResult{ID: doc.ID, Version: doc.Version, Sheet: wb.Sheets[index].Name, Changes: []WrittenCell{}}
	if len(changes) == 0 {
		return result, nil
	}
	saved, err := w.storeWorkbook(ctx, doc, request.Version, wb)
	if err != nil {
		return WriteRangeResult{}, err
	}
	result.Version = saved.Version
	evaluator := spreadsheets.NewEvaluator(wb)
	for _, change := range changes {
		cell, _ := spreadsheets.ParseCell(change.Ref)
		result.Changes = append(result.Changes, WrittenCell{CellChange: change, Value: evaluator.Value(index, cell).String()})
	}
	return result, nil
}

// SheetChange names a sheet operation at the expected version.
type SheetChange struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Sheet    string `json:"sheet,omitempty"`
	Name     string `json:"name,omitempty"`
	RTL      *bool  `json:"rtl,omitempty"`
	Position *int   `json:"position,omitempty"`
}

// SheetsResult lists the sheets after a sheet operation.
type SheetsResult struct {
	ID      string                   `json:"id"`
	Version int                      `json:"version"`
	Sheets  []spreadsheets.SheetInfo `json:"sheets"`
}

func (w *Workspace) changeSheets(ctx context.Context, change SheetChange, apply func(*spreadsheets.Workbook) error) (SheetsResult, error) {
	doc, wb, err := w.spreadsheet(ctx, change.ID)
	if err != nil {
		return SheetsResult{}, err
	}
	if doc.Version != change.Version {
		return SheetsResult{}, &model.Error{Code: model.ErrConflict, Message: "the spreadsheet changed: read it again and retry at the new version"}
	}
	if err := apply(wb); err != nil {
		var domain *model.Error
		if errors.As(err, &domain) {
			return SheetsResult{}, err
		}
		return SheetsResult{}, invalid("%s", err)
	}
	saved, err := w.storeWorkbook(ctx, doc, change.Version, wb)
	if err != nil {
		return SheetsResult{}, err
	}
	return SheetsResult{ID: doc.ID, Version: saved.Version, Sheets: wb.SheetInfos()}, nil
}

// AddSheet adds an empty sheet, at the end unless a position is given.
func (w *Workspace) AddSheet(ctx context.Context, change SheetChange) (SheetsResult, error) {
	return w.changeSheets(ctx, change, func(wb *spreadsheets.Workbook) error {
		position := -1
		if change.Position != nil {
			position = *change.Position
		}
		_, err := wb.AddSheet(change.Name, change.RTL != nil && *change.RTL, position)
		return err
	})
}

// RenameSheet renames a sheet and updates formulas that refer to it.
func (w *Workspace) RenameSheet(ctx context.Context, change SheetChange) (SheetsResult, error) {
	return w.changeSheets(ctx, change, func(wb *spreadsheets.Workbook) error { return wb.RenameSheet(change.Sheet, change.Name) })
}

// DeleteSheet removes a sheet; the last sheet stays.
func (w *Workspace) DeleteSheet(ctx context.Context, change SheetChange) (SheetsResult, error) {
	return w.changeSheets(ctx, change, func(wb *spreadsheets.Workbook) error { return wb.DeleteSheet(change.Sheet) })
}

// SetSheetRTL switches a sheet between right-to-left and left-to-right.
func (w *Workspace) SetSheetRTL(ctx context.Context, change SheetChange) (SheetsResult, error) {
	if change.RTL == nil {
		return SheetsResult{}, invalid("rtl is required")
	}
	return w.changeSheets(ctx, change, func(wb *spreadsheets.Workbook) error {
		sheet, _, err := wb.SheetOrActive(change.Sheet)
		if err != nil {
			return err
		}
		sheet.RTL = *change.RTL
		return nil
	})
}

// Spreadsheet file formats.
const (
	SpreadsheetCSV  = "csv"
	SpreadsheetTSV  = "tsv"
	SpreadsheetXLSX = "xlsx"
)

// SpreadsheetFile is an exported spreadsheet.
type SpreadsheetFile struct {
	Filename  string `json:"filename"`
	MediaType string `json:"mediaType"`
	Data      []byte `json:"-"`
}

// RenderSpreadsheet exports a workbook as XLSX, or one sheet as CSV or TSV.
func (w *Workspace) RenderSpreadsheet(ctx context.Context, id, format, sheet string) (SpreadsheetFile, error) {
	doc, wb, err := w.spreadsheet(ctx, id)
	if err != nil {
		return SpreadsheetFile{}, err
	}
	var out bytes.Buffer
	name := suggestedName(doc.Title)
	switch strings.ToLower(format) {
	case SpreadsheetXLSX:
		if err := spreadsheets.WriteXLSX(&out, wb); err != nil {
			return SpreadsheetFile{}, err
		}
		return SpreadsheetFile{Filename: name + ".xlsx", MediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Data: out.Bytes()}, nil
	case SpreadsheetCSV, SpreadsheetTSV:
		target, index, err := wb.SheetOrActive(sheet)
		if err != nil {
			return SpreadsheetFile{}, invalid("%s", err)
		}
		comma, media := ',', "text/csv"
		if strings.EqualFold(format, SpreadsheetTSV) {
			comma, media = '\t', "text/tab-separated-values"
		}
		if err := spreadsheets.ExportDelimited(&out, wb, index, comma); err != nil {
			return SpreadsheetFile{}, err
		}
		if len(wb.Sheets) > 1 {
			name += " - " + suggestedName(target.Name)
		}
		return SpreadsheetFile{Filename: name + "." + strings.ToLower(format), MediaType: media + "; charset=utf-8", Data: out.Bytes()}, nil
	}
	return SpreadsheetFile{}, invalid("format must be csv, tsv or xlsx")
}

// MaxSpreadsheetImport bounds an imported file.
const MaxSpreadsheetImport = 32 << 20

// ImportSpreadsheet creates a spreadsheet from CSV, TSV or XLSX bytes in the
// open vault's root or one of its folders.
func (w *Workspace) ImportSpreadsheet(ctx context.Context, folderID, filename string, data []byte) (WorkbookDocument, error) {
	return w.importSpreadsheet(ctx, "", folderID, filename, data)
}

func (w *Workspace) importSpreadsheet(ctx context.Context, project, folderID, filename string, data []byte) (WorkbookDocument, error) {
	if len(data) > MaxSpreadsheetImport {
		return WorkbookDocument{}, invalid("the file exceeds 32 MiB")
	}
	extension := strings.ToLower(filepath.Ext(filename))
	title := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	var wb *spreadsheets.Workbook
	switch extension {
	case ".csv", ".tsv", ".txt":
		comma := ','
		if extension != ".csv" {
			comma = '\t'
		}
		name := vault.SafeName(title, "Sheet1")
		name = strings.Map(func(r rune) rune {
			if strings.ContainsRune("[]*?/\\:'", r) {
				return ' '
			}
			return r
		}, name)
		if len([]rune(name)) > spreadsheets.MaxSheetName {
			name = string([]rune(name)[:spreadsheets.MaxSheetName])
		}
		name = strings.TrimSpace(name)
		if name == "" {
			name = "Sheet1"
		}
		sheet, err := spreadsheets.ImportDelimited(bytes.NewReader(data), comma, name)
		if err != nil {
			return WorkbookDocument{}, invalid("could not import %s: %s", filepath.Base(filename), err)
		}
		wb = &spreadsheets.Workbook{Sheets: []*spreadsheets.Sheet{sheet}}
	case ".xlsx":
		var err error
		if wb, err = spreadsheets.ReadXLSX(data); err != nil {
			return WorkbookDocument{}, invalid("could not import %s: %s", filepath.Base(filename), err)
		}
	default:
		return WorkbookDocument{}, invalid("import a .csv, .tsv or .xlsx file")
	}
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		return WorkbookDocument{}, err
	}
	if project != "" && opened.Workspace.ID != project {
		return WorkbookDocument{}, importConflict()
	}
	var folder *string
	if folderID != "" {
		item, err := w.GetFolder(ctx, folderID)
		if err != nil {
			return WorkbookDocument{}, err
		}
		if item.ProjectID != opened.Workspace.ID {
			return WorkbookDocument{}, invalid("choose a folder of the open vault")
		}
		folder = &folderID
	}
	return w.createWorkbook(ctx, opened.Workspace.ID, folder, title, wb)
}

// SpreadsheetExportRequest exports through the MCP export rules: bounded
// inline content, or a new file under the workspace's exports directory.
type SpreadsheetExportRequest struct {
	ID          string `json:"id"`
	Format      string `json:"format"`
	Sheet       string `json:"sheet,omitempty"`
	Destination string `json:"destination,omitempty"`
}

// ExportSpreadsheet renders a spreadsheet and returns it inline or writes it
// to a relative path in the workspace-owned exports directory.
func (s *Exports) ExportSpreadsheet(ctx context.Context, request SpreadsheetExportRequest) (model.ExportResult, error) {
	file, err := s.workspace.RenderSpreadsheet(ctx, request.ID, request.Format, request.Sheet)
	if err != nil {
		return model.ExportResult{}, err
	}
	extension := filepath.Ext(file.Filename)
	result := model.ExportResult{Format: model.ExportFormat(strings.ToLower(request.Format)), Filename: file.Filename, MediaType: file.MediaType}
	if destination := request.Destination; destination != "" {
		if !safeRelative(destination) || !strings.EqualFold(filepath.Ext(destination), extension) {
			return model.ExportResult{}, invalid("destination must be a relative export filename with extension %s", extension)
		}
		if err := s.writeWorkspaceExport(destination, file.Data); err != nil {
			return model.ExportResult{}, err
		}
		result.Path, result.Filename = destination, filepath.Base(destination)
		return result, nil
	}
	if len(file.Data) > MaxInlineExport {
		return model.ExportResult{}, invalid("export is too large to return inline; pass a destination")
	}
	if extension == ".xlsx" {
		result.Encoding, result.Content = "base64", base64.StdEncoding.EncodeToString(file.Data)
	} else {
		result.Encoding, result.Content = "utf-8", string(file.Data)
	}
	return result, nil
}
