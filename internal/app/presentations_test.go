package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/presentations"
	"edzet/internal/store"
)

func TestPresentationVaultRoundTrip(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

func TestDeckDesignsRegistryAndV2UpgradeSnapshot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(t.TempDir(), nil)

	// ListDeckDesigns returns core themes and built-in layouts.
	reg := w.ListDeckDesigns(ctx, pm, "")
	if len(reg.Themes) == 0 || len(reg.Layouts) < 14 {
		t.Fatalf("expected core themes and 14+ layouts, got %d themes, %d layouts", len(reg.Themes), len(reg.Layouts))
	}

	// Save and delete user deck design pack.
	rawTheme := json.RawMessage(`{"name":"Coral Reef","background":"#fff7ed","text":"#1c1917","accent":"#ea580c"}`)
	savedID, err := w.SaveUserDeckDesign(ctx, pm, "themes", "coral-reef", rawTheme)
	if err != nil || savedID != "user:coral-reef" {
		t.Fatalf("SaveUserDeckDesign: id=%q err=%v", savedID, err)
	}
	filtered := w.ListDeckDesigns(ctx, pm, "coral-reef")
	if len(filtered.Themes) != 1 || filtered.Themes[0].ID != "user:coral-reef" {
		t.Fatalf("expected user:coral-reef in search results, got %+v", filtered.Themes)
	}

	// Deterministic non-default theme pick.
	picked1 := w.PickDefaultTheme(ctx, pm, "Quarterly Review")
	picked2 := w.PickDefaultTheme(ctx, pm, "Quarterly Review")
	if picked1.Name != picked2.Name || strings.EqualFold(picked1.Name, "Edzet") {
		t.Fatalf("PickDefaultTheme not deterministic or picked default: %+v / %+v", picked1, picked2)
	}

	// V1 deck upgrade creates a revision snapshot first.
	v1Deck := presentations.Deck{
		Settings: presentations.DefaultSettings(""),
		Slides:   []presentations.Slide{{ID: "s1", Layout: presentations.LayoutTitle}},
	}
	v1Deck.Settings.Design = 0
	doc, err := w.CreatePresentation(ctx, opened.Workspace.ID, nil, "Legacy Deck", v1Deck)
	if err != nil {
		t.Fatal(err)
	}
	updated, upgradedDeck, revID, err := w.EditPresentationWithUpgrade(ctx, doc.ID, doc.Version, true, func(d *presentations.Deck) error {
		d.Settings.Theme = picked1
		return nil
	})
	if err != nil {
		t.Fatalf("EditPresentationWithUpgrade: %v", err)
	}
	if revID == "" || upgradedDeck.Settings.Design != 2 {
		t.Fatalf("expected snapshot revision and design=2, got revID=%q design=%d", revID, upgradedDeck.Settings.Design)
	}

	// SetPresentationSections & CheckPresentation.
	secDoc, _, summary, err := w.SetPresentationSections(ctx, pm, updated.ID, updated.Version,
		[]presentations.Section{{ID: "sec-1", Title: "Intro", Variant: "dark"}},
		map[string]string{upgradedDeck.Slides[0].ID: "sec-1"},
	)
	if err != nil {
		t.Fatalf("SetPresentationSections: %v", err)
	}
	if summary.SlideIndex != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	report, err := w.CheckPresentation(ctx, pm, secDoc.ID)
	if err != nil || report.SlideCount != 1 {
		t.Fatalf("CheckPresentation: %+v err=%v", report, err)
	}

	// ValidateSlideSlots rejects unknown slots.
	if err := w.ValidateSlideSlots(ctx, pm, upgradedDeck, presentations.LayoutCover, map[string]any{"title": "Hi", "bogus": "nope"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for unknown slot, got %v", err)
	}

	// Delete user pack.
	if err := w.DeleteUserDeckDesign(ctx, pm, "themes", "coral-reef"); err != nil {
		t.Fatalf("DeleteUserDeckDesign: %v", err)
	}
}
