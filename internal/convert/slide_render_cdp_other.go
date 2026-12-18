//go:build !unix

package convert

import (
	"context"
	"errors"
)

func renderHTMLBatchCDP(_ context.Context, _ []string, _, _ int) ([][]byte, error) {
	return nil, errors.New("cdp debugging pipe unavailable on this platform")
}
