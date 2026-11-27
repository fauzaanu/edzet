//go:build !darwin || !cgo

package convert

import (
	"context"
	"fmt"
)

func pdf(_ context.Context, _ []byte) (string, error) {
	return "", fmt.Errorf("PDF conversion requires macOS PDFKit")
}
