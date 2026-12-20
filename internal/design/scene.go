// Package design implements the single-artboard Edzet design format.
package design

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"edzet/internal/design/icons"
	"edzet/internal/vault"
)

const MaxBytes = 4 << 20
const fence = "```edzet-design\n"

type Extra = map[string]json.RawMessage

// Fields outside the v1 vocabulary survive edits without becoming executable
// rendering instructions. Decode against an alias to avoid recursive methods.
func decode(data []byte, dst any, extra *Extra) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	var fields Extra
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	typ := reflect.TypeOf(dst).Elem()
	for i := 0; i < typ.NumField(); i++ {
		key, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		delete(fields, key)
	}
	if len(fields) > 0 {
		*extra = fields
	}
	return nil
}

func marshalUnescaped(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func encode(src any, extra Extra) ([]byte, error) {
	data, err := marshalUnescaped(src)
	if err != nil || len(extra) == 0 {
		return data, err
	}
	fields := maps.Clone(extra)
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	return marshalUnescaped(fields)
}

func MergePreservedExtra(old, next Scene) Scene {
	merge := func(a, b Extra) Extra {
		if len(a) == 0 {
			return b
		}
		out := maps.Clone(a)
		maps.Copy(out, b)
		return out
	}
	next.Extra = merge(old.Extra, next.Extra)
	next.Artboard.Extra = merge(old.Artboard.Extra, next.Artboard.Extra)
	next.Layers = slices.Clone(next.Layers)
	byID := map[string]Layer{}
	for _, l := range old.Layers {
		byID[l.ID] = l
	}
	for i, l := range next.Layers {
		next.Layers[i].Extra = merge(byID[l.ID].Extra, l.Extra)
	}
	return next
}

func ParseBody(body string) (Scene, error) {
	if len(body) > MaxBytes {
		return Scene{}, fmt.Errorf("design exceeds 4 MiB")
	}
	raw, ok := strings.CutPrefix(strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")), fence)
	raw, end := strings.CutSuffix(raw, "\n```")
	if !ok || !end {
		return Scene{}, fmt.Errorf("expected one edzet-design block")
	}
	var s Scene
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Scene{}, fmt.Errorf("invalid design: %w", err)
	}
	if s.Layers == nil {
		s.Layers = []Layer{}
	}
	s.retainLegacyEffects()
	if err := s.Validate(); err != nil {
		return Scene{}, err
	}
	return s, nil
}

func Serialize(s Scene) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	if s.Layers == nil {
		s.Layers = []Layer{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	body := fence + strings.TrimSuffix(buf.String(), "\n") + "\n```\n"
	if len(body) > MaxBytes {
		return "", fmt.Errorf("design exceeds 4 MiB")
	}
	return body, nil
}

func one(s string, options ...string) bool { return slices.Contains(options, s) }
func valid(n, lo, hi float64) bool         { return n >= lo && n <= hi }

var hexColor = regexp.MustCompile("^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$")

func color(c string) bool { return c == "" || c == "transparent" || hexColor.MatchString(c) }
func gradient(g *Gradient) bool {
	if g == nil {
		return true
	}
	if !one(g.Type, "linear", "radial") || !valid(g.Angle, -1e6, 1e6) || len(g.Stops) < 2 || len(g.Stops) > 32 {
		return false
	}
	for _, st := range g.Stops {
		if !valid(st.Offset, 0, 1) || st.Color == "" || !color(st.Color) {
			return false
		}
	}
	return true
}

func validShadow(sh *Shadow) bool {
	return sh == nil || color(sh.Color) && valid(sh.X, -32768, 32768) && valid(sh.Y, -32768, 32768) && valid(sh.Blur, 0, 256)
}

// Early v1 files allowed wider numeric ranges than the inspector. Only a
// loaded file or undo snapshot may retain such values. New patches must stay
// within the public limits, even when editing another field on that layer.
func (s Scene) retainLegacyEffects() {
	for i := range s.Layers {
		if e := s.Layers[i].Effects; e != nil {
			for j, v := range e.toneValues() {
				if v != nil && !valid(*v, toneLimits[j][0], toneLimits[j][1]) {
					e.legacyTone[j] = *v
				}
			}
		}
	}
}

var toneLimits = [5][4]float64{
	{0, 3, 0, 10}, {0, 3, 0, 10}, {0, 3, 0, 10}, {-4, 4, -10, 10}, {0, 100, 0, 256},
}

func (e *Effects) toneValues() [5]*float64 {
	return [5]*float64{e.Brightness, e.Contrast, e.Saturation, &e.Exposure, &e.Blur}
}

func validEffects(e *Effects) bool {
	if e == nil {
		return true
	}
	for j, n := range e.toneValues() {
		limits := toneLimits[j]
		if n != nil && !valid(*n, limits[0], limits[1]) && (*n != e.legacyTone[j] || !valid(*n, limits[2], limits[3])) {
			return false
		}
	}
	for _, n := range []float64{e.Vibrance, e.Temperature, e.Tint, e.Highlights, e.Shadows} {
		if !valid(n, -100, 100) {
			return false
		}
	}
	for _, n := range []float64{e.Grayscale, e.Sepia, e.Invert, e.Vignette} {
		if !valid(n, 0, 1) {
			return false
		}
	}
	validTints := func(intensity *float64, colors ...string) bool {
		for _, c := range colors {
			if c != "" && !hexColor.MatchString(c) {
				return false
			}
		}
		return intensity == nil || valid(*intensity, 0, 1)
	}
	if d := e.Duotone; d != nil && !validTints(d.Intensity, d.Shadow, d.Highlight, d.Dark, d.Light) {
		return false
	}
	if g := e.ColorGrade; g != nil && (!validTints(g.Intensity, g.Shadows, g.Midtones, g.Highlights) || len(g.Preset) > 128) {
		return false
	}
	return validShadow(e.Shadow) && valid(e.Hue, -180, 180)
}

func (s Scene) Validate() error {
	if s.Version != 1 {
		return fmt.Errorf("unsupported design version %d", s.Version)
	}
	a := s.Artboard
	if !valid(a.Width, 1, 8192) || !valid(a.Height, 1, 8192) || math.Trunc(a.Width) != a.Width || math.Trunc(a.Height) != a.Height || a.Width*a.Height > 32000000 {
		return fmt.Errorf("invalid artboard dimensions")
	}
	if a.PresetID != "" && a.PresetID != "custom" {
		p, ok := Presets[a.PresetID]
		if !ok || p.Width != a.Width || p.Height != a.Height {
			return fmt.Errorf("invalid design preset or dimensions")
		}
	}
	if _, ok := SafeZones[a.SafeZonePreset]; !ok && a.SafeZonePreset != "" {
		return fmt.Errorf("unknown safe zone")
	}
	if !gradient(a.BackgroundGradient) || !color(a.BackgroundColor) {
		return fmt.Errorf("invalid background")
	}
	if len(s.Layers) > 500 || len(s.ContextDocs) > 100 {
		return fmt.Errorf("too many layers or context documents")
	}
	byID := map[string]Layer{}
	for _, l := range s.Layers {
		if strings.TrimSpace(l.ID) == "" || len(l.ID) > 128 || byID[l.ID].ID != "" {
			return fmt.Errorf("missing or duplicate layer id")
		}
		byID[l.ID] = l
		if !valid(l.X, -1e6, 1e6) || !valid(l.Y, -1e6, 1e6) || !valid(l.Width, .01, 32768) || !valid(l.Height, .01, 32768) || !valid(l.Rotation, -1e6, 1e6) || !valid(l.Opacity, 0, 1) || !one(l.BlendMode, "", "normal", "multiply", "overlay", "screen", "soft-light") {
			return fmt.Errorf("invalid layer geometry or blend: %s", l.ID)
		}
		if !gradient(l.FillGradient) || !color(l.Fill) || !color(l.Color) || !color(l.Stroke) || !color(l.HighlightBg) || !color(l.OutlineColor) || !validShadow(l.Shadow) || !validEffects(l.Effects) || !valid(l.CornerRadius, 0, 32768) || !valid(l.Blur, 0, 256) || !valid(l.BackdropBlur, 0, 256) || !valid(l.StrokeWidth, 0, 8192) {
			return fmt.Errorf("invalid style: %s", l.ID)
		}
		if m := l.Mask; m != nil && (!validMask(m) || l.Kind == "text" && m.Kind != "none") {
			return fmt.Errorf("invalid mask on layer %s", l.ID)
		}
		switch l.Kind {
		case "text":
			if !one(l.Align, "", "left", "right", "center", "start", "end") || !one(l.Direction, "", "auto", "ltr", "rtl") || !valid(l.FontSize, 0, 8192) || !valid(l.LineHeight, 0, 20) || !valid(l.LetterSpacing, -8192, 8192) || !valid(l.HighlightPadding, 0, 8192) || !valid(l.OutlineWidth, 0, 8192) || l.FontWeight < 0 || l.FontWeight > 1000 || len(l.FontFamily) > 256 || len(l.Content) > 65536 {
				return fmt.Errorf("invalid typography: %s", l.ID)
			}
		case "image":
			name, err := vault.MediaName(l.Src)
			media, _ := vault.MediaPath(name)
			if err != nil || media.Kind != "image" || strings.Contains(l.Src, "..") {
				return fmt.Errorf("expected an image directly under assets/")
			}
			if !one(l.Fit, "", "cover", "contain", "fill") || !valid(l.Zoom, 0, 100) || !valid(l.FocalX, 0, 1) || !valid(l.FocalY, 0, 1) || !valid(l.CropX, 0, .999999) || !valid(l.CropY, 0, .999999) || l.CropW < 0 || l.CropH < 0 || l.CropX+l.CropW > 1 || l.CropY+l.CropH > 1 {
				return fmt.Errorf("invalid image crop or fit")
			}
		case "icon":
			if icons.Lookup(l.Icon()) == "" {
				return fmt.Errorf("unknown icon %q", l.Icon())
			}
		case "rect", "line", "ellipse", "group":
		default:
			return fmt.Errorf("unknown layer kind %q", l.Kind)
		}
	}
	for _, l := range s.Layers {
		for p, n := l.ParentID, 0; p != ""; p, n = byID[p].ParentID, n+1 {
			if n >= 32 || byID[p].Kind != "group" || p == l.ID {
				return fmt.Errorf("invalid or cyclic group parent")
			}
		}
	}
	return nil
}

func (l Layer) Icon() string {
	if l.IconName != "" {
		return l.IconName
	}
	return l.Name
}

type Scene struct {
	Version     int      `json:"version"`
	Artboard    Artboard `json:"artboard"`
	Layers      []Layer  `json:"layers"`
	ContextDocs []string `json:"contextDocs,omitempty"`
	Extra       Extra    `json:"-"`
}

func (v *Scene) UnmarshalJSON(b []byte) error {
	type plain Scene
	*v = Scene{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Scene) MarshalJSON() ([]byte, error) { type plain Scene; return encode(plain(v), v.Extra) }

type Artboard struct {
	PresetID           string    `json:"presetId,omitempty"`
	Width              float64   `json:"width"`
	Height             float64   `json:"height"`
	BackgroundColor    string    `json:"backgroundColor,omitempty"`
	BackgroundGradient *Gradient `json:"backgroundGradient,omitempty"`
	SafeZonePreset     string    `json:"safeZonePreset,omitempty"`
	Caption            string    `json:"caption,omitempty"`
	AltText            string    `json:"altText,omitempty"`
	Extra              Extra     `json:"-"`
}

func (v *Artboard) UnmarshalJSON(b []byte) error {
	type plain Artboard
	*v = Artboard{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Artboard) MarshalJSON() ([]byte, error) {
	type plain Artboard
	return encode(plain(v), v.Extra)
}

type Gradient struct {
	Type  string  `json:"type,omitempty"`
	Angle float64 `json:"angle,omitempty"`
	Stops []Stop  `json:"stops,omitempty"`
	Extra Extra   `json:"-"`
}

func (v *Gradient) UnmarshalJSON(b []byte) error {
	type plain Gradient
	*v = Gradient{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Gradient) MarshalJSON() ([]byte, error) {
	type plain Gradient
	return encode(plain(v), v.Extra)
}

type Stop struct {
	Offset float64 `json:"offset"`
	Color  string  `json:"color,omitempty"`
	Extra  Extra   `json:"-"`
}

func (v *Stop) UnmarshalJSON(b []byte) error {
	type plain Stop
	*v = Stop{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Stop) MarshalJSON() ([]byte, error) { type plain Stop; return encode(plain(v), v.Extra) }

type Shadow struct {
	Color string  `json:"color,omitempty"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Blur  float64 `json:"blur,omitempty"`
	Extra Extra   `json:"-"`
}

func (v *Shadow) UnmarshalJSON(b []byte) error {
	type plain Shadow
	*v = Shadow{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Shadow) MarshalJSON() ([]byte, error) { type plain Shadow; return encode(plain(v), v.Extra) }

func validMask(m *Mask) bool {
	if !valid(m.Feather, 0, 8192) || !one(m.Shape, "", "rounded", "circle", "pill", "arch", "hexagon", "star") {
		return false
	}
	if m.MaskSrc != "" {
		name, err := vault.MediaName(m.MaskSrc)
		media, _ := vault.MediaPath(name)
		if err != nil || media.Kind != "image" || strings.Contains(m.MaskSrc, "..") {
			return false
		}
	}
	switch m.Kind {
	case "none", "clip-shape":
		return true
	case "gradient":
		return one(m.Direction, "", "down", "up", "left", "right", "radial")
	case "subject", "alpha":
		return m.MaskSrc != ""
	case "text-clip":
		return len(m.Text) <= 65536 && len(m.FontFamily) <= 256 && valid(m.FontSize, 0, 8192) && m.FontWeight >= 0 && m.FontWeight <= 1000 && one(m.Align, "", "left", "right", "start", "end", "center") && one(m.Direction, "", "auto", "ltr", "rtl") && valid(m.LineHeight, 0, 20) && valid(m.LetterSpacing, -8192, 8192)
	}
	return false
}

type Mask struct {
	MaskSrc       string  `json:"maskSrc,omitempty"`
	Text          string  `json:"text,omitempty"`
	FontFamily    string  `json:"fontFamily,omitempty"`
	FontSize      float64 `json:"fontSize,omitempty"`
	FontWeight    int     `json:"fontWeight,omitempty"`
	Align         string  `json:"align,omitempty"`
	LineHeight    float64 `json:"lineHeight,omitempty"`
	LetterSpacing float64 `json:"letterSpacing,omitempty"`
	Kind          string  `json:"kind"`
	Shape         string  `json:"shape,omitempty"`
	Direction     string  `json:"direction,omitempty"`
	Invert        bool    `json:"invert,omitempty"`
	Feather       float64 `json:"feather,omitempty"`
	Extra         Extra   `json:"-"`
}

func (v *Mask) UnmarshalJSON(b []byte) error {
	type plain Mask
	*v = Mask{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Mask) MarshalJSON() ([]byte, error) { type plain Mask; return encode(plain(v), v.Extra) }

// Missing intensity means full strength. An explicit zero bypasses the effect.
// Older v1 files use dark/light with no enabled flag.
type DuotoneEffect struct {
	Enabled   *bool    `json:"enabled,omitempty"`
	Shadow    string   `json:"shadow,omitempty"`
	Highlight string   `json:"highlight,omitempty"`
	Intensity *float64 `json:"intensity,omitempty"`
	Dark      string   `json:"dark,omitempty"`
	Light     string   `json:"light,omitempty"`
	Extra     Extra    `json:"-"`
}

type ColorGradeEffect struct {
	Preset     string   `json:"preset,omitempty"`
	Shadows    string   `json:"shadows,omitempty"`
	Midtones   string   `json:"midtones,omitempty"`
	Highlights string   `json:"highlights,omitempty"`
	Intensity  *float64 `json:"intensity,omitempty"`
	Extra      Extra    `json:"-"`
}

func (v *DuotoneEffect) UnmarshalJSON(b []byte) error {
	type plain DuotoneEffect
	*v = DuotoneEffect{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v DuotoneEffect) MarshalJSON() ([]byte, error) {
	type plain DuotoneEffect
	return encode(plain(v), v.Extra)
}

func (v *ColorGradeEffect) UnmarshalJSON(b []byte) error {
	type plain ColorGradeEffect
	*v = ColorGradeEffect{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v ColorGradeEffect) MarshalJSON() ([]byte, error) {
	type plain ColorGradeEffect
	return encode(plain(v), v.Extra)
}

type Effects struct {
	legacyTone  [5]float64        `json:"-"`
	Brightness  *float64          `json:"brightness,omitempty"`
	Contrast    *float64          `json:"contrast,omitempty"`
	Saturation  *float64          `json:"saturation,omitempty"`
	Exposure    float64           `json:"exposure,omitempty"`
	Blur        float64           `json:"blur,omitempty"`
	Hue         float64           `json:"hue,omitempty"`
	Vibrance    float64           `json:"vibrance,omitempty"`
	Temperature float64           `json:"temperature,omitempty"`
	Tint        float64           `json:"tint,omitempty"`
	Highlights  float64           `json:"highlights,omitempty"`
	Shadows     float64           `json:"shadows,omitempty"`
	Grayscale   float64           `json:"grayscale,omitempty"`
	Sepia       float64           `json:"sepia,omitempty"`
	Invert      float64           `json:"invert,omitempty"`
	Vignette    float64           `json:"vignette,omitempty"`
	ColorGrade  *ColorGradeEffect `json:"colorGrade,omitempty"`
	Duotone     *DuotoneEffect    `json:"duotone,omitempty"`
	Shadow      *Shadow           `json:"shadow,omitempty"`
	Extra       Extra             `json:"-"`
}

func (v *Effects) UnmarshalJSON(b []byte) error {
	type plain Effects
	*v = Effects{}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Effects) MarshalJSON() ([]byte, error) { type plain Effects; return encode(plain(v), v.Extra) }

type Layer struct {
	ID               string    `json:"id"`
	Kind             string    `json:"kind"`
	Name             string    `json:"name,omitempty"`
	ParentID         string    `json:"parentId,omitempty"`
	X                float64   `json:"x"`
	Y                float64   `json:"y"`
	Width            float64   `json:"width"`
	Height           float64   `json:"height"`
	Rotation         float64   `json:"rotation,omitempty"`
	Opacity          float64   `json:"opacity"`
	Visible          bool      `json:"visible"`
	Locked           bool      `json:"locked,omitempty"`
	BlendMode        string    `json:"blendMode,omitempty"`
	Content          string    `json:"content,omitempty"`
	FontFamily       string    `json:"fontFamily,omitempty"`
	FontSize         float64   `json:"fontSize,omitempty"`
	FontWeight       int       `json:"fontWeight,omitempty"`
	Color            string    `json:"color,omitempty"`
	Align            string    `json:"align,omitempty"`
	Direction        string    `json:"direction,omitempty"`
	LineHeight       float64   `json:"lineHeight,omitempty"`
	LetterSpacing    float64   `json:"letterSpacing,omitempty"`
	AutoFit          bool      `json:"autoFit,omitempty"`
	HighlightBg      string    `json:"highlightBg,omitempty"`
	HighlightPadding float64   `json:"highlightPadding,omitempty"`
	OutlineColor     string    `json:"outlineColor,omitempty"`
	OutlineWidth     float64   `json:"outlineWidth,omitempty"`
	Src              string    `json:"src,omitempty"`
	Fit              string    `json:"fit,omitempty"`
	FocalX           float64   `json:"focalX"`
	FocalY           float64   `json:"focalY"`
	Zoom             float64   `json:"zoom,omitempty"`
	CropX            float64   `json:"cropX,omitempty"`
	CropY            float64   `json:"cropY,omitempty"`
	CropW            float64   `json:"cropW,omitempty"`
	CropH            float64   `json:"cropH,omitempty"`
	CornerRadius     float64   `json:"cornerRadius,omitempty"`
	Mask             *Mask     `json:"mask,omitempty"`
	Effects          *Effects  `json:"effects,omitempty"`
	Fill             string    `json:"fill,omitempty"`
	FillGradient     *Gradient `json:"fillGradient,omitempty"`
	Stroke           string    `json:"stroke,omitempty"`
	StrokeWidth      float64   `json:"strokeWidth,omitempty"`
	Shadow           *Shadow   `json:"shadow,omitempty"`
	BackdropBlur     float64   `json:"backdropBlur,omitempty"`
	Blur             float64   `json:"blur,omitempty"`
	IconName         string    `json:"iconName,omitempty"`
	Extra            Extra     `json:"-"`
}

func (v *Layer) UnmarshalJSON(b []byte) error {
	type plain Layer
	*v = Layer{Visible: true, Opacity: 1, FocalX: .5, FocalY: .5}
	return decode(b, (*plain)(v), &v.Extra)
}

func (v Layer) MarshalJSON() ([]byte, error) { type plain Layer; return encode(plain(v), v.Extra) }
