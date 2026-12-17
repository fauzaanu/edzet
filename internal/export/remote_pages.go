package export

import (
	"context"
	"regexp"
)

// Remove link destinations from generated anchors before the PDF backend can
// turn them into annotations. Never rewrite the trusted paginator script.
var remoteLink = regexp.MustCompile(`(<a [^<>]*?)href="[^"]*"`)

func RemotePages(ctx context.Context, d Document) ([]byte, error) {
	d.RenderedHTML = ""
	// Keep the original Markdown even for classic files. The legacy export
	// reconstruction prepends metadata and loses image syntax.
	if !d.Rich() {
		d.Layout = map[string]any{"dialect": 1}
	}
	markup, _, err := richHTML(d, "", richPDFMode)
	if err != nil {
		return nil, err
	}
	return renderPagedPDF(ctx, remoteLink.ReplaceAll(markup, []byte("$1")))
}
