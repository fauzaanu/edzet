package export

import "context"

// MaxMarkup bounds self-contained HTML handed over for printing or PDF.
const MaxMarkup = 48 << 20

// PDFFromMarkup renders a self-contained HTML document, such as a
// presentation's print layout, to PDF with the same engine as PDF exports.
func PDFFromMarkup(ctx context.Context, markup []byte) ([]byte, error) {
	return renderPDF(ctx, markup)
}
