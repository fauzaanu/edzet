package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"edzet/internal/model"
)

const (
	deckDesignsDirName = "deck-designs"
	deckThemesKind     = "themes"
	deckLayoutsKind    = "layouts"
	deckStartersKind   = "starters"
	maxDeckPackBytes   = 64 << 10
)

var (
	deckStemPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	deckHexColorPattern   = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	deckColorIdentPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)
	deckIconPattern       = regexp.MustCompile(`^[a-z0-9-]{1,48}$`)
	deckFontNamePattern   = regexp.MustCompile(`^[A-Za-z0-9 ,._-]{0,80}$`)
	deckUnsafePatterns    = []string{
		"http://",
		"https://",
		"javascript:",
		"data:",
		"file:",
		"<script",
		"url(",
		"@import",
	}
)

// DeckDesignCatalog is the merged, read-only catalog of slide deck themes,
// declarative layouts and starter decks from core, enabled plugins, user data
// and the active vault.
type DeckDesignCatalog struct {
	Themes   []DeckThemePack   `json:"themes"`
	Layouts  []DeckLayoutPack  `json:"layouts"`
	Starters []DeckStarterPack `json:"starters"`
	Warnings []string          `json:"warnings,omitempty"`
}

// DeckThemeRoles defines semantic color roles for a Theme v2 pack.
type DeckThemeRoles struct {
	Surface    string   `json:"surface,omitempty"`
	OnSurface  string   `json:"onSurface,omitempty"`
	SurfaceAlt string   `json:"surfaceAlt,omitempty"`
	Primary    string   `json:"primary,omitempty"`
	Secondary  string   `json:"secondary,omitempty"`
	Emphasis   string   `json:"emphasis,omitempty"`
	Muted      string   `json:"muted,omitempty"`
	Chart      []string `json:"chart,omitempty"`
}

// DeckThemeVariant defines a slide surface variant (e.g. dark or accent).
type DeckThemeVariant struct {
	Surface    string `json:"surface,omitempty"`
	OnSurface  string `json:"onSurface,omitempty"`
	SurfaceAlt string `json:"surfaceAlt,omitempty"`
	Primary    string `json:"primary,omitempty"`
	Emphasis   string `json:"emphasis,omitempty"`
	Muted      string `json:"muted,omitempty"`
}

// DeckThemeScriptPair holds separate values for Latin and Thaana scripts.
type DeckThemeScriptPair struct {
	Latin  string `json:"latin,omitempty"`
	Thaana string `json:"thaana,omitempty"`
}

// DeckThemeLineHeight holds script-specific line heights.
type DeckThemeLineHeight struct {
	Latin  float64 `json:"latin,omitempty"`
	Thaana float64 `json:"thaana,omitempty"`
}

// DeckThemeType defines typography rules for a Theme v2 pack.
type DeckThemeType struct {
	Heading    DeckThemeScriptPair `json:"heading,omitempty"`
	Body       DeckThemeScriptPair `json:"body,omitempty"`
	Scale      float64             `json:"scale,omitempty"`
	LineHeight DeckThemeLineHeight `json:"lineHeight,omitempty"`
}

// DeckThemeMotif defines the single visual motif for a Theme v2 pack.
type DeckThemeMotif struct {
	Radius     float64 `json:"radius,omitempty"`
	Shadow     string  `json:"shadow,omitempty"`
	ImageFrame string  `json:"imageFrame,omitempty"`
	Card       string  `json:"card,omitempty"`
	Background string  `json:"background,omitempty"`
}

// DeckThemePack is a validated Theme v2 design pack with source provenance.
type DeckThemePack struct {
	ID          string                      `json:"id"`
	Source      string                      `json:"source"`
	SourceLabel string                      `json:"sourceLabel"`
	Name        string                      `json:"name"`
	Description string                      `json:"description,omitempty"`
	Background  string                      `json:"background"`
	Text        string                      `json:"text"`
	Accent      string                      `json:"accent"`
	Accent2     string                      `json:"accent2,omitempty"`
	Colors      map[string]string           `json:"colors,omitempty"`
	Roles       *DeckThemeRoles             `json:"roles,omitempty"`
	Variants    map[string]DeckThemeVariant `json:"variants,omitempty"`
	Type        *DeckThemeType              `json:"type,omitempty"`
	Motif       *DeckThemeMotif             `json:"motif,omitempty"`
}

// DeckLayoutSlot declares one content slot in a declarative slide layout.
type DeckLayoutSlot struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Icon     string `json:"icon,omitempty"`
	Aspect   string `json:"aspect,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// DeckLayoutRegion places a named slot using logical start/top/width/height coordinates.
type DeckLayoutRegion struct {
	Slot   string  `json:"slot"`
	Start  float64 `json:"start"`
	Top    float64 `json:"top"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Align  string  `json:"align,omitempty"`
}

// DeckLayoutPack is a validated declarative slide layout pack with source provenance.
type DeckLayoutPack struct {
	ID          string             `json:"id"`
	Source      string             `json:"source"`
	SourceLabel string             `json:"sourceLabel"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Slots       []DeckLayoutSlot   `json:"slots"`
	Regions     []DeckLayoutRegion `json:"regions"`
}

// DeckStarterItem is a structured card or step item inside a starter slide.
type DeckStarterItem struct {
	Icon  string `json:"icon,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// DeckStarterSlide describes one slide in a starter deck.
type DeckStarterSlide struct {
	Layout   string            `json:"layout"`
	Variant  string            `json:"variant,omitempty"`
	Title    string            `json:"title,omitempty"`
	Subtitle string            `json:"subtitle,omitempty"`
	Stat     string            `json:"stat,omitempty"`
	Body     string            `json:"body,omitempty"`
	Items    []DeckStarterItem `json:"items,omitempty"`
	Notes    string            `json:"notes,omitempty"`
}

// DeckStarterPack is a validated starter deck pack with source provenance.
type DeckStarterPack struct {
	ID          string             `json:"id"`
	Source      string             `json:"source"`
	SourceLabel string             `json:"sourceLabel"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Theme       string             `json:"theme,omitempty"`
	Size        string             `json:"size,omitempty"`
	Slides      []DeckStarterSlide `json:"slides"`
}

// coreDefaultTheme returns the minimal core theme so presentations always work
// even when the slide-design bundled plugin is disabled.
func coreDefaultTheme() DeckThemePack {
	return DeckThemePack{
		ID:          "core:edzet",
		Source:      "core",
		SourceLabel: "Edzet Core",
		Name:        "Edzet Core",
		Description: "Minimal built-in fallback theme.",
		Background:  "#FAF9F6",
		Text:        "#1C1917",
		Accent:      "#0F766E",
		Accent2:     "#B45309",
		Roles: &DeckThemeRoles{
			Surface:    "#FAF9F6",
			OnSurface:  "#1C1917",
			SurfaceAlt: "#F0EDE6",
			Primary:    "#0F766E",
			Secondary:  "#44403C",
			Emphasis:   "#B45309",
			Muted:      "#57534E",
			Chart:      []string{"#0F766E", "#B45309", "#1D4ED8", "#7C3AED", "#BE123C", "#15803D"},
		},
		Variants: map[string]DeckThemeVariant{
			"dark": {
				Surface:    "#1C1917",
				OnSurface:  "#FAF9F6",
				SurfaceAlt: "#292524",
				Primary:    "#2DD4BF",
				Emphasis:   "#F59E0B",
				Muted:      "#A8A29E",
			},
			"accent": {
				Surface:    "#0F766E",
				OnSurface:  "#F0FDFA",
				SurfaceAlt: "#115E59",
				Primary:    "#F0FDFA",
				Emphasis:   "#FDE68A",
				Muted:      "#CCFBF1",
			},
		},
		Type: &DeckThemeType{
			Scale:      1.0,
			LineHeight: DeckThemeLineHeight{Latin: 1.3, Thaana: 1.65},
		},
		Motif: &DeckThemeMotif{
			Radius:     12,
			Shadow:     "soft",
			ImageFrame: "rounded",
			Card:       "tinted",
		},
	}
}

type deckDirStamp struct {
	exists bool
	files  []fileStat
}

func (a deckDirStamp) equal(b deckDirStamp) bool {
	if a.exists != b.exists || len(a.files) != len(b.files) {
		return false
	}
	for i := range a.files {
		if a.files[i] != b.files[i] {
			return false
		}
	}
	return true
}

func statDeckBase(baseDir string) deckDirStamp {
	if baseDir == "" {
		return deckDirStamp{}
	}
	if _, err := os.Stat(baseDir); err != nil {
		return deckDirStamp{}
	}
	stamp := deckDirStamp{exists: true}
	for _, kind := range []string{deckThemesKind, deckLayoutsKind, deckStartersKind} {
		subDir := filepath.Join(baseDir, kind)
		entries, err := os.ReadDir(subDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !hasExtension(entry.Name(), ".json") {
				continue
			}
			if info, err := entry.Info(); err == nil {
				stamp.files = append(stamp.files, fileStat{
					name:    kind + "/" + entry.Name(),
					size:    info.Size(),
					modTime: info.ModTime(),
				})
			}
		}
	}
	return stamp
}

type cachedDeckCatalog struct {
	toolsRev   int64
	deckRev    int64
	hasLocal   bool
	userStamp  deckDirStamp
	vaultStamp deckDirStamp
	catalog    DeckDesignCatalog
}

func cloneDeckCatalog(in DeckDesignCatalog) DeckDesignCatalog {
	out := DeckDesignCatalog{
		Themes:   make([]DeckThemePack, len(in.Themes)),
		Layouts:  make([]DeckLayoutPack, len(in.Layouts)),
		Starters: make([]DeckStarterPack, len(in.Starters)),
		Warnings: slices.Clone(in.Warnings),
	}
	for i, t := range in.Themes {
		t.Colors = maps.Clone(t.Colors)
		if t.Roles != nil {
			roles := *t.Roles
			roles.Chart = slices.Clone(roles.Chart)
			t.Roles = &roles
		}
		t.Variants = maps.Clone(t.Variants)
		if t.Type != nil {
			tp := *t.Type
			t.Type = &tp
		}
		if t.Motif != nil {
			m := *t.Motif
			t.Motif = &m
		}
		out.Themes[i] = t
	}
	for i, l := range in.Layouts {
		l.Slots = slices.Clone(l.Slots)
		l.Regions = slices.Clone(l.Regions)
		out.Layouts[i] = l
	}
	for i, s := range in.Starters {
		if len(s.Slides) > 0 {
			slides := make([]DeckStarterSlide, len(s.Slides))
			for j, sl := range s.Slides {
				sl.Items = slices.Clone(sl.Items)
				slides[j] = sl
			}
			s.Slides = slides
		}
		out.Starters[i] = s
	}
	return out
}

func (s *bundledSet) deckPacks(id string) bundledDeckPacks {
	if s == nil {
		return bundledDeckPacks{}
	}
	s.deckOnce.Do(func() {
		s.decks = make(map[string]bundledDeckPacks, len(s.ids))
		for _, pid := range s.ids {
			manifest := s.manifests[pid].manifest
			label := manifest.Name
			if label == "" {
				label = pid
			}
			prefix := "plugin:" + pid + ":"
			p := Plugin{ID: pid, Name: manifest.Name, Source: SourceBundled, Decks: manifest.Decks}
			var bp bundledDeckPacks
			for _, f := range readBundledDeckFiles(s, p, deckThemesKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckThemePack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					bp.warnings = append(bp.warnings, fmt.Sprintf("%s themes/%s: %v", pid, f.name, err))
					continue
				}
				bp.themes = append(bp.themes, pack)
			}
			for _, f := range readBundledDeckFiles(s, p, deckLayoutsKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckLayoutPack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					bp.warnings = append(bp.warnings, fmt.Sprintf("%s layouts/%s: %v", pid, f.name, err))
					continue
				}
				bp.layouts = append(bp.layouts, pack)
			}
			for _, f := range readBundledDeckFiles(s, p, deckStartersKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckStarterPack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					bp.warnings = append(bp.warnings, fmt.Sprintf("%s starters/%s: %v", pid, f.name, err))
					continue
				}
				bp.starters = append(bp.starters, pack)
			}
			if len(bp.themes) > 0 || len(bp.layouts) > 0 || len(bp.starters) > 0 || len(bp.warnings) > 0 {
				s.decks[pid] = bp
			}
		}
	})
	return s.decks[id]
}

func readBundledDeckFiles(s *bundledSet, p Plugin, kind string) []packFile {
	defaultDir := path.Join("decks", kind)
	var dirs []string
	var files []string
	seenDir := map[string]bool{}
	seenFile := map[string]bool{}
	addEntry := func(entry string) {
		if entry == "" || !validAssetPath(entry) {
			return
		}
		if hasExtension(entry, ".json") {
			if !seenFile[entry] {
				seenFile[entry] = true
				files = append(files, entry)
			}
		} else {
			if !seenDir[entry] {
				seenDir[entry] = true
				dirs = append(dirs, entry)
			}
		}
	}
	addEntry(defaultDir)
	if p.Decks != nil {
		var declared []string
		switch kind {
		case deckThemesKind:
			declared = p.Decks.Themes
		case deckLayoutsKind:
			declared = p.Decks.Layouts
		case deckStartersKind:
			declared = p.Decks.Starters
		}
		for _, entry := range declared {
			addEntry(entry)
		}
	}
	var out []packFile
	seenName := map[string]bool{}
	for _, dir := range dirs {
		entries, err := fs.ReadDir(s.roots[p.ID], dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !hasExtension(entry.Name(), ".json") || seenName[entry.Name()] {
				continue
			}
			data, err := s.read(p.ID, path.Join(dir, entry.Name()))
			if err != nil || len(data) > maxPackFileBytes {
				continue
			}
			seenName[entry.Name()] = true
			out = append(out, packFile{name: entry.Name(), data: data})
		}
	}
	for _, filePath := range files {
		name := path.Base(filePath)
		if seenName[name] {
			continue
		}
		if data, err := s.read(p.ID, filePath); err == nil && len(data) <= maxDeckPackBytes {
			seenName[name] = true
			out = append(out, packFile{name: name, data: data})
		}
	}
	slices.SortFunc(out, func(a, b packFile) int { return strings.Compare(a.name, b.name) })
	return out
}

// DeckDesigns returns the merged read-only catalog of deck themes, layouts and
// starters from core, enabled plugins, user appData, and the given vaultRoot
// (falling back to the active vault if vaultRoot is empty).
func (m *Manager) DeckDesigns(vaultRoot string) DeckDesignCatalog {
	catalog := DeckDesignCatalog{
		Themes:   []DeckThemePack{coreDefaultTheme()},
		Layouts:  []DeckLayoutPack{},
		Starters: []DeckStarterPack{},
	}
	if m == nil {
		return catalog
	}

	vaultRoot = strings.TrimSpace(vaultRoot)
	if vaultRoot == "" {
		vaultRoot = m.activeVault()
	}

	toolsRev := m.ToolsRevision()
	deckRev := m.deckRev.Load()
	var userBase, vaultBase string
	if m.dir != "" {
		userBase = filepath.Join(m.dir, deckDesignsDirName)
	}
	if vaultRoot != "" {
		vaultBase = filepath.Join(vaultRoot, ".edzet", deckDesignsDirName)
	}
	userStamp := statDeckBase(userBase)
	vaultStamp := statDeckBase(vaultBase)

	m.deckCacheMu.Lock()
	if cached, ok := m.deckCache[vaultRoot]; ok &&
		!cached.hasLocal &&
		cached.toolsRev == toolsRev &&
		cached.deckRev == deckRev &&
		cached.userStamp.equal(userStamp) &&
		cached.vaultStamp.equal(vaultStamp) {
		out := cloneDeckCatalog(cached.catalog)
		m.deckCacheMu.Unlock()
		return out
	}
	m.deckCacheMu.Unlock()

	hasLocal := false
	// 1. Enabled bundled & installed plugins.
	if list, err := m.List(); err == nil {
		for _, p := range list {
			if !p.Enabled || p.Error != "" {
				continue
			}
			if p.Source == SourceBundled {
				bp := m.bundled.deckPacks(p.ID)
				catalog.Themes = append(catalog.Themes, bp.themes...)
				catalog.Layouts = append(catalog.Layouts, bp.layouts...)
				catalog.Starters = append(catalog.Starters, bp.starters...)
				catalog.Warnings = append(catalog.Warnings, bp.warnings...)
				continue
			}
			if p.Source == SourceLocal {
				hasLocal = true
			}
			label := p.Name
			if label == "" {
				label = p.ID
			}
			prefix := "plugin:" + p.ID + ":"
			for _, f := range m.readPluginDeckFiles(p, deckThemesKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckThemePack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s themes/%s: %v", p.ID, f.name, err))
					continue
				}
				catalog.Themes = append(catalog.Themes, pack)
			}
			for _, f := range m.readPluginDeckFiles(p, deckLayoutsKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckLayoutPack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s layouts/%s: %v", p.ID, f.name, err))
					continue
				}
				catalog.Layouts = append(catalog.Layouts, pack)
			}
			for _, f := range m.readPluginDeckFiles(p, deckStartersKind) {
				stem := fileStem(f.name)
				pack, err := parseDeckStarterPack(f.data, prefix+stem, "plugin", label)
				if err != nil {
					catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s starters/%s: %v", p.ID, f.name, err))
					continue
				}
				catalog.Starters = append(catalog.Starters, pack)
			}
		}
	}

	// 2. Writer packs (<appData>/deck-designs/{themes,layouts,starters}/*.json).
	if userBase != "" && userStamp.exists {
		loadDiskDeckPacks(userBase, "user:", "user", "User", &catalog)
	}

	// 3. Vault packs (<vaultRoot>/.edzet/deck-designs/{themes,layouts,starters}/*.json).
	if vaultBase != "" && vaultStamp.exists {
		loadDiskDeckPacks(vaultBase, "vault:", "vault", "Vault", &catalog)
	}

	if !hasLocal && m.ToolsRevision() == toolsRev && m.deckRev.Load() == deckRev {
		m.deckCacheMu.Lock()
		if m.deckCache == nil || len(m.deckCache) >= 8 {
			m.deckCache = map[string]cachedDeckCatalog{}
		}
		m.deckCache[vaultRoot] = cachedDeckCatalog{
			toolsRev:   toolsRev,
			deckRev:    deckRev,
			hasLocal:   hasLocal,
			userStamp:  userStamp,
			vaultStamp: vaultStamp,
			catalog:    cloneDeckCatalog(catalog),
		}
		m.deckCacheMu.Unlock()
	}

	return cloneDeckCatalog(catalog)
}

// SaveUserDeckDesign validates and writes a user deck design pack under
// <appData>/deck-designs/<kind>/<stem>.json using os.Root confinement.
// It returns the namespaced ID "user:<stem>".
func (m *Manager) SaveUserDeckDesign(kind, stem string, data []byte) (string, error) {
	if m == nil || strings.TrimSpace(m.dir) == "" {
		return "", failure(model.ErrUnavailable, "plugin manager data directory is unavailable")
	}
	normKind, err := normalizeDeckKind(kind)
	if err != nil {
		return "", err
	}
	stem = strings.TrimSpace(stem)
	if !deckStemPattern.MatchString(stem) {
		return "", invalid("deck design stem %q must be a lowercase slug", stem)
	}
	id := "user:" + stem
	switch normKind {
	case deckThemesKind:
		if _, err := parseDeckThemePack(data, id, "user", "User"); err != nil {
			return "", err
		}
	case deckLayoutsKind:
		if _, err := parseDeckLayoutPack(data, id, "user", "User"); err != nil {
			return "", err
		}
	case deckStartersKind:
		if _, err := parseDeckStarterPack(data, id, "user", "User"); err != nil {
			return "", err
		}
	}

	targetDir := filepath.Join(m.dir, deckDesignsDirName, normKind)
	if err := os.MkdirAll(targetDir, 0700); err != nil {
		return "", failure(model.ErrUnavailable, "could not create deck-designs directory")
	}
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return "", failure(model.ErrUnavailable, "could not open deck-designs directory")
	}
	defer root.Close()

	filename := stem + ".json"
	f, err := root.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", failure(model.ErrUnavailable, "could not write deck design pack")
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return "", failure(model.ErrUnavailable, "could not write deck design pack")
	}
	m.deckRev.Add(1)
	return id, nil
}

// DeleteUserDeckDesign removes a user deck design pack from
// <appData>/deck-designs/<kind>/<stem>.json using os.Root confinement.
func (m *Manager) DeleteUserDeckDesign(kind, stem string) error {
	if m == nil || strings.TrimSpace(m.dir) == "" {
		return failure(model.ErrUnavailable, "plugin manager data directory is unavailable")
	}
	normKind, err := normalizeDeckKind(kind)
	if err != nil {
		return err
	}
	stem = strings.TrimSpace(stem)
	if !deckStemPattern.MatchString(stem) {
		return invalid("deck design stem %q must be a lowercase slug", stem)
	}
	targetDir := filepath.Join(m.dir, deckDesignsDirName, normKind)
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return failure(model.ErrNotFound, "deck design pack not found")
		}
		return failure(model.ErrUnavailable, "could not open deck-designs directory")
	}
	defer root.Close()

	if err := root.Remove(stem + ".json"); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return failure(model.ErrNotFound, "deck design pack not found")
		}
		return failure(model.ErrUnavailable, "could not delete deck design pack")
	}
	m.deckRev.Add(1)
	return nil
}

func normalizeDeckKind(kind string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "theme", deckThemesKind:
		return deckThemesKind, nil
	case "layout", deckLayoutsKind:
		return deckLayoutsKind, nil
	case "starter", deckStartersKind:
		return deckStartersKind, nil
	default:
		return "", invalid("deck design kind %q must be themes, layouts, or starters", kind)
	}
}

func fileStem(filename string) string {
	return strings.TrimSuffix(path.Base(filename), path.Ext(filename))
}

func (m *Manager) readPluginDeckFiles(p Plugin, kind string) []packFile {
	defaultDir := path.Join("decks", kind)
	var dirs []string
	var files []string
	seenDir := map[string]bool{}
	seenFile := map[string]bool{}

	addEntry := func(entry string) {
		if entry == "" || !validAssetPath(entry) {
			return
		}
		if hasExtension(entry, ".json") {
			if !seenFile[entry] {
				seenFile[entry] = true
				files = append(files, entry)
			}
		} else {
			if !seenDir[entry] {
				seenDir[entry] = true
				dirs = append(dirs, entry)
			}
		}
	}

	// Always auto-discover the conventional decks/<kind> directory.
	addEntry(defaultDir)
	if p.Decks != nil {
		var declared []string
		switch kind {
		case deckThemesKind:
			declared = p.Decks.Themes
		case deckLayoutsKind:
			declared = p.Decks.Layouts
		case deckStartersKind:
			declared = p.Decks.Starters
		}
		for _, entry := range declared {
			addEntry(entry)
		}
	}

	var out []packFile
	seenName := map[string]bool{}
	for _, dir := range dirs {
		for _, pf := range m.readPackDir(p, dir, ".json") {
			if !seenName[pf.name] {
				seenName[pf.name] = true
				out = append(out, pf)
			}
		}
	}
	for _, filePath := range files {
		name := path.Base(filePath)
		if seenName[name] {
			continue
		}
		if data, ok := m.readSinglePackFile(p, filePath); ok {
			seenName[name] = true
			out = append(out, packFile{name: name, data: data})
		}
	}
	slices.SortFunc(out, func(a, b packFile) int { return strings.Compare(a.name, b.name) })
	return out
}

func (m *Manager) readSinglePackFile(p Plugin, relPath string) ([]byte, bool) {
	if p.Source == SourceBundled {
		data, err := m.bundled.read(p.ID, relPath)
		if err != nil || len(data) > maxDeckPackBytes {
			return nil, false
		}
		return data, true
	}
	root, err := os.OpenRoot(p.Path)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	f, err := openRegular(root, relPath)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDeckPackBytes+1))
	if err != nil || len(data) > maxDeckPackBytes {
		return nil, false
	}
	return data, true
}

func loadDiskDeckPacks(baseDir, idPrefix, source, sourceLabel string, catalog *DeckDesignCatalog) {
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return
	}
	defer root.Close()

	readSubdir := func(subName string) []packFile {
		sub, err := root.OpenRoot(subName)
		if err != nil {
			return nil
		}
		defer sub.Close()
		entries, err := fs.ReadDir(sub.FS(), ".")
		if err != nil {
			return nil
		}
		var out []packFile
		for _, entry := range entries {
			if entry.IsDir() || !hasExtension(entry.Name(), ".json") {
				continue
			}
			f, err := openRegular(sub, entry.Name())
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, maxDeckPackBytes+1))
			f.Close()
			if err != nil {
				continue
			}
			out = append(out, packFile{name: entry.Name(), data: data})
		}
		slices.SortFunc(out, func(a, b packFile) int { return strings.Compare(a.name, b.name) })
		return out
	}

	for _, f := range readSubdir(deckThemesKind) {
		stem := fileStem(f.name)
		pack, err := parseDeckThemePack(f.data, idPrefix+stem, source, sourceLabel)
		if err != nil {
			catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s themes/%s: %v", source, f.name, err))
			continue
		}
		catalog.Themes = append(catalog.Themes, pack)
	}
	for _, f := range readSubdir(deckLayoutsKind) {
		stem := fileStem(f.name)
		pack, err := parseDeckLayoutPack(f.data, idPrefix+stem, source, sourceLabel)
		if err != nil {
			catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s layouts/%s: %v", source, f.name, err))
			continue
		}
		catalog.Layouts = append(catalog.Layouts, pack)
	}
	for _, f := range readSubdir(deckStartersKind) {
		stem := fileStem(f.name)
		pack, err := parseDeckStarterPack(f.data, idPrefix+stem, source, sourceLabel)
		if err != nil {
			catalog.Warnings = append(catalog.Warnings, fmt.Sprintf("%s starters/%s: %v", source, f.name, err))
			continue
		}
		catalog.Starters = append(catalog.Starters, pack)
	}
}

func validateDeckPackRaw(data []byte) error {
	if len(data) == 0 {
		return invalid("deck design pack is empty")
	}
	if len(data) > maxDeckPackBytes {
		return invalid("deck design pack exceeds 64 KiB")
	}
	if !utf8.Valid(data) {
		return invalid("deck design pack must be valid UTF-8")
	}
	lower := strings.ToLower(string(data))
	for _, bad := range deckUnsafePatterns {
		if strings.Contains(lower, bad) {
			return invalid("deck design pack contains disallowed pattern %q", bad)
		}
	}
	// Only decode into an untyped tree when JSON escape sequences are present
	// (e.g. \u00xx escapes that could conceal a disallowed pattern in raw bytes).
	if bytes.IndexByte(data, '\\') >= 0 {
		var decoded any
		if err := json.Unmarshal(data, &decoded); err != nil {
			return invalid("deck design pack is not valid JSON")
		}
		return checkUnsafeStrings(decoded)
	}
	return nil
}

func checkUnsafeStrings(v any) error {
	switch x := v.(type) {
	case string:
		lower := strings.ToLower(x)
		for _, bad := range deckUnsafePatterns {
			if strings.Contains(lower, bad) {
				return invalid("deck design pack contains disallowed pattern %q", bad)
			}
		}
	case []any:
		for _, item := range x {
			if err := checkUnsafeStrings(item); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, val := range x {
			if err := checkUnsafeStrings(val); err != nil {
				return err
			}
		}
	}
	return nil
}

func validDeckColor(c string) bool {
	c = strings.TrimSpace(c)
	return deckHexColorPattern.MatchString(c) || deckColorIdentPattern.MatchString(c)
}

func validDeckFont(f string) bool {
	f = strings.TrimSpace(f)
	if f == "" {
		return true
	}
	if strings.ContainsAny(f, ";{}") || strings.Contains(strings.ToLower(f), "url(") {
		return false
	}
	return deckFontNamePattern.MatchString(f)
}

func validDeckIcon(icon string) bool {
	if icon == "" {
		return true
	}
	return deckIconPattern.MatchString(icon)
}

func parseDeckThemePack(data []byte, id, source, sourceLabel string) (DeckThemePack, error) {
	if err := validateDeckPackRaw(data); err != nil {
		return DeckThemePack{}, err
	}
	var pack DeckThemePack
	if err := json.Unmarshal(bytes.TrimSpace(data), &pack); err != nil {
		return DeckThemePack{}, invalid("theme pack is not valid JSON")
	}
	pack.ID = id
	pack.Source = source
	pack.SourceLabel = sourceLabel
	pack.Name = strings.TrimSpace(pack.Name)
	if pack.Name == "" || !plainText(pack.Name, 80) {
		return DeckThemePack{}, invalid("theme pack requires a name up to 80 characters")
	}
	if !plainText(pack.Description, 300) {
		return DeckThemePack{}, invalid("theme pack description is too long")
	}
	for label, color := range map[string]string{
		"background": pack.Background,
		"text":       pack.Text,
		"accent":     pack.Accent,
	} {
		if !validDeckColor(color) {
			return DeckThemePack{}, invalid("theme %s color %q is invalid", label, color)
		}
	}
	if pack.Accent2 != "" && !validDeckColor(pack.Accent2) {
		return DeckThemePack{}, invalid("theme accent2 color %q is invalid", pack.Accent2)
	}
	for name, color := range pack.Colors {
		if !deckColorIdentPattern.MatchString(name) || !validDeckColor(color) {
			return DeckThemePack{}, invalid("theme palette entry %q=%q is invalid", name, color)
		}
	}
	if pack.Roles != nil {
		for label, color := range map[string]string{
			"roles.surface":    pack.Roles.Surface,
			"roles.onSurface":  pack.Roles.OnSurface,
			"roles.surfaceAlt": pack.Roles.SurfaceAlt,
			"roles.primary":    pack.Roles.Primary,
			"roles.secondary":  pack.Roles.Secondary,
			"roles.emphasis":   pack.Roles.Emphasis,
			"roles.muted":      pack.Roles.Muted,
		} {
			if color != "" && !validDeckColor(color) {
				return DeckThemePack{}, invalid("theme %s color %q is invalid", label, color)
			}
		}
		for _, c := range pack.Roles.Chart {
			if !validDeckColor(c) {
				return DeckThemePack{}, invalid("theme chart color %q is invalid", c)
			}
		}
	}
	for vName, v := range pack.Variants {
		if !deckColorIdentPattern.MatchString(vName) {
			return DeckThemePack{}, invalid("theme variant %q has an invalid name", vName)
		}
		for label, color := range map[string]string{
			"surface":    v.Surface,
			"onSurface":  v.OnSurface,
			"surfaceAlt": v.SurfaceAlt,
			"primary":    v.Primary,
			"emphasis":   v.Emphasis,
			"muted":      v.Muted,
		} {
			if color != "" && !validDeckColor(color) {
				return DeckThemePack{}, invalid("theme variant %s.%s color %q is invalid", vName, label, color)
			}
		}
	}
	if pack.Type != nil {
		for _, font := range []string{
			pack.Type.Heading.Latin,
			pack.Type.Heading.Thaana,
			pack.Type.Body.Latin,
			pack.Type.Body.Thaana,
		} {
			if !validDeckFont(font) {
				return DeckThemePack{}, invalid("theme font %q is invalid", font)
			}
		}
	}
	if pack.Motif != nil && pack.Motif.Background != "" {
		if strings.ContainsAny(pack.Motif.Background, ";{}") || !plainText(pack.Motif.Background, 200) {
			return DeckThemePack{}, invalid("theme motif background is invalid")
		}
	}
	return pack, nil
}

func parseDeckLayoutPack(data []byte, id, source, sourceLabel string) (DeckLayoutPack, error) {
	if err := validateDeckPackRaw(data); err != nil {
		return DeckLayoutPack{}, err
	}
	var pack DeckLayoutPack
	if err := json.Unmarshal(bytes.TrimSpace(data), &pack); err != nil {
		return DeckLayoutPack{}, invalid("layout pack is not valid JSON")
	}
	pack.ID = id
	pack.Source = source
	pack.SourceLabel = sourceLabel
	pack.Name = strings.TrimSpace(pack.Name)
	if pack.Name == "" || !plainText(pack.Name, 80) {
		return DeckLayoutPack{}, invalid("layout pack requires a name up to 80 characters")
	}
	if !plainText(pack.Description, 300) {
		return DeckLayoutPack{}, invalid("layout pack description is too long")
	}
	if len(pack.Slots) == 0 || len(pack.Regions) == 0 {
		return DeckLayoutPack{}, invalid("layout pack requires at least one slot and region")
	}
	for _, slot := range pack.Slots {
		if strings.TrimSpace(slot.Name) == "" || !validDeckIcon(slot.Icon) {
			return DeckLayoutPack{}, invalid("layout slot %q has invalid name or icon %q", slot.Name, slot.Icon)
		}
	}
	return pack, nil
}

func parseDeckStarterPack(data []byte, id, source, sourceLabel string) (DeckStarterPack, error) {
	if err := validateDeckPackRaw(data); err != nil {
		return DeckStarterPack{}, err
	}
	var pack DeckStarterPack
	if err := json.Unmarshal(bytes.TrimSpace(data), &pack); err != nil {
		return DeckStarterPack{}, invalid("starter pack is not valid JSON")
	}
	pack.ID = id
	pack.Source = source
	pack.SourceLabel = sourceLabel
	pack.Name = strings.TrimSpace(pack.Name)
	if pack.Name == "" || !plainText(pack.Name, 80) {
		return DeckStarterPack{}, invalid("starter pack requires a name up to 80 characters")
	}
	if !plainText(pack.Description, 300) {
		return DeckStarterPack{}, invalid("starter pack description is too long")
	}
	if len(pack.Slides) == 0 {
		return DeckStarterPack{}, invalid("starter pack requires at least one slide")
	}
	for _, slide := range pack.Slides {
		if strings.TrimSpace(slide.Layout) == "" {
			return DeckStarterPack{}, invalid("starter slide requires a layout")
		}
		for _, item := range slide.Items {
			if !validDeckIcon(item.Icon) {
				return DeckStarterPack{}, invalid("starter slide item icon %q is invalid", item.Icon)
			}
		}
	}
	return pack, nil
}
