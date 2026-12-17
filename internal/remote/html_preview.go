package remote

import (
	"context"

	"edzet/internal/model"
)

func (s *Session) htmlPreview(ctx context.Context, d model.Document) []byte {
	if !supported(d.Kind) || d.ProjectID != s.projectID || ctx.Err() != nil {
		return failure("denied")
	}
	switch d.Kind {
	case model.DocumentBrowser, model.DocumentPresentation, model.DocumentSpreadsheet:
		return failure("denied")
	}
	if len(d.Body) > 512<<10 {
		return failure("too_large")
	}
	markup, err := s.workspace.RenderRemoteHTML(ctx, s.path, d)
	if err != nil {
		return failure("unavailable")
	}
	if markup == "" {
		return failure("too_large")
	}
	return encode(map[string]any{"ok": true, "version": d.Version, "html": markup})
}
