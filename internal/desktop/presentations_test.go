package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
)

func TestPresentationMarkupBounds(t *testing.T) {
	service := NewPresentationService(NewTestCoreGate(), nil, nil, nil)
	for name, markup := range map[string]string{
		"empty":     "",
		"too large": strings.Repeat("a", export.MaxMarkup+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.PrintSlides(t.Context(), markup); !isValidation(err) {
				t.Fatalf("PrintSlides(%s) error = %v, want validation", name, err)
			}
			if _, err := service.SaveSlidesPDF(context.Background(), "Deck", markup); !isValidation(err) {
				t.Fatalf("SaveSlidesPDF(%s) error = %v, want validation", name, err)
			}
		})
	}
	if err := checkMarkup("<!doctype html><p>ok</p>"); err != nil {
		t.Fatalf("checkMarkup(valid) = %v", err)
	}
}

func isValidation(err error) bool {
	var failure *model.Error
	return errors.As(err, &failure) && failure.Code == model.ErrValidation
}

func TestPresentationServiceDesignBindings(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(t.TempDir(), nil)

	service := NewPresentationService(NewTestCoreGate(), nil, nil, nil)
	AttachPresentationDeps(service, w, pm)

	reg, err := service.ListDeckDesigns(ctx, "")
	if err != nil || len(reg.Themes) == 0 || len(reg.Layouts) < 14 {
		t.Fatalf("ListDeckDesigns: err=%v themes=%d layouts=%d", err, len(reg.Themes), len(reg.Layouts))
	}

	id, err := service.SaveUserDeckDesign(ctx, "themes", "ocean-mist", `{"name":"Ocean Mist","background":"#f0f9ff","text":"#0c4a6e","accent":"#0284c7"}`)
	if err != nil || id != "user:ocean-mist" {
		t.Fatalf("SaveUserDeckDesign: id=%q err=%v", id, err)
	}

	doc, err := service.CreateFromStarter(ctx, opened.Workspace.ID, "Ocean Briefing", "", "user:ocean-mist")
	if err != nil || doc.Kind != model.DocumentPresentation {
		t.Fatalf("CreateFromStarter: %+v err=%v", doc, err)
	}

	report, err := service.CheckPresentation(ctx, doc.ID)
	if err != nil || report.SlideCount != 1 {
		t.Fatalf("CheckPresentation: %+v err=%v", report, err)
	}

	if err := service.DeleteUserDeckDesign(ctx, "themes", "ocean-mist"); err != nil {
		t.Fatalf("DeleteUserDeckDesign: %v", err)
	}
}
