//go:build !darwin || !cgo

package export

import (
	"context"

	"fusedocs/internal/model"
)

func renderPDF(context.Context, []byte) ([]byte, error) {
	return nil, &model.Error{Code: model.ErrUnavailable, Message: "PDF rendering requires macOS"}
}

func PrintHTML([]byte) (bool, error) {
	return false, &model.Error{Code: model.ErrUnavailable, Message: "native printing requires macOS"}
}
