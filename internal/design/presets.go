package design

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

type Preset struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Safe   string  `json:"safe"`
}

type Zone struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Label  string  `json:"label"`
	Kind   string  `json:"kind"`
}

//go:embed presets.json
var presetData []byte

//go:embed zones.json
var zoneData []byte
var Presets map[string]Preset
var SafeZones map[string][]Zone

func init() {
	if err := json.Unmarshal(presetData, &Presets); err != nil {
		panic(err)
	}
	if err := json.Unmarshal(zoneData, &SafeZones); err != nil {
		panic(err)
	}
}

func NewScene(id string, w, h float64) Scene {
	if id == "" {
		if w == 0 && h == 0 {
			id = "ig-square"
		} else {
			id = "custom"
		}
	}
	p := Presets[id]
	if id != "custom" {
		w, h = p.Width, p.Height
	} else {
		p.Safe = "none"
	}
	return Scene{Version: 1, Artboard: Artboard{PresetID: id, Width: w, Height: h, BackgroundColor: "#ffffff", SafeZonePreset: p.Safe}, Layers: []Layer{}}
}

func scaleLayer(l *Layer, sx, sy float64) {
	l.Width *= sx
	l.Height *= sy
	s := math.Min(sx, sy)
	if l.Mask != nil {
		m := *l.Mask
		m.Feather *= s
		m.FontSize *= s
		m.LetterSpacing *= s
		l.Mask = &m
	}
	l.FontSize *= s
	l.LetterSpacing *= s
	l.CornerRadius *= s
	l.OutlineWidth *= s
	l.HighlightPadding *= s
	if l.Kind != "icon" {
		l.StrokeWidth *= s
	}
}

func ResizeArtboard(s Scene, id string, w, h float64) (Scene, error) {
	a := NewScene(id, w, h).Artboard
	if a.Width <= 0 || a.Height <= 0 {
		return Scene{}, fmt.Errorf("invalid size")
	}
	sx, sy := a.Width/s.Artboard.Width, a.Height/s.Artboard.Height
	s.Artboard.Width, s.Artboard.Height, s.Artboard.PresetID, s.Artboard.SafeZonePreset = a.Width, a.Height, a.PresetID, a.SafeZonePreset
	s.Layers = slices.Clone(s.Layers)
	for i := range s.Layers {
		l := &s.Layers[i]
		l.X *= sx
		l.Y *= sy
		scaleLayer(l, sx, sy)
	}
	return s, s.Validate()
}
