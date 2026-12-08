package app

import (
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/presentations"
)

// A chat scoped to an open presentation or spreadsheet is told to edit that
// item in place instead of creating a duplicate.
func TestChatPromptEditsOpenPresentationAndSpreadsheetInPlace(t *testing.T) {
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	a := &AI{workspace: w}

	deck := presentations.Deck{Settings: presentations.DefaultSettings("")}
	deck.Normalize()
	deck.Slides = append(deck.Slides, deck.NewSlide(presentations.LayoutTitle))
	blank, err := w.CreatePresentation(ctx, opened.Workspace.ID, nil, "Island deck", deck)
	if err != nil {
		t.Fatal(err)
	}
	prompt := chatPrompt(t, a, ai.Scope{ProjectID: opened.Workspace.ID, DocumentID: blank.ID})
	for _, want := range []string{
		"Open presentation: id=" + blank.ID, `title="Island deck"`, "blank, 1 untitled slide",
		"edzet_set_slide", "edzet_add_slide", "edzet_delete_slide", "edzet_reorder_slides", "edzet_set_slide_notes",
		"edzet_update_presentation_theme", "edzet_get_presentation",
		"call edzet_create_presentation only when the user asks for a separate new deck",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("presentation prompt lacks %q:\n%s", want, prompt)
		}
	}

	_, _, err = w.EditPresentation(ctx, blank.ID, blank.Version, func(d *presentations.Deck) error {
		d.Slides[0].SetPlaceholder("title", "Atolls")
		_, err := d.Insert(d.NewSlide(presentations.LayoutTitleContent), -1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	prompt = chatPrompt(t, a, ai.Scope{ProjectID: opened.Workspace.ID, DocumentID: blank.ID})
	if !strings.Contains(prompt, "(2 slides)") || strings.Contains(prompt, "blank") {
		t.Errorf("filled deck summary wrong:\n%s", prompt)
	}

	sheet, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Budget", SheetName: "ހަރަދު", RTL: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.AddSheet(ctx, SheetChange{ID: sheet.ID, Version: sheet.Version, Name: "Totals"}); err != nil {
		t.Fatal(err)
	}
	prompt = chatPrompt(t, a, ai.Scope{ProjectID: opened.Workspace.ID, DocumentID: sheet.ID})
	for _, want := range []string{
		"Open spreadsheet: id=" + sheet.ID, `title="Budget"`, `sheets=["ހަރަދު", "Totals"]`,
		"edzet_read_range", "edzet_write_range", "edzet_add_sheet", "edzet_rename_sheet",
		"call edzet_create_spreadsheet only when the user asks for a separate new workbook",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("spreadsheet prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Open presentation") {
		t.Errorf("spreadsheet prompt names a presentation:\n%s", prompt)
	}
}

func chatPrompt(t *testing.T, a *AI, scope ai.Scope) string {
	t.Helper()
	context, err := a.writingContext(t.Context(), scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ai.ChatPrompt(context, scope, "Build a presentation about atolls")
}
