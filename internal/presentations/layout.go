package presentations

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
)

// SlotSpec describes one declarative slot in a LayoutDef.
type SlotSpec struct {
	Type     string `json:"type" yaml:"type"` // text, image, items, cards, steps, stats, chart, table
	Required bool   `json:"required,omitempty" yaml:"required,omitempty"`
	Min      int    `json:"min,omitempty" yaml:"min,omitempty"`
	Max      int    `json:"max,omitempty" yaml:"max,omitempty"`
}

// LayoutRegion describes a logical region in a 16:9 (1280x720) coordinate frame.
type LayoutRegion struct {
	Slot       string  `json:"slot" yaml:"slot"`
	X          float64 `json:"x" yaml:"x"`
	Y          float64 `json:"y" yaml:"y"`
	W          float64 `json:"w" yaml:"w"`
	H          float64 `json:"h" yaml:"h"`
	Role       string  `json:"role,omitempty" yaml:"role,omitempty"` // display, h1, h2, body, caption, eyebrow, image, chart, table, cards, timeline
	Align      string  `json:"align,omitempty" yaml:"align,omitempty"`
	NoMirror   bool    `json:"noMirror,omitempty" yaml:"noMirror,omitempty"`
}

// LayoutDef defines a declarative v2 slide archetype.
type LayoutDef struct {
	ID          string              `json:"id" yaml:"id"`
	Name        string              `json:"name" yaml:"name"`
	Description string              `json:"description,omitempty" yaml:"description,omitempty"`
	Slots       map[string]SlotSpec `json:"slots" yaml:"slots"`
	Regions     []LayoutRegion      `json:"regions,omitempty" yaml:"regions,omitempty"`
}

// BuiltInLayouts returns all 14 built-in v2 slide archetypes in canonical order.
func BuiltInLayouts() []LayoutDef {
	return []LayoutDef{
		{
			ID: LayoutCover, Name: "Cover", Description: "Opening title slide with optional eyebrow, subtitle, meta and hero visual",
			Slots: map[string]SlotSpec{
				"eyebrow":  {Type: "text", Max: 60},
				"title":    {Type: "text", Required: true, Max: 120},
				"subtitle": {Type: "text", Max: 200},
				"meta":     {Type: "text", Max: 120},
				"image":    {Type: "image"},
			},
			Regions: []LayoutRegion{
				{Slot: "eyebrow", X: 80, Y: 160, W: 720, H: 36, Role: "eyebrow", Align: "start"},
				{Slot: "title", X: 80, Y: 208, W: 760, H: 160, Role: "display", Align: "start"},
				{Slot: "subtitle", X: 80, Y: 384, W: 720, H: 96, Role: "h2", Align: "start"},
				{Slot: "meta", X: 80, Y: 600, W: 720, H: 40, Role: "caption", Align: "start"},
				{Slot: "image", X: 860, Y: 80, W: 340, H: 560, Role: "image"},
			},
		},
		{
			ID: LayoutAgenda, Name: "Agenda", Description: "Numbered agenda list, auto-populated from deck sections when items are omitted",
			Slots: map[string]SlotSpec{
				"title":    {Type: "text", Max: 100},
				"items":    {Type: "items", Min: 1, Max: 8},
				"sections": {Type: "items", Min: 1, Max: 8},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 72, Y: 56, W: 1136, H: 84, Role: "h1", Align: "start"},
				{Slot: "items", X: 72, Y: 168, W: 1136, H: 480, Role: "body", Align: "start"},
			},
		},
		{
			ID: LayoutStatement, Name: "Statement", Description: "High-impact centered statement with optional eyebrow and attribution",
			Slots: map[string]SlotSpec{
				"eyebrow":     {Type: "text", Max: 60},
				"statement":   {Type: "text", Required: true, Max: 220},
				"attribution": {Type: "text", Max: 100},
			},
			Regions: []LayoutRegion{
				{Slot: "eyebrow", X: 140, Y: 170, W: 1000, H: 36, Role: "eyebrow", Align: "center"},
				{Slot: "statement", X: 120, Y: 224, W: 1040, H: 260, Role: "display", Align: "center"},
				{Slot: "attribution", X: 140, Y: 510, W: 1000, H: 44, Role: "caption", Align: "center"},
			},
		},
		{
			ID: LayoutStat, Name: "Stat", Description: "Hero metric callout or row of up to 3 key metrics",
			Slots: map[string]SlotSpec{
				"eyebrow": {Type: "text", Max: 60},
				"title":   {Type: "text", Max: 120},
				"value":   {Type: "text", Required: true, Max: 32},
				"label":   {Type: "text", Required: true, Max: 100},
				"detail":  {Type: "text", Max: 240},
				"stats":   {Type: "stats", Min: 1, Max: 3},
			},
			Regions: []LayoutRegion{
				{Slot: "eyebrow", X: 72, Y: 56, W: 1136, H: 34, Role: "eyebrow", Align: "start"},
				{Slot: "title", X: 72, Y: 96, W: 1136, H: 76, Role: "h1", Align: "start"},
				{Slot: "value", X: 72, Y: 220, W: 1136, H: 150, Role: "display", Align: "start"},
				{Slot: "label", X: 72, Y: 380, W: 900, H: 64, Role: "h2", Align: "start"},
				{Slot: "detail", X: 72, Y: 456, W: 900, H: 140, Role: "body", Align: "start"},
			},
		},
		{
			ID: LayoutQuote, Name: "Quote", Description: "Pull quote with author and role",
			Slots: map[string]SlotSpec{
				"quote":  {Type: "text", Required: true, Max: 360},
				"author": {Type: "text", Max: 100},
				"role":   {Type: "text", Max: 100},
			},
			Regions: []LayoutRegion{
				{Slot: "quote", X: 120, Y: 180, W: 1040, H: 280, Role: "h1", Align: "start"},
				{Slot: "author", X: 120, Y: 488, W: 1040, H: 44, Role: "h2", Align: "start"},
				{Slot: "role", X: 120, Y: 536, W: 1040, H: 36, Role: "caption", Align: "start"},
			},
		},
		{
			ID: LayoutImageStart, Name: "Image Start", Description: "Media on the start side, text on the end side",
			Slots: map[string]SlotSpec{
				"image":   {Type: "image"},
				"eyebrow": {Type: "text", Max: 60},
				"title":   {Type: "text", Required: true, Max: 120},
				"body":    {Type: "text", Max: 600},
			},
			Regions: []LayoutRegion{
				{Slot: "image", X: 64, Y: 56, W: 560, H: 608, Role: "image"},
				{Slot: "eyebrow", X: 664, Y: 72, W: 552, H: 32, Role: "eyebrow", Align: "start"},
				{Slot: "title", X: 664, Y: 112, W: 552, H: 112, Role: "h1", Align: "start"},
				{Slot: "body", X: 664, Y: 240, W: 552, H: 400, Role: "body", Align: "start"},
			},
		},
		{
			ID: LayoutImageEnd, Name: "Image End", Description: "Text on the start side, media on the end side",
			Slots: map[string]SlotSpec{
				"eyebrow": {Type: "text", Max: 60},
				"title":   {Type: "text", Required: true, Max: 120},
				"body":    {Type: "text", Max: 600},
				"image":   {Type: "image"},
			},
			Regions: []LayoutRegion{
				{Slot: "eyebrow", X: 64, Y: 72, W: 552, H: 32, Role: "eyebrow", Align: "start"},
				{Slot: "title", X: 64, Y: 112, W: 552, H: 112, Role: "h1", Align: "start"},
				{Slot: "body", X: 64, Y: 240, W: 552, H: 400, Role: "body", Align: "start"},
				{Slot: "image", X: 656, Y: 56, W: 560, H: 608, Role: "image"},
			},
		},
		{
			ID: LayoutImageFull, Name: "Image Full", Description: "Full-bleed image with overlaid title and subtitle",
			Slots: map[string]SlotSpec{
				"image":    {Type: "image"},
				"eyebrow":  {Type: "text", Max: 60},
				"title":    {Type: "text", Required: true, Max: 120},
				"subtitle": {Type: "text", Max: 200},
			},
			Regions: []LayoutRegion{
				{Slot: "image", X: 0, Y: 0, W: 1280, H: 720, Role: "image", NoMirror: true},
				{Slot: "eyebrow", X: 80, Y: 420, W: 1120, H: 34, Role: "eyebrow", Align: "start"},
				{Slot: "title", X: 80, Y: 462, W: 1120, H: 110, Role: "display", Align: "start"},
				{Slot: "subtitle", X: 80, Y: 580, W: 1000, H: 72, Role: "h2", Align: "start"},
			},
		},
		{
			ID: LayoutCards, Name: "Cards", Description: "Title with 2 to 6 structured cards",
			Slots: map[string]SlotSpec{
				"title":    {Type: "text", Required: true, Max: 120},
				"subtitle": {Type: "text", Max: 180},
				"cards":    {Type: "cards", Required: true, Min: 2, Max: 6},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 64, Y: 48, W: 1152, H: 80, Role: "h1", Align: "start"},
				{Slot: "subtitle", X: 64, Y: 128, W: 1152, H: 40, Role: "caption", Align: "start"},
				{Slot: "cards", X: 64, Y: 188, W: 1152, H: 472, Role: "cards"},
			},
		},
		{
			ID: LayoutComparison, Name: "Comparison", Description: "Side-by-side comparison columns",
			Slots: map[string]SlotSpec{
				"title":      {Type: "text", Required: true, Max: 120},
				"leftTitle":  {Type: "text", Required: true, Max: 80},
				"leftBody":   {Type: "text", Required: true, Max: 500},
				"rightTitle": {Type: "text", Required: true, Max: 80},
				"rightBody":  {Type: "text", Required: true, Max: 500},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 64, Y: 48, W: 1152, H: 84, Role: "h1", Align: "start"},
				{Slot: "leftTitle", X: 64, Y: 164, W: 556, H: 52, Role: "h2", Align: "start"},
				{Slot: "leftBody", X: 64, Y: 224, W: 556, H: 432, Role: "body", Align: "start"},
				{Slot: "rightTitle", X: 660, Y: 164, W: 556, H: 52, Role: "h2", Align: "start"},
				{Slot: "rightBody", X: 660, Y: 224, W: 556, H: 432, Role: "body", Align: "start"},
			},
		},
		{
			ID: LayoutTimeline, Name: "Timeline", Description: "Ordered horizontal timeline of 2 to 6 steps (never mirrored)",
			Slots: map[string]SlotSpec{
				"title": {Type: "text", Required: true, Max: 120},
				"steps": {Type: "steps", Required: true, Min: 2, Max: 6},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 64, Y: 48, W: 1152, H: 84, Role: "h1", Align: "start"},
				{Slot: "steps", X: 64, Y: 200, W: 1152, H: 440, Role: "timeline", NoMirror: true},
			},
		},
		{
			ID: LayoutChartFocus, Name: "Chart Focus", Description: "Chart with headline and takeaway (chart is never mirrored)",
			Slots: map[string]SlotSpec{
				"title":    {Type: "text", Required: true, Max: 120},
				"takeaway": {Type: "text", Max: 240},
				"chart":    {Type: "chart", Required: true},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 64, Y: 48, W: 1152, H: 76, Role: "h1", Align: "start"},
				{Slot: "takeaway", X: 64, Y: 128, W: 1152, H: 48, Role: "caption", Align: "start"},
				{Slot: "chart", X: 64, Y: 192, W: 1152, H: 468, Role: "chart", NoMirror: true},
			},
		},
		{
			ID: LayoutTable, Name: "Table", Description: "Structured data table with title and optional caption",
			Slots: map[string]SlotSpec{
				"title":   {Type: "text", Required: true, Max: 120},
				"caption": {Type: "text", Max: 180},
				"table":   {Type: "table", Required: true},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 64, Y: 48, W: 1152, H: 76, Role: "h1", Align: "start"},
				{Slot: "table", X: 64, Y: 152, W: 1152, H: 460, Role: "table"},
				{Slot: "caption", X: 64, Y: 628, W: 1152, H: 40, Role: "caption", Align: "start"},
			},
		},
		{
			ID: LayoutClosing, Name: "Closing", Description: "Closing slide with call to action and contact details",
			Slots: map[string]SlotSpec{
				"title":    {Type: "text", Required: true, Max: 120},
				"subtitle": {Type: "text", Max: 200},
				"cta":      {Type: "text", Max: 120},
				"contact":  {Type: "text", Max: 160},
			},
			Regions: []LayoutRegion{
				{Slot: "title", X: 100, Y: 200, W: 1080, H: 140, Role: "display", Align: "center"},
				{Slot: "subtitle", X: 140, Y: 356, W: 1000, H: 84, Role: "h2", Align: "center"},
				{Slot: "cta", X: 340, Y: 468, W: 600, H: 60, Role: "h2", Align: "center"},
				{Slot: "contact", X: 140, Y: 564, W: 1000, H: 44, Role: "caption", Align: "center"},
			},
		},
	}
}

var (
	builtInLayoutOnce  sync.Once
	builtInLayoutCache map[string]LayoutDef
)

// builtInLayoutMap returns a read-only shared map of built-in v2 layouts.
func builtInLayoutMap() map[string]LayoutDef {
	builtInLayoutOnce.Do(func() {
		all := BuiltInLayouts()
		m := make(map[string]LayoutDef, len(all))
		for _, l := range all {
			m[l.ID] = l
		}
		builtInLayoutCache = m
	})
	return builtInLayoutCache
}

func isV2Archetype(name string, extra map[string]LayoutDef) bool {
	if _, ok := extra[name]; ok {
		return true
	}
	_, ok := builtInLayoutMap()[name]
	return ok
}

// ValidateSlots validates a slide's slots map against a LayoutDef schema.
func ValidateSlots(layout LayoutDef, slots map[string]any) []string {
	var errs []string
	allowed := make([]string, 0, len(layout.Slots))
	for k := range layout.Slots {
		allowed = append(allowed, k)
	}
	slices.Sort(allowed)

	for k := range slots {
		if _, ok := layout.Slots[k]; !ok {
			errs = append(errs, fmt.Sprintf("layout %q: unknown slot %q (allowed: %s)", layout.ID, k, strings.Join(allowed, ", ")))
		}
	}
	for _, name := range allowed {
		spec := layout.Slots[name]
		val, exists := slots[name]
		if !exists || val == nil {
			if spec.Required {
				errs = append(errs, fmt.Sprintf("layout %q: required slot %q (%s) is missing", layout.ID, name, spec.Type))
			}
			continue
		}
		switch spec.Type {
		case "text":
			s, ok := val.(string)
			if !ok {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q must be a string", layout.ID, name))
				continue
			}
			n := len([]rune(strings.TrimSpace(s)))
			if spec.Required && n == 0 {
				errs = append(errs, fmt.Sprintf("layout %q: required slot %q cannot be empty", layout.ID, name))
			}
			if spec.Min > 0 && n < spec.Min {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q length %d is below minimum %d", layout.ID, name, n, spec.Min))
			}
			if spec.Max > 0 && n > spec.Max {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q length %d exceeds maximum %d", layout.ID, name, n, spec.Max))
			}
		case "items", "cards", "steps", "stats":
			list := toAnySlice(val)
			if list == nil {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q must be an array", layout.ID, name))
				continue
			}
			if spec.Min > 0 && len(list) < spec.Min {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q has %d items, minimum is %d", layout.ID, name, len(list), spec.Min))
			}
			if spec.Max > 0 && len(list) > spec.Max {
				errs = append(errs, fmt.Sprintf("layout %q: slot %q has %d items, maximum is %d", layout.ID, name, len(list), spec.Max))
			}
		}
	}
	return errs
}

// ResolveLayout resolves a v2 declarative slide into concrete positioned
// Elements for the deck's canvas size, theme, and detected script direction.
func ResolveLayout(deck Deck, slide Slide, extraLayouts map[string]LayoutDef) []Element {
	rt := ResolveTheme(deck.Settings.Theme)
	roles := resolveSlideVariantWith(deck, slide, rt)
	return resolveLayoutWith(deck, slide, extraLayouts, rt, roles)
}

func resolveLayoutWith(deck Deck, slide Slide, extraLayouts map[string]LayoutDef, rt ResolvedTheme, roles ResolvedRoles) []Element {
	def, ok := lookupLayout(slide.Layout, extraLayouts)
	if !ok {
		// Fall back to returning slide elements directly.
		return slices.Clone(slide.Elements)
	}

	width, _ := Dimensions(deck.Settings.Size)
	scaleX := width / 1280.0
	rtl := detectSlideRTL(slide)

	slots := slide.Slots
	// Auto-populate agenda items from deck.Settings.Sections when omitted.
	if def.ID == LayoutAgenda && (slots == nil || slots["items"] == nil) {
		if slots != nil && slots["sections"] != nil {
			slots = cloneMap(slots)
			slots["items"] = slots["sections"]
		} else if len(deck.Settings.Sections) > 0 {
			slots = cloneMap(slots)
			if slots == nil {
				slots = map[string]any{}
			}
			items := make([]any, 0, len(deck.Settings.Sections))
			for _, sec := range deck.Settings.Sections {
				items = append(items, sec.Title)
			}
			slots["items"] = items
		}
	}

	// Collect pinned elements from slide.Elements to preserve on top.
	var pinned []Element
	for _, el := range slide.Elements {
		if el.Pinned {
			pinned = append(pinned, el)
		}
	}

	var out []Element
	scale := rt.Type.Scale
	mirror := func(x, w float64, noMirror bool) float64 {
		sx, sw := x*scaleX, w*scaleX
		if rtl && !noMirror {
			return math.Round((width - (sx + sw)) * 100) / 100
		}
		return math.Round(sx*100) / 100
	}
	sw := func(w float64) float64 { return math.Round(w*scaleX*100) / 100 }

	for _, reg := range def.Regions {
		val := slots[reg.Slot]
		x := mirror(reg.X, reg.W, reg.NoMirror)
		w := sw(reg.W)

		switch reg.Role {
		case "image":
			src, alt := extractImageSlot(val)
			if src != "" {
				out = append(out, Element{
					ID: reg.Slot, Type: ElementImage, Placeholder: reg.Slot,
					X: x, Y: reg.Y, W: w, H: reg.H,
					Src: src, Alt: alt, Fit: "cover", Frame: rt.Motif.ImageFrame,
					Radius: rt.Motif.Radius,
				})
			} else if def.ID != LayoutCover {
				// Empty image slot renders a finished theme motif, never a broken box.
				out = append(out,
					Element{
						ID: reg.Slot + "-motif", Type: ElementShape, Shape: "roundRect",
						X: x, Y: reg.Y, W: w, H: reg.H,
						Radius: rt.Motif.Radius, Shadow: rt.Motif.Shadow,
						Style: &Style{Fill: roles.SurfaceAlt, Stroke: roles.Primary, StrokeWidth: 1},
					},
					Element{
						ID: reg.Slot + "-icon", Type: ElementIcon, Icon: "image",
						X: math.Round((x+w/2-24)*100) / 100, Y: math.Round((reg.Y+reg.H/2-24)*100) / 100, W: 48, H: 48,
						Style: &Style{Color: roles.Muted},
					},
				)
			}

		case "cards":
			cards := toAnySlice(val)
			if len(cards) == 0 {
				continue
			}
			out = append(out, resolveCards(cards, reg, width, scaleX, rtl, roles, rt)...)

		case "timeline":
			steps := toAnySlice(val)
			if len(steps) == 0 {
				continue
			}
			out = append(out, resolveTimeline(steps, reg, scaleX, roles, rt)...)

		case "chart":
			if ch := extractChartSlot(val); ch != nil {
				out = append(out, Element{
					ID: reg.Slot, Type: ElementChart, Placeholder: reg.Slot,
					X: x, Y: reg.Y, W: w, H: reg.H, Chart: ch,
				})
			}

		case "table":
			if tbl := extractTableSlot(val); len(tbl) > 0 {
				out = append(out, Element{
					ID: reg.Slot, Type: ElementTable, Placeholder: reg.Slot,
					X: x, Y: reg.Y, W: w, H: reg.H, Table: tbl,
				})
			}

		default:
			text := extractTextSlot(val)
			if text == "" {
				continue
			}
			st := styleForRole(reg.Role, reg.Align, roles, scale)
			out = append(out, Element{
				ID: reg.Slot, Type: ElementText, Placeholder: reg.Slot,
				X: x, Y: reg.Y, W: w, H: reg.H,
				Text: text, Style: st,
			})
		}
	}

	// Preserve non-pinned explicit elements if no slots were provided, plus always append pinned elements.
	if len(slide.Slots) == 0 && len(out) == 0 {
		out = append(out, slide.Elements...)
	} else {
		out = append(out, pinned...)
	}
	return out
}

func resolveCards(cards []any, reg LayoutRegion, canvasW, scaleX float64, rtl bool, roles ResolvedRoles, rt ResolvedTheme) []Element {
	n := len(cards)
	cols := n
	rows := 1
	if n > 3 {
		cols = (n + 1) / 2
		rows = 2
	}
	gap := 24.0 * scaleX
	totalW := reg.W * scaleX
	cardW := (totalW - gap*float64(cols-1)) / float64(cols)
	cardH := (reg.H - 24.0*float64(rows-1)) / float64(rows)
	startX := reg.X * scaleX

	var out []Element
	for i, item := range cards {
		r := i / cols
		c := i % cols
		cx := startX + float64(c)*(cardW+gap)
		if rtl {
			cx = canvasW - (cx + cardW)
		}
		cy := reg.Y + float64(r)*(cardH+24.0)
		cx = math.Round(cx*100) / 100
		cw := math.Round(cardW*100) / 100
		ch := math.Round(cardH*100) / 100

		cardStyle := &Style{Fill: roles.SurfaceAlt}
		if rt.Motif.Card == "outline" {
			cardStyle = &Style{Fill: roles.Surface, Stroke: roles.Muted, StrokeWidth: 1.5}
		}
		out = append(out, Element{
			ID: fmt.Sprintf("card-%d-bg", i+1), Type: ElementShape, Shape: "roundRect",
			X: cx, Y: cy, W: cw, H: ch, Radius: rt.Motif.Radius, Shadow: rt.Motif.Shadow,
			Style: cardStyle,
		})

		m, _ := item.(map[string]any)
		title, _ := m["title"].(string)
		body, _ := m["body"].(string)
		icon, _ := m["icon"].(string)
		if title == "" && body == "" {
			if s, ok := item.(string); ok {
				title = s
			}
		}
		pad := 20.0
		topY := cy + pad
		if icon != "" {
			ix := cx + pad
			if rtl {
				ix = cx + cw - pad - 28
			}
			out = append(out, Element{
				ID: fmt.Sprintf("card-%d-icon", i+1), Type: ElementIcon, Icon: icon,
				X: math.Round(ix*100) / 100, Y: topY, W: 28, H: 28,
				Style: &Style{Color: roles.Primary},
			})
			topY += 40
		}
		if title != "" {
			out = append(out, Element{
				ID: fmt.Sprintf("card-%d-title", i+1), Type: ElementText,
				X: cx + pad, Y: topY, W: cw - 2*pad, H: 40,
				Text:  title,
				Style: &Style{FontSize: rt.Type.Scale.H2 - 4, Bold: true, Color: roles.OnSurface, Align: "start"},
			})
			topY += 46
		}
		if body != "" {
			out = append(out, Element{
				ID: fmt.Sprintf("card-%d-body", i+1), Type: ElementText,
				X: cx + pad, Y: topY, W: cw - 2*pad, H: math.Max(40, cy+ch-topY-pad),
				Text:  body,
				Style: &Style{FontSize: rt.Type.Scale.Body - 2, Color: roles.Muted, Align: "start"},
			})
		}
	}
	return out
}

func resolveTimeline(steps []any, reg LayoutRegion, scaleX float64, roles ResolvedRoles, rt ResolvedTheme) []Element {
	n := len(steps)
	totalW := reg.W * scaleX
	startX := reg.X * scaleX
	stepW := totalW / float64(n)
	lineY := reg.Y + 64

	out := []Element{
		{
			ID: "timeline-axis", Type: ElementLine,
			X: math.Round(startX*100) / 100, Y: lineY, W: math.Round(totalW*100) / 100, H: 0,
			Style: &Style{Stroke: roles.Primary, StrokeWidth: 3},
		},
	}
	for i, item := range steps {
		sx := startX + float64(i)*stepW
		cx := sx + stepW/2
		m, _ := item.(map[string]any)
		date, _ := m["date"].(string)
		title, _ := m["title"].(string)
		detail, _ := m["detail"].(string)
		if title == "" {
			if s, ok := item.(string); ok {
				title = s
			}
		}
		out = append(out, Element{
			ID: fmt.Sprintf("step-%d-dot", i+1), Type: ElementShape, Shape: "ellipse",
			X: math.Round((cx-10)*100) / 100, Y: lineY - 10, W: 20, H: 20,
			Style: &Style{Fill: roles.Primary},
		})
		if date != "" {
			out = append(out, Element{
				ID: fmt.Sprintf("step-%d-date", i+1), Type: ElementText,
				X: math.Round((sx+8)*100) / 100, Y: reg.Y, W: math.Round((stepW-16)*100) / 100, H: 36,
				Text:  date,
				Style: &Style{FontSize: rt.Type.Scale.Caption, Bold: true, Color: roles.Primary, Align: "center"},
			})
		}
		if title != "" {
			out = append(out, Element{
				ID: fmt.Sprintf("step-%d-title", i+1), Type: ElementText,
				X: math.Round((sx+8)*100) / 100, Y: lineY + 28, W: math.Round((stepW-16)*100) / 100, H: 48,
				Text:  title,
				Style: &Style{FontSize: rt.Type.Scale.Body, Bold: true, Color: roles.OnSurface, Align: "center"},
			})
		}
		if detail != "" {
			out = append(out, Element{
				ID: fmt.Sprintf("step-%d-detail", i+1), Type: ElementText,
				X: math.Round((sx+8)*100) / 100, Y: lineY + 84, W: math.Round((stepW-16)*100) / 100, H: 180,
				Text:  detail,
				Style: &Style{FontSize: rt.Type.Scale.Caption + 2, Color: roles.Muted, Align: "center"},
			})
		}
	}
	return out
}

func styleForRole(role, align string, roles ResolvedRoles, scale *TypeScale) *Style {
	if align == "" {
		align = "start"
	}
	switch role {
	case "display":
		return &Style{FontSize: scale.Display, Bold: true, Color: roles.OnSurface, Align: align}
	case "h1":
		return &Style{FontSize: scale.H1, Bold: true, Color: roles.OnSurface, Align: align}
	case "h2":
		return &Style{FontSize: scale.H2, Bold: true, Color: roles.OnSurface, Align: align}
	case "eyebrow":
		return &Style{FontSize: scale.Caption, Bold: true, Color: roles.Primary, Align: align}
	case "caption":
		return &Style{FontSize: scale.Caption, Color: roles.Muted, Align: align}
	default:
		return &Style{FontSize: scale.Body, Color: roles.OnSurface, Align: align}
	}
}

func lookupLayout(id string, extra map[string]LayoutDef) (LayoutDef, bool) {
	if extra != nil {
		if l, ok := extra[id]; ok {
			return l, true
		}
	}
	l, ok := builtInLayoutMap()[id]
	return l, ok
}

func detectSlideRTL(slide Slide) bool {
	if title := SlideTitle(slide); title != "" {
		if HasThaana(title) || IsRTL(title) {
			return true
		}
	}
	for _, v := range slide.Slots {
		if s, ok := v.(string); ok && HasThaana(s) {
			return true
		}
	}
	for _, el := range slide.Elements {
		if el.Type == ElementText && HasThaana(el.Text) {
			return true
		}
	}
	return false
}

func toAnySlice(v any) []any {
	if v == nil {
		return nil
	}
	switch s := v.(type) {
	case []any:
		return s
	case []string:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out
	}
	return nil
}

func extractTextSlot(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var lines []string
		for i, item := range t {
			switch it := item.(type) {
			case string:
				lines = append(lines, fmt.Sprintf("%d. %s", i+1, it))
			case map[string]any:
				title, _ := it["title"].(string)
				detail, _ := it["detail"].(string)
				if detail != "" {
					lines = append(lines, fmt.Sprintf("%d. **%s** — %s", i+1, title, detail))
				} else if title != "" {
					lines = append(lines, fmt.Sprintf("%d. %s", i+1, title))
				}
			}
		}
		return strings.Join(lines, "\n")
	case []string:
		var lines []string
		for i, item := range t {
			lines = append(lines, fmt.Sprintf("%d. %s", i+1, item))
		}
		return strings.Join(lines, "\n")
	}
	return ""
}

func extractImageSlot(v any) (src, alt string) {
	switch t := v.(type) {
	case string:
		return t, ""
	case map[string]any:
		src, _ = t["src"].(string)
		alt, _ = t["alt"].(string)
		return src, alt
	}
	return "", ""
}

func extractChartSlot(v any) *Chart {
	if v == nil {
		return nil
	}
	if ch, ok := v.(*Chart); ok {
		return ch
	}
	if ch, ok := v.(Chart); ok {
		return &ch
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var ch Chart
	if err := json.Unmarshal(b, &ch); err != nil || ch.Type == "" {
		return nil
	}
	return &ch
}

func extractTableSlot(v any) [][]string {
	if v == nil {
		return nil
	}
	if tbl, ok := v.([][]string); ok {
		return tbl
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var tbl [][]string
	if err := json.Unmarshal(b, &tbl); err != nil {
		return nil
	}
	return tbl
}
