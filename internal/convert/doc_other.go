//go:build !darwin

package convert

import (
	"context"
	"fmt"
)

func legacyDocument(_ context.Context, extension string, _ []byte) (string, error) {
	return "", fmt.Errorf("%s document conversion requires macOS textutil", extension)
}
