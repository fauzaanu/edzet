package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/store"
)

func TestPresentationVaultRoundTrip(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	writeVaultFile(t, root, "Talks/Deck.edzet", "---\nedzet: 1\nkind: presentation\ntitle: Deck\ncustom_owner: keep-me\n"+
		"deck:\n  size: \"4:3\"\n  theme:\n    background: \"#000000\"\n    text: \"#ffffff\"\n    accent: \"#ff0000\"\n---\n"+
		"# Hello\n\n- one\n\n---\n\n# ދިވެހި\n\n<!-- notes\nSpeak slowly\n-->\n")
	settle(t, root)
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	documents, err := w.ListProjectDocuments(ctx, opened.Workspace.ID)
	if err != nil || len(documents) != 1 || documents[0].Kind != model.DocumentPresentation {
		t.Fatalf("presentation was not indexed as one: %v %#v", err, documents)
	}
	doc, deck, err := w.GetPresentation(ctx, documents[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if deck.Settings.Size != presentations.Size4x3 || deck.Settings.Theme.Background != "#000000" || len(deck.Slides) != 2 ||
		deck.Slides[1].Notes != "Speak slowly" || presentations.SlideTitle(deck.Slides[1]) != "ދިވެހި" {
		t.Fatalf("deck read from the vault: %#v", deck)
	}
	if !strings.HasPrefix(doc.Body, "<!-- edzet:deck ") {
		t.Fatalf("stored body lacks deck settings: %q", doc.Body[:40])
	}

	// A stale version never overwrites newer edits.
	_, _, err = w.EditPresentation(ctx, doc.ID, doc.Version-1, func(d *presentations.Deck) error { return nil })
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	updated, deck, err := w.EditPresentation(ctx, doc.ID, doc.Version, func(d *presentations.Deck) error {
		slide := d.NewSlide(presentations.LayoutSection)
		slide.SetPlaceholder("title", "Part two")
		_, err := d.Insert(slide, 1)
		return err
	})
	if err != nil || updated.Version != doc.Version+1 || len(deck.Slides) != 3 {
		t.Fatalf("edit: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "Talks", "Deck.edzet"))
	if err != nil {
		t.Fatal(err)
	}
	file := string(data)
	for _, want := range []string{"custom_owner: keep-me", "kind: presentation", "deck:\n", "size: \"4:3\"", "background: '#000000'", "<!-- slide ", "Part two", "<!-- notes\nSpeak slowly\n-->"} {
		if !strings.Contains(file, want) {
			t.Fatalf("vault file misses %q:\n%s", want, file)
		}
	}
	if strings.Contains(file, "edzet:deck") {
		t.Fatalf("deck settings stayed in the vault body:\n%s", file)
	}

	// Reading the written file back gives the same stored body.
	settle(t, root)
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := w.GetDocument(ctx, doc.ID)
	if err != nil || again.Body != updated.Body || again.Version != updated.Version {
		t.Fatalf("vault round trip changed the deck: %v\n%s\n----\n%s", err, again.Body, updated.Body)
	}

	created, err := w.CreatePresentation(ctx, opened.Workspace.ID, nil, "New deck", presentations.Deck{Settings: presentations.DefaultSettings("")})
	if err != nil || created.Kind != model.DocumentPresentation {
		t.Fatalf("create: %v", err)
	}
	if _, _, err := w.GetPresentation(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	note, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Kind: model.DocumentNote, Title: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.GetPresentation(ctx, note.ID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a note opened as a presentation: %v", err)
	}
}

func TestEditPresentationPublishesChange(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var events []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(event WorkspaceChangedEvent) { events = append(events, event) }))
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.CreatePresentation(ctx, opened.Workspace.ID, nil, "Deck", presentations.Deck{Settings: presentations.DefaultSettings("")})
	if err != nil {
		t.Fatal(err)
	}
	events = nil
	updated, _, err := w.EditPresentation(ctx, doc.ID, doc.Version, func(d *presentations.Deck) error {
		slide := d.NewSlide(presentations.LayoutSection)
		slide.SetPlaceholder("title", "Realtime")
		_, err := d.Insert(slide, 0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("published %d events: %#v", len(events), events)
	}
	event := events[0]
	if event.Operation != "update_document" || !slices.Contains(event.DocumentIDs, doc.ID) ||
		updated.Version != doc.Version+1 || event.Versions[doc.ID] != updated.Version {
		t.Fatalf("event for version %d: %#v", updated.Version, event)
	}
}
