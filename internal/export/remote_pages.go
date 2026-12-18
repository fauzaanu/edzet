package export

import (
	"context"
	"regexp"
)

// PageDim reports a rendered PDF page's dimensions in PDF points.
type PageDim struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ProgressivePage carries one single-page PDF emitted during progressive export.
type ProgressivePage struct {
	Index  int
	Width  float64
	Height float64
	PDF    []byte
}

// Remove link destinations from generated anchors before the PDF backend can
// turn them into annotations. Never rewrite the trusted paginator script.
var remoteLink = regexp.MustCompile(`(<a [^<>]*?)href="[^"]*"`)

func remotePagesMarkup(d Document) ([]byte, error) {
	d.RenderedHTML = ""
	// Keep the original Markdown even for classic files. The legacy export
	// reconstruction prepends metadata and loses image syntax.
	if !d.Rich() {
		d.Layout = map[string]any{"dialect": 1}
	}
	markup, _, err := richHTMLFromModel(d, d.model(), "", richPDFMode, richHTMLOpts{remote: true})
	if err != nil {
		return nil, err
	}
	return remoteLink.ReplaceAll(markup, []byte("$1")), nil
}

func RemotePages(ctx context.Context, d Document) ([]byte, error) {
	markup, err := remotePagesMarkup(d)
	if err != nil {
		return nil, err
	}
	return renderPagedPDF(ctx, markup)
}

// RemotePagesProgressive renders a remote document page-by-page, invoking
// onMeta as soon as pagination finishes and onPage as each single-page PDF is
// ready. Cancelling ctx aborts remaining pages.
func RemotePagesProgressive(ctx context.Context, d Document, onMeta func(int, []PageDim), onPage func(ProgressivePage)) error {
	markup, err := remotePagesMarkup(d)
	if err != nil {
		return err
	}
	return renderProgressivePDF(ctx, markup, onMeta, onPage)
}
