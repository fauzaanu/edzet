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
	t.Parallel()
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
	t.Parallel()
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

func TestPresentationServicePrintSlidesPrinterDelegation(t *testing.T) {
	t.Parallel()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	service := NewPresentationService(gate, nil, nil, nil)

	var printed string
	var calls int
	AttachPresentationPrinter(service, func(_ context.Context, html string) error {
		calls++
		printed = html
		return nil
	})

	// Unauthorized context must be rejected before printer is invoked.
	if _, err := service.PrintSlides(context.Background(), "<html><body>Deck</body></html>"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("PrintSlides unauthorized err = %v, want ErrUnauthorized", err)
	}
	if calls != 0 {
		t.Fatalf("printer invoked %d times on unauthorized call", calls)
	}

	coreCtx := gate.WithCore(t.Context())

	// Empty markup fails validation before printer is invoked.
	if _, err := service.PrintSlides(coreCtx, ""); !isValidation(err) {
		t.Fatalf("PrintSlides empty err = %v, want validation", err)
	}
	if calls != 0 {
		t.Fatalf("printer invoked %d times on invalid markup", calls)
	}

	// Valid markup delegates to attached printer.
	markup := "<!doctype html><html><body><section>Slide 1</section></body></html>"
	ok, err := service.PrintSlides(coreCtx, markup)
	if err != nil || !ok {
		t.Fatalf("PrintSlides = (%v, %v), want (true, nil)", ok, err)
	}
	if calls != 1 || printed != markup {
		t.Fatalf("printer received calls=%d html=%q", calls, printed)
	}

	// Printer errors are surfaced with ok=false.
	wantErr := errors.New("print dialog failed")
	AttachPresentationPrinter(service, func(context.Context, string) error {
		return wantErr
	})
	ok, err = service.PrintSlides(coreCtx, markup)
	if ok || !errors.Is(err, wantErr) {
		t.Fatalf("PrintSlides error = (%v, %v), want (false, %v)", ok, err, wantErr)
	}
}
