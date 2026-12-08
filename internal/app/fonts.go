package app

import (
	"context"

	"edzet/internal/fonts"
	"edzet/internal/model"
)

func (w *Workspace) ListSystemFonts(ctx context.Context, refresh bool) ([]model.SystemFont, error) {
	return fonts.List(ctx, refresh)
}
