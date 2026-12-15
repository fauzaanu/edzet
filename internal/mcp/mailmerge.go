package mcp

import (
	"context"
	"strings"

	"edzet/internal/app"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type configureMergeResult struct {
	ID      string           `json:"id"`
	Version int              `json:"version"`
	Title   string           `json:"title"`
	Config  mailmerge.Config `json:"config"`
}

type mailMergeExportInput struct {
	DocumentID      string               `json:"documentId" jsonschema:"ID of the template document to merge"`
	Format          model.ExportFormat   `json:"format" jsonschema:"Output format: pdf, html_pdf, docx, html, or markdown (md)"`
	OutputMode      string               `json:"outputMode,omitempty" jsonschema:"Packaging mode: combined or zip (defaults to saved meta.merge outputMode or combined)"`
	Source          *app.MailMergeSource `json:"source,omitempty" jsonschema:"Optional data source override; falls back to saved meta.merge spreadsheet when omitted"`
	Mapping         map[string]string    `json:"mapping,omitempty" jsonschema:"Optional explicit field-to-column mapping overrides"`
	FilenamePattern string               `json:"filenamePattern,omitempty" jsonschema:"Filename pattern with {{field}} placeholders for zip mode"`
	OnMissing       string               `json:"onMissing,omitempty" jsonschema:"Missing value policy: warn, empty, skip_row, or error (default warn)"`
	Destination     string               `json:"destination,omitempty" jsonschema:"Optional relative filename inside workspace exports/ directory, such as salary-batch.zip"`
}

// registerMailMergeTools exposes Sheet-to-Document Mail Merge authoring,
// inspection, configuration, and batch export over MCP.
func registerMailMergeTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "documents", "convert_to_merge_fields",
		"Convert literal phrases in a document (body, headers, footers, and watermark) into dynamic {{field}} mail-merge template elements in one atomic, version-checked, snapshot-backed operation. Can optionally create a linked vault spreadsheet pre-populated with column headers (Row 1) and the original literal values (Row 2).",
		func(ctx context.Context, _ *sdk.CallToolRequest, in app.ConvertToMergeFieldsRequest) (app.ConvertToMergeFieldsResult, error) {
			return w.ConvertToMergeFields(ctx, in)
		})

	tool(cat, "exports", "inspect_merge_fields",
		"Inspect a template document's dynamic {{field}} mail-merge fields and elements, saved meta.merge configuration, and optional data source (vault spreadsheet or base64 .xlsx/.csv/.tsv). Returns discovered merge fields, column headers, auto-mapped statuses, record count, and sample records.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in app.InspectMailMergeRequest) (app.MailMergeInspection, error) {
			return w.InspectMailMerge(ctx, in)
		})

	tool(cat, "exports", "configure_merge",
		"Save or update default mail-merge template settings in frontmatter (meta.merge: spreadsheetId, sheet, headerRow, field mapping, filenamePattern, outputMode, onMissing, rowStart, rowEnd, filterColumn, filterValue, groupBy) at the expected document version.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in app.ConfigureMailMergeRequest) (configureMergeResult, error) {
			doc, err := w.ConfigureMailMerge(ctx, in)
			if err != nil {
				return configureMergeResult{}, err
			}
			return configureMergeResult{
				ID:      doc.ID,
				Version: doc.Version,
				Title:   doc.Title,
				Config:  mailmerge.NormalizeConfig(in.Config),
			}, nil
		})

	tool(cat, "exports", "export_mail_merge",
		"Run a sheet-to-document mail merge from a vault spreadsheet (or base64 .xlsx/.csv/.tsv) against a template document with merge fields, exporting as pdf, html_pdf, docx, html, or markdown (md) in combined or zip mode to a safe relative path under the workspace exports/ folder.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in mailMergeExportInput) (app.MailMergeExportResult, error) {
			var src app.MailMergeSource
			if in.Source != nil {
				src = *in.Source
			}
			format := in.Format
			if strings.EqualFold(strings.TrimSpace(string(format)), "md") {
				format = model.ExportMarkdown
			}
			return e.ExportMailMerge(ctx, app.MailMergeExportRequest{
				DocumentID:      in.DocumentID,
				Format:          format,
				OutputMode:      in.OutputMode,
				Source:          src,
				Mapping:         in.Mapping,
				FilenamePattern: in.FilenamePattern,
				OnMissing:       in.OnMissing,
				Destination:     in.Destination,
			})
		})
}
