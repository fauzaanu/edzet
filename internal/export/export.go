package export

import (
	"context"

	"edzet/internal/model"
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
	case model.ExportPPTX:
		return FormatInfo{Extension: ".pptx", MediaType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", Binary: true}, nil
	default:
		return FormatInfo{}, &model.Error{Code: model.ErrValidation, Message: "unsupported export format"}
	}
}

func Render(ctx context.Context, d Document, format model.ExportFormat) ([]byte, error) {
	return RenderWithHead(ctx, d, format, "")
}

// RenderWithHead renders like Render. headHTML is added, sanitized, to the
// head of HTML and PDF output; the other formats have no head and ignore it.
func RenderWithHead(ctx context.Context, d Document, format model.ExportFormat, headHTML string) ([]byte, error) {
	data, _, err := RenderWithWarnings(ctx, d, format, headHTML)
	return data, err
}

// RenderWithWarnings renders like RenderWithHead and also returns the
// fidelity warnings of the rich engines ("code: message"), such as a list
// format Word cannot number or an image that was too large to embed.
func RenderWithWarnings(ctx context.Context, d Document, format model.ExportFormat, headHTML string) ([]byte, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	switch format {
	case model.ExportHTML:
		if d.Rich() {
			data, warnings, err := richHTML(d, headHTML, modeFlow)
			return data, WarningStrings(warnings), err
		}
		data, err := HTMLWithHead(d, headHTML)
		return data, nil, err
	case model.ExportMarkdown:
		if d.Dialect == 2 {
			data, warnings := richMarkdown(d)
			return data, WarningStrings(warnings), nil
		}
		return Markdown(d), nil, nil
	case model.ExportDOCX:
		data, warnings, err := DOCXWithWarnings(d)
		return data, WarningStrings(warnings), err
	case model.ExportPDF, model.ExportHTMLPDF:
		if format == model.ExportPDF {
			d.HTMLCSS = nil
		}
		if d.Rich() {
			return renderRichPDF(ctx, d, headHTML)
		}
		markup, err := HTMLWithHead(d, headHTML)
		if err != nil {
			return nil, nil, err
		}
		data, err := renderPDF(ctx, markup)
		return data, nil, err
	case model.ExportPPTX:
		data, err := PPTX(d)
		return data, nil, err
	default:
		_, err := Format(format)
		return nil, nil, err
	}
}
