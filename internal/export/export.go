package export

import (
	"context"

	"fusedocs/internal/model"
)

type FormatInfo struct {
	Extension string
	MediaType string
	Binary    bool
}

func Format(format model.ExportFormat) (FormatInfo, error) {
	switch format {
	case model.ExportHTML:
		return FormatInfo{Extension: ".html", MediaType: "text/html; charset=utf-8"}, nil
	case model.ExportMarkdown:
		return FormatInfo{Extension: ".md", MediaType: "text/markdown; charset=utf-8"}, nil
	case model.ExportDOCX:
		return FormatInfo{Extension: ".docx", MediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Binary: true}, nil
	case model.ExportPDF, model.ExportHTMLPDF:
		return FormatInfo{Extension: ".pdf", MediaType: "application/pdf", Binary: true}, nil
	default:
		return FormatInfo{}, &model.Error{Code: model.ErrValidation, Message: "unsupported export format"}
	}
}

func Render(ctx context.Context, d Document, format model.ExportFormat) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch format {
	case model.ExportHTML:
		return HTML(d)
	case model.ExportMarkdown:
		return Markdown(d), nil
	case model.ExportDOCX:
		return DOCX(d)
	case model.ExportPDF, model.ExportHTMLPDF:
		if format == model.ExportPDF {
			d.HTMLCSS = nil
		}
		markup, err := HTML(d)
		if err != nil {
			return nil, err
		}
		return renderPDF(ctx, markup)
	default:
		_, err := Format(format)
		return nil, err
	}
}
