package app

import (
	"context"
	"encoding/json"
	"strings"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/presentations"
)

// DeckThemeEntry is one theme in the merged deck design registry.
type DeckThemeEntry struct {
	ID          string              `json:"id"`
	Source      string              `json:"source"`
	SourceLabel string              `json:"sourceLabel"`
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Theme       presentations.Theme `json:"theme"`
}

// DeckLayoutEntry is one declarative slide layout in the merged registry.
type DeckLayoutEntry struct {
	ID          string                  `json:"id"`
	Source      string                  `json:"source"`
	SourceLabel string                  `json:"sourceLabel"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Layout      presentations.LayoutDef `json:"layout"`
}

// DeckStarterEntry is one starter deck template in the merged registry.
type DeckStarterEntry struct {
	ID          string                     `json:"id"`
	Source      string                     `json:"source"`
	SourceLabel string                     `json:"sourceLabel"`
	Name        string                     `json:"name"`
	Description string                     `json:"description,omitempty"`
	Theme       string                     `json:"theme,omitempty"`
	Size        string                     `json:"size,omitempty"`
	SlideCount  int                        `json:"slideCount"`
	Slides      []plugins.DeckStarterSlide `json:"slides,omitempty"`
}

// DeckDesignRegistry is the merged catalog of themes, layouts, and starters
// from Edzet Core, enabled plugins, writer packs, and vault packs.
type DeckDesignRegistry struct {
	Themes   []DeckThemeEntry   `json:"themes"`
	Layouts  []DeckLayoutEntry  `json:"layouts"`
	Starters []DeckStarterEntry `json:"starters"`
	Warnings []string           `json:"warnings,omitempty"`
}

// ListDeckDesigns returns the merged deck design catalog from core, enabled
// plugins, user data, and the active vault, optionally filtered by search.
func (w *Workspace) ListDeckDesigns(ctx context.Context, pm *plugins.Manager, search string) DeckDesignRegistry {
	reg := DeckDesignRegistry{
		Themes:   []DeckThemeEntry{},
		Layouts:  []DeckLayoutEntry{},
		Starters: []DeckStarterEntry{},
	}

	seenThemes := map[string]bool{}
	seenLayouts := map[string]bool{}

	// 1. Built-in core themes.
	for _, t := range presentations.BuiltInCoreThemes() {
		id := t.Source
		if id == "" {
			id = "core:" + slugify(t.Name)
		}
		if seenThemes[id] {
			continue
		}
		seenThemes[id] = true
		presentations.SyncThemeV1(&t)
		reg.Themes = append(reg.Themes, DeckThemeEntry{
			ID:          id,
			Source:      "core",
			SourceLabel: "Edzet Core",
			Name:        t.Name,
			Theme:       t,
		})
	}

	// 2. Built-in v2 layout archetypes.
	for _, l := range presentations.BuiltInLayouts() {
		seenLayouts[l.ID] = true
		reg.Layouts = append(reg.Layouts, DeckLayoutEntry{
			ID:          l.ID,
			Source:      "core",
			SourceLabel: "Edzet Core",
			Name:        l.Name,
			Description: l.Description,
			Layout:      l,
		})
	}

	// 3. Plugin, user, and vault packs via plugins.Manager.
	if pm != nil {
		vaultRoot := ""
		if w != nil {
			vaultRoot = w.OpenVaultPath()
		}
		cat := pm.DeckDesigns(vaultRoot)
		reg.Warnings = append(reg.Warnings, cat.Warnings...)

		for _, tp := range cat.Themes {
			if seenThemes[tp.ID] {
				continue
			}
			seenThemes[tp.ID] = true
			reg.Themes = append(reg.Themes, DeckThemeEntry{
				ID:          tp.ID,
				Source:      tp.Source,
				SourceLabel: tp.SourceLabel,
				Name:        tp.Name,
				Description: tp.Description,
				Theme:       themeFromPack(tp),
			})
		}
		for _, lp := range cat.Layouts {
			if seenLayouts[lp.ID] {
				continue
			}
			seenLayouts[lp.ID] = true
			reg.Layouts = append(reg.Layouts, DeckLayoutEntry{
				ID:          lp.ID,
				Source:      lp.Source,
				SourceLabel: lp.SourceLabel,
				Name:        lp.Name,
				Description: lp.Description,
				Layout:      layoutFromPack(lp),
			})
		}
		for _, sp := range cat.Starters {
			reg.Starters = append(reg.Starters, DeckStarterEntry{
				ID:          sp.ID,
				Source:      sp.Source,
				SourceLabel: sp.SourceLabel,
				Name:        sp.Name,
				Description: sp.Description,
				Theme:       sp.Theme,
				Size:        sp.Size,
				SlideCount:  len(sp.Slides),
				Slides:      sp.Slides,
			})
		}
	}

	q := strings.ToLower(strings.TrimSpace(search))
	if q == "" {
		return reg
	}
	match := func(fields ...string) bool {
		for _, f := range fields {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
		return false
	}

	filtered := DeckDesignRegistry{
		Themes:   []DeckThemeEntry{},
		Layouts:  []DeckLayoutEntry{},
		Starters: []DeckStarterEntry{},
		Warnings: reg.Warnings,
	}
	for _, t := range reg.Themes {
		if match(t.ID, t.Name, t.Description, t.SourceLabel, t.Source) {
			filtered.Themes = append(filtered.Themes, t)
		}
	}
	for _, l := range reg.Layouts {
		if match(l.ID, l.Name, l.Description, l.SourceLabel, l.Source) {
			filtered.Layouts = append(filtered.Layouts, l)
		}
	}
	for _, s := range reg.Starters {
		if match(s.ID, s.Name, s.Description, s.SourceLabel, s.Source, s.Theme) {
			filtered.Starters = append(filtered.Starters, s)
		}
	}
	return filtered
}

// ResolveThemeByID looks up a theme in the merged catalog by exact ID or case-insensitive name.
func (w *Workspace) ResolveThemeByID(ctx context.Context, pm *plugins.Manager, id string) (presentations.Theme, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return presentations.Theme{}, false
	}
	reg := w.ListDeckDesigns(ctx, pm, "")
	for _, entry := range reg.Themes {
		if entry.ID == id || strings.EqualFold(entry.ID, id) || strings.EqualFold(entry.Name, id) {
			return entry.Theme, true
		}
	}
	return presentations.Theme{}, false
}

// PickDefaultTheme deterministically picks a non-default theme from the merged
// catalog based on the presentation title, excluding core:edzet when other
// themes are available.
func (w *Workspace) PickDefaultTheme(ctx context.Context, pm *plugins.Manager, title string) presentations.Theme {
	reg := w.ListDeckDesigns(ctx, pm, "")
	var candidates []presentations.Theme
	var fallback presentations.Theme
	for _, entry := range reg.Themes {
		if entry.ID == "core:edzet" {
			fallback = entry.Theme
			continue
		}
		candidates = append(candidates, entry.Theme)
	}
	if len(candidates) == 0 {
		if fallback.Name != "" {
			return fallback
		}
		return presentations.PickThemeForTitle(title, nil)
	}
	return presentations.PickThemeForTitle(title, candidates)
}

// MergedLayouts builds a lookup map of all layouts available for deck:
// built-in archetypes, plugin/user/vault layout packs, and deck-custom layouts.
func (w *Workspace) MergedLayouts(ctx context.Context, pm *plugins.Manager, deck presentations.Deck) map[string]presentations.LayoutDef {
	out := map[string]presentations.LayoutDef{}
	reg := w.ListDeckDesigns(ctx, pm, "")
	for _, l := range reg.Layouts {
		out[l.ID] = l.Layout
	}
	for k, v := range deck.Settings.Layouts {
		if v.ID == "" {
			v.ID = k
		}
		out[k] = v
	}
	return out
}

// SaveUserDeckDesign validates and persists a user deck design pack under
// <appData>/deck-designs/<kind>/<stem>.json.
func (w *Workspace) SaveUserDeckDesign(_ context.Context, pm *plugins.Manager, kind, stem string, raw json.RawMessage) (string, error) {
	if pm == nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "plugin manager is unavailable"}
	}
	return pm.SaveUserDeckDesign(kind, stem, raw)
}

// DeleteUserDeckDesign removes a user deck design pack from <appData>/deck-designs/.
func (w *Workspace) DeleteUserDeckDesign(_ context.Context, pm *plugins.Manager, kind, stem string) error {
	if pm == nil {
		return &model.Error{Code: model.ErrUnavailable, Message: "plugin manager is unavailable"}
	}
	return pm.DeleteUserDeckDesign(kind, stem)
}

func themeFromPack(p plugins.DeckThemePack) presentations.Theme {
	t := presentations.Theme{
		Name:       p.Name,
		Background: p.Background,
		Text:       p.Text,
		Accent:     p.Accent,
		Accent2:    p.Accent2,
		Source:     p.ID,
		Colors:     p.Colors,
	}
	if p.Roles != nil {
		t.Roles = &presentations.ThemeRoles{
			Surface:    p.Roles.Surface,
			OnSurface:  p.Roles.OnSurface,
			SurfaceAlt: p.Roles.SurfaceAlt,
			Primary:    p.Roles.Primary,
			Secondary:  p.Roles.Secondary,
			Emphasis:   p.Roles.Emphasis,
			Muted:      p.Roles.Muted,
			Chart:      p.Roles.Chart,
		}
	}
	if len(p.Variants) > 0 {
		t.Variants = make(map[string]presentations.ThemeRoles, len(p.Variants))
		for k, v := range p.Variants {
			t.Variants[k] = presentations.ThemeRoles{
				Surface:    v.Surface,
				OnSurface:  v.OnSurface,
				SurfaceAlt: v.SurfaceAlt,
				Primary:    v.Primary,
				Emphasis:   v.Emphasis,
				Muted:      v.Muted,
			}
		}
	}
	if p.Type != nil {
		t.Type = &presentations.ThemeType{
			Heading: &presentations.ScriptFont{
				Latin:  p.Type.Heading.Latin,
				Thaana: p.Type.Heading.Thaana,
			},
			Body: &presentations.ScriptFont{
				Latin:  p.Type.Body.Latin,
				Thaana: p.Type.Body.Thaana,
			},
			LineHeight: &presentations.ScriptLineHeight{
				Latin:  p.Type.LineHeight.Latin,
				Thaana: p.Type.LineHeight.Thaana,
			},
		}
	}
	if p.Motif != nil {
		t.Motif = &presentations.ThemeMotif{
			Radius:     p.Motif.Radius,
			Shadow:     p.Motif.Shadow,
			ImageFrame: p.Motif.ImageFrame,
			Card:       p.Motif.Card,
		}
		if p.Motif.Background != "" {
			t.Motif.Background = &presentations.Background{
				Type:  "solid",
				Color: p.Motif.Background,
			}
		}
	}
	presentations.SyncThemeV1(&t)
	return t
}

func layoutFromPack(p plugins.DeckLayoutPack) presentations.LayoutDef {
	def := presentations.LayoutDef{
		ID:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		Slots:       make(map[string]presentations.SlotSpec, len(p.Slots)),
		Regions:     make([]presentations.LayoutRegion, 0, len(p.Regions)),
	}
	for _, s := range p.Slots {
		slotType := s.Kind
		if slotType == "" {
			slotType = "text"
		}
		def.Slots[s.Name] = presentations.SlotSpec{
			Type:     slotType,
			Required: !s.Optional,
		}
	}
	for _, r := range p.Regions {
		def.Regions = append(def.Regions, presentations.LayoutRegion{
			Slot:  r.Slot,
			X:     r.Start,
			Y:     r.Top,
			W:     r.Width,
			H:     r.Height,
			Align: r.Align,
		})
	}
	return def
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
