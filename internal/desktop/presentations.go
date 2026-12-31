package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"

	"edzet/internal/app"
	"edzet/internal/convert"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/presentations"
)

// PresentationService prints and saves the print layouts of slide decks
// (slides, handouts and notes pages) that the webview renders as
// self-contained HTML, and exposes deck design registry, checks, starter
// creation, and headless slide rendering.
type PresentationService struct {
	core
	exports   *app.Exports
	choose    app.SaveDialog
	saved     *ExportService
	workspace *app.Workspace
	plugins   *plugins.Manager
	printHTML func(context.Context, string) error
}

func NewPresentationService(gate *CoreGate, exports *app.Exports, choose app.SaveDialog, saved *ExportService) *PresentationService {
	return &PresentationService{core: core{gate}, exports: exports, choose: choose, saved: saved}
}

// AttachPresentationDeps wires workspace and plugin manager dependencies for
// deck design registry, checks, starter creation, and headless slide rendering.
func AttachPresentationDeps(s *PresentationService, workspace *app.Workspace, pm *plugins.Manager) {
	if s == nil {
		return
	}
	s.workspace = workspace
	s.plugins = pm
}

// AttachPresentationPrinter wires an optional HTML print handler (such as
// Electron's ShellBridge print.html RPC) used by PrintSlides instead of
// export.PrintHTML.
func AttachPresentationPrinter(s *PresentationService, fn func(context.Context, string) error) {
	if s == nil {
		return
	}
	s.printHTML = fn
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
	if s.printHTML != nil {
		if err := s.printHTML(ctx, markup); err != nil {
			return false, err
		}
		return true, nil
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
	result, err := s.exports.SaveCustom(ctx, title+".pdf", data, s.choose)
	if err == nil && s.saved != nil {
		return s.saved.remember(result, nil)
	}
	return result, err
}

// ListDeckDesigns returns the merged deck design catalog (themes, layouts, starters).
func (s *PresentationService) ListDeckDesigns(ctx context.Context, search string) (app.DeckDesignRegistry, error) {
	if err := s.check(ctx); err != nil {
		return app.DeckDesignRegistry{}, err
	}
	return s.workspace.ListDeckDesigns(ctx, s.plugins, search), nil
}

// SaveUserDeckDesign validates and persists a writer deck design pack.
func (s *PresentationService) SaveUserDeckDesign(ctx context.Context, kind, stem string, raw string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.SaveUserDeckDesign(ctx, s.plugins, kind, stem, json.RawMessage(raw))
}

// DeleteUserDeckDesign removes a writer deck design pack.
func (s *PresentationService) DeleteUserDeckDesign(ctx context.Context, kind, stem string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.workspace.DeleteUserDeckDesign(ctx, s.plugins, kind, stem)
}

// CheckPresentation runs deterministic design checks on a saved presentation.
func (s *PresentationService) CheckPresentation(ctx context.Context, id string) (presentations.CheckReport, error) {
	if err := s.check(ctx); err != nil {
		return presentations.CheckReport{}, err
	}
	if s.workspace == nil {
		return presentations.CheckReport{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	return s.workspace.CheckPresentation(ctx, s.plugins, id)
}

// RenderSlide renders one slide of a presentation to a base64-encoded PNG.
func (s *PresentationService) RenderSlide(ctx context.Context, id string, slideIndex int) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	if s.workspace == nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	_, deck, err := s.workspace.GetPresentation(ctx, id)
	if err != nil {
		return "", err
	}
	assetsDir := ""
	if vaultRoot := s.workspace.OpenVaultPath(); vaultRoot != "" {
		assetsDir = filepath.Join(vaultRoot, "assets")
	}
	pngBytes, err := convert.RenderSlidePNG(ctx, deck, slideIndex, assetsDir, 0, 0)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(pngBytes), nil
}

// CreateFromStarter creates a new v2 presentation from an optional starter pack
// and/or theme ID. If themeID is empty, a deterministic non-default theme is picked.
func (s *PresentationService) CreateFromStarter(ctx context.Context, projectID, title, starterID, themeID string) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	if s.workspace == nil {
		return model.Document{}, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Untitled Presentation"
	}

	reg := s.workspace.ListDeckDesigns(ctx, s.plugins, "")
	var starter *app.DeckStarterEntry
	if strings.TrimSpace(starterID) != "" {
		for i := range reg.Starters {
			if reg.Starters[i].ID == starterID {
				starter = &reg.Starters[i]
				break
			}
		}
		if starter == nil {
			return model.Document{}, &model.Error{Code: model.ErrNotFound, Message: "starter deck not found: " + starterID}
		}
	}

	size := presentations.Size16x9
	if starter != nil && starter.Size != "" {
		size = starter.Size
	}
	deck := presentations.Deck{Settings: presentations.DefaultSettings(size)}
	deck.Settings.Design = 2

	chosenThemeID := strings.TrimSpace(themeID)
	if chosenThemeID == "" && starter != nil {
		chosenThemeID = strings.TrimSpace(starter.Theme)
	}
	if chosenThemeID != "" {
		if t, ok := s.workspace.ResolveThemeByID(ctx, s.plugins, chosenThemeID); ok {
			deck.Settings.Theme = t
		} else {
			return model.Document{}, &model.Error{Code: model.ErrNotFound, Message: "theme not found: " + chosenThemeID}
		}
	} else {
		deck.Settings.Theme = s.workspace.PickDefaultTheme(ctx, s.plugins, title)
	}
	presentations.SyncThemeV1(&deck.Settings.Theme)

	if starter != nil && len(starter.Slides) > 0 {
		for _, ss := range starter.Slides {
			slide := deck.NewSlide(ss.Layout)
			slide.Variant = ss.Variant
			slide.Notes = ss.Notes
			slots := map[string]any{}
			if ss.Title != "" {
				slots["title"] = ss.Title
			}
			if ss.Subtitle != "" {
				slots["subtitle"] = ss.Subtitle
			}
			if ss.Body != "" {
				slots["body"] = ss.Body
			}
			if ss.Stat != "" {
				slots["value"] = ss.Stat
			}
			if len(ss.Items) > 0 {
				items := make([]any, 0, len(ss.Items))
				for _, it := range ss.Items {
					items = append(items, map[string]any{"icon": it.Icon, "title": it.Title, "body": it.Body})
				}
				if ss.Layout == presentations.LayoutCards {
					slots["cards"] = items
				} else if ss.Layout == presentations.LayoutTimeline {
					slots["steps"] = items
				} else {
					slots["items"] = items
				}
			}
			if len(slots) > 0 {
				slide.Slots = slots
			}
			deck.Slides = append(deck.Slides, slide)
		}
	} else {
		cover := deck.NewSlide(presentations.LayoutCover)
		cover.Slots = map[string]any{"title": title}
		deck.Slides = append(deck.Slides, cover)
	}

	return s.workspace.CreatePresentation(ctx, projectID, nil, title, deck)
}
