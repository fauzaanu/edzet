package mcp

import (
	"context"
	"strings"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/presentations"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// presentationSummary is one deck in a listing.
type presentationSummary struct {
	ID         string  `json:"id"`
	ProjectID  string  `json:"projectId"`
	FolderID   *string `json:"folderId"`
	Title      string  `json:"title"`
	Version    int     `json:"version"`
	SlideCount int     `json:"slideCount"`
	UpdatedAt  string  `json:"updatedAt"`
}

// slideSummary is a slide without its element geometry.
type slideSummary struct {
	Number   int    `json:"number"`
	ID       string `json:"id"`
	Layout   string `json:"layout"`
	Title    string `json:"title"`
	Hidden   bool   `json:"hidden,omitempty"`
	HasNotes bool   `json:"hasNotes"`
}

// presentationResult is a deck with the version to pass to the next edit.
type presentationResult struct {
	ID       string                 `json:"id"`
	Title    string                 `json:"title"`
	Version  int                    `json:"version"`
	Settings presentations.Settings `json:"settings"`
	Slides   []slideSummary         `json:"slides"`
	Layouts  []string               `json:"layouts"`
	Detail   []presentations.Slide  `json:"detail,omitempty"`
}

// slideResult is one slide with its resolved elements.
type slideResult struct {
	PresentationID string                  `json:"presentationId"`
	Version        int                     `json:"version"`
	Number         int                     `json:"number"`
	Slide          presentations.Slide     `json:"slide"`
	Resolved       []presentations.Element `json:"resolved"`
}

type slideRef struct {
	model.VersionedID
	SlideID string `json:"slideId,omitempty" jsonschema:"Slide ID; or use number"`
	Number  int    `json:"number,omitempty" jsonschema:"1-based slide number when slideId is empty"`
}

// slideContent is the simple text form AI tools use: placeholders by name.
type slideContent struct {
	Title      *string                   `json:"title,omitempty" jsonschema:"Title placeholder text"`
	Subtitle   *string                   `json:"subtitle,omitempty" jsonschema:"Subtitle placeholder text (title and section layouts)"`
	Body       *string                   `json:"body,omitempty" jsonschema:"Body placeholder Markdown: paragraphs, **bold**, *italic*, '- ' bullets and '1. ' numbers, two spaces per indent level"`
	Left       *string                   `json:"left,omitempty" jsonschema:"Left column Markdown (two-column layout)"`
	Right      *string                   `json:"right,omitempty" jsonschema:"Right column Markdown (two-column layout)"`
	Notes      *string                   `json:"notes,omitempty" jsonschema:"Private speaker notes"`
	Elements   []presentations.Element   `json:"elements,omitempty" jsonschema:"Replace every element of the slide (advanced: text, image, shape, line, table, chart, audio, video)"`
	Transition *presentations.Transition `json:"transition,omitempty" jsonschema:"Slide transition override: type none, fade or slide; advance click, delay or media"`
}

func (c slideContent) apply(slide *presentations.Slide) {
	if c.Elements != nil {
		slide.Elements = c.Elements
	}
	for name, value := range map[string]*string{"title": c.Title, "subtitle": c.Subtitle, "body": c.Body, "left": c.Left, "right": c.Right} {
		if value != nil {
			slide.SetPlaceholder(name, *value)
		}
	}
	if c.Notes != nil {
		slide.Notes = strings.Trim(*c.Notes, "\n")
	}
	if c.Transition != nil {
		slide.Transition = c.Transition
	}
}

func presentationOf(d model.Document, deck presentations.Deck, detail bool) presentationResult {
	result := presentationResult{ID: d.ID, Title: d.Title, Version: d.Version, Settings: deck.Settings,
		Slides: make([]slideSummary, len(deck.Slides)), Layouts: deck.Settings.MasterNames()}
	for i, slide := range deck.Slides {
		result.Slides[i] = slideSummary{Number: i + 1, ID: slide.ID, Layout: slide.Layout, Title: presentations.SlideTitle(slide),
			Hidden: slide.Hidden, HasNotes: strings.TrimSpace(slide.Notes) != ""}
	}
	if detail {
		result.Detail = deck.Slides
	}
	return result
}

func registerPresentationTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "presentations", "list_presentations", "List the slide decks in an open vault workspace with slide counts and versions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty" jsonschema:"Workspace ID; defaults to the open vault"`
	}) (page[presentationSummary], error) {
		projectID := in.ProjectID
		if projectID == "" {
			projects, err := w.ListProjects(ctx)
			if err != nil || len(projects) == 0 {
				return page[presentationSummary]{Items: []presentationSummary{}}, err
			}
			projectID = projects[0].ID
		}
		documents, err := w.ListProjectDocuments(ctx, projectID)
		var items []presentationSummary
		for _, d := range documents {
			if d.Kind != model.DocumentPresentation {
				continue
			}
			count := 0
			if deck, parseErr := presentations.Parse(d.Body); parseErr == nil {
				count = len(deck.Slides)
			}
			items = append(items, presentationSummary{ID: d.ID, ProjectID: d.ProjectID, FolderID: d.FolderID, Title: d.Title,
				Version: d.Version, SlideCount: count, UpdatedAt: d.UpdatedAt})
		}
		if items == nil {
			items = []presentationSummary{}
		}
		return paginate(items, in.pagination, err)
	})
	tool(cat, "presentations", "create_presentation", "Create a slide deck as an .edzet file in the vault root or a folder. Optionally pass slides with a layout (title, title-content, two-column, section, blank) and placeholder text.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string               `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open folder"`
		FolderID  *string              `json:"folderId,omitempty"`
		Title     string               `json:"title"`
		Size      string               `json:"size,omitempty" jsonschema:"16:9 (default) or 4:3"`
		Theme     *presentations.Theme `json:"theme,omitempty"`
		Slides    []struct {
			Layout string `json:"layout,omitempty"`
			slideContent
		} `json:"slides,omitempty"`
	}) (presentationResult, error) {
		deck := presentations.Deck{Settings: presentations.DefaultSettings(in.Size)}
		if in.Theme != nil {
			deck.Settings.Theme = *in.Theme
		}
		deck.Normalize()
		if len(in.Slides) == 0 {
			slide := deck.NewSlide(presentations.LayoutTitle)
			slide.SetPlaceholder("title", in.Title)
			deck.Slides = append(deck.Slides, slide)
		}
		for _, item := range in.Slides {
			layout := item.Layout
			if layout == "" {
				layout = presentations.LayoutTitleContent
			}
			slide := deck.NewSlide(layout)
			item.slideContent.apply(&slide)
			if _, err := deck.Insert(slide, -1); err != nil {
				return presentationResult{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
			}
		}
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return presentationResult{}, err
		}
		d, err := w.CreatePresentation(ctx, projectID, in.FolderID, in.Title, deck)
		if err != nil {
			return presentationResult{}, err
		}
		_, deck, err = w.GetPresentation(ctx, d.ID)
		return presentationOf(d, deck, false), err
	})
	tool(cat, "presentations", "get_presentation", "Get a deck's settings (theme, size, masters, transitions) and slide list with the version to pass to edits. Set detail to include every slide's elements and notes.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID     string `json:"id"`
		Detail bool   `json:"detail,omitempty"`
	}) (presentationResult, error) {
		d, deck, err := w.GetPresentation(ctx, in.ID)
		return presentationOf(d, deck, in.Detail), err
	})
	tool(cat, "presentations", "get_slide", "Get one slide by slideId or 1-based number, with its notes and elements resolved against its layout master.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID      string `json:"id"`
		SlideID string `json:"slideId,omitempty"`
		Number  int    `json:"number,omitempty"`
	}) (slideResult, error) {
		d, deck, err := w.GetPresentation(ctx, in.ID)
		if err != nil {
			return slideResult{}, err
		}
		i, err := deck.Locate(in.SlideID, in.Number)
		if err != nil {
			return slideResult{}, &model.Error{Code: model.ErrNotFound, Message: err.Error()}
		}
		return slideResult{PresentationID: d.ID, Version: d.Version, Number: i + 1, Slide: deck.Slides[i], Resolved: deck.Resolved(deck.Slides[i])}, nil
	})
	edit := func(ctx context.Context, id string, version int, fn func(*presentations.Deck) (int, error)) (slideResult, error) {
		index := -1
		d, deck, err := w.EditPresentation(ctx, id, version, func(deck *presentations.Deck) error {
			var err error
			index, err = fn(deck)
			return err
		})
		if err != nil {
			return slideResult{}, err
		}
		result := slideResult{PresentationID: d.ID, Version: d.Version, Resolved: []presentations.Element{}}
		if index >= 0 && index < len(deck.Slides) {
			result.Number, result.Slide, result.Resolved = index+1, deck.Slides[index], deck.Resolved(deck.Slides[index])
		}
		return result, nil
	}
	tool(cat, "presentations", "set_slide", "Update one slide at the expected deck version: layout, placeholder text (title, subtitle, body, left, right), notes, transition, or every element.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		slideRef
		Layout string `json:"layout,omitempty"`
		slideContent
	}) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, func(deck *presentations.Deck) (int, error) {
			i, err := deck.Locate(in.SlideID, in.Number)
			if err != nil {
				return -1, err
			}
			if in.Layout != "" {
				if _, ok := deck.Settings.Masters[in.Layout]; !ok {
					return -1, &model.Error{Code: model.ErrValidation, Message: "unknown layout " + in.Layout}
				}
				deck.Slides[i].Layout = in.Layout
			}
			in.slideContent.apply(&deck.Slides[i])
			return i, nil
		})
	})
	tool(cat, "presentations", "add_slide", "Add a slide from a layout (title, title-content, two-column, section, blank) at a 1-based position (default: end) at the expected deck version.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Layout   string `json:"layout,omitempty"`
		Position int    `json:"position,omitempty" jsonschema:"1-based position of the new slide; omit to append"`
		slideContent
	}) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, func(deck *presentations.Deck) (int, error) {
			layout := in.Layout
			if layout == "" {
				layout = presentations.LayoutTitleContent
			}
			if _, ok := deck.Settings.Masters[layout]; !ok {
				return -1, &model.Error{Code: model.ErrValidation, Message: "unknown layout " + layout}
			}
			slide := deck.NewSlide(layout)
			in.slideContent.apply(&slide)
			return deck.Insert(slide, in.Position-1)
		})
	})
	tool(cat, "presentations", "delete_slide", "Delete one slide by slideId or number at the expected deck version.", func(ctx context.Context, _ *sdk.CallToolRequest, in slideRef) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, func(deck *presentations.Deck) (int, error) {
			i, err := deck.Locate(in.SlideID, in.Number)
			if err != nil {
				return -1, err
			}
			return -1, deck.Delete(i)
		})
	})
	tool(cat, "presentations", "reorder_slides", "Reorder a deck's slides at the expected version. Pass every slide ID once in the new order.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		SlideIDs []string `json:"slideIds"`
	}) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, func(deck *presentations.Deck) (int, error) {
			return -1, deck.Reorder(in.SlideIDs)
		})
	})
	tool(cat, "presentations", "set_slide_notes", "Set the private speaker notes of one slide at the expected deck version. Notes never show to the audience.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		slideRef
		Notes string `json:"notes"`
	}) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, func(deck *presentations.Deck) (int, error) {
			i, err := deck.Locate(in.SlideID, in.Number)
			if err == nil {
				deck.Slides[i].Notes = strings.Trim(in.Notes, "\n")
			}
			return i, err
		})
	})
	tool(cat, "presentations", "update_presentation_theme", "Update a deck's theme colours and fonts, slide size, default transition or a layout master at the expected version. Theme and master changes apply to every slide.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Theme      *presentations.Theme      `json:"theme,omitempty" jsonschema:"Whole theme: background, text, accent and accent2 colours as #rrggbb, headingFont and bodyFont (empty uses Edzet typography)"`
		Size       string                    `json:"size,omitempty" jsonschema:"16:9 or 4:3"`
		Transition *presentations.Transition `json:"transition,omitempty"`
		Layout     string                    `json:"layout,omitempty" jsonschema:"Master to replace with master"`
		Master     *presentations.Master     `json:"master,omitempty"`
	}) (presentationResult, error) {
		d, deck, err := w.EditPresentation(ctx, in.ID, in.Version, func(deck *presentations.Deck) error {
			if in.Theme != nil {
				deck.Settings.Theme = *in.Theme
			}
			if in.Size != "" {
				deck.SetSize(in.Size)
			}
			if in.Transition != nil {
				deck.Settings.Transition = *in.Transition
			}
			if in.Master != nil {
				if in.Layout == "" {
					return &model.Error{Code: model.ErrValidation, Message: "name the layout of the master"}
				}
				deck.Settings.Masters[in.Layout] = *in.Master
			}
			return nil
		})
		return presentationOf(d, deck, false), err
	})
	tool(cat, "presentations", "export_presentation", "Export a saved deck as native PowerPoint (pptx), Markdown or HTML. Without destination the content returns inline (base64 for pptx); a destination writes a new file under the Edzet exports folder.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID          string             `json:"id"`
		Format      model.ExportFormat `json:"format,omitempty" jsonschema:"pptx (default), markdown or html"`
		Destination string             `json:"destination,omitempty" jsonschema:"Relative filename under the exports folder"`
	}) (model.ExportResult, error) {
		if _, _, err := w.GetPresentation(ctx, in.ID); err != nil {
			return model.ExportResult{}, err
		}
		format := in.Format
		if format == "" {
			format = model.ExportPPTX
		}
		switch format {
		case model.ExportPPTX, model.ExportMarkdown, model.ExportHTML:
		default:
			return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "presentations export as pptx, markdown or html"}
		}
		return e.ExportDocument(ctx, model.ExportRequest{DocumentID: in.ID, Format: format, Destination: in.Destination})
	})
}
