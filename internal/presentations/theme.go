package presentations

import (
	"fmt"
	"hash/fnv"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ResolvedRoles holds concrete #rrggbb hex colors for every semantic role.
type ResolvedRoles struct {
	Surface    string   `json:"surface"`
	OnSurface  string   `json:"onSurface"`
	SurfaceAlt string   `json:"surfaceAlt"`
	Primary    string   `json:"primary"`
	Secondary  string   `json:"secondary"`
	Emphasis   string   `json:"emphasis"`
	Muted      string   `json:"muted"`
	Chart      []string `json:"chart"`
}

// ResolvedTheme holds the fully resolved base roles, variants, type, and motif.
type ResolvedTheme struct {
	Name     string                   `json:"name"`
	Roles    ResolvedRoles            `json:"roles"`
	Variants map[string]ResolvedRoles `json:"variants"`
	Type     ThemeType                `json:"type"`
	Motif    ThemeMotif               `json:"motif"`
}

// SyncThemeV1 copies resolved base v2 roles/type back into v1 theme fields so
// older builds still draw the deck with matching colors and fonts.
func SyncThemeV1(t *Theme) {
	if t == nil {
		return
	}
	r := ResolveVariant(*t, "")
	if r.Surface != "" {
		t.Background = r.Surface
	}
	if r.OnSurface != "" {
		t.Text = r.OnSurface
	}
	if r.Primary != "" {
		t.Accent = r.Primary
	}
	if r.Secondary != "" {
		t.Accent2 = r.Secondary
	}
	if t.Type != nil {
		if t.Type.Heading != nil && t.HeadingFont == "" && t.Type.Heading.Latin != "" {
			t.HeadingFont = t.Type.Heading.Latin
		}
		if t.Type.Body != nil && t.BodyFont == "" && t.Type.Body.Latin != "" {
			t.BodyFont = t.Type.Body.Latin
		}
	}
}

// ResolveTheme resolves a v1 or v2 Theme into concrete roles, derived variants
// (dark, accent), typography scale, and motif defaults.
func ResolveTheme(t Theme) ResolvedTheme {
	base := resolveBaseRoles(t)
	variants := map[string]ResolvedRoles{
		"default": base,
	}
	// Auto-derive dark and accent variants when absent.
	variants["dark"] = deriveDarkVariant(base)
	variants["accent"] = deriveAccentVariant(base)
	for name, ov := range t.Variants {
		variants[name] = applyRoleOverrides(t, base, ov)
	}

	tt := ThemeType{
		Heading:    &ScriptFont{Latin: t.HeadingFont},
		Body:       &ScriptFont{Latin: t.BodyFont},
		Scale:      &TypeScale{Display: 56, H1: 40, H2: 28, Body: 22, Caption: 15},
		LineHeight: &ScriptLineHeight{Latin: 1.35, Thaana: 1.65},
	}
	if t.Type != nil {
		if t.Type.Heading != nil {
			if t.Type.Heading.Latin != "" {
				tt.Heading.Latin = t.Type.Heading.Latin
			}
			if t.Type.Heading.Thaana != "" {
				tt.Heading.Thaana = t.Type.Heading.Thaana
			}
		}
		if t.Type.Body != nil {
			if t.Type.Body.Latin != "" {
				tt.Body.Latin = t.Type.Body.Latin
			}
			if t.Type.Body.Thaana != "" {
				tt.Body.Thaana = t.Type.Body.Thaana
			}
		}
		if t.Type.Scale != nil {
			if t.Type.Scale.Display > 0 {
				tt.Scale.Display = t.Type.Scale.Display
			}
			if t.Type.Scale.H1 > 0 {
				tt.Scale.H1 = t.Type.Scale.H1
			}
			if t.Type.Scale.H2 > 0 {
				tt.Scale.H2 = t.Type.Scale.H2
			}
			if t.Type.Scale.Body > 0 {
				tt.Scale.Body = t.Type.Scale.Body
			}
			if t.Type.Scale.Caption > 0 {
				tt.Scale.Caption = t.Type.Scale.Caption
			}
		}
		if t.Type.LineHeight != nil {
			if t.Type.LineHeight.Latin > 0 {
				tt.LineHeight.Latin = t.Type.LineHeight.Latin
			}
			if t.Type.LineHeight.Thaana > 0 {
				tt.LineHeight.Thaana = t.Type.LineHeight.Thaana
			}
		}
	}

	motif := ThemeMotif{
		Radius:     12,
		Shadow:     "soft",
		ImageFrame: "rounded",
		Card:       "tint",
	}
	if t.Motif != nil {
		if t.Motif.Radius > 0 {
			motif.Radius = t.Motif.Radius
		}
		if t.Motif.Shadow != "" {
			motif.Shadow = t.Motif.Shadow
		}
		if t.Motif.ImageFrame != "" {
			motif.ImageFrame = t.Motif.ImageFrame
		}
		if t.Motif.Card != "" {
			motif.Card = t.Motif.Card
		}
		motif.Background = t.Motif.Background
	}

	return ResolvedTheme{
		Name:     t.Name,
		Roles:    base,
		Variants: variants,
		Type:     tt,
		Motif:    motif,
	}
}

// ResolveVariant resolves a theme variant ("", "default", "dark", "accent", or custom).
func ResolveVariant(t Theme, variant string) ResolvedRoles {
	rt := ResolveTheme(t)
	if variant == "" || variant == "default" {
		return rt.Roles
	}
	if r, ok := rt.Variants[variant]; ok {
		return r
	}
	return rt.Roles
}

// ResolveSlideVariant resolves the effective variant for a slide, falling back
// to its section's variant and then the theme's base roles.
func ResolveSlideVariant(deck Deck, slide Slide) ResolvedRoles {
	return resolveSlideVariantWith(deck, slide, ResolveTheme(deck.Settings.Theme))
}

func resolveSlideVariantWith(deck Deck, slide Slide, rt ResolvedTheme) ResolvedRoles {
	variant := slide.Variant
	if variant == "" && slide.Section != "" {
		for _, sec := range deck.Settings.Sections {
			if sec.ID == slide.Section && sec.Variant != "" {
				variant = sec.Variant
				break
			}
		}
	}
	if variant == "" || variant == "default" {
		return rt.Roles
	}
	if r, ok := rt.Variants[variant]; ok {
		return r
	}
	return rt.Roles
}

// ResolveColor resolves a hex color, a theme palette alias, or a semantic role
// name to a normalized #rrggbb string. Returns fallback if unrecognized.
func ResolveColor(t Theme, roles ResolvedRoles, value, fallback string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return fallback
	}
	if hex, ok := normalizeHex(v); ok {
		return hex
	}
	// Check semantic role names.
	switch strings.ToLower(v) {
	case "surface":
		return roles.Surface
	case "onsurface", "on-surface", "text":
		return roles.OnSurface
	case "surfacealt", "surface-alt":
		return roles.SurfaceAlt
	case "primary", "accent":
		return roles.Primary
	case "secondary", "accent2":
		return roles.Secondary
	case "emphasis":
		return roles.Emphasis
	case "muted":
		return roles.Muted
	}
	// Check palette aliases in theme.Colors.
	if t.Colors != nil {
		if raw, ok := t.Colors[v]; ok {
			if hex, ok := normalizeHex(raw); ok {
				return hex
			}
		}
	}
	return fallback
}

func resolveToken(t Theme, raw, fallback string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fallback
	}
	if hex, ok := normalizeHex(v); ok {
		return hex
	}
	if t.Colors != nil {
		if c, ok := t.Colors[v]; ok {
			if hex, ok := normalizeHex(c); ok {
				return hex
			}
		}
	}
	return fallback
}

func resolveBaseRoles(t Theme) ResolvedRoles {
	bg := resolveToken(t, t.Background, "#ffffff")
	txt := resolveToken(t, t.Text, "#1f2328")
	acc := resolveToken(t, t.Accent, "#0f766e")
	acc2 := resolveToken(t, t.Accent2, "#b45309")
	if t.Accent2 == "" {
		acc2 = acc
	}

	r := ResolvedRoles{
		Surface:   bg,
		OnSurface: txt,
		Primary:   acc,
		Secondary: acc2,
		Emphasis:  acc2,
	}
	if t.Roles != nil {
		r.Surface = resolveToken(t, t.Roles.Surface, r.Surface)
		r.OnSurface = resolveToken(t, t.Roles.OnSurface, r.OnSurface)
		r.Primary = resolveToken(t, t.Roles.Primary, r.Primary)
		r.Secondary = resolveToken(t, t.Roles.Secondary, r.Secondary)
		r.Emphasis = resolveToken(t, t.Roles.Emphasis, r.Secondary)
		if t.Roles.SurfaceAlt != "" {
			r.SurfaceAlt = resolveToken(t, t.Roles.SurfaceAlt, "")
		}
		if t.Roles.Muted != "" {
			r.Muted = resolveToken(t, t.Roles.Muted, "")
		}
		for _, c := range t.Roles.Chart {
			if hex := resolveToken(t, c, ""); hex != "" {
				r.Chart = append(r.Chart, hex)
			}
		}
	}
	if r.SurfaceAlt == "" {
		r.SurfaceAlt = blendHex(r.Surface, r.OnSurface, 0.08)
	}
	if r.Muted == "" {
		r.Muted = blendHex(r.OnSurface, r.Surface, 0.42)
	}
	if len(r.Chart) == 0 {
		r.Chart = []string{r.Primary, r.Secondary, "#2563eb", "#7c3aed", "#059669", "#dc2626"}
	}
	return r
}

func applyRoleOverrides(t Theme, base ResolvedRoles, ov ThemeRoles) ResolvedRoles {
	out := base
	if ov.Surface != "" {
		out.Surface = resolveToken(t, ov.Surface, out.Surface)
	}
	if ov.OnSurface != "" {
		out.OnSurface = resolveToken(t, ov.OnSurface, out.OnSurface)
	}
	if ov.SurfaceAlt != "" {
		out.SurfaceAlt = resolveToken(t, ov.SurfaceAlt, out.SurfaceAlt)
	}
	if ov.Primary != "" {
		out.Primary = resolveToken(t, ov.Primary, out.Primary)
	}
	if ov.Secondary != "" {
		out.Secondary = resolveToken(t, ov.Secondary, out.Secondary)
	}
	if ov.Emphasis != "" {
		out.Emphasis = resolveToken(t, ov.Emphasis, out.Emphasis)
	}
	if ov.Muted != "" {
		out.Muted = resolveToken(t, ov.Muted, out.Muted)
	}
	if len(ov.Chart) > 0 {
		out.Chart = nil
		for _, c := range ov.Chart {
			if hex := resolveToken(t, c, ""); hex != "" {
				out.Chart = append(out.Chart, hex)
			}
		}
	}
	return out
}

func deriveDarkVariant(base ResolvedRoles) ResolvedRoles {
	return ResolvedRoles{
		Surface:    "#0f172a",
		OnSurface:  "#f8fafc",
		SurfaceAlt: "#1e293b",
		Primary:    lightenHex(base.Primary, 0.35),
		Secondary:  lightenHex(base.Secondary, 0.35),
		Emphasis:   lightenHex(base.Emphasis, 0.35),
		Muted:      "#94a3b8",
		Chart:      base.Chart,
	}
}

func deriveAccentVariant(base ResolvedRoles) ResolvedRoles {
	onAcc := "#ffffff"
	if relativeLuminance(base.Primary) > 0.45 {
		onAcc = "#0f172a"
	}
	return ResolvedRoles{
		Surface:    base.Primary,
		OnSurface:  onAcc,
		SurfaceAlt: blendHex(base.Primary, onAcc, 0.14),
		Primary:    onAcc,
		Secondary:  base.Secondary,
		Emphasis:   base.Secondary,
		Muted:      blendHex(onAcc, base.Primary, 0.3),
		Chart:      base.Chart,
	}
}

// --- SafePaint validation ---

var iconNameRe = regexp.MustCompile(`^[a-z0-9-]+$`)

// ValidateIconName reports whether name is a safe Lucide icon identifier.
func ValidateIconName(name string) error {
	if !iconNameRe.MatchString(name) {
		return fmt.Errorf("invalid icon name %q: must match ^[a-z0-9-]+$", name)
	}
	return nil
}

// ValidateAssetPath reports whether src is a safe local vault asset path.
func ValidateAssetPath(src string) error {
	s := strings.TrimSpace(src)
	if s == "" {
		return nil
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "javascript:") {
		return fmt.Errorf("remote or inline URL not allowed in asset path: %q", src)
	}
	clean := path.Clean(strings.ReplaceAll(s, "\\", "/"))
	if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
		return fmt.Errorf("path traversal not allowed in asset path: %q", src)
	}
	if !strings.HasPrefix(clean, "assets/") {
		return fmt.Errorf("asset path must live under assets/: %q", src)
	}
	return nil
}

// ValidateColor reports whether value is a safe hex color, role name, or theme alias.
func ValidateColor(t Theme, value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	if strings.ContainsAny(v, ";{}()<>") {
		return fmt.Errorf("raw CSS not allowed in color: %q", value)
	}
	if _, ok := normalizeHex(v); ok {
		return nil
	}
	switch strings.ToLower(v) {
	case "surface", "onsurface", "on-surface", "text", "surfacealt", "surface-alt",
		"primary", "accent", "secondary", "accent2", "emphasis", "muted":
		return nil
	}
	if t.Colors != nil {
		if _, ok := t.Colors[v]; ok {
			return nil
		}
	}
	return fmt.Errorf("unknown color or role %q", value)
}

// ValidateBackground validates a Background struct against SafePaint rules.
func ValidateBackground(t Theme, bg *Background) error {
	if bg == nil {
		return nil
	}
	switch bg.Type {
	case "", "solid":
		if bg.Color != "" {
			if err := ValidateColor(t, bg.Color); err != nil {
				return err
			}
		}
	case "gradient":
		if len(bg.Stops) < 2 {
			return fmt.Errorf("gradient background requires at least 2 stops")
		}
		if math.IsNaN(bg.Angle) || math.IsInf(bg.Angle, 0) {
			return fmt.Errorf("gradient angle must be finite")
		}
		for _, stop := range bg.Stops {
			if err := ValidateColor(t, stop); err != nil {
				return fmt.Errorf("gradient stop: %w", err)
			}
		}
	case "image":
		if err := ValidateAssetPath(bg.Src); err != nil {
			return err
		}
		if bg.Scrim != nil {
			if bg.Scrim.Opacity < 0 || bg.Scrim.Opacity > 1 {
				return fmt.Errorf("scrim opacity %.2f must be in [0, 1]", bg.Scrim.Opacity)
			}
			if err := ValidateColor(t, bg.Scrim.Color); err != nil {
				return fmt.Errorf("scrim color: %w", err)
			}
		}
	default:
		return fmt.Errorf("unsupported background type %q", bg.Type)
	}
	return nil
}

// ValidateDeckPaint validates all backgrounds, icons, and asset paths in a deck.
func ValidateDeckPaint(deck Deck) []error {
	var errs []error
	t := deck.Settings.Theme
	if t.Motif != nil && t.Motif.Background != nil {
		if err := ValidateBackground(t, t.Motif.Background); err != nil {
			errs = append(errs, err)
		}
	}
	for i, s := range deck.Slides {
		if bg := s.EffectiveBackground(); bg != nil {
			if err := ValidateBackground(t, bg); err != nil {
				errs = append(errs, fmt.Errorf("slide %d (%s): %w", i+1, s.ID, err))
			}
		}
		for _, el := range s.Elements {
			if el.Type == ElementIcon && el.Icon != "" {
				if err := ValidateIconName(el.Icon); err != nil {
					errs = append(errs, fmt.Errorf("slide %d element %s: %w", i+1, el.ID, err))
				}
			}
			if (el.Type == ElementImage || el.Type == ElementAudio || el.Type == ElementVideo) && el.Src != "" {
				if err := ValidateAssetPath(el.Src); err != nil {
					errs = append(errs, fmt.Errorf("slide %d element %s: %w", i+1, el.ID, err))
				}
			}
		}
	}
	return errs
}

// --- Built-in Core Themes ---

// BuiltInCoreThemes returns the 4 built-in v2 themes (Edzet + 3 non-default).
func BuiltInCoreThemes() []Theme {
	return []Theme{
		{
			Name: "Edzet", Background: "#ffffff", Text: "#1f2328", Accent: "#0f766e", Accent2: "#b45309",
			Source: "builtin:edzet",
			Colors: map[string]string{
				"paper": "#ffffff", "ink": "#1f2328", "mist": "#f1f5f9",
				"teal": "#0f766e", "amber": "#b45309", "slate": "#64748b",
			},
			Roles: &ThemeRoles{
				Surface: "paper", OnSurface: "ink", SurfaceAlt: "mist",
				Primary: "teal", Secondary: "amber", Emphasis: "amber", Muted: "slate",
				Chart: []string{"#0f766e", "#b45309", "#2563eb", "#7c3aed", "#059669", "#dc2626"},
			},
			Type:  &ThemeType{Scale: &TypeScale{Display: 56, H1: 40, H2: 28, Body: 22, Caption: 15}, LineHeight: &ScriptLineHeight{Latin: 1.35, Thaana: 1.65}},
			Motif: &ThemeMotif{Radius: 12, Shadow: "soft", ImageFrame: "rounded", Card: "tint"},
		},
		{
			Name: "Atoll Slate", Background: "#f8fafc", Text: "#0f172a", Accent: "#0284c7", Accent2: "#0f766e",
			Source: "builtin:atoll-slate",
			Colors: map[string]string{
				"paper": "#f8fafc", "ink": "#0f172a", "mist": "#e2e8f0",
				"ocean": "#0284c7", "lagoon": "#0f766e", "slate": "#475569",
			},
			Roles: &ThemeRoles{
				Surface: "paper", OnSurface: "ink", SurfaceAlt: "mist",
				Primary: "ocean", Secondary: "lagoon", Emphasis: "ocean", Muted: "slate",
				Chart: []string{"#0284c7", "#0f766e", "#6366f1", "#f59e0b", "#10b981", "#ef4444"},
			},
			Type:  &ThemeType{Scale: &TypeScale{Display: 58, H1: 40, H2: 28, Body: 22, Caption: 15}, LineHeight: &ScriptLineHeight{Latin: 1.35, Thaana: 1.65}},
			Motif: &ThemeMotif{Radius: 14, Shadow: "soft", ImageFrame: "rounded", Card: "tint"},
		},
		{
			Name: "Coral Paper", Background: "#fffbf5", Text: "#1c1917", Accent: "#c2410c", Accent2: "#0f766e",
			Source: "builtin:coral-paper",
			Colors: map[string]string{
				"sand": "#fffbf5", "charcoal": "#1c1917", "stone": "#f5efe6",
				"coral": "#c2410c", "sea": "#0f766e", "warmgray": "#57534e",
			},
			Roles: &ThemeRoles{
				Surface: "sand", OnSurface: "charcoal", SurfaceAlt: "stone",
				Primary: "coral", Secondary: "sea", Emphasis: "coral", Muted: "warmgray",
				Chart: []string{"#c2410c", "#0f766e", "#d97706", "#2563eb", "#7c3aed", "#16a34a"},
			},
			Type:  &ThemeType{Scale: &TypeScale{Display: 56, H1: 40, H2: 28, Body: 22, Caption: 15}, LineHeight: &ScriptLineHeight{Latin: 1.38, Thaana: 1.65}},
			Motif: &ThemeMotif{Radius: 10, Shadow: "none", ImageFrame: "rounded", Card: "outline"},
		},
		{
			Name: "Midnight Lagoon", Background: "#0b1220", Text: "#f1f5f9", Accent: "#2dd4bf", Accent2: "#fbbf24",
			Source: "builtin:midnight-lagoon",
			Colors: map[string]string{
				"night": "#0b1220", "snow": "#f1f5f9", "deep": "#162033",
				"aqua": "#2dd4bf", "gold": "#fbbf24", "silver": "#94a3b8",
			},
			Roles: &ThemeRoles{
				Surface: "night", OnSurface: "snow", SurfaceAlt: "deep",
				Primary: "aqua", Secondary: "gold", Emphasis: "gold", Muted: "silver",
				Chart: []string{"#2dd4bf", "#fbbf24", "#60a5fa", "#c084fc", "#34d399", "#fb7185"},
			},
			Type:  &ThemeType{Scale: &TypeScale{Display: 58, H1: 42, H2: 28, Body: 22, Caption: 15}, LineHeight: &ScriptLineHeight{Latin: 1.35, Thaana: 1.65}},
			Motif: &ThemeMotif{Radius: 14, Shadow: "lifted", ImageFrame: "rounded", Card: "tint"},
		},
	}
}

// PickThemeForTitle deterministically picks a non-default theme from available
// based on the presentation title.
func PickThemeForTitle(title string, available []Theme) Theme {
	if len(available) == 0 {
		available = BuiltInCoreThemes()
	}
	var candidates []Theme
	for _, t := range available {
		if !strings.EqualFold(t.Name, "Edzet") {
			candidates = append(candidates, t)
		}
	}
	if len(candidates) == 0 {
		return available[0]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(strings.ToLower(title))))
	return candidates[int(h.Sum32())%len(candidates)]
}

// --- Color math helpers ---

func normalizeHex(s string) (string, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if len(v) != 6 {
		return "", false
	}
	if _, err := strconv.ParseUint(v, 16, 32); err != nil {
		return "", false
	}
	return "#" + strings.ToLower(v), true
}

func parseRGB(hex string) (r, g, b uint8, ok bool) {
	norm, valid := normalizeHex(hex)
	if !valid {
		return 0, 0, 0, false
	}
	v, _ := strconv.ParseUint(norm[1:], 16, 32)
	return uint8(v >> 16), uint8((v >> 8) & 0xff), uint8(v & 0xff), true
}

func formatRGB(r, g, b uint8) string {
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func blendHex(a, b string, t float64) string {
	ar, ag, ab, okA := parseRGB(a)
	br, bg, bb, okB := parseRGB(b)
	if !okA || !okB {
		return a
	}
	lerp := func(x, y uint8) uint8 {
		v := float64(x)*(1-t) + float64(y)*t
		return uint8(math.Round(math.Max(0, math.Min(255, v))))
	}
	return formatRGB(lerp(ar, br), lerp(ag, bg), lerp(ab, bb))
}

func lightenHex(hex string, amount float64) string {
	return blendHex(hex, "#ffffff", amount)
}

func relativeLuminance(hex string) float64 {
	r, g, b, ok := parseRGB(hex)
	if !ok {
		return 0.5
	}
	lin := func(c uint8) float64 {
		v := float64(c) / 255.0
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// ContrastRatio returns the WCAG 2.1 contrast ratio between two hex colors (1..21).
func ContrastRatio(fg, bg string) float64 {
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}
