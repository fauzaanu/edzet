package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"edzet/internal/app"
	"edzet/internal/convert"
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
	Variant  string `json:"variant,omitempty"`
	Section  string `json:"section,omitempty"`
	Title    string `json:"title"`
	Hidden   bool   `json:"hidden,omitempty"`
	HasNotes bool   `json:"hasNotes"`
}

// presentationResult is a deck with the version to pass to the next edit.
type presentationResult struct {
	ID       string                       `json:"id"`
	Title    string                       `json:"title"`
	Version  int                          `json:"version"`
	Settings presentations.Settings       `json:"settings"`
	Slides   []slideSummary               `json:"slides"`
	Layouts  []string                     `json:"layouts"`
	Detail   []presentations.Slide        `json:"detail,omitempty"`
	Design   *presentations.DesignSummary `json:"design,omitempty"`
}

// slideResult is one slide with its resolved elements.
type slideResult struct {
	PresentationID string                       `json:"presentationId"`
	Version        int                          `json:"version"`
	Number         int                          `json:"number"`
	Slide          presentations.Slide          `json:"slide"`
	Resolved       []presentations.Element      `json:"resolved"`
	Design         *presentations.DesignSummary `json:"design,omitempty"`
}

type slideRef struct {
	model.VersionedID
	SlideID string `json:"slideId,omitempty" jsonschema:"Slide ID; or use number"`
	Number  int    `json:"number,omitempty" jsonschema:"1-based slide number when slideId is empty"`
}

// slideContent is the simple text and v2 slot form AI tools use.
type slideContent struct {
	Title      *string                   `json:"title,omitempty" jsonschema:"Title placeholder text"`
	Subtitle   *string                   `json:"subtitle,omitempty" jsonschema:"Subtitle placeholder text (title and section layouts)"`
	Body       *string                   `json:"body,omitempty" jsonschema:"Body placeholder Markdown: paragraphs, **bold**, *italic*, '- ' bullets and '1. ' numbers, two spaces per indent level"`
	Left       *string                   `json:"left,omitempty" jsonschema:"Left column Markdown (two-column layout)"`
	Right      *string                   `json:"right,omitempty" jsonschema:"Right column Markdown (two-column layout)"`
	Variant    *string                   `json:"variant,omitempty" jsonschema:"Slide surface variant (default, dark, accent, or theme-defined)"`
	Section    *string                   `json:"section,omitempty" jsonschema:"Section ID from deck.settings.sections"`
	Slots      map[string]any            `json:"slots,omitempty" jsonschema:"Declarative v2 layout slots matching the target layout schema"`
	Background any                       `json:"background,omitempty" jsonschema:"Slide background: hex/role string or {type, color, angle, stops, src, fit, focus, scrim}"`
	Notes      *string                   `json:"notes,omitempty" jsonschema:"Private speaker notes"`
	Elements   []presentations.Element   `json:"elements,omitempty" jsonschema:"Replace every element of the slide (advanced: text, image, shape, line, table, chart, icon, audio, video)"`
	Transition *presentations.Transition `json:"transition,omitempty" jsonschema:"Slide transition override: type none, fade or slide; advance click, delay or media"`
}

func (c slideContent) hasV2Fields() bool {
	return c.Variant != nil || c.Section != nil || len(c.Slots) > 0 || c.Background != nil
}

func (c slideContent) apply(slide *presentations.Slide) error {
	if c.Elements != nil {
		slide.Elements = c.Elements
	}
	for name, value := range map[string]*string{"title": c.Title, "subtitle": c.Subtitle, "body": c.Body, "left": c.Left, "right": c.Right} {
		if value != nil {
			slide.SetPlaceholder(name, *value)
		}
	}
	if c.Variant != nil {
		slide.Variant = strings.TrimSpace(*c.Variant)
	}
	if c.Section != nil {
		slide.Section = strings.TrimSpace(*c.Section)
	}
	if len(c.Slots) > 0 {
		if slide.Slots == nil {
			slide.Slots = map[string]any{}
		}
		for k, v := range c.Slots {
			slide.Slots[k] = v
		}
	}
	if c.Background != nil {
		switch bg := c.Background.(type) {
		case string:
			slide.Background = strings.TrimSpace(bg)
			slide.BackgroundFill = nil
		default:
			rawBG, err := json.Marshal(bg)
			if err != nil {
				return &model.Error{Code: model.ErrValidation, Message: "invalid slide background object"}
			}
			var bgObj presentations.Background
			if err := json.Unmarshal(rawBG, &bgObj); err != nil {
				return &model.Error{Code: model.ErrValidation, Message: "invalid slide background object: " + err.Error()}
			}
			slide.BackgroundFill = &bgObj
			slide.Background = ""
		}
	}
	if c.Notes != nil {
		slide.Notes = strings.Trim(*c.Notes, "\n")
	}
	if c.Transition != nil {
		slide.Transition = c.Transition
	}
	return nil
}

func presentationOf(d model.Document, deck presentations.Deck, detail bool, summary *presentations.DesignSummary) presentationResult {
	result := presentationResult{
		ID:       d.ID,
		Title:    d.Title,
		Version:  d.Version,
		Settings: deck.Settings,
		Slides:   make([]slideSummary, len(deck.Slides)),
		Layouts:  deck.Settings.MasterNames(),
		Design:   summary,
	}
	for i, slide := range deck.Slides {
		result.Slides[i] = slideSummary{
			Number:   i + 1,
			ID:       slide.ID,
			Layout:   slide.Layout,
			Variant:  slide.Variant,
			Section:  slide.Section,
			Title:    presentations.SlideTitle(slide),
			Hidden:   slide.Hidden,
			HasNotes: strings.TrimSpace(slide.Notes) != "",
		}
	}
	if detail {
		result.Detail = deck.Slides
	}
	return result
}

func isValidSlideLayout(ctx context.Context, w *app.Workspace, cat *toolCatalog, deck presentations.Deck, layout string) bool {
	if _, ok := deck.Settings.Masters[layout]; ok {
		return true
	}
	allLayouts := w.MergedLayouts(ctx, cat.plugins, deck)
	_, ok := allLayouts[layout]
	return ok
}

func isV2SlideLayout(ctx context.Context, w *app.Workspace, cat *toolCatalog, deck presentations.Deck, layout string) bool {
	allLayouts := w.MergedLayouts(ctx, cat.plugins, deck)
	_, ok := allLayouts[layout]
	return ok
}

func resolveDesignInput(ctx context.Context, w *app.Workspace, cat *toolCatalog, raw any) (presentations.Theme, bool, error) {
	if raw == nil {
		return presentations.Theme{}, false, nil
	}
	if themeID, ok := raw.(string); ok {
		themeID = strings.TrimSpace(themeID)
		if themeID == "" {
			return presentations.Theme{}, false, nil
		}
		t, found := w.ResolveThemeByID(ctx, cat.plugins, themeID)
		if !found {
			return presentations.Theme{}, false, &model.Error{Code: model.ErrNotFound, Message: "unknown deck design theme " + themeID}
		}
		return t, true, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return presentations.Theme{}, false, &model.Error{Code: model.ErrValidation, Message: "invalid inline design theme"}
	}
	var t presentations.Theme
	if err := json.Unmarshal(encoded, &t); err != nil {
		return presentations.Theme{}, false, &model.Error{Code: model.ErrValidation, Message: "invalid inline design theme: " + err.Error()}
	}
	presentations.SyncThemeV1(&t)
	return t, true, nil
}

// Compact deck design listing types capped under ~10 KB.
const deckDesignListBudget = 10 << 10

type deckThemeBrief struct {
	ID          string                    `json:"id"`
	Name        string                    `json:"name"`
	Source      string                    `json:"source"`
	SourceLabel string                    `json:"sourceLabel,omitempty"`
	Roles       presentations.ResolvedRoles `json:"roles"`
	Variants    []string                  `json:"variants,omitempty"`
}

type deckLayoutBrief struct {
	ID          string                           `json:"id"`
	Name        string                           `json:"name"`
	Source      string                           `json:"source"`
	Description string                           `json:"description,omitempty"`
	Slots       map[string]presentations.SlotSpec `json:"slots"`
}

type deckStarterBrief struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Theme      string `json:"theme,omitempty"`
	SlideCount int    `json:"slideCount"`
}

type deckDesignListResult struct {
	Themes          []deckThemeBrief   `json:"themes"`
	Layouts         []deckLayoutBrief  `json:"layouts"`
	Starters        []deckStarterBrief `json:"starters"`
	OmittedThemes   int                `json:"omittedThemes,omitempty"`
	OmittedLayouts  int                `json:"omittedLayouts,omitempty"`
	OmittedStarters int                `json:"omittedStarters,omitempty"`
}

func fitDeckDesignList(reg app.DeckDesignRegistry) deckDesignListResult {
	out := deckDesignListResult{
		Themes:   []deckThemeBrief{},
		Layouts:  []deckLayoutBrief{},
		Starters: []deckStarterBrief{},
	}
	used := 128

	for _, t := range reg.Themes {
		rt := presentations.ResolveTheme(t.Theme)
		variants := make([]string, 0, len(rt.Variants))
		for k := range rt.Variants {
			if k != "default" {
				variants = append(variants, k)
			}
		}
		slices.Sort(variants)
		item := deckThemeBrief{
			ID:          t.ID,
			Name:        t.Name,
			Source:      t.Source,
			SourceLabel: t.SourceLabel,
			Roles:       rt.Roles,
			Variants:    variants,
		}
		b, _ := json.Marshal(item)
		if len(out.Themes) > 0 && used+len(b) > deckDesignListBudget {
			out.OmittedThemes++
			continue
		}
		used += len(b) + 1
		out.Themes = append(out.Themes, item)
	}
	for _, l := range reg.Layouts {
		item := deckLayoutBrief{
			ID:          l.ID,
			Name:        l.Name,
			Source:      l.Source,
			Description: l.Description,
			Slots:       l.Layout.Slots,
		}
		b, _ := json.Marshal(item)
		if len(out.Layouts) > 0 && used+len(b) > deckDesignListBudget {
			out.OmittedLayouts++
			continue
		}
		used += len(b) + 1
		out.Layouts = append(out.Layouts, item)
	}
	for _, s := range reg.Starters {
		item := deckStarterBrief{
			ID:         s.ID,
			Name:       s.Name,
			Source:     s.Source,
			Theme:      s.Theme,
			SlideCount: s.SlideCount,
		}
		b, _ := json.Marshal(item)
		if len(out.Starters) > 0 && used+len(b) > deckDesignListBudget {
			out.OmittedStarters++
			continue
		}
		used += len(b) + 1
		out.Starters = append(out.Starters, item)
	}
	return out
}

// readOnlyPresentationTool registers a read-only presentation tool directly in
// cat so tools whose names do not start with get_/list_/read_/search_ (such as
// edzet_check_presentation and edzet_render_slide) are available under
// read-only MCP grants without modifying server.go.
func readOnlyPresentationTool[In, Out any](cat *toolCatalog, name, description string, fn func(context.Context, *sdk.CallToolRequest, In) (*sdk.CallToolResult, Out, error)) {
	fullName := "edzet_" + name
	schemaMap, resolved := inputSchemaFor[In](fullName)
	var entry *toolEntry
	entry = &toolEntry{
		name:          fullName,
		category:      "presentations",
		description:   description,
		summary:       oneLineSummary(description),
		readOnly:      true,
		inputSchema:   schemaMap,
		resolvedInput: resolved,
		addToServer: func(s *sdk.Server) {
			sdk.AddTool(s, &sdk.Tool{
				Name:        fullName,
				Description: description,
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
			}, func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
				if !cat.enabled(entry) {
					var zero Out
					return unavailableTool(fullName), zero, nil
				}
				res, out, err := fn(ctx, req, in)
				if err != nil {
					return nil, out, domainError(err)
				}
				return res, out, nil
			})
		},
		invoke: func(ctx context.Context, outer *sdk.CallToolRequest, rawArgs json.RawMessage) (*sdk.CallToolResult, error) {
			if !cat.enabled(entry) {
				return unavailableTool(fullName), nil
			}
			if len(rawArgs) == 0 || string(rawArgs) == "null" {
				rawArgs = json.RawMessage(`{}`)
			}
			var generic any
			if err := json.Unmarshal(rawArgs, &generic); err != nil {
				return toolErrorResult("invalid arguments JSON: " + err.Error()), nil
			}
			if err := resolved.Validate(generic); err != nil {
				return toolErrorResult("invalid arguments for " + fullName + ": " + err.Error()), nil
			}
			var in In
			if err := json.Unmarshal(rawArgs, &in); err != nil {
				return toolErrorResult("invalid arguments for " + fullName + ": " + err.Error()), nil
			}
			res, out, err := fn(ctx, outer, in)
			if err != nil {
				return toolErrorResult(domainError(err).Error()), nil
			}
			if res != nil {
				return res, nil
			}
			encoded, err := json.Marshal(out)
			if err != nil {
				return toolErrorResult("failed to encode tool result"), nil
			}
			return &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: string(encoded)}},
				StructuredContent: out,
			}, nil
		},
	}
	entry.addDirect = func(s *sdk.Server) {
		s.AddTool(&sdk.Tool{
			Name:        fullName,
			Description: description,
			InputSchema: schemaMap,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return entry.invoke(ctx, req, req.Params.Arguments)
		})
	}
	cat.entries = append(cat.entries, entry)
	cat.byName[fullName] = entry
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

	tool(cat, "presentations", "list_deck_designs", "List available presentation themes, declarative layouts (with slot schemas), and starter decks from core, enabled plugins, user packs, and the active vault.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Search string `json:"search,omitempty" jsonschema:"Optional keyword filter across theme, layout, and starter IDs, names, and descriptions"`
	}) (deckDesignListResult, error) {
		reg := w.ListDeckDesigns(ctx, cat.plugins, in.Search)
		return fitDeckDesignList(reg), nil
	})

	readOnlyPresentationTool(cat, "check_presentation", "Presentation doctor. Always run after creating or editing a deck and again after repairs. Returns estimated text clipping and word splits by slide and element with suggested dimensions, plus contrast, variety, accessibility and score.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID string `json:"id"`
	}) (*sdk.CallToolResult, presentations.CheckReport, error) {
		rep, err := w.CheckPresentation(ctx, cat.plugins, in.ID)
		return nil, rep, err
	})

	tool(cat, "presentations", "create_presentation", "Create a slide deck as an .edzet file in the vault root or a folder. Picks a non-default Design System v2 theme deterministically when design/theme is omitted. Supports v2 declarative layouts, slots, variants, sections, and backgrounds as well as legacy placeholders. Always run edzet_check_presentation on the finished deck and after fixes.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string                             `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open folder"`
		FolderID  *string                            `json:"folderId,omitempty"`
		Title     string                             `json:"title"`
		Size      string                             `json:"size,omitempty" jsonschema:"16:9 (default) or 4:3"`
		Design    any                                `json:"design,omitempty" jsonschema:"Theme ID from edzet_list_deck_designs or an inline Theme v2 object"`
		Theme     *presentations.Theme               `json:"theme,omitempty"`
		Sections  []presentations.Section            `json:"sections,omitempty" jsonschema:"Ordered deck sections"`
		Layouts   map[string]presentations.LayoutDef `json:"layouts,omitempty" jsonschema:"Optional deck-custom declarative layouts"`
		Slides    []struct {
			Layout string `json:"layout,omitempty"`
			slideContent
		} `json:"slides,omitempty"`
	}) (presentationResult, error) {
		deck := presentations.Deck{Settings: presentations.DefaultSettings(in.Size)}
		deck.Settings.Design = 2
		if len(in.Sections) > 0 {
			deck.Settings.Sections = in.Sections
		}
		if len(in.Layouts) > 0 {
			deck.Settings.Layouts = in.Layouts
		}
		if t, ok, err := resolveDesignInput(ctx, w, cat, in.Design); err != nil {
			return presentationResult{}, err
		} else if ok {
			deck.Settings.Theme = t
		} else if in.Theme != nil {
			deck.Settings.Theme = *in.Theme
			presentations.SyncThemeV1(&deck.Settings.Theme)
		} else {
			deck.Settings.Theme = w.PickDefaultTheme(ctx, cat.plugins, in.Title)
			presentations.SyncThemeV1(&deck.Settings.Theme)
		}
		deck.Normalize()
		if len(in.Slides) == 0 {
			slide := deck.NewSlide(presentations.LayoutCover)
			slide.Slots = map[string]any{"title": in.Title}
			deck.Slides = append(deck.Slides, slide)
		}
		for _, item := range in.Slides {
			layout := item.Layout
			if layout == "" {
				layout = presentations.LayoutTitleContent
			}
			if !isValidSlideLayout(ctx, w, cat, deck, layout) {
				return presentationResult{}, &model.Error{Code: model.ErrValidation, Message: "unknown layout " + layout}
			}
			if err := w.ValidateSlideSlots(ctx, cat.plugins, deck, layout, item.Slots); err != nil {
				return presentationResult{}, err
			}
			slide := deck.NewSlide(layout)
			if err := item.slideContent.apply(&slide); err != nil {
				return presentationResult{}, err
			}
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
		if err != nil {
			return presentationResult{}, err
		}
		summary := w.DesignSummaryFor(ctx, cat.plugins, deck, 0)
		return presentationOf(d, deck, false, &summary), nil
	})

	tool(cat, "presentations", "get_presentation", "Get a deck's settings (theme, size, masters, transitions, sections) and slide list with the version to pass to edits. Set detail to include every slide's elements and notes.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID     string `json:"id"`
		Detail bool   `json:"detail,omitempty"`
	}) (presentationResult, error) {
		d, deck, err := w.GetPresentation(ctx, in.ID)
		return presentationOf(d, deck, in.Detail, nil), err
	})

	tool(cat, "presentations", "get_slide", "Get one slide by slideId or 1-based number, with its notes and elements resolved against its layout.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
		resolved := resolveSlideElements(ctx, w, cat, deck, deck.Slides[i])
		return slideResult{PresentationID: d.ID, Version: d.Version, Number: i + 1, Slide: deck.Slides[i], Resolved: resolved}, nil
	})

	edit := func(ctx context.Context, id string, version int, upgradeToV2 bool, fn func(*presentations.Deck) (int, error)) (slideResult, error) {
		index := -1
		d, deck, _, err := w.EditPresentationWithUpgrade(ctx, id, version, upgradeToV2, func(deck *presentations.Deck) error {
			var err error
			index, err = fn(deck)
			return err
		})
		if err != nil {
			return slideResult{}, err
		}
		result := slideResult{PresentationID: d.ID, Version: d.Version, Resolved: []presentations.Element{}}
		if index >= 0 && index < len(deck.Slides) {
			result.Number = index + 1
			result.Slide = deck.Slides[index]
			result.Resolved = resolveSlideElements(ctx, w, cat, deck, deck.Slides[index])
			summary := w.DesignSummaryFor(ctx, cat.plugins, deck, index)
			result.Design = &summary
		} else if len(deck.Slides) > 0 {
			summary := w.DesignSummaryFor(ctx, cat.plugins, deck, 0)
			result.Design = &summary
		}
		return result, nil
	}

	tool(cat, "presentations", "set_slide", "Update one slide at the expected deck version: layout, variant, section, declarative slots, background, placeholder text (title, subtitle, body, left, right), notes, transition, or elements.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		slideRef
		Layout string `json:"layout,omitempty"`
		slideContent
	}) (slideResult, error) {
		upgrade := in.slideContent.hasV2Fields()
		return edit(ctx, in.ID, in.Version, upgrade, func(deck *presentations.Deck) (int, error) {
			i, err := deck.Locate(in.SlideID, in.Number)
			if err != nil {
				return -1, err
			}
			targetLayout := deck.Slides[i].Layout
			if in.Layout != "" {
				if !isValidSlideLayout(ctx, w, cat, *deck, in.Layout) {
					return -1, &model.Error{Code: model.ErrValidation, Message: "unknown layout " + in.Layout}
				}
				deck.Slides[i].Layout = in.Layout
				targetLayout = in.Layout
				if isV2SlideLayout(ctx, w, cat, *deck, in.Layout) {
					deck.Settings.Design = 2
				}
			}
			if len(in.Slots) > 0 {
				if err := w.ValidateSlideSlots(ctx, cat.plugins, *deck, targetLayout, in.Slots); err != nil {
					return -1, err
				}
			}
			if err := in.slideContent.apply(&deck.Slides[i]); err != nil {
				return -1, err
			}
			return i, nil
		})
	})

	tool(cat, "presentations", "add_slide", "Add a slide from a layout (v2 archetype, pack layout, or legacy master) at a 1-based position (default: end) at the expected deck version.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Layout   string `json:"layout,omitempty"`
		Position int    `json:"position,omitempty" jsonschema:"1-based position of the new slide; omit to append"`
		slideContent
	}) (slideResult, error) {
		upgrade := in.slideContent.hasV2Fields()
		return edit(ctx, in.ID, in.Version, upgrade, func(deck *presentations.Deck) (int, error) {
			layout := in.Layout
			if layout == "" {
				layout = presentations.LayoutTitleContent
			}
			if !isValidSlideLayout(ctx, w, cat, *deck, layout) {
				return -1, &model.Error{Code: model.ErrValidation, Message: "unknown layout " + layout}
			}
			if isV2SlideLayout(ctx, w, cat, *deck, layout) {
				deck.Settings.Design = 2
			}
			if len(in.Slots) > 0 {
				if err := w.ValidateSlideSlots(ctx, cat.plugins, *deck, layout, in.Slots); err != nil {
					return -1, err
				}
			}
			slide := deck.NewSlide(layout)
			if err := in.slideContent.apply(&slide); err != nil {
				return -1, err
			}
			return deck.Insert(slide, in.Position-1)
		})
	})

	tool(cat, "presentations", "delete_slide", "Delete one slide by slideId or number at the expected deck version.", func(ctx context.Context, _ *sdk.CallToolRequest, in slideRef) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, false, func(deck *presentations.Deck) (int, error) {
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
		return edit(ctx, in.ID, in.Version, false, func(deck *presentations.Deck) (int, error) {
			return -1, deck.Reorder(in.SlideIDs)
		})
	})

	tool(cat, "presentations", "set_slide_notes", "Set the private speaker notes of one slide at the expected deck version. Notes never show to the audience.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		slideRef
		Notes string `json:"notes"`
	}) (slideResult, error) {
		return edit(ctx, in.ID, in.Version, false, func(deck *presentations.Deck) (int, error) {
			i, err := deck.Locate(in.SlideID, in.Number)
			if err == nil {
				deck.Slides[i].Notes = strings.Trim(in.Notes, "\n")
			}
			return i, err
		})
	})

	tool(cat, "presentations", "update_presentation_theme", "Update a deck's theme (by themeId/design or JSON merge patch), slide size, default transition, sections, custom layouts, or a layout master at the expected version. Upgrades v1 decks to v2 after saving a revision snapshot.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		ThemeID    string                             `json:"themeId,omitempty" jsonschema:"Theme ID from edzet_list_deck_designs"`
		Design     any                                `json:"design,omitempty" jsonschema:"Theme ID string or inline Theme v2 object"`
		Theme      map[string]any                     `json:"theme,omitempty" jsonschema:"JSON merge patch over the deck's Theme"`
		Size       string                             `json:"size,omitempty" jsonschema:"16:9 or 4:3"`
		Transition *presentations.Transition          `json:"transition,omitempty"`
		Sections   []presentations.Section            `json:"sections,omitempty" jsonschema:"Ordered deck sections"`
		Layouts    map[string]presentations.LayoutDef `json:"layouts,omitempty" jsonschema:"Deck-custom declarative layouts"`
		Layout     string                             `json:"layout,omitempty" jsonschema:"Legacy master to replace with master"`
		Master     *presentations.Master              `json:"master,omitempty"`
	}) (presentationResult, error) {
		d, deck, _, err := w.EditPresentationWithUpgrade(ctx, in.ID, in.Version, true, func(deck *presentations.Deck) error {
			if strings.TrimSpace(in.ThemeID) != "" {
				t, ok := w.ResolveThemeByID(ctx, cat.plugins, in.ThemeID)
				if !ok {
					return &model.Error{Code: model.ErrNotFound, Message: "unknown deck design theme " + in.ThemeID}
				}
				deck.Settings.Theme = t
			}
			if t, ok, err := resolveDesignInput(ctx, w, cat, in.Design); err != nil {
				return err
			} else if ok {
				deck.Settings.Theme = t
			}
			if len(in.Theme) > 0 {
				rawPatch, err := json.Marshal(in.Theme)
				if err != nil {
					return &model.Error{Code: model.ErrValidation, Message: "invalid theme patch"}
				}
				merged, err := app.MergeThemePatch(deck.Settings.Theme, rawPatch)
				if err != nil {
					return err
				}
				deck.Settings.Theme = merged
			}
			if in.Size != "" {
				deck.SetSize(in.Size)
			}
			if in.Transition != nil {
				deck.Settings.Transition = *in.Transition
			}
			if in.Sections != nil {
				deck.Settings.Sections = in.Sections
			}
			if in.Layouts != nil {
				if deck.Settings.Layouts == nil {
					deck.Settings.Layouts = map[string]presentations.LayoutDef{}
				}
				for k, v := range in.Layouts {
					if v.ID == "" {
						v.ID = k
					}
					deck.Settings.Layouts[k] = v
				}
			}
			if in.Master != nil {
				if in.Layout == "" {
					return &model.Error{Code: model.ErrValidation, Message: "name the layout of the master"}
				}
				deck.Settings.Masters[in.Layout] = *in.Master
			}
			return nil
		})
		if err != nil {
			return presentationResult{}, err
		}
		summary := w.DesignSummaryFor(ctx, cat.plugins, deck, 0)
		return presentationOf(d, deck, false, &summary), nil
	})

	tool(cat, "presentations", "set_presentation_sections", "Set a deck's ordered sections and optional per-slide section assignments at the expected version.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		model.VersionedID
		Sections      []presentations.Section `json:"sections"`
		SlideSections map[string]string       `json:"slideSections,omitempty" jsonschema:"Optional map of slideId to sectionId"`
	}) (presentationResult, error) {
		d, deck, summary, err := w.SetPresentationSections(ctx, cat.plugins, in.ID, in.Version, in.Sections, in.SlideSections)
		if err != nil {
			return presentationResult{}, err
		}
		return presentationOf(d, deck, false, &summary), nil
	})

	tool(cat, "presentations", "save_deck_design", "Save a validated theme, layout, or starter deck pack to the user's deck-designs directory.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Kind string         `json:"kind" jsonschema:"themes, layouts, or starters"`
		Stem string         `json:"stem" jsonschema:"Lowercase slug filename stem (e.g. ocean-slate)"`
		Pack map[string]any `json:"pack" jsonschema:"JSON pack object matching the theme, layout, or starter schema"`
	}) (struct {
		ID string `json:"id"`
	}, error) {
		rawPack, err := json.Marshal(in.Pack)
		if err != nil {
			return struct {
				ID string `json:"id"`
			}{}, &model.Error{Code: model.ErrValidation, Message: "invalid deck design pack"}
		}
		id, err := w.SaveUserDeckDesign(ctx, cat.plugins, in.Kind, in.Stem, rawPack)
		return struct {
			ID string `json:"id"`
		}{ID: id}, err
	})

	readOnlyPresentationTool(cat, "render_slide", "Render one slide of a presentation to a PNG image using a headless browser for visual inspection.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID      string `json:"id"`
		SlideID string `json:"slideId,omitempty" jsonschema:"Slide ID; or use number"`
		Number  int    `json:"number,omitempty" jsonschema:"1-based slide number when slideId is empty"`
		Width   int    `json:"width,omitempty" jsonschema:"Optional output width in pixels"`
		Height  int    `json:"height,omitempty" jsonschema:"Optional output height in pixels"`
	}) (*sdk.CallToolResult, struct {
		PresentationID string `json:"presentationId"`
		SlideID        string `json:"slideId"`
		Number         int    `json:"number"`
		MimeType       string `json:"mimeType"`
		Base64PNG      string `json:"base64Png"`
	}, error) {
		type renderOut = struct {
			PresentationID string `json:"presentationId"`
			SlideID        string `json:"slideId"`
			Number         int    `json:"number"`
			MimeType       string `json:"mimeType"`
			Base64PNG      string `json:"base64Png"`
		}
		d, deck, err := w.GetPresentation(ctx, in.ID)
		if err != nil {
			return nil, renderOut{}, err
		}
		idx, err := deck.Locate(in.SlideID, in.Number)
		if err != nil {
			return nil, renderOut{}, &model.Error{Code: model.ErrNotFound, Message: err.Error()}
		}
		assetsDir := ""
		if vaultRoot := w.OpenVaultPath(); vaultRoot != "" {
			assetsDir = filepath.Join(vaultRoot, "assets")
		}
		pngBytes, err := convert.RenderSlidePNG(ctx, deck, idx, assetsDir, in.Width, in.Height)
		if err != nil {
			return nil, renderOut{}, err
		}
		out := renderOut{
			PresentationID: d.ID,
			SlideID:        deck.Slides[idx].ID,
			Number:         idx + 1,
			MimeType:       "image/png",
			Base64PNG:      base64.StdEncoding.EncodeToString(pngBytes),
		}
		res := &sdk.CallToolResult{
			Content: []sdk.Content{
				&sdk.ImageContent{Data: pngBytes, MIMEType: "image/png"},
			},
			StructuredContent: out,
		}
		return res, out, nil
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

func resolveSlideElements(ctx context.Context, w *app.Workspace, cat *toolCatalog, deck presentations.Deck, slide presentations.Slide) []presentations.Element {
	extra := w.MergedLayouts(ctx, cat.plugins, deck)
	if len(slide.Slots) > 0 || isV2SlideLayout(ctx, w, cat, deck, slide.Layout) {
		return presentations.ResolveLayout(deck, slide, extra)
	}
	return deck.Resolved(slide)
}
