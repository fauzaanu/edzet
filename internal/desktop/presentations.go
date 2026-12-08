package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
)

// PresentationService prints and saves the print layouts of slide decks
// (slides, handouts and notes pages) that the webview renders as
// self-contained HTML. Deck editing itself goes through WritingService and
// native PPTX through ExportService.
type PresentationService struct {
	core
	exports *app.Exports
	choose  app.SaveDialog
	saved   *ExportService
}

func NewPresentationService(gate *CoreGate, exports *app.Exports, choose app.SaveDialog, saved *ExportService) *PresentationService {
	return &PresentationService{core: core{gate}, exports: exports, choose: choose, saved: saved}
}

func checkMarkup(markup string) error {
	if len(markup) == 0 || len(markup) > export.MaxMarkup {
		return &model.Error{Code: model.ErrValidation, Message: "print layout must be 1 byte to 48 MiB of HTML"}
	}
	return nil
}

// PrintSlides opens the native print dialog for a deck's print layout.
func (s *PresentationService) PrintSlides(ctx context.Context, markup string) (bool, error) {
	if err := s.check(ctx); err != nil {
		return false, err
	}
	if err := checkMarkup(markup); err != nil {
		return false, err
	}
	return export.PrintHTML([]byte(markup))
}

// SaveSlidesPDF renders a deck's print layout to PDF at a path the user picks.
func (s *PresentationService) SaveSlidesPDF(ctx context.Context, title, markup string) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	if err := checkMarkup(markup); err != nil {
		return model.ExportResult{}, err
	}
	data, err := export.PDFFromMarkup(ctx, []byte(markup))
	if err != nil {
		return model.ExportResult{}, err
	}
	result, err := s.exports.SaveCustom(title+".pdf", data, s.choose)
	if err == nil && s.saved != nil {
		return s.saved.remember(result, nil)
	}
	return result, err
}
