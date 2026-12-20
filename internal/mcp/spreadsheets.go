package mcp

import (
	"context"
	"encoding/base64"
	"strings"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type sheetList struct {
	ID      string                   `json:"id"`
	Version int                      `json:"version"`
	Sheets  []spreadsheets.SheetInfo `json:"sheets"`
}

type versionedSheet struct {
	ID      string `json:"id" jsonschema:"Spreadsheet document ID"`
	Version int    `json:"version" jsonschema:"Expected spreadsheet version from the last read; a stale version is a conflict"`
}

// registerSpreadsheetTools adds the spreadsheet tools. Writes carry the
// expected document version, so they never overwrite edits they did not see.
func registerSpreadsheetTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "spreadsheets", "list_spreadsheets", "List the spreadsheets (workbooks stored as .edzet files) of the open vault or a project, with their sheet names and versions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open vault"`
	}) (page[app.SpreadsheetSummary], error) {
		items, err := w.ListSpreadsheets(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "spreadsheets", "create_spreadsheet", "Create an empty spreadsheet with one sheet in the vault root or a folder. Set rtl for a Dhivehi (right-to-left) sheet.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.CreateSpreadsheetRequest) (sheetList, error) {
		var err error
		if in.ProjectID, err = targetProject(ctx, w, in.ProjectID); err != nil {
			return sheetList{}, err
		}
		created, err := w.CreateSpreadsheet(ctx, in)
		if err != nil {
			return sheetList{}, err
		}
		return sheetList{ID: created.ID, Version: created.Version, Sheets: created.Workbook.SheetInfos()}, nil
	})
	tool(cat, "spreadsheets", "list_sheets", "List a spreadsheet's sheets with their used range, cell count, chart count, and right-to-left flag, and the spreadsheet version for writes.", func(ctx context.Context, _ *sdk.CallToolRequest, in idInput) (sheetList, error) {
		sheets, version, err := w.ListSheets(ctx, in.ID)
		return sheetList{ID: in.ID, Version: version, Sheets: sheets}, err
	})
	tool(cat, "spreadsheets", "read_range", "Read an A1 range such as A1:D20, 'Sheet 2'!B:B or Data!A1. Returns evaluated display text row by row (including spilled dynamic array values and cached script formula outputs from =GO, =PYTHON, =PY, or =R; untrusted script formulas without cached values evaluate to #BLOCKED!), and each non-empty cell's value and raw formula. Omit range for the used range. Results stop at maxCells (default 2000, at most 10000) and 1000 rows, with truncated set.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID       string `json:"id" jsonschema:"Spreadsheet document ID"`
		Sheet    string `json:"sheet,omitempty" jsonschema:"Sheet name; omit for the active sheet or a sheet named in range"`
		Range    string `json:"range,omitempty" jsonschema:"A1 range; omit for the used range"`
		MaxCells int    `json:"maxCells,omitempty" jsonschema:"Cell cap, default 2000, at most 10000"`
	}) (app.RangeResult, error) {
		return w.ReadRange(ctx, in.ID, in.Sheet, in.Range, in.MaxCells)
	})
	tool(cat, "spreadsheets", "write_range", "Write rows of raw cell input starting at the top-left cell of range, at the expected version. Input is a number, TRUE/FALSE, text, an ISO date, or a formula starting with =. Supports 221 functions: 217 Excel-compatible functions across Aggregation & Criteria (SUM, AVERAGE, MIN, MAX, COUNT, COUNTA, COUNTBLANK, COUNTIF/S, SUMIF/S, AVERAGEIF/S, MINIFS, MAXIFS, SUMPRODUCT, SUBTOTAL), Lookup & Reference (VLOOKUP, HLOOKUP, XLOOKUP, LOOKUP, INDEX, MATCH, XMATCH, CHOOSE, ROW/S, COLUMN/S, OFFSET, INDIRECT, ADDRESS), Logical & Info (IF, IFS, SWITCH, AND, OR, XOR, NOT, IFERROR, IFNA, ISBLANK/ISNUMBER/ISTEXT/ISLOGICAL/ISERROR/ISNA/ISERR, ERROR.TYPE, NA), Date & Time (DATE, TIME, TODAY, NOW, YEAR/MONTH/DAY/HOUR/MINUTE/SECOND, WEEKDAY, WEEKNUM, ISOWEEKNUM, EDATE, EOMONTH, DATEDIF, DAYS, NETWORKDAYS(.INTL), WORKDAY(.INTL), YEARFRAC), Text & Regex (CONCAT, TEXTJOIN, TEXT, VALUE, NUMBERVALUE, LEN, TRIM, CLEAN, LEFT, RIGHT, MID, LOWER, UPPER, PROPER, FIND, SEARCH, SUBSTITUTE, REPLACE, REPT, SPLIT, TEXTSPLIT, TEXTBEFORE, TEXTAFTER, EXACT, CHAR/CODE, UNICHAR/UNICODE, REGEXMATCH/EXTRACT/REPLACE), Math & Trig (ABS, ROUND/UP/DOWN, INT, TRUNC, MOD, POWER, SQRT, SIGN, CEILING, FLOOR, MROUND, PI, EXP, LN, LOG/10, RAND/BETWEEN, PRODUCT, QUOTIENT, GCD, LCM, FACT, COMBIN, PERMUT, SIN/COS/TAN, RADIANS/DEGREES), Statistics & Distributions (MEDIAN, MODE/MODE.SNGL, STDEV/STDEV.S/STDEV.P, VAR/VAR.S/VAR.P, PERCENTILE/QUARTILE/PERCENTRANK INC/EXC, RANK/RANK.EQ/RANK.AVG, LARGE, SMALL, CORREL, RSQ, SLOPE, INTERCEPT, FORECAST.LINEAR, NORM.DIST/INV/S.DIST/S.INV, T.DIST/INV, CHISQ.DIST, CONFIDENCE.NORM), Financial (PMT, IPMT, PPMT, PV, FV, NPER, RATE, NPV, XNPV, IRR, XIRR, MIRR, SLN, DB, DDB, EFFECT, NOMINAL), Dynamic Arrays (FILTER, SORT, SORTBY, UNIQUE, SEQUENCE, TOCOL, TOROW, VSTACK, HSTACK, TAKE, DROP, CHOOSECOLS, CHOOSEROWS, TRANSPOSE, FREQUENCY) with automatic spilling and # spill-range references (e.g. A1#), Lambda & Functional (LET, LAMBDA, ISOMITTED, MAP, REDUCE, SCAN, BYROW, BYCOL, MAKEARRAY), SPARKLINE(A1:F1, \"column\", -10, 20) (line/column/bar/winloss, up to 256 cells, omit limits for auto-scale), and 4 Script Formulas: GO(code, args...), PYTHON(code, args...) / PY(code, args...), and R(code, args...) which accept cell arguments and xl(\"A1:B10\") references and can return scalars or 2D spilled arrays. Script formulas are gated by local per-workbook trust (never auto-run on untrusted workbooks; return #BLOCKED! or read-only cached values until the user enables scripts locally in Edzet). GO runs offline in Edzet's built-in sandbox (math, strings, sort, strconv, regexp, json, stats); PYTHON/PY and R run in Edzet-managed isolated runtimes in app storage with user-approved PyPI or CRAN packages and curated data libraries (Python: numpy, pandas, scipy, statsmodels, scikit-learn, polars; R: dplyr, tidyr, data.table, lubridate, stringr, jsonlite, MASS). Accepts Excel _xlfn. prefixes and honours 1900/1904 workbook date epochs. Prefix text with ' to keep it literal; an empty string clears a cell. Returns each changed cell's input before and after, its new value, and the new version. At most 5000 cells.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		versionedSheet
		Sheet  string     `json:"sheet,omitempty" jsonschema:"Sheet name; omit for the active sheet"`
		Range  string     `json:"range" jsonschema:"Top-left cell or range, such as B2 or Data!B2"`
		Values [][]string `json:"values" jsonschema:"Rows of raw cell input"`
	}) (app.WriteRangeResult, error) {
		return w.WriteRange(ctx, app.WriteRangeRequest{ID: in.ID, Version: in.Version, Sheet: in.Sheet, Range: in.Range, Values: in.Values})
	})
	tool(cat, "spreadsheets", "add_sheet", "Add an empty sheet at the expected version, at the end unless position is given.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		versionedSheet
		Name     string `json:"name,omitempty" jsonschema:"New sheet name; omit for the next SheetN"`
		RTL      bool   `json:"rtl,omitempty" jsonschema:"Start the sheet right to left for Dhivehi"`
		Position *int   `json:"position,omitempty" jsonschema:"Zero-based tab position"`
	}) (app.SheetsResult, error) {
		return w.AddSheet(ctx, app.SheetChange{ID: in.ID, Version: in.Version, Name: in.Name, RTL: &in.RTL, Position: in.Position})
	})
	tool(cat, "spreadsheets", "rename_sheet", "Rename a sheet at the expected version. Formulas that refer to it are updated.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		versionedSheet
		Sheet string `json:"sheet" jsonschema:"Current sheet name"`
		Name  string `json:"name" jsonschema:"New sheet name"`
	}) (app.SheetsResult, error) {
		return w.RenameSheet(ctx, app.SheetChange{ID: in.ID, Version: in.Version, Sheet: in.Sheet, Name: in.Name})
	})
	tool(cat, "spreadsheets", "delete_sheet", "Delete a sheet at the expected version. The last sheet cannot be deleted; formulas that referred to it show #REF!.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		versionedSheet
		Sheet string `json:"sheet" jsonschema:"Sheet name"`
	}) (app.SheetsResult, error) {
		return w.DeleteSheet(ctx, app.SheetChange{ID: in.ID, Version: in.Version, Sheet: in.Sheet})
	})
	tool(cat, "spreadsheets", "set_sheet_rtl", "Switch a sheet between right-to-left (Dhivehi, column A on the right) and left-to-right at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		versionedSheet
		Sheet string `json:"sheet,omitempty" jsonschema:"Sheet name; omit for the active sheet"`
		RTL   bool   `json:"rtl"`
	}) (app.SheetsResult, error) {
		return w.SetSheetRTL(ctx, app.SheetChange{ID: in.ID, Version: in.Version, Sheet: in.Sheet, RTL: &in.RTL})
	})
	tool(cat, "spreadsheets", "export_spreadsheet", "Export a spreadsheet as XLSX (every sheet, including Excel _xlfn. prefixes for modern functions and 1900/1904 date epoch preservation), or one sheet as CSV or TSV of evaluated values (including spilled dynamic array values). Without destination the content is returned inline (XLSX as base64); with a relative destination it is written to the workspace exports folder.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID          string `json:"id" jsonschema:"Spreadsheet document ID"`
		Format      string `json:"format" jsonschema:"csv, tsv or xlsx"`
		Sheet       string `json:"sheet,omitempty" jsonschema:"Sheet for CSV and TSV; omit for the active sheet"`
		Destination string `json:"destination,omitempty" jsonschema:"Relative file name in the exports folder, such as reports/budget.xlsx"`
	}) (model.ExportResult, error) {
		return e.ExportSpreadsheet(ctx, app.SpreadsheetExportRequest{ID: in.ID, Format: in.Format, Sheet: in.Sheet, Destination: in.Destination})
	})
	tool(cat, "spreadsheets", "import_spreadsheet", "Create a spreadsheet in the open vault from a .csv, .tsv or .xlsx file of up to 8 MiB passed as standard base64. CSV and TSV are read as UTF-8 with or without a byte order mark.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		FolderID   string `json:"folderId,omitempty" jsonschema:"Direct subfolder ID; omit for the vault root"`
		Filename   string `json:"filename" jsonschema:"File name with its extension, which becomes the title"`
		DataBase64 string `json:"dataBase64" jsonschema:"Standard base64 file bytes, up to 8 MiB decoded"`
	}) (sheetList, error) {
		const limit = 8 << 20
		if len(in.DataBase64) > base64.StdEncoding.EncodedLen(limit) {
			return sheetList{}, &model.Error{Code: model.ErrValidation, Message: "MCP spreadsheet import exceeds 8 MiB"}
		}
		data, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(in.DataBase64))
		if err != nil {
			return sheetList{}, &model.Error{Code: model.ErrValidation, Message: "dataBase64 must be standard base64"}
		}
		created, err := w.ImportSpreadsheet(ctx, in.FolderID, in.Filename, data)
		if err != nil {
			return sheetList{}, err
		}
		return sheetList{ID: created.ID, Version: created.Version, Sheets: created.Workbook.SheetInfos()}, nil
	})

	registerChartTools(cat, w, e)
}
