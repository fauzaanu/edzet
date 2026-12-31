package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"edzet/internal/docmodel"
	"edzet/internal/export"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"

	"gopkg.in/yaml.v3"
)

// MaxMailMergeExternalBytes caps decoded external .xlsx/.csv/.tsv data sources
// passed inline as base64 (16 MiB).
const MaxMailMergeExternalBytes = 16 << 20

// DirDialog opens a native directory chooser and returns the selected directory
// path, or "" if cancelled.
type DirDialog func(ctx context.Context, title string) (string, error)

// OpenFileDialog opens a native file chooser filtered to exts (e.g. [".xlsx", ".csv", ".tsv"])
// and returns the selected file path, or "" if cancelled.
type OpenFileDialog func(ctx context.Context, title string, exts []string) (string, error)

// MailMergeSource identifies the tabular data source for a mail merge operation:
// either a vault spreadsheet (SpreadsheetID) or an external file supplied as
// base64 (Filename + DataBase64).
type MailMergeSource struct {
	SpreadsheetID string `json:"spreadsheetId,omitempty" jsonschema:"ID of a vault spreadsheet to use as the data source"`
	Filename      string `json:"filename,omitempty" jsonschema:"Filename with extension (.xlsx, .csv, or .tsv) when providing external dataBase64"`
	DataBase64    string `json:"dataBase64,omitempty" jsonschema:"Standard base64-encoded .xlsx, .csv, or .tsv file content (max 16 MiB decoded)"`
	Sheet         string `json:"sheet,omitempty" jsonschema:"Worksheet name; omit for the active or first sheet"`
	HeaderRow     int    `json:"headerRow,omitempty" jsonschema:"1-based header row number (default 1)"`
	RowStart      int    `json:"rowStart,omitempty" jsonschema:"1-based first data row to include (optional)"`
	RowEnd        int    `json:"rowEnd,omitempty" jsonschema:"1-based last data row to include (optional)"`
	FilterColumn  string `json:"filterColumn,omitempty" jsonschema:"Optional column header used to filter rows"`
	FilterValue   string `json:"filterValue,omitempty" jsonschema:"Value to match in filterColumn (case-insensitive trimmed)"`
	GroupBy       string `json:"groupBy,omitempty" jsonschema:"Optional column header used to group consecutive or matching rows into one record"`
}

// InspectMailMergeRequest requests template field discovery and optional
// dataset inspection and auto-mapping.
type InspectMailMergeRequest struct {
	DocumentID string            `json:"documentId" jsonschema:"ID of the template document to inspect"`
	Source     *MailMergeSource  `json:"source,omitempty" jsonschema:"Optional data source override; omits saved meta.merge source only when both are unset"`
	Mapping    map[string]string `json:"mapping,omitempty" jsonschema:"Optional explicit field-to-column mapping overrides"`
}

// MailMergeInspection reports discovered template fields, saved mail-merge
// configuration, dataset metadata, field mapping statuses, and sample rows.
type MailMergeInspection struct {
	DocumentID    string                         `json:"documentId"`
	DocumentTitle string                         `json:"documentTitle"`
	Fields        []docmodel.MergeFieldInfo      `json:"fields"`
	SavedConfig   *mailmerge.Config              `json:"savedConfig,omitempty"`
	Sheet         string                         `json:"sheet,omitempty"`
	Sheets        []string                       `json:"sheets,omitempty"`
	Headers       []string                       `json:"headers,omitempty"`
	Mappings      []mailmerge.FieldMappingStatus `json:"mappings,omitempty"`
	UnusedHeaders []string                       `json:"unusedHeaders,omitempty"`
	RecordCount   int                            `json:"recordCount"`
	TotalRows     int                            `json:"totalRows"`
	Truncated     bool                           `json:"truncated,omitempty"`
	SampleRecords []map[string]string            `json:"sampleRecords,omitempty"`
	Warnings      []string                       `json:"warnings,omitempty"`
}

// PreviewMailMergeRequest renders one merged record as HTML for live preview.
type PreviewMailMergeRequest struct {
	DocumentID      string             `json:"documentId" jsonschema:"ID of the template document"`
	Source          MailMergeSource    `json:"source" jsonschema:"Data source to load records from (falls back to saved meta.merge spreadsheet when empty)"`
	Mapping         map[string]string  `json:"mapping,omitempty" jsonschema:"Optional explicit field-to-column mapping overrides"`
	FilenamePattern string             `json:"filenamePattern,omitempty" jsonschema:"Optional filename pattern with {{field}} placeholders"`
	RecordIndex     int                `json:"recordIndex,omitempty" jsonschema:"0-based record index to preview (default 0)"`
	Format          model.ExportFormat `json:"format,omitempty" jsonschema:"Target export format used for filename preview (default pdf)"`
}

// MailMergePreview is the rendered HTML preview and resolved values for one record.
type MailMergePreview struct {
	RecordIndex int               `json:"recordIndex"`
	RowNumber   int               `json:"rowNumber"`
	RecordCount int               `json:"recordCount"`
	HTML        string            `json:"html"`
	Values      map[string]string `json:"values"`
	Missing     []string          `json:"missing,omitempty"`
	Filename    string            `json:"filename"`
	Warnings    []string          `json:"warnings,omitempty"`
}

// ConfigureMailMergeRequest persists a document template's mail-merge
// configuration in frontmatter meta.merge.
type ConfigureMailMergeRequest struct {
	DocumentID string           `json:"documentId" jsonschema:"ID of the template document"`
	Version    int              `json:"version,omitempty" jsonschema:"Expected document version for conflict detection (0 skips check)"`
	Config     mailmerge.Config `json:"config" jsonschema:"Mail merge configuration to store under meta.merge"`
}

// MergeFieldConversion replaces an exact text phrase in a document with a
// canonical {{field | ...}} merge token.
type MergeFieldConversion struct {
	Match          string `json:"match" jsonschema:"Exact single-line text phrase to replace"`
	Field          string `json:"field" jsonschema:"Merge field name (e.g. client_name or ނަން)"`
	Ref            string `json:"ref,omitempty" jsonschema:"Optional block ref; omit to search across all blocks, headers, footers, and watermark"`
	Occurrence     int    `json:"occurrence,omitempty" jsonschema:"1-based occurrence index; 0 replaces all occurrences when ref is omitted, or the 1st when ref is set"`
	Format         string `json:"format,omitempty" jsonschema:"Optional format modifier (currency:MVR, number:2, percent:1, date:dv, date:long, date:iso)"`
	Dir            string `json:"dir,omitempty" jsonschema:"Optional bidi direction override: ltr or rtl"`
	Default        string `json:"default,omitempty" jsonschema:"Optional fallback text when data cell is empty"`
	Sample         string `json:"sample,omitempty" jsonschema:"Optional sample text shown in template preview"`
	PreserveSample bool   `json:"preserveSample,omitempty" jsonschema:"When true and sample is empty, preserve the matched text as the sample value"`
}

// ConvertToMergeFieldsRequest converts static phrases in a document into
// merge fields, optionally creating a pre-populated vault spreadsheet.
type ConvertToMergeFieldsRequest struct {
	DocumentID        string                 `json:"documentId" jsonschema:"ID of the document to convert"`
	Version           int                    `json:"version,omitempty" jsonschema:"Expected document version for conflict detection (0 skips check)"`
	Conversions       []MergeFieldConversion `json:"conversions" jsonschema:"List of text phrases to convert into merge fields"`
	CreateSpreadsheet bool                   `json:"createSpreadsheet,omitempty" jsonschema:"When true, create a vault spreadsheet with field headers in Row 1 and original phrases in Row 2"`
	SpreadsheetTitle  string                 `json:"spreadsheetTitle,omitempty" jsonschema:"Optional title for the created spreadsheet"`
	SheetName         string                 `json:"sheetName,omitempty" jsonschema:"Optional sheet name for the created spreadsheet"`
	RTL               bool                   `json:"rtl,omitempty" jsonschema:"When true, configure the created spreadsheet sheet as right-to-left"`
}

// ConvertToMergeFieldsResult summarizes a merge-field conversion operation.
type ConvertToMergeFieldsResult struct {
	DocumentID       string                    `json:"documentId"`
	Version          int                       `json:"version"`
	ConvertedCount   int                       `json:"convertedCount"`
	Fields           []docmodel.MergeFieldInfo `json:"fields"`
	SpreadsheetID    string                    `json:"spreadsheetId,omitempty"`
	SpreadsheetTitle string                    `json:"spreadsheetTitle,omitempty"`
	RevisionID       string                    `json:"revisionId,omitempty"`
	Warnings         []string                  `json:"warnings,omitempty"`
}

// MailMergeExportRequest executes a batch mail merge export.
type MailMergeExportRequest struct {
	DocumentID      string             `json:"documentId" jsonschema:"ID of the template document to merge"`
	Format          model.ExportFormat `json:"format" jsonschema:"Output format: pdf, html_pdf, docx, html, or md"`
	OutputMode      string             `json:"outputMode,omitempty" jsonschema:"Packaging mode: combined, folder (desktop only), or zip (default combined)"`
	Source          MailMergeSource    `json:"source" jsonschema:"Data source (falls back to saved meta.merge spreadsheet when empty)"`
	Mapping         map[string]string  `json:"mapping,omitempty" jsonschema:"Optional explicit field-to-column mapping overrides"`
	FilenamePattern string             `json:"filenamePattern,omitempty" jsonschema:"Filename pattern with {{field}} placeholders for zip and folder modes"`
	OnMissing       string             `json:"onMissing,omitempty" jsonschema:"Missing value policy: warn, empty, skip_row, or error (default warn)"`
	Destination     string             `json:"destination,omitempty" jsonschema:"Optional relative path inside workspace exports/ directory for headless/MCP exports"`
}

// MailMergeExportResult describes the artifact(s) produced by a mail merge export.
type MailMergeExportResult struct {
	Format       model.ExportFormat `json:"format"`
	OutputMode   string             `json:"outputMode"`
	RecordCount  int                `json:"recordCount"`
	SkippedCount int                `json:"skippedCount"`
	Path         string             `json:"path,omitempty"`
	Filename     string             `json:"filename,omitempty"`
	MediaType    string             `json:"mediaType,omitempty"`
	Files        []string           `json:"files,omitempty"`
	Warnings     []string           `json:"warnings,omitempty"`
	Cancelled    bool               `json:"cancelled,omitempty"`
}

var (
	mergeFmtCurrency = regexp.MustCompile(`^currency:[A-Za-z]{1,6}$`)
	mergeFmtNumber   = regexp.MustCompile(`^number(?::[0-6])?$`)
	mergeFmtPercent  = regexp.MustCompile(`^percent(?::[0-6])?$`)
)

func validateMailMergeDocumentKind(kind model.DocumentKind) error {
	switch kind {
	case model.DocumentPresentation:
		return invalid("presentations cannot be used for mail merge")
	case model.DocumentSpreadsheet:
		return invalid("spreadsheets cannot be used as mail merge templates; choose a document instead")
	case model.DocumentBrowser:
		return invalid("browser workspaces cannot be used for mail merge")
	case model.DocumentDesign:
		return invalid("designs cannot be used for mail merge")
	case model.DocumentCanvas:
		return invalid("canvases cannot be used for mail merge")
	default:
		return nil
	}
}

func parseDocumentForMerge(doc model.Document) (*docmodel.Document, []docmodel.Warning) {
	layout, layoutWarnings := docmodel.ParseLayoutJSON(model.LayoutJSON(doc.Layout))
	parsed := docmodel.Parse(doc.Body, layout, docmodel.Options{Direction: string(doc.Direction), Dialect: 2})
	return parsed, append(layoutWarnings, parsed.Warnings...)
}

func (w *Workspace) readSavedMailMergeConfig(ctx context.Context, docID string) (*mailmerge.Config, error) {
	raw, err := w.GetDocumentMeta(ctx, docID, mailmerge.FrontmatterNamespace)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var cfg mailmerge.Config
	encoded, err := yaml.Marshal(raw)
	if err != nil {
		return nil, nil
	}
	if err := yaml.Unmarshal(encoded, &cfg); err != nil {
		return nil, nil
	}
	// Also tolerate camelCase keys if written directly by a user or tool.
	if cfg.SpreadsheetID == "" && cfg.SourceKind == "" && cfg.FilenamePattern == "" && cfg.OutputMode == "" && cfg.OnMissing == "" && len(cfg.Mapping) == 0 {
		if jraw, jerr := json.Marshal(raw); jerr == nil {
			_ = json.Unmarshal(jraw, &cfg)
		}
	}
	norm := mailmerge.NormalizeConfig(cfg)
	return &norm, nil
}

func mailMergeConfigToMetaMap(cfg mailmerge.Config) map[string]any {
	norm := mailmerge.NormalizeConfig(cfg)
	// Nil values delete stale keys when vault.File.SetMeta merges maps.
	data := map[string]any{
		"source_kind":      nil,
		"spreadsheet_id":   nil,
		"sheet":            nil,
		"header_row":       nil,
		"mapping":          nil,
		"filename_pattern": nil,
		"output_mode":      nil,
		"on_missing":       nil,
		"row_start":        nil,
		"row_end":          nil,
		"filter_column":    nil,
		"filter_value":     nil,
		"group_by":         nil,
	}
	if norm.SourceKind != "" {
		data["source_kind"] = norm.SourceKind
	}
	if norm.SpreadsheetID != "" {
		data["spreadsheet_id"] = norm.SpreadsheetID
	}
	if norm.Sheet != "" {
		data["sheet"] = norm.Sheet
	}
	if norm.HeaderRow > 0 {
		data["header_row"] = norm.HeaderRow
	}
	if len(norm.Mapping) > 0 {
		data["mapping"] = norm.Mapping
	}
	if norm.FilenamePattern != "" {
		data["filename_pattern"] = norm.FilenamePattern
	}
	if norm.OutputMode != "" {
		data["output_mode"] = norm.OutputMode
	}
	if norm.OnMissing != "" {
		data["on_missing"] = norm.OnMissing
	}
	if norm.RowStart > 0 {
		data["row_start"] = norm.RowStart
	}
	if norm.RowEnd > 0 {
		data["row_end"] = norm.RowEnd
	}
	if norm.FilterColumn != "" {
		data["filter_column"] = norm.FilterColumn
	}
	if norm.FilterValue != "" {
		data["filter_value"] = norm.FilterValue
	}
	if norm.GroupBy != "" {
		data["group_by"] = norm.GroupBy
	}
	return data
}

func (s MailMergeSource) hasDataSource() bool {
	return strings.TrimSpace(s.SpreadsheetID) != "" || strings.TrimSpace(s.DataBase64) != ""
}

func mergeSourceWithConfig(src MailMergeSource, saved *mailmerge.Config) MailMergeSource {
	if saved == nil {
		return src
	}
	out := src
	if !out.hasDataSource() && saved.SpreadsheetID != "" {
		out.SpreadsheetID = saved.SpreadsheetID
		if out.Sheet == "" {
			out.Sheet = saved.Sheet
		}
		if out.HeaderRow == 0 {
			out.HeaderRow = saved.HeaderRow
		}
		if out.RowStart == 0 {
			out.RowStart = saved.RowStart
		}
		if out.RowEnd == 0 {
			out.RowEnd = saved.RowEnd
		}
		if out.FilterColumn == "" {
			out.FilterColumn = saved.FilterColumn
			if out.FilterValue == "" {
				out.FilterValue = saved.FilterValue
			}
		}
		if out.GroupBy == "" {
			out.GroupBy = saved.GroupBy
		}
	}
	return out
}

func sourceMatchesSavedConfig(effectiveSrc MailMergeSource, loadedSheet string, saved *mailmerge.Config) bool {
	if saved == nil {
		return false
	}
	if strings.TrimSpace(effectiveSrc.DataBase64) != "" {
		return false
	}
	srcID := strings.TrimSpace(effectiveSrc.SpreadsheetID)
	savedID := strings.TrimSpace(saved.SpreadsheetID)
	if srcID == "" || savedID == "" || srcID != savedID {
		return false
	}
	savedSheet := strings.TrimSpace(saved.Sheet)
	if savedSheet != "" && loadedSheet != "" && !strings.EqualFold(loadedSheet, savedSheet) {
		return false
	}
	return true
}

func mergeMappings(saved *mailmerge.Config, override map[string]string) map[string]string {
	if (saved == nil || len(saved.Mapping) == 0) && len(override) == 0 {
		return nil
	}
	out := make(map[string]string)
	if saved != nil {
		for k, v := range saved.Mapping {
			out[k] = v
		}
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

func (w *Workspace) loadMailMergeDataset(ctx context.Context, src MailMergeSource) (*mailmerge.Dataset, error) {
	spreadsheetID := strings.TrimSpace(src.SpreadsheetID)
	dataB64 := strings.TrimSpace(src.DataBase64)
	if spreadsheetID != "" && dataB64 != "" {
		return nil, invalid("specify either spreadsheetId or dataBase64, not both")
	}
	if spreadsheetID == "" && dataB64 == "" {
		return nil, invalid("mail merge source requires spreadsheetId or dataBase64")
	}

	opts := mailmerge.LoadOptions{
		Sheet:        strings.TrimSpace(src.Sheet),
		HeaderRow:    src.HeaderRow,
		RowStart:     src.RowStart,
		RowEnd:       src.RowEnd,
		FilterColumn: strings.TrimSpace(src.FilterColumn),
		FilterValue:  strings.TrimSpace(src.FilterValue),
		GroupBy:      strings.TrimSpace(src.GroupBy),
	}

	if spreadsheetID != "" {
		_, wb, err := w.spreadsheet(ctx, spreadsheetID)
		if err != nil {
			return nil, err
		}
		ds, err := mailmerge.LoadWorkbook(wb, opts)
		if err != nil {
			return nil, invalid("%s", err)
		}
		return ds, nil
	}

	filename := strings.TrimSpace(src.Filename)
	if filename == "" {
		return nil, invalid("filename is required when supplying dataBase64")
	}
	// Allow line breaks in base64 while rejecting oversized payloads early.
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, dataB64)
	if len(cleaned) > base64.StdEncoding.EncodedLen(MaxMailMergeExternalBytes) {
		return nil, invalid("mail merge data file exceeds 16 MiB")
	}
	raw, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, invalid("mail merge dataBase64 must be valid base64")
	}
	if len(raw) > MaxMailMergeExternalBytes {
		return nil, invalid("mail merge data file exceeds 16 MiB")
	}
	ds, err := mailmerge.LoadExternalBytes(filename, raw, opts)
	if err != nil {
		return nil, invalid("%s", err)
	}
	return ds, nil
}

// InspectMailMerge discovers merge fields in a template document and, when a
// data source is supplied or configured in meta.merge, loads the dataset and
// computes field-to-column auto-mappings and sample records.
func (w *Workspace) InspectMailMerge(ctx context.Context, req InspectMailMergeRequest) (MailMergeInspection, error) {
	if strings.TrimSpace(req.DocumentID) == "" {
		return MailMergeInspection{}, invalid("documentId is required")
	}
	doc, err := w.GetDocument(ctx, req.DocumentID)
	if err != nil {
		return MailMergeInspection{}, err
	}
	if err := validateMailMergeDocumentKind(doc.Kind); err != nil {
		return MailMergeInspection{}, err
	}

	parsed, parseWarnings := parseDocumentForMerge(doc)
	fields := docmodel.ExtractMergeFields(parsed)
	savedCfg, err := w.readSavedMailMergeConfig(ctx, doc.ID)
	if err != nil {
		return MailMergeInspection{}, err
	}

	res := MailMergeInspection{
		DocumentID:    doc.ID,
		DocumentTitle: doc.Title,
		Fields:        fields,
		SavedConfig:   savedCfg,
		Warnings:      export.WarningStrings(parseWarnings),
	}

	var effectiveSrc MailMergeSource
	if req.Source != nil {
		effectiveSrc = *req.Source
	}
	effectiveSrc = mergeSourceWithConfig(effectiveSrc, savedCfg)
	if !effectiveSrc.hasDataSource() {
		return res, nil
	}

	ds, err := w.loadMailMergeDataset(ctx, effectiveSrc)
	if err != nil {
		return MailMergeInspection{}, err
	}

	fieldNames := make([]string, len(fields))
	for i, f := range fields {
		fieldNames[i] = f.Name
	}
	var mappingCfg *mailmerge.Config
	if sourceMatchesSavedConfig(effectiveSrc, ds.Sheet, savedCfg) {
		mappingCfg = savedCfg
	}
	effectiveMapping := mergeMappings(mappingCfg, req.Mapping)
	mappings, unused := mailmerge.AutoMap(fieldNames, ds.Headers, effectiveMapping)
	if len(ds.Records) > 0 {
		first := ds.Records[0]
		for i := range mappings {
			if mappings[i].Column != "" {
				mappings[i].Sample = first.Values[mappings[i].Column]
			}
		}
	}

	sampleCount := min(len(ds.Records), 5)
	samples := make([]map[string]string, 0, sampleCount)
	for i := 0; i < sampleCount; i++ {
		cp := make(map[string]string, len(ds.Records[i].Values))
		for k, v := range ds.Records[i].Values {
			cp[k] = v
		}
		samples = append(samples, cp)
	}

	res.Sheet = ds.Sheet
	res.Sheets = ds.Sheets
	res.Headers = ds.Headers
	res.Mappings = mappings
	res.UnusedHeaders = unused
	res.RecordCount = len(ds.Records)
	res.TotalRows = ds.TotalRows
	res.Truncated = ds.Truncated
	res.SampleRecords = samples
	res.Warnings = appendUniqueStrings(res.Warnings, ds.Warnings)
	return res, nil
}

// ConfigureMailMerge validates and persists a template's mail-merge
// configuration into the document's frontmatter under meta.merge.
func (w *Workspace) ConfigureMailMerge(ctx context.Context, req ConfigureMailMergeRequest) (model.Document, error) {
	if strings.TrimSpace(req.DocumentID) == "" {
		return model.Document{}, invalid("documentId is required")
	}
	doc, err := w.GetDocument(ctx, req.DocumentID)
	if err != nil {
		return model.Document{}, err
	}
	if err := validateMailMergeDocumentKind(doc.Kind); err != nil {
		return model.Document{}, err
	}
	if req.Version > 0 && doc.Version != req.Version {
		return model.Document{}, &model.Error{Code: model.ErrConflict, Message: "document changed; read it again"}
	}

	norm := mailmerge.NormalizeConfig(req.Config)
	if err := mailmerge.ValidateConfig(norm); err != nil {
		return model.Document{}, invalid("%s", err)
	}
	if norm.SourceKind == mailmerge.SourceSpreadsheet && norm.SpreadsheetID != "" {
		if _, _, err := w.spreadsheet(ctx, norm.SpreadsheetID); err != nil {
			return model.Document{}, err
		}
	}

	if _, err := w.SetDocumentMeta(ctx, doc.ID, mailmerge.FrontmatterNamespace, mailMergeConfigToMetaMap(norm)); err != nil {
		return model.Document{}, err
	}
	return w.GetDocument(ctx, doc.ID)
}

// ConvertToMergeFields converts static text phrases into canonical {{field}}
// merge tokens across dialect-2 blocks and layout header/footer/watermark
// slots. It always takes a revision snapshot before editing, auto-upgrades
// dialect-1 documents to dialect 2, and optionally creates a vault spreadsheet
// seeded with field headers (Row 1) and original phrases (Row 2).
func (w *Workspace) ConvertToMergeFields(ctx context.Context, req ConvertToMergeFieldsRequest) (ConvertToMergeFieldsResult, error) {
	if strings.TrimSpace(req.DocumentID) == "" {
		return ConvertToMergeFieldsResult{}, invalid("documentId is required")
	}
	if len(req.Conversions) == 0 {
		return ConvertToMergeFieldsResult{}, invalid("at least one conversion is required")
	}
	if req.CreateSpreadsheet && len(req.Conversions) > spreadsheets.MaxColumns {
		return ConvertToMergeFieldsResult{}, invalid("cannot create spreadsheet: conversions exceed the %d-column limit", spreadsheets.MaxColumns)
	}

	type preparedConversion struct {
		conv  MergeFieldConversion
		field string
		attrs docmodel.Props
		token string
	}
	prepared := make([]preparedConversion, 0, len(req.Conversions))
	sampleByField := make(map[string]string, len(req.Conversions))

	for i, c := range req.Conversions {
		if c.Match == "" || strings.ContainsAny(c.Match, "\n\r[]{}") {
			return ConvertToMergeFieldsResult{}, invalid("conversion %d: match must be non-empty single-line text without brackets or braces", i+1)
		}
		if c.Occurrence < 0 {
			return ConvertToMergeFieldsResult{}, invalid("conversion %d: occurrence must not be negative", i+1)
		}
		fieldName := strings.TrimSpace(c.Field)
		if !docmodel.ValidMergeFieldName(fieldName) {
			return ConvertToMergeFieldsResult{}, invalid("conversion %d: invalid merge field name %q", i+1, c.Field)
		}
		attrs, err := validateConversionAttrs(c)
		if err != nil {
			return ConvertToMergeFieldsResult{}, invalid("conversion %d: %s", i+1, err)
		}
		prepared = append(prepared, preparedConversion{
			conv:  c,
			field: fieldName,
			attrs: attrs,
			token: docmodel.FormatMergeToken(fieldName, attrs),
		})
		if _, exists := sampleByField[fieldName]; !exists {
			sampleByField[fieldName] = c.Match
		}
	}

	var result ConvertToMergeFieldsResult
	var updatedDoc model.Document
	var warnings []string

	err := w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		current, err := tx.GetDocument(ctx, req.DocumentID)
		if err != nil {
			return err
		}
		if err := validateMailMergeDocumentKind(current.Kind); err != nil {
			return err
		}
		if req.Version > 0 && current.Version != req.Version {
			return &model.Error{Code: model.ErrConflict, Message: "document changed; read it again"}
		}

		body, layoutRaw, _, _, err := upgraded(current)
		if err != nil {
			return err
		}
		layoutObj := layoutMap(layoutRaw)
		if layoutObj == nil {
			layoutObj = map[string]any{"dialect": 2}
		}

		// Apply Ref-targeted conversions atomically via docmodel.EditBlocks first
		// so block refs match the pre-edit document.
		var refOps []docmodel.EditOp
		var globalConvs []preparedConversion
		for _, p := range prepared {
			if strings.TrimSpace(p.conv.Ref) != "" {
				var rawAttrs map[string]any
				if len(p.attrs) > 0 {
					rawAttrs = make(map[string]any, len(p.attrs))
					for k, v := range p.attrs {
						rawAttrs[k] = v
					}
				}
				refOps = append(refOps, docmodel.EditOp{
					Op:         "make_merge_field",
					Ref:        strings.TrimSpace(p.conv.Ref),
					Match:      p.conv.Match,
					Occurrence: p.conv.Occurrence,
					Field:      p.field,
					Attrs:      rawAttrs,
				})
			} else {
				globalConvs = append(globalConvs, p)
			}
		}

		convertedCount := 0
		if len(refOps) > 0 {
			parsedLayout, _ := docmodel.ParseLayoutJSON(layoutRaw)
			edited, _, editErr := docmodel.EditBlocks(body, parsedLayout, refOps)
			if editErr != nil {
				return layoutFailure(editErr)
			}
			body = edited
			convertedCount += len(refOps)
		}

		// Apply global (non-Ref) conversions longest-Match-first so phrases
		// like "Ahmed Ali" convert before shorter prefixes like "Ahmed".
		sort.SliceStable(globalConvs, func(i, j int) bool {
			return len(globalConvs[i].conv.Match) > len(globalConvs[j].conv.Match)
		})
		for _, p := range globalConvs {
			var count int
			body, layoutObj, count = replaceAcrossBodyAndLayout(body, layoutObj, p.conv.Match, p.token, p.conv.Occurrence)
			if count == 0 {
				warnings = append(warnings, fmt.Sprintf("match %q not found in document", p.conv.Match))
			}
			convertedCount += count
		}

		if convertedCount == 0 {
			return invalid("no matching text was found in the document")
		}

		// Always snapshot the document before modifying/upgrading.
		rev, err := tx.CreateSnapshot(ctx, current.ID, current.Version, "Before mail merge conversion", model.RevisionUser)
		if err != nil {
			return err
		}
		result.RevisionID = rev.ID
		event.entity(rev.ID, 0)

		next := current
		next.Body = body
		next.Layout = layoutObj
		updated, err := tx.UpdateDocument(ctx, next, current.Version)
		if err != nil {
			return err
		}
		event.document(updated)
		updatedDoc = updated
		result.DocumentID = updated.ID
		result.Version = updated.Version
		result.ConvertedCount = convertedCount
		return nil
	})
	if err != nil {
		return ConvertToMergeFieldsResult{}, err
	}

	parsedDoc, parseWarnings := parseDocumentForMerge(updatedDoc)
	result.Fields = docmodel.ExtractMergeFields(parsedDoc)
	result.Warnings = appendUniqueStrings(warnings, export.WarningStrings(parseWarnings))

	if req.CreateSpreadsheet {
		sheetName := strings.TrimSpace(req.SheetName)
		if sheetName == "" {
			sheetName = "Data"
		}
		wb := spreadsheets.NewWorkbook(sheetName, req.RTL)
		if err := wb.ValidateSheetName(wb.Sheets[0].Name, 0); err != nil {
			wb.Sheets[0].Name = "Data"
		}
		sheet := wb.Sheets[0]
		if len(result.Fields) > spreadsheets.MaxColumns {
			return ConvertToMergeFieldsResult{}, invalid("cannot create spreadsheet: document has %d merge fields, exceeding the %d-column limit", len(result.Fields), spreadsheets.MaxColumns)
		}
		for col, f := range result.Fields {
			headerCell := spreadsheets.Cell{Row: 0, Col: col}.String()
			sheet.Cells[headerCell] = escapeSpreadsheetCellText(f.Name)
			val := sampleByField[f.Name]
			if val == "" {
				val = f.Sample
			}
			if val != "" {
				valCell := spreadsheets.Cell{Row: 1, Col: col}.String()
				sheet.Cells[valCell] = escapeSpreadsheetCellText(val)
			}
		}

		title := strings.TrimSpace(req.SpreadsheetTitle)
		if title == "" {
			if strings.TrimSpace(updatedDoc.Title) != "" {
				title = updatedDoc.Title + " — Merge Data"
			} else {
				title = "Merge Data"
			}
		}
		wbDoc, err := w.createWorkbook(ctx, updatedDoc.ProjectID, updatedDoc.FolderID, title, wb)
		if err != nil {
			return ConvertToMergeFieldsResult{}, err
		}
		result.SpreadsheetID = wbDoc.ID
		result.SpreadsheetTitle = wbDoc.Title

		cfg := mailmerge.Config{
			SourceKind:    mailmerge.SourceSpreadsheet,
			SpreadsheetID: wbDoc.ID,
			Sheet:         wbDoc.Workbook.Sheets[0].Name,
			HeaderRow:     1,
		}
		if _, metaErr := w.SetDocumentMeta(ctx, updatedDoc.ID, mailmerge.FrontmatterNamespace, mailMergeConfigToMetaMap(cfg)); metaErr != nil {
			// A DB-only workspace without a vault folder cannot persist frontmatter;
			// surface a warning instead of failing the already-committed conversion.
			result.Warnings = appendUniqueStrings(result.Warnings, []string{"could not save meta.merge configuration: " + metaErr.Error()})
		}
	}

	return result, nil
}

func validateConversionAttrs(c MergeFieldConversion) (docmodel.Props, error) {
	props := docmodel.Props{}
	if f := strings.TrimSpace(c.Format); f != "" {
		lower := strings.ToLower(f)
		switch {
		case lower == "date:iso" || lower == "date:long" || lower == "date:dv":
			props["format"] = lower
		case mergeFmtCurrency.MatchString(lower):
			props["format"] = "currency:" + strings.ToUpper(lower[len("currency:"):])
		case mergeFmtNumber.MatchString(lower):
			props["format"] = lower
		case mergeFmtPercent.MatchString(lower):
			props["format"] = lower
		default:
			return nil, fmt.Errorf("invalid merge format %q", c.Format)
		}
	}
	if d := strings.ToLower(strings.TrimSpace(c.Dir)); d != "" {
		if d != "ltr" && d != "rtl" {
			return nil, fmt.Errorf("invalid merge dir %q (expected ltr or rtl)", c.Dir)
		}
		props["dir"] = d
	}
	if c.Default != "" {
		if strings.ContainsAny(c.Default, "\n\r") {
			return nil, fmt.Errorf("merge default cannot contain newlines")
		}
		props["default"] = c.Default
	}
	sample := c.Sample
	if sample == "" && c.PreserveSample {
		sample = c.Match
	}
	if sample != "" {
		if strings.ContainsAny(sample, "\n\r") {
			return nil, fmt.Errorf("merge sample cannot contain newlines")
		}
		props["sample"] = sample
	}
	if len(props) == 0 {
		return nil, nil
	}
	return props, nil
}

// replaceAcrossBodyAndLayout replaces match with token across body markdown
// (skipping code fences, inline code spans, standalone attribute lines, and
// existing {{...}} tokens) and across layout headers, footers, and watermark.
// When occurrence == 0, every occurrence is replaced; when occurrence > 0, only
// the 1-based occurrence-th match is replaced.
func replaceAcrossBodyAndLayout(body string, layout map[string]any, match, token string, occurrence int) (string, map[string]any, int) {
	seen := 0
	replaced := 0

	nextBody, bodySeen, bodyReplaced := replaceInMarkdownBody(body, match, token, occurrence, seen)
	seen = bodySeen
	replaced += bodyReplaced

	if occurrence > 0 && replaced > 0 {
		return nextBody, layout, replaced
	}

	nextLayout := cloneMapDeep(layout)
	replaceText := func(s string) string {
		if s == "" || (occurrence > 0 && replaced > 0) {
			return s
		}
		out, nSeen, nRepl := replaceInLineOutsideTokens(s, match, token, occurrence, seen)
		seen = nSeen
		replaced += nRepl
		return out
	}

	for _, groupKey := range []string{"headers", "footers"} {
		bands, ok := nextLayout[groupKey].(map[string]any)
		if !ok {
			continue
		}
		variants := orderedBandKeys(bands)
		for _, variant := range variants {
			bandMap, ok := bands[variant].(map[string]any)
			if !ok {
				continue
			}
			for _, slotKey := range []string{"start", "center", "end"} {
				switch slotVal := bandMap[slotKey].(type) {
				case string:
					bandMap[slotKey] = replaceText(slotVal)
				case map[string]any:
					if blocksStr, ok := slotVal["blocks"].(string); ok && blocksStr != "" {
						if occurrence == 0 || replaced == 0 {
							nb, nSeen, nRepl := replaceInMarkdownBody(blocksStr, match, token, occurrence, seen)
							seen = nSeen
							replaced += nRepl
							slotVal["blocks"] = nb
						}
					}
				}
			}
		}
	}

	if wm, ok := nextLayout["watermark"].(map[string]any); ok {
		if text, ok := wm["text"].(string); ok && text != "" {
			wm["text"] = replaceText(text)
		}
	}

	return nextBody, nextLayout, replaced
}

func orderedBandKeys(m map[string]any) []string {
	var extra []string
	var out []string
	for _, k := range []string{"default", "first", "even"} {
		if _, ok := m[k]; ok {
			out = append(out, k)
		}
	}
	for k := range m {
		if k != "default" && k != "first" && k != "even" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

func replaceInMarkdownBody(body, match, token string, occurrence, seen int) (string, int, int) {
	lines := strings.Split(body, "\n")
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	replaced := 0

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ch, n := fenceMarker(trimmed); n >= 3 {
				inFence, fenceChar, fenceLen = true, ch, n
				continue
			}
		} else {
			if ch, n := fenceMarker(trimmed); ch == fenceChar && n >= fenceLen && strings.Trim(trimmed, string(ch)) == "" {
				inFence = false
			}
			continue
		}
		// Skip standalone attribute lines like "{.lead color=#333}" and container fences ":::section{...}".
		if strings.HasPrefix(trimmed, ":::") {
			continue
		}
		if strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}") {
			continue
		}
		if occurrence > 0 && replaced > 0 {
			continue
		}
		nextLine, nSeen, nRepl := replaceInLineOutsideTokens(line, match, token, occurrence, seen)
		seen = nSeen
		replaced += nRepl
		lines[i] = nextLine
	}

	return strings.Join(lines, "\n"), seen, replaced
}

func fenceMarker(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return ch, n
}

func escapeSpreadsheetCellText(v string) string {
	if strings.HasPrefix(v, "=") || strings.HasPrefix(v, "'") {
		return "'" + v
	}
	return v
}

func replaceInLineOutsideTokens(line, match, token string, occurrence, seen int) (string, int, int) {
	if match == "" || !strings.Contains(line, match) {
		return line, seen, 0
	}
	var out strings.Builder
	replaced := 0
	for i := 0; i < len(line); {
		if line[i] == '\\' && i+1 < len(line) {
			if line[i+1] == '\\' || line[i+1] == '`' {
				out.WriteString(line[i : i+2])
				i += 2
				continue
			}
			if i+2 < len(line) && line[i+1] == '{' && line[i+2] == '{' {
				out.WriteString(line[i : i+3])
				i += 3
				continue
			}
		}
		// Skip existing {{...}} merge tokens (quote-aware so "}}" inside quotes
		// does not prematurely terminate the token).
		if line[i] == '{' && i+1 < len(line) && line[i+1] == '{' {
			if endIdx := mergeTokenSpanEnd(line, i); endIdx > i {
				out.WriteString(line[i:endIdx])
				i = endIdx
				continue
			}
		}
		// Skip inline code spans `...`.
		if line[i] == '`' {
			if endIdx := inlineCodeSpanEnd(line, i); endIdx > i {
				out.WriteString(line[i:endIdx])
				i = endIdx
				continue
			}
		}
		// Skip {...} attribute lists and single-brace field tokens.
		if line[i] == '{' {
			if endIdx := braceAttrSpanEnd(line, i); endIdx > i {
				out.WriteString(line[i:endIdx])
				i = endIdx
				continue
			}
		}
		if (occurrence == 0 || replaced == 0) && strings.HasPrefix(line[i:], match) {
			seen++
			if occurrence == 0 || seen == occurrence {
				out.WriteString(token)
				replaced++
				i += len(match)
				continue
			}
		}
		out.WriteByte(line[i])
		i++
	}
	return out.String(), seen, replaced
}

func mergeTokenSpanEnd(s string, i int) int {
	if i+3 >= len(s) || s[i] != '{' || s[i+1] != '{' {
		return -1
	}
	quoted := false
	for j := i + 2; j < len(s); {
		c := s[j]
		if c == '\n' || c == '\r' {
			return -1
		}
		if quoted {
			if c == '\\' {
				if j+1 >= len(s) || s[j+1] == '\n' || s[j+1] == '\r' {
					return -1
				}
				j += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			j++
			continue
		}
		switch c {
		case '"':
			quoted = true
			j++
		case '{':
			return -1
		case '}':
			if j+1 < len(s) && s[j+1] == '}' {
				return j + 2
			}
			return -1
		default:
			j++
		}
	}
	return -1
}

func inlineCodeSpanEnd(s string, i int) int {
	ticks := 0
	for i+ticks < len(s) && s[i+ticks] == '`' {
		ticks++
	}
	if ticks == 0 {
		return -1
	}
	for j := i + ticks; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		run := 0
		for j+run < len(s) && s[j+run] == '`' {
			run++
		}
		if run == ticks {
			return j + run
		}
		j += run
	}
	return -1
}

func braceAttrSpanEnd(s string, i int) int {
	if i >= len(s) || s[i] != '{' {
		return -1
	}
	quoted := false
	for j := i + 1; j < len(s); {
		c := s[j]
		if c == '\n' || c == '\r' {
			return -1
		}
		if quoted {
			if c == '\\' {
				if j+1 >= len(s) || s[j+1] == '\n' || s[j+1] == '\r' {
					return -1
				}
				j += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			j++
			continue
		}
		switch c {
		case '"':
			quoted = true
			j++
		case '{':
			return -1
		case '}':
			return j + 1
		default:
			j++
		}
	}
	return -1
}

func cloneMapDeep(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		cp := make(map[string]any, len(m))
		for k, v := range m {
			cp[k] = v
		}
		return cp
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

// PreviewMailMergeRecord renders a single merged record as HTML along with its
// resolved field values, missing field list, and rendered output filename.
func (s *Exports) PreviewMailMergeRecord(ctx context.Context, req PreviewMailMergeRequest) (MailMergePreview, error) {
	if strings.TrimSpace(req.DocumentID) == "" {
		return MailMergePreview{}, invalid("documentId is required")
	}
	format := req.Format
	if format == "" {
		format = model.ExportPDF
	}
	formatInfo, err := export.Format(format)
	if err != nil {
		return MailMergePreview{}, err
	}
	if format == model.ExportPPTX {
		return MailMergePreview{}, invalid("mail merge supports md, html, docx, pdf, and html_pdf formats")
	}

	document, err := s.savedExport(ctx, req.DocumentID)
	if err != nil {
		return MailMergePreview{}, err
	}
	if document.Media != nil {
		defer document.Media.Close()
	}
	if err := validateMailMergeDocumentKind(document.Kind); err != nil {
		return MailMergePreview{}, err
	}

	docRow, err := s.workspace.GetDocument(ctx, req.DocumentID)
	if err != nil {
		return MailMergePreview{}, err
	}
	savedCfg, err := s.workspace.readSavedMailMergeConfig(ctx, req.DocumentID)
	if err != nil {
		return MailMergePreview{}, err
	}

	effectiveSrc := mergeSourceWithConfig(req.Source, savedCfg)
	ds, err := s.workspace.loadMailMergeDataset(ctx, effectiveSrc)
	if err != nil {
		return MailMergePreview{}, err
	}
	if len(ds.Records) == 0 {
		return MailMergePreview{}, invalid("data source contains no records")
	}
	if req.RecordIndex < 0 || req.RecordIndex >= len(ds.Records) {
		return MailMergePreview{}, invalid("recordIndex %d is out of range (0..%d)", req.RecordIndex, len(ds.Records)-1)
	}

	parsed, _ := parseDocumentForMerge(docRow)
	fields := docmodel.ExtractMergeFields(parsed)
	var mappingCfg *mailmerge.Config
	if sourceMatchesSavedConfig(effectiveSrc, ds.Sheet, savedCfg) {
		mappingCfg = savedCfg
	}
	effectiveMapping := mergeMappings(mappingCfg, req.Mapping)
	rec := ds.Records[req.RecordIndex]
	values, missing := mailmerge.ResolveTypedValues(rec, fields, effectiveMapping)

	document.MergeValues = values
	document.WarnUnresolvedMerge = true
	if document.Dialect != 2 {
		document.Dialect = 2
	}
	s.applyDesign(&document, nil)

	markup, renderWarnings, err := export.RenderWithWarnings(ctx, document, model.ExportHTML, "")
	if err != nil {
		return MailMergePreview{}, err
	}

	pattern := strings.TrimSpace(req.FilenamePattern)
	if pattern == "" && mappingCfg != nil {
		pattern = mappingCfg.FilenamePattern
	}
	filename := mailmerge.RenderFilename(pattern, mergeFilenameValues(rec.Values, values), document.Title, rec.Index, formatInfo.Extension, nil)

	warnings := appendUniqueStrings(ds.Warnings, renderWarnings)
	return MailMergePreview{
		RecordIndex: rec.Index,
		RowNumber:   rec.RowNumber,
		RecordCount: len(ds.Records),
		HTML:        string(markup),
		Values:      values,
		Missing:     missing,
		Filename:    filename,
		Warnings:    warnings,
	}, nil
}

// ExportMailMerge executes a headless/MCP mail merge export confined safely
// inside the workspace's exports/ directory via os.Root. Supports combined and
// zip output modes.
func (s *Exports) ExportMailMerge(ctx context.Context, req MailMergeExportRequest) (MailMergeExportResult, error) {
	return s.exportMailMerge(ctx, req, nil, nil, nil, false)
}

// ExportMailMergeWithDialogs executes a desktop mail merge export using native
// file/folder dialogs. Supports combined, zip, and folder output modes.
func (s *Exports) ExportMailMergeWithDialogs(ctx context.Context, req MailMergeExportRequest, chooseFile SaveDialog, chooseDir DirDialog, onProgress func(done, total int, label string)) (MailMergeExportResult, error) {
	return s.exportMailMerge(ctx, req, chooseFile, chooseDir, onProgress, true)
}

func (s *Exports) exportMailMerge(ctx context.Context, req MailMergeExportRequest, chooseFile SaveDialog, chooseDir DirDialog, onProgress func(done, total int, label string), desktop bool) (MailMergeExportResult, error) {
	if err := ctx.Err(); err != nil {
		return MailMergeExportResult{}, err
	}
	if strings.TrimSpace(req.DocumentID) == "" {
		return MailMergeExportResult{}, invalid("documentId is required")
	}
	formatInfo, err := export.Format(req.Format)
	if err != nil {
		return MailMergeExportResult{}, err
	}
	if req.Format == model.ExportPPTX {
		return MailMergeExportResult{}, invalid("mail merge supports md, html, docx, pdf, and html_pdf formats")
	}
	if req.Format == model.ExportHTMLPDF {
		if err := s.workspace.RequireHTMLDesign(); err != nil {
			return MailMergeExportResult{}, err
		}
	}

	docRow, err := s.workspace.GetDocument(ctx, req.DocumentID)
	if err != nil {
		return MailMergeExportResult{}, err
	}
	if err := validateMailMergeDocumentKind(docRow.Kind); err != nil {
		return MailMergeExportResult{}, err
	}
	savedCfg, err := s.workspace.readSavedMailMergeConfig(ctx, req.DocumentID)
	if err != nil {
		return MailMergeExportResult{}, err
	}

	outputMode := strings.ToLower(strings.TrimSpace(req.OutputMode))
	if outputMode == "" && savedCfg != nil {
		outputMode = savedCfg.OutputMode
	}
	if outputMode == "" {
		outputMode = mailmerge.OutputCombined
	}
	switch outputMode {
	case mailmerge.OutputCombined, mailmerge.OutputZIP:
	case mailmerge.OutputFolder:
		if !desktop {
			return MailMergeExportResult{}, invalid("outputMode \"folder\" is only available in the desktop app; use \"zip\" or \"combined\" for headless exports")
		}
	default:
		return MailMergeExportResult{}, invalid("invalid outputMode %q (expected combined, folder, or zip)", outputMode)
	}

	onMissing := strings.ToLower(strings.TrimSpace(req.OnMissing))
	if onMissing == "" && savedCfg != nil {
		onMissing = savedCfg.OnMissing
	}
	if onMissing == "" {
		onMissing = mailmerge.MissingWarn
	}
	switch onMissing {
	case mailmerge.MissingWarn, mailmerge.MissingEmpty, mailmerge.MissingSkipRow, mailmerge.MissingError:
	default:
		return MailMergeExportResult{}, invalid("invalid onMissing %q (expected warn, empty, skip_row, or error)", onMissing)
	}

	effectiveSrc := mergeSourceWithConfig(req.Source, savedCfg)
	ds, err := s.workspace.loadMailMergeDataset(ctx, effectiveSrc)
	if err != nil {
		return MailMergeExportResult{}, err
	}
	if len(ds.Records) == 0 {
		return MailMergeExportResult{}, invalid("data source contains no records")
	}

	document, err := s.savedExport(ctx, req.DocumentID)
	if err != nil {
		return MailMergeExportResult{}, err
	}
	if document.Media != nil {
		defer document.Media.Close()
	}
	if document.Dialect != 2 {
		document.Dialect = 2
	}
	s.applyDesign(&document, nil)

	parsed, _ := parseDocumentForMerge(docRow)
	fields := docmodel.ExtractMergeFields(parsed)
	var mappingCfg *mailmerge.Config
	if sourceMatchesSavedConfig(effectiveSrc, ds.Sheet, savedCfg) {
		mappingCfg = savedCfg
	}
	effectiveMapping := mergeMappings(mappingCfg, req.Mapping)
	pattern := strings.TrimSpace(req.FilenamePattern)
	if pattern == "" && mappingCfg != nil {
		pattern = mappingCfg.FilenamePattern
	}

	var warnings []string
	warnings = appendUniqueStrings(warnings, ds.Warnings)
	usedNames := make(map[string]int, len(ds.Records))
	mergedInputs := make([]export.MergedRecordInput, 0, len(ds.Records))
	skipped := 0

	for _, rec := range ds.Records {
		values, missing := mailmerge.ResolveTypedValues(rec, fields, effectiveMapping)
		if len(missing) > 0 {
			switch onMissing {
			case mailmerge.MissingError:
				return MailMergeExportResult{}, invalid("row %d: missing required merge field(s): %s", rec.RowNumber, strings.Join(missing, ", "))
			case mailmerge.MissingSkipRow:
				skipped++
				warnings = appendUniqueStrings(warnings, []string{fmt.Sprintf("row %d skipped: missing %s", rec.RowNumber, strings.Join(missing, ", "))})
				continue
			case mailmerge.MissingWarn:
				warnings = appendUniqueStrings(warnings, []string{fmt.Sprintf("row %d: missing %s", rec.RowNumber, strings.Join(missing, ", "))})
			case mailmerge.MissingEmpty:
				// Leave missing values blank without warning.
			}
		}

		recFilename := mailmerge.RenderFilename(pattern, mergeFilenameValues(rec.Values, values), document.Title, rec.Index, formatInfo.Extension, usedNames)
		recTitle := document.Title
		if strings.Contains(recTitle, "{{") {
			recTitle, _ = docmodel.ResolveMergeText(recTitle, values)
		}
		mergedInputs = append(mergedInputs, export.MergedRecordInput{
			Filename: recFilename,
			Title:    recTitle,
			Values:   values,
		})
	}

	if len(mergedInputs) == 0 {
		return MailMergeExportResult{}, invalid("no records remain after applying missing-value policy")
	}

	document.WarnUnresolvedMerge = onMissing == mailmerge.MissingWarn

	// Determine target format/extension/media type for the output container.
	targetInfo := formatInfo
	if outputMode == mailmerge.OutputZIP {
		targetInfo = export.FormatInfo{Extension: ".zip", MediaType: "application/zip", Binary: true}
	}

	result := MailMergeExportResult{
		Format:       req.Format,
		OutputMode:   outputMode,
		RecordCount:  len(mergedInputs),
		SkippedCount: skipped,
		MediaType:    targetInfo.MediaType,
	}

	// Select destination BEFORE heavy rendering so user cancellation is instant.
	var selectedPath string
	var workspaceDest string
	if desktop {
		switch outputMode {
		case mailmerge.OutputCombined, mailmerge.OutputZIP:
			if chooseFile == nil {
				return MailMergeExportResult{}, &model.Error{Code: model.ErrUnavailable, Message: "save dialog is unavailable"}
			}
			defaultName := suggestedName(document.Title) + "-merged" + targetInfo.Extension
			dest, err := chooseFile(ctx, defaultName, targetInfo)
			if err != nil {
				return MailMergeExportResult{}, err
			}
			if dest == "" {
				result.Cancelled = true
				return result, nil
			}
			if !strings.EqualFold(filepath.Ext(dest), targetInfo.Extension) {
				return MailMergeExportResult{}, invalid("selected filename must use extension %s", targetInfo.Extension)
			}
			selectedPath = dest
		case mailmerge.OutputFolder:
			if chooseDir == nil {
				return MailMergeExportResult{}, &model.Error{Code: model.ErrUnavailable, Message: "folder picker is unavailable"}
			}
			dir, err := chooseDir(ctx, "Choose folder for mail merge output")
			if err != nil {
				return MailMergeExportResult{}, err
			}
			if dir == "" {
				result.Cancelled = true
				return result, nil
			}
			if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
				return MailMergeExportResult{}, invalid("invalid output folder path")
			}
			selectedPath = dir
		}
	} else {
		dest := strings.TrimSpace(req.Destination)
		if dest != "" {
			if !safeRelative(dest) || !strings.EqualFold(filepath.Ext(dest), targetInfo.Extension) {
				return MailMergeExportResult{}, invalid("destination must be a relative export filename with extension %s", targetInfo.Extension)
			}
			workspaceDest = dest
		} else {
			var err error
			workspaceDest, err = s.availableWorkspaceExport(suggestedName(document.Title)+"-merged", targetInfo.Extension)
			if err != nil {
				return MailMergeExportResult{}, err
			}
		}
	}

	// Render and write according to outputMode.
	switch outputMode {
	case mailmerge.OutputCombined:
		if onProgress != nil {
			onProgress(0, len(mergedInputs), "")
		}
		data, renderWarnings, err := export.RenderMergedCombined(ctx, document, mergedInputs, req.Format, "")
		if err != nil {
			return MailMergeExportResult{}, err
		}
		warnings = appendUniqueStrings(warnings, renderWarnings)
		if desktop {
			if err := writeSelectedExport(selectedPath, data); err != nil {
				return MailMergeExportResult{}, err
			}
			result.Path = selectedPath
			result.Filename = filepath.Base(selectedPath)
		} else {
			if err := s.writeWorkspaceExport(workspaceDest, data); err != nil {
				return MailMergeExportResult{}, err
			}
			result.Path = workspaceDest
			result.Filename = filepath.Base(workspaceDest)
		}
		if onProgress != nil {
			onProgress(len(mergedInputs), len(mergedInputs), result.Filename)
		}
		result.Files = []string{result.Filename}

	case mailmerge.OutputZIP:
		data, renderWarnings, err := export.RenderMergedZIP(ctx, document, mergedInputs, req.Format, "", onProgress)
		if err != nil {
			return MailMergeExportResult{}, err
		}
		warnings = appendUniqueStrings(warnings, renderWarnings)
		if desktop {
			if err := writeSelectedExport(selectedPath, data); err != nil {
				return MailMergeExportResult{}, err
			}
			result.Path = selectedPath
			result.Filename = filepath.Base(selectedPath)
		} else {
			if err := s.writeWorkspaceExport(workspaceDest, data); err != nil {
				return MailMergeExportResult{}, err
			}
			result.Path = workspaceDest
			result.Filename = filepath.Base(workspaceDest)
		}
		files := make([]string, len(mergedInputs))
		for i, rec := range mergedInputs {
			files[i] = rec.Filename
		}
		result.Files = files

	case mailmerge.OutputFolder:
		info, err := os.Lstat(selectedPath)
		if err != nil || !info.IsDir() {
			return MailMergeExportResult{}, invalid("selected output folder must be an existing directory")
		}
		root, err := os.OpenRoot(selectedPath)
		if err != nil {
			return MailMergeExportResult{}, err
		}
		defer root.Close()

		writtenFiles := make([]string, 0, len(mergedInputs))
		cleanupWritten := func() {
			for _, name := range writtenFiles {
				_ = root.Remove(name)
			}
		}
		for i, rec := range mergedInputs {
			if err := ctx.Err(); err != nil {
				cleanupWritten()
				return MailMergeExportResult{}, err
			}
			recDoc := document
			recDoc.MergeValues = rec.Values
			if rec.Title != "" {
				recDoc.Title = rec.Title
			}
			data, recWarnings, err := export.RenderWithWarnings(ctx, recDoc, req.Format, "")
			if err != nil {
				cleanupWritten()
				return MailMergeExportResult{}, err
			}
			warnings = appendUniqueStrings(warnings, recWarnings)
			targetName, err := availableRootFilename(root, rec.Filename)
			if err != nil {
				cleanupWritten()
				return MailMergeExportResult{}, err
			}
			if err := writeExportFile(root, targetName, data, false); err != nil {
				cleanupWritten()
				return MailMergeExportResult{}, err
			}
			writtenFiles = append(writtenFiles, targetName)
			if onProgress != nil {
				onProgress(i+1, len(mergedInputs), targetName)
			}
		}
		result.Path = selectedPath
		result.Filename = filepath.Base(selectedPath)
		result.Files = writtenFiles
	}

	result.Warnings = warnings
	return result, nil
}

func availableRootFilename(root *os.Root, desired string) (string, error) {
	if _, err := root.Lstat(desired); errors.Is(err, os.ErrNotExist) {
		return desired, nil
	} else if err != nil {
		return "", err
	}
	ext := filepath.Ext(desired)
	stem := strings.TrimSuffix(desired, ext)
	for n := 2; n < 10000; n++ {
		cand := stem + "-" + strconv.Itoa(n) + ext
		if _, err := root.Lstat(cand); errors.Is(err, os.ErrNotExist) {
			return cand, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", invalid("could not allocate an unused filename for %q", desired)
}

func (s *Exports) availableWorkspaceExport(baseStem, ext string) (string, error) {
	workspace, err := os.OpenRoot(s.workspaceDir)
	if err != nil {
		return "", err
	}
	defer workspace.Close()
	if err := workspace.Mkdir("exports", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	exportsRoot, err := openExportDirectory(workspace, "exports")
	if err != nil {
		return "", err
	}
	defer exportsRoot.Close()

	cand := baseStem + ext
	if _, err := exportsRoot.Lstat(cand); errors.Is(err, os.ErrNotExist) {
		return cand, nil
	}
	for n := 2; n < 10000; n++ {
		cand = baseStem + "-" + strconv.Itoa(n) + ext
		if _, err := exportsRoot.Lstat(cand); errors.Is(err, os.ErrNotExist) {
			return cand, nil
		}
	}
	return "", invalid("could not allocate an unused export filename in exports/")
}

func mergeFilenameValues(rowValues, fieldValues map[string]string) map[string]string {
	out := make(map[string]string, len(rowValues)+len(fieldValues))
	for k, v := range rowValues {
		out[k] = v
	}
	for k, v := range fieldValues {
		if v != "" || out[k] == "" {
			out[k] = v
		}
	}
	return out
}

func appendUniqueStrings(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, s := range base {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
