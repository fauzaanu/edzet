package remote

import (
	"context"
	"encoding/json"

	"edzet/internal/model"
	"edzet/internal/remote/transport"
)

func (s *Session) htmlPreview(ctx context.Context, ap activeProject, d model.Document) []byte {
	if !supported(d.Kind) || d.ProjectID != ap.project.ID || ctx.Err() != nil {
		return failure("denied")
	}
	switch d.Kind {
	case model.DocumentBrowser, model.DocumentPresentation, model.DocumentSpreadsheet, model.DocumentCanvas, model.DocumentDesign:
		return failure("denied")
	}
	caps := s.capsFor(ctx)
	maxBody := 512 << 10
	maxMarkup := 1 << 20
	maxImages := 512 << 10
	if caps.gzip {
		// HTML compresses 4-6x under gzip; raise pre-compression budget safely
		// while still enforcing the 1 MiB post-compression wire limit below.
		maxBody = 2 << 20
		maxMarkup = 3 << 20
		maxImages = 1 << 20
	}
	if len(d.Body) > maxBody {
		return failure("too_large")
	}
	cache := s.getCache()
	key := htmlCacheKey{projectID: ap.project.ID, docID: d.ID, version: d.Version, allowGzip: caps.gzip}
	var markup string
	if cached, ok := cache.Get(key); ok {
		markup = cached.(string)
	} else {
		var err error
		if caps.gzip {
			markup, err = s.workspace.RenderRemoteHTMLWithBudget(ctx, ap.path, d, maxMarkup, maxImages)
		} else {
			markup, err = s.workspace.RenderRemoteHTML(ctx, ap.path, d)
		}
		if err != nil {
			return failure("unavailable")
		}
		if markup == "" {
			return failure("too_large")
		}
		cache.Put(key, markup, len(markup))
	}
	raw, err := json.Marshal(map[string]any{"ok": true, "version": d.Version, "html": markup})
	if err != nil {
		return failure("too_large")
	}
	if caps.gzip {
		packed := transport.PackJSON(raw, true)
		if len(packed) > transport.MaxFramePayload {
			return failure("too_large")
		}
		return packed
	}
	if len(raw) > transport.MaxFramePayload {
		return failure("too_large")
	}
	return raw
}
