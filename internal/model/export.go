package model

type ExportFormat string

const (
	ExportHTML     ExportFormat = "html"
	ExportMarkdown ExportFormat = "markdown"
	ExportDOCX     ExportFormat = "docx"
	ExportPDF      ExportFormat = "pdf"
	ExportHTMLPDF  ExportFormat = "html_pdf"
	// ExportPPTX is native PowerPoint, available for presentations only.
	ExportPPTX ExportFormat = "pptx"
)

type ExportRequest struct {
	DocumentID  string       `json:"documentId"`
	Format      ExportFormat `json:"format"`
	Destination string       `json:"destination"`
}

type ExportResult struct {
	Format    ExportFormat `json:"format"`
	Filename  string       `json:"filename"`
	MediaType string       `json:"mediaType"`
	Path      string       `json:"path,omitempty"`
	Content   string       `json:"content,omitempty"`
	Encoding  string       `json:"encoding,omitempty"`
	Cancelled bool         `json:"cancelled"`
	// Warnings lists what the export could not reproduce exactly, such as a
	// list format Word lacks, an image that could not be embedded or a block
	// scaled to fit a page. Each entry is "code: message".
	Warnings []string `json:"warnings,omitempty"`
}
