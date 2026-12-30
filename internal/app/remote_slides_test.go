package app

import (
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
)

func TestRemoteSlidesRejectsUnrelatedOrStaleRows(t *testing.T) {
	t.Parallel()
	w, project := mediaWorkspace(t)
	ctx := t.Context()
	deck, err := presentations.Parse("# First\n\n---\n\n# Second")
	if err != nil {
		t.Fatal(err)
	}
	d, err := w.CreatePresentation(ctx, project, nil, "Deck", deck)
	if err != nil {
		t.Fatal(err)
	}
	note, err := w.CreateDocument(ctx, model.Document{ProjectID: project, Kind: model.DocumentNote, Title: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		project, id string
		version     int
	}{
		{"other", d.ID, d.Version},
		{project, d.ID, d.Version + 1},
		{project, note.ID, note.Version},
	} {
		if data, err := w.RemoteSlides(ctx, tc.project, tc.id, tc.version); err == nil || len(data) != 0 {
			t.Fatal("unexpected preview")
		}
	}
}
