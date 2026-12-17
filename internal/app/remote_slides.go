package app

import (
	"context"
	"time"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/presentations"
)

// RemoteSlides renders only the saved revision requested by the paired reader.
// The session rechecks the grant and revision on every PDF chunk.
func (w *Workspace) RemoteSlides(ctx context.Context, projectID, documentID string, version int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	w.vaultMu.Lock()
	if projectID == "" || w.activeProject != projectID {
		w.vaultMu.Unlock()
		return nil, invalid("project changed")
	}
	d, err := w.GetDocument(ctx, documentID)
	if err != nil || d.ProjectID != projectID || d.Kind != model.DocumentPresentation || d.Version != version || len(d.Body) > 2<<20 {
		w.vaultMu.Unlock()
		return nil, invalid("presentation unavailable")
	}
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer disk.Close()
	deck, err := presentations.Parse(d.Body)
	if err != nil {
		return nil, invalid("invalid presentation")
	}
	return export.RemoteSlides(ctx, deck, disk)
}
