// Package canvas implements Edzet's native infinite canvas board model,
// fenced Markdown serialization, atomic operations with undo inversion,
// search/backlink/media indexing, and JSON Canvas 1.0 import/export.
package canvas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"edzet/internal/vault"
)

const (
	// CurrentSchemaVersion is the current native canvas JSON schema version.
	CurrentSchemaVersion = 1
	// MaxCanvasBytes bounds one stored canvas document body (32 MiB).
	MaxCanvasBytes = 32 << 20
	// MaxObjects bounds the number of objects on a single canvas board.
	MaxObjects = 20000
	// MaxPointsPerStroke bounds the number of sample points in one freehand stroke.
	MaxPointsPerStroke = 20000
	// MaxCoord bounds absolute world coordinate magnitude.
	MaxCoord = 1e6
	// FenceTag is the fenced code block info string inside .edzet Markdown bodies.
	FenceTag = "edzet-canvas"
)

// Built-in canvas object types.
const (
	TypeStroke    = "stroke"
	TypeText      = "text"
	TypeNote      = "note"
	TypeShape     = "shape"
	TypeFrame     = "frame"
	TypeConnector = "connector"
	TypeCard      = "card"
)

// Built-in card kinds.
const (
	CardDesign       = "design"
	CardDocument     = "document"
	CardPresentation = "presentation"
	CardSpreadsheet  = "spreadsheet"
	CardMedia        = "media"
	CardURL          = "url"
	CardBrowser      = "browser"
)

// IsChartCardKindAlias reports whether raw is a chart card kind alias (such as
// "chart", "charts", "graph", "graphs", "plot", "plots", "spreadsheet_chart",
// "spreadsheet-chart", "sheet_chart", or "sheet-chart") that maps to
// CardSpreadsheet while also implying chart display mode.
func IsChartCardKindAlias(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "chart", "charts", "graph", "graphs", "plot", "plots",
		"spreadsheet_chart", "spreadsheet-chart", "sheet_chart", "sheet-chart":
		return true
	default:
		return false
	}
}

// NormalizeCardKind maps canonical card kinds and common LLM aliases (such as
// "sheet"/"sheets"/"workbook"/"chart"/"charts"/"graph"/"plot"/"spreadsheet_chart"/
// "sheet_chart" -> "spreadsheet", "doc"/"docs"/"note" -> "document",
// "slide"/"slides"/"deck" -> "presentation", "link" -> "url") to their canonical
// Canvas card kind. Unknown non-empty card kinds are returned trimmed as-is so
// future card kinds round-trip cleanly.
func NormalizeCardKind(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if IsChartCardKindAlias(trimmed) {
		return CardSpreadsheet
	}
	switch strings.ToLower(trimmed) {
	case "":
		return ""
	case CardSpreadsheet, "sheet", "sheets", "workbook":
		return CardSpreadsheet
	case CardDocument, "doc", "docs", "note":
		return CardDocument
	case CardPresentation, "slide", "slides", "deck":
		return CardPresentation
	case CardDesign:
		return CardDesign
	case CardMedia:
		return CardMedia
	case CardURL, "link":
		return CardURL
	case CardBrowser:
		return CardBrowser
	default:
		return trimmed
	}
}

// NormalizeCardObject canonicalizes a card object's CardKind and, when CardKind
// was a chart alias, preserves chart display intent by setting Target.Mode to
// "chart" if no explicit target mode was provided. Non-card objects and unknown
// future card kinds are left untouched.
func NormalizeCardObject(obj *Object) {
	if obj == nil || obj.Type != TypeCard || obj.CardKind == "" {
		return
	}
	isChartAlias := IsChartCardKindAlias(obj.CardKind)
	obj.CardKind = NormalizeCardKind(obj.CardKind)
	if isChartAlias {
		if obj.Target == nil {
			obj.Target = &CardTarget{Mode: "chart"}
		} else if strings.TrimSpace(obj.Target.Mode) == "" {
			obj.Target.Mode = "chart"
		}
	}
}

// SceneMeta holds board-level presentation metadata stored inside the canvas file.
// Camera and selection are local per device and are never stored here.
type SceneMeta struct {
	Background string                     `json:"background,omitempty"`
	GridSize   float64                    `json:"gridSize,omitempty"`
	Extra      map[string]json.RawMessage `json:"-"`
}

type sceneMetaWire struct {
	Background string  `json:"background,omitempty"`
	GridSize   float64 `json:"gridSize,omitempty"`
}

var sceneMetaKnownKeys = map[string]struct{}{
	"background": {},
	"gridSize":   {},
}

func (m SceneMeta) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(sceneMetaWire{Background: m.Background, GridSize: m.GridSize}, m.Extra)
}

func (m *SceneMeta) UnmarshalJSON(data []byte) error {
	var w sceneMetaWire
	if err := unmarshalWithExtra(data, &w, sceneMetaKnownKeys, &m.Extra); err != nil {
		return err
	}
	m.Background = w.Background
	m.GridSize = w.GridSize
	return nil
}

// Style holds visual styling shared across canvas objects.
type Style struct {
	StrokeColor  string                     `json:"strokeColor,omitempty"`
	FillColor    string                     `json:"fillColor,omitempty"`
	TextColor    string                     `json:"textColor,omitempty"`
	StrokeWidth  *float64                   `json:"strokeWidth,omitempty"`
	Opacity      *float64                   `json:"opacity,omitempty"`
	FontSize     *float64                   `json:"fontSize,omitempty"`
	FontFamily   string                     `json:"fontFamily,omitempty"`
	TextAlign    string                     `json:"textAlign,omitempty"`
	CornerRadius *float64                   `json:"cornerRadius,omitempty"`
	Dash         string                     `json:"dash,omitempty"`
	NoteColor    string                     `json:"noteColor,omitempty"`
	Extra        map[string]json.RawMessage `json:"-"`
}

type styleWire struct {
	StrokeColor  string   `json:"strokeColor,omitempty"`
	FillColor    string   `json:"fillColor,omitempty"`
	TextColor    string   `json:"textColor,omitempty"`
	StrokeWidth  *float64 `json:"strokeWidth,omitempty"`
	Opacity      *float64 `json:"opacity,omitempty"`
	FontSize     *float64 `json:"fontSize,omitempty"`
	FontFamily   string   `json:"fontFamily,omitempty"`
	TextAlign    string   `json:"textAlign,omitempty"`
	CornerRadius *float64 `json:"cornerRadius,omitempty"`
	Dash         string   `json:"dash,omitempty"`
	NoteColor    string   `json:"noteColor,omitempty"`
}

var styleKnownKeys = map[string]struct{}{
	"strokeColor": {}, "fillColor": {}, "textColor": {}, "strokeWidth": {},
	"opacity": {}, "fontSize": {}, "fontFamily": {}, "textAlign": {},
	"cornerRadius": {}, "dash": {}, "noteColor": {},
}

func (s Style) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(styleWire{
		StrokeColor: s.StrokeColor, FillColor: s.FillColor, TextColor: s.TextColor,
		StrokeWidth: s.StrokeWidth, Opacity: s.Opacity, FontSize: s.FontSize,
		FontFamily: s.FontFamily, TextAlign: s.TextAlign, CornerRadius: s.CornerRadius,
		Dash: s.Dash, NoteColor: s.NoteColor,
	}, s.Extra)
}

func (s *Style) UnmarshalJSON(data []byte) error {
	var w styleWire
	if err := unmarshalWithExtra(data, &w, styleKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.StrokeColor = w.StrokeColor
	s.FillColor = w.FillColor
	s.TextColor = w.TextColor
	s.StrokeWidth = w.StrokeWidth
	s.Opacity = w.Opacity
	s.FontSize = w.FontSize
	s.FontFamily = w.FontFamily
	s.TextAlign = w.TextAlign
	s.CornerRadius = w.CornerRadius
	s.Dash = w.Dash
	s.NoteColor = w.NoteColor
	return nil
}

// ConnectorEnd describes one endpoint of a connector, with world fallback
// coordinates and optional attachment to a target object.
type ConnectorEnd struct {
	X        float64                    `json:"x"`
	Y        float64                    `json:"y"`
	ObjectID string                     `json:"objectId,omitempty"`
	Side     string                     `json:"side,omitempty"`
	AnchorX  *float64                   `json:"anchorX,omitempty"`
	AnchorY  *float64                   `json:"anchorY,omitempty"`
	Extra    map[string]json.RawMessage `json:"-"`
}

type connectorEndWire struct {
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	ObjectID string   `json:"objectId,omitempty"`
	Side     string   `json:"side,omitempty"`
	AnchorX  *float64 `json:"anchorX,omitempty"`
	AnchorY  *float64 `json:"anchorY,omitempty"`
}

var connectorEndKnownKeys = map[string]struct{}{
	"x": {}, "y": {}, "objectId": {}, "side": {}, "anchorX": {}, "anchorY": {},
}

func (c ConnectorEnd) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(connectorEndWire{
		X: c.X, Y: c.Y, ObjectID: c.ObjectID, Side: c.Side, AnchorX: c.AnchorX, AnchorY: c.AnchorY,
	}, c.Extra)
}

func (c *ConnectorEnd) UnmarshalJSON(data []byte) error {
	var w connectorEndWire
	if err := unmarshalWithExtra(data, &w, connectorEndKnownKeys, &c.Extra); err != nil {
		return err
	}
	c.X, c.Y = w.X, w.Y
	c.ObjectID, c.Side = w.ObjectID, w.Side
	c.AnchorX, c.AnchorY = w.AnchorX, w.AnchorY
	return nil
}

// CardTarget pins a linked card to a specific slide, heading, spreadsheet range/chart,
// browser trail/annotation/snapshot, or media kind.
type CardTarget struct {
	Mode          string                     `json:"mode,omitempty"`
	SlideID       string                     `json:"slideId,omitempty"`
	SlideTitle    string                     `json:"slideTitle,omitempty"`
	HeadingSlug   string                     `json:"headingSlug,omitempty"`
	HeadingText   string                     `json:"headingText,omitempty"`
	SheetName     string                     `json:"sheetName,omitempty"`
	RangeRef      string                     `json:"rangeRef,omitempty"`
	ChartID       string                     `json:"chartId,omitempty"`
	MediaKind     string                     `json:"mediaKind,omitempty"`
	Poster        string                     `json:"poster,omitempty"`
	BrowserDocID  string                     `json:"browserDocId,omitempty"`
	TrailNodeID   string                     `json:"trailNodeId,omitempty"`
	AnnotationID  string                     `json:"annotationId,omitempty"`
	FaviconURL    string                     `json:"faviconUrl,omitempty"`
	SnapshotAsset string                     `json:"snapshotAsset,omitempty"`
	CapturedAt    string                     `json:"capturedAt,omitempty"`
	Excerpt       string                     `json:"excerpt,omitempty"`
	AnchorColor   string                     `json:"anchorColor,omitempty"`
	Selector        string                     `json:"selector,omitempty"`
	ElementLabel    string                     `json:"elementLabel,omitempty"`
	LockAspectRatio bool                       `json:"lockAspectRatio,omitempty"`
	Extra           map[string]json.RawMessage `json:"-"`
}

type cardTargetWire struct {
	Mode          string `json:"mode,omitempty"`
	SlideID       string `json:"slideId,omitempty"`
	SlideTitle    string `json:"slideTitle,omitempty"`
	HeadingSlug   string `json:"headingSlug,omitempty"`
	HeadingText   string `json:"headingText,omitempty"`
	SheetName     string `json:"sheetName,omitempty"`
	RangeRef      string `json:"rangeRef,omitempty"`
	ChartID       string `json:"chartId,omitempty"`
	MediaKind     string `json:"mediaKind,omitempty"`
	Poster        string `json:"poster,omitempty"`
	BrowserDocID  string `json:"browserDocId,omitempty"`
	TrailNodeID   string `json:"trailNodeId,omitempty"`
	AnnotationID  string `json:"annotationId,omitempty"`
	FaviconURL    string `json:"faviconUrl,omitempty"`
	SnapshotAsset string `json:"snapshotAsset,omitempty"`
	CapturedAt    string `json:"capturedAt,omitempty"`
	Excerpt       string `json:"excerpt,omitempty"`
	AnchorColor   string `json:"anchorColor,omitempty"`
	Selector        string `json:"selector,omitempty"`
	ElementLabel    string `json:"elementLabel,omitempty"`
	LockAspectRatio bool   `json:"lockAspectRatio,omitempty"`
}

var cardTargetKnownKeys = map[string]struct{}{
	"mode": {}, "slideId": {}, "slideTitle": {}, "headingSlug": {}, "headingText": {},
	"sheetName": {}, "rangeRef": {}, "chartId": {}, "mediaKind": {}, "poster": {},
	"browserDocId": {}, "trailNodeId": {}, "annotationId": {}, "faviconUrl": {},
	"snapshotAsset": {}, "capturedAt": {}, "excerpt": {}, "anchorColor": {},
	"selector": {}, "elementLabel": {}, "lockAspectRatio": {},
}

func (t CardTarget) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(cardTargetWire{
		Mode: t.Mode, SlideID: t.SlideID, SlideTitle: t.SlideTitle,
		HeadingSlug: t.HeadingSlug, HeadingText: t.HeadingText,
		SheetName: t.SheetName, RangeRef: t.RangeRef, ChartID: t.ChartID,
		MediaKind: t.MediaKind, Poster: t.Poster,
		BrowserDocID: t.BrowserDocID, TrailNodeID: t.TrailNodeID, AnnotationID: t.AnnotationID,
		FaviconURL: t.FaviconURL, SnapshotAsset: t.SnapshotAsset, CapturedAt: t.CapturedAt,
		Excerpt: t.Excerpt, AnchorColor: t.AnchorColor,
		Selector: t.Selector, ElementLabel: t.ElementLabel, LockAspectRatio: t.LockAspectRatio,
	}, t.Extra)
}

func (t *CardTarget) UnmarshalJSON(data []byte) error {
	var w cardTargetWire
	if err := unmarshalWithExtra(data, &w, cardTargetKnownKeys, &t.Extra); err != nil {
		return err
	}
	t.Mode, t.SlideID, t.SlideTitle = w.Mode, w.SlideID, w.SlideTitle
	t.HeadingSlug, t.HeadingText = w.HeadingSlug, w.HeadingText
	t.SheetName, t.RangeRef, t.ChartID = w.SheetName, w.RangeRef, w.ChartID
	t.MediaKind, t.Poster = w.MediaKind, w.Poster
	t.BrowserDocID, t.TrailNodeID, t.AnnotationID = w.BrowserDocID, w.TrailNodeID, w.AnnotationID
	t.FaviconURL, t.SnapshotAsset, t.CapturedAt = w.FaviconURL, w.SnapshotAsset, w.CapturedAt
	t.Excerpt, t.AnchorColor = w.Excerpt, w.AnchorColor
	t.Selector, t.ElementLabel, t.LockAspectRatio = w.Selector, w.ElementLabel, w.LockAspectRatio
	return nil
}

// Object is one item on a canvas board. Unknown fields and unknown types are
// preserved in Extra so future versions and third-party tools round-trip safely.
type Object struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Rotation float64 `json:"rotation,omitempty"`
	Locked   bool    `json:"locked,omitempty"`
	FrameID  string  `json:"frameId,omitempty"`
	Style    *Style  `json:"style,omitempty"`

	// Stroke fields.
	Points [][]float64 `json:"points,omitempty"`

	// Text / Note / Shape / Frame fields.
	Text            string `json:"text,omitempty"`
	Dir             string `json:"dir,omitempty"`
	Shape           string `json:"shape,omitempty"`
	Label           string `json:"label,omitempty"`
	Title           string `json:"title,omitempty"`
	Background      string `json:"background,omitempty"`
	BackgroundStyle string `json:"backgroundStyle,omitempty"`

	// Connector fields.
	From       *ConnectorEnd `json:"from,omitempty"`
	To         *ConnectorEnd `json:"to,omitempty"`
	Routing    string        `json:"routing,omitempty"`
	StartArrow string        `json:"startArrow,omitempty"`
	EndArrow   string        `json:"endArrow,omitempty"`

	// Card fields.
	CardKind    string      `json:"cardKind,omitempty"`
	DocID       string      `json:"docId,omitempty"`
	Asset       string      `json:"asset,omitempty"`
	URL         string      `json:"url,omitempty"`
	Description string      `json:"description,omitempty"`
	Target      *CardTarget `json:"target,omitempty"`

	Extra map[string]json.RawMessage `json:"-"`
}

type objectWire struct {
	ID              string        `json:"id"`
	Type            string        `json:"type"`
	X               float64       `json:"x"`
	Y               float64       `json:"y"`
	Width           float64       `json:"width"`
	Height          float64       `json:"height"`
	Rotation        float64       `json:"rotation,omitempty"`
	Locked          bool          `json:"locked,omitempty"`
	FrameID         string        `json:"frameId,omitempty"`
	Style           *Style        `json:"style,omitempty"`
	Points          [][]float64   `json:"points,omitempty"`
	Text            string        `json:"text,omitempty"`
	Dir             string        `json:"dir,omitempty"`
	Shape           string        `json:"shape,omitempty"`
	Label           string        `json:"label,omitempty"`
	Title           string        `json:"title,omitempty"`
	Background      string        `json:"background,omitempty"`
	BackgroundStyle string        `json:"backgroundStyle,omitempty"`
	From            *ConnectorEnd `json:"from,omitempty"`
	To              *ConnectorEnd `json:"to,omitempty"`
	Routing         string        `json:"routing,omitempty"`
	StartArrow      string        `json:"startArrow,omitempty"`
	EndArrow        string        `json:"endArrow,omitempty"`
	CardKind        string        `json:"cardKind,omitempty"`
	DocID           string        `json:"docId,omitempty"`
	Asset           string        `json:"asset,omitempty"`
	URL             string        `json:"url,omitempty"`
	Description     string        `json:"description,omitempty"`
	Target          *CardTarget   `json:"target,omitempty"`
}

var objectKnownKeys = map[string]struct{}{
	"id": {}, "type": {}, "x": {}, "y": {}, "width": {}, "height": {},
	"rotation": {}, "locked": {}, "frameId": {}, "style": {},
	"points": {}, "text": {}, "dir": {}, "shape": {}, "label": {},
	"title": {}, "background": {}, "backgroundStyle": {},
	"from": {}, "to": {}, "routing": {}, "startArrow": {}, "endArrow": {},
	"cardKind": {}, "docId": {}, "asset": {}, "url": {}, "description": {}, "target": {},
}

func (o Object) toWire() objectWire {
	return objectWire{
		ID: o.ID, Type: o.Type, X: o.X, Y: o.Y, Width: o.Width, Height: o.Height,
		Rotation: o.Rotation, Locked: o.Locked, FrameID: o.FrameID, Style: o.Style,
		Points: o.Points, Text: o.Text, Dir: o.Dir, Shape: o.Shape, Label: o.Label,
		Title: o.Title, Background: o.Background, BackgroundStyle: o.BackgroundStyle,
		From: o.From, To: o.To, Routing: o.Routing, StartArrow: o.StartArrow, EndArrow: o.EndArrow,
		CardKind: o.CardKind, DocID: o.DocID, Asset: o.Asset, URL: o.URL,
		Description: o.Description, Target: o.Target,
	}
}

func (o *Object) fromWire(w objectWire) {
	o.ID, o.Type = w.ID, w.Type
	o.X, o.Y, o.Width, o.Height = w.X, w.Y, w.Width, w.Height
	o.Rotation, o.Locked, o.FrameID, o.Style = w.Rotation, w.Locked, w.FrameID, w.Style
	o.Points = w.Points
	o.Text, o.Dir, o.Shape, o.Label = w.Text, w.Dir, w.Shape, w.Label
	o.Title, o.Background, o.BackgroundStyle = w.Title, w.Background, w.BackgroundStyle
	o.From, o.To = w.From, w.To
	o.Routing, o.StartArrow, o.EndArrow = w.Routing, w.StartArrow, w.EndArrow
	o.CardKind, o.DocID, o.Asset, o.URL = w.CardKind, w.DocID, w.Asset, w.URL
	o.Description, o.Target = w.Description, w.Target
}

func (o Object) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(o.toWire(), o.Extra)
}

func (o *Object) UnmarshalJSON(data []byte) error {
	var w objectWire
	if err := unmarshalWithExtra(data, &w, objectKnownKeys, &o.Extra); err != nil {
		return err
	}
	o.fromWire(w)
	return nil
}

// Clone returns a deep copy of Object.
func (o Object) Clone() Object {
	out := o
	if o.Style != nil {
		s := *o.Style
		s.StrokeWidth = cloneFloatPtr(o.Style.StrokeWidth)
		s.Opacity = cloneFloatPtr(o.Style.Opacity)
		s.FontSize = cloneFloatPtr(o.Style.FontSize)
		s.CornerRadius = cloneFloatPtr(o.Style.CornerRadius)
		s.Extra = cloneRawMap(o.Style.Extra)
		out.Style = &s
	}
	if o.Points != nil {
		out.Points = make([][]float64, len(o.Points))
		for i, pt := range o.Points {
			out.Points[i] = slices.Clone(pt)
		}
	}
	if o.From != nil {
		f := *o.From
		f.AnchorX = cloneFloatPtr(o.From.AnchorX)
		f.AnchorY = cloneFloatPtr(o.From.AnchorY)
		f.Extra = cloneRawMap(o.From.Extra)
		out.From = &f
	}
	if o.To != nil {
		t := *o.To
		t.AnchorX = cloneFloatPtr(o.To.AnchorX)
		t.AnchorY = cloneFloatPtr(o.To.AnchorY)
		t.Extra = cloneRawMap(o.To.Extra)
		out.To = &t
	}
	if o.Target != nil {
		t := *o.Target
		t.Extra = cloneRawMap(o.Target.Extra)
		out.Target = &t
	}
	out.Extra = cloneRawMap(o.Extra)
	return out
}

// Scene is the top-level canvas scene stored inside the fenced edzet-canvas block.
type Scene struct {
	Version int                        `json:"version"`
	Objects []Object                   `json:"objects"`
	Meta    SceneMeta                  `json:"meta"`
	Extra   map[string]json.RawMessage `json:"-"`
}

type sceneWire struct {
	Version int       `json:"version"`
	Objects []Object  `json:"objects"`
	Meta    SceneMeta `json:"meta"`
}

var sceneKnownKeys = map[string]struct{}{
	"version": {},
	"objects": {},
	"meta":    {},
}

func (s Scene) MarshalJSON() ([]byte, error) {
	objs := s.Objects
	if objs == nil {
		objs = []Object{}
	}
	return marshalWithExtra(sceneWire{
		Version: s.Version,
		Objects: objs,
		Meta:    s.Meta,
	}, s.Extra)
}

func (s *Scene) UnmarshalJSON(data []byte) error {
	var w sceneWire
	if err := unmarshalWithExtra(data, &w, sceneKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.Version = w.Version
	s.Objects = w.Objects
	if s.Objects == nil {
		s.Objects = []Object{}
	}
	s.Meta = w.Meta
	return nil
}

// Clone returns a deep copy of Scene.
func (s Scene) Clone() Scene {
	out := Scene{
		Version: s.Version,
		Objects: make([]Object, len(s.Objects)),
		Meta:    SceneMeta{Background: s.Meta.Background, GridSize: s.Meta.GridSize, Extra: cloneRawMap(s.Meta.Extra)},
		Extra:   cloneRawMap(s.Extra),
	}
	for i, obj := range s.Objects {
		out.Objects[i] = obj.Clone()
	}
	return out
}

// NewScene returns a clean empty version-1 canvas scene.
func NewScene() Scene {
	return Scene{
		Version: CurrentSchemaVersion,
		Objects: []Object{},
		Meta: SceneMeta{
			Background: "dots",
			GridSize:   24,
		},
	}
}

// ParseResult holds the outcome of parsing a canvas document body.
type ParseResult struct {
	Scene          Scene  `json:"scene"`
	ReadOnly       bool   `json:"readOnly"`
	ReadOnlyReason string `json:"readOnlyReason,omitempty"`
	Corrupt        bool   `json:"corrupt"`
	ErrorMessage   string `json:"errorMessage,omitempty"`
}

// ParseBody parses a canvas Markdown body containing a fenced edzet-canvas JSON block.
// An empty body returns a clean empty v1 scene. A schema version > CurrentSchemaVersion
// opens in read-only mode ("newer_version"). Malformed or missing blocks return
// Corrupt=true, ReadOnly=true, ReadOnlyReason="corrupt" without replacing the board.
func ParseBody(body string) ParseResult {
	if strings.TrimSpace(body) == "" {
		return ParseResult{Scene: NewScene()}
	}
	if len(body) > MaxCanvasBytes {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "canvas body exceeds maximum size of 32 MiB",
		}
	}
	rawJSON, err := extractFencedCanvasJSON(body)
	if err != nil {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   err.Error(),
		}
	}
	trimmed := bytes.TrimSpace(rawJSON)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "edzet-canvas block must contain a JSON object",
		}
	}
	var probe struct {
		Version *int            `json:"version"`
		Objects json.RawMessage `json:"objects"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "invalid canvas JSON: " + err.Error(),
		}
	}
	if probe.Version == nil || *probe.Version < 1 {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "canvas JSON is missing a valid positive version",
		}
	}
	if *probe.Version > CurrentSchemaVersion {
		scene := Scene{Version: *probe.Version, Objects: []Object{}}
		_ = json.Unmarshal(trimmed, &scene)
		if scene.Objects == nil {
			scene.Objects = []Object{}
		}
		return ParseResult{
			Scene:          scene,
			ReadOnly:       true,
			ReadOnlyReason: "newer_version",
			Corrupt:        false,
			ErrorMessage:   fmt.Sprintf("canvas schema version %d is newer than supported version %d", *probe.Version, CurrentSchemaVersion),
		}
	}
	if objectsRaw := bytes.TrimSpace(probe.Objects); len(objectsRaw) > 0 && objectsRaw[0] != '[' {
		return ParseResult{
			Scene:          Scene{Version: *probe.Version, Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "canvas objects field must be an array",
		}
	}
	var scene Scene
	if err := json.Unmarshal(trimmed, &scene); err != nil {
		return ParseResult{
			Scene:          Scene{Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "invalid canvas scene: " + err.Error(),
		}
	}
	if scene.Objects == nil {
		scene.Objects = []Object{}
	}
	for i := range scene.Objects {
		NormalizeCardObject(&scene.Objects[i])
	}
	if len(scene.Objects) > MaxObjects {
		return ParseResult{
			Scene:          Scene{Version: scene.Version, Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   fmt.Sprintf("canvas exceeds maximum of %d objects", MaxObjects),
		}
	}
	if err := ValidateScene(scene); err != nil {
		return ParseResult{
			Scene:          Scene{Version: scene.Version, Objects: []Object{}},
			ReadOnly:       true,
			ReadOnlyReason: "corrupt",
			Corrupt:        true,
			ErrorMessage:   "invalid canvas scene: " + err.Error(),
		}
	}
	return ParseResult{Scene: scene}
}

// Serialize formats scene as a fenced edzet-canvas Markdown code block.
// HTML escaping is disabled so Markdown text and literal "assets/..." paths stay clean.
func Serialize(scene Scene) (string, error) {
	if scene.Version == 0 {
		scene.Version = CurrentSchemaVersion
	}
	if scene.Objects == nil {
		scene.Objects = []Object{}
	}
	if err := ValidateScene(scene); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(scene); err != nil {
		return "", err
	}
	jsonText := strings.TrimRight(buf.String(), "\n")
	// Choose a backtick fence longer than any backtick run in the serialized JSON.
	fence := "```"
	for strings.Contains(jsonText, fence) {
		fence += "`"
	}
	out := fence + FenceTag + "\n" + jsonText + "\n" + fence + "\n"
	if len(out) > MaxCanvasBytes {
		return "", fmt.Errorf("canvas exceeds maximum size of %d bytes", MaxCanvasBytes)
	}
	return out, nil
}

// ValidateScene verifies schema version, object count, unique IDs, coordinates,
// stroke limits, and vault-relative asset paths.
func ValidateScene(scene Scene) error {
	if scene.Version < 1 || scene.Version > CurrentSchemaVersion {
		return fmt.Errorf("unsupported canvas schema version %d", scene.Version)
	}
	if len(scene.Objects) > MaxObjects {
		return fmt.Errorf("canvas cannot exceed %d objects", MaxObjects)
	}
	if scene.Meta.GridSize != 0 && (!isFinite(scene.Meta.GridSize) || scene.Meta.GridSize < 1 || scene.Meta.GridSize > 1000) {
		return fmt.Errorf("invalid gridSize %v", scene.Meta.GridSize)
	}
	seen := make(map[string]struct{}, len(scene.Objects))
	for i, obj := range scene.Objects {
		if err := ValidateObject(obj); err != nil {
			return fmt.Errorf("object[%d] (%s): %w", i, obj.ID, err)
		}
		if _, dup := seen[obj.ID]; dup {
			return fmt.Errorf("duplicate object id %q", obj.ID)
		}
		seen[obj.ID] = struct{}{}
	}
	return nil
}

// ValidateObject validates one canvas object's identity, geometry, stroke points,
// connector endpoints, and media asset paths.
func ValidateObject(obj Object) error {
	if strings.TrimSpace(obj.ID) == "" {
		return errors.New("object id is required")
	}
	if strings.TrimSpace(obj.Type) == "" {
		return errors.New("object type is required")
	}
	if err := validateCoord("x", obj.X); err != nil {
		return err
	}
	if err := validateCoord("y", obj.Y); err != nil {
		return err
	}
	if err := validateNonNegCoord("width", obj.Width); err != nil {
		return err
	}
	if err := validateNonNegCoord("height", obj.Height); err != nil {
		return err
	}
	if !isFinite(obj.Rotation) || math.Abs(obj.Rotation) > 36000 {
		return fmt.Errorf("invalid rotation %v", obj.Rotation)
	}
	if obj.Style != nil {
		if obj.Style.StrokeWidth != nil && (!isFinite(*obj.Style.StrokeWidth) || *obj.Style.StrokeWidth < 0 || *obj.Style.StrokeWidth > 200) {
			return errors.New("invalid strokeWidth")
		}
		if obj.Style.Opacity != nil && (!isFinite(*obj.Style.Opacity) || *obj.Style.Opacity < 0 || *obj.Style.Opacity > 1) {
			return errors.New("opacity must be between 0 and 1")
		}
		if obj.Style.FontSize != nil && (!isFinite(*obj.Style.FontSize) || *obj.Style.FontSize <= 0 || *obj.Style.FontSize > 1000) {
			return errors.New("invalid fontSize")
		}
		if obj.Style.CornerRadius != nil && (!isFinite(*obj.Style.CornerRadius) || *obj.Style.CornerRadius < 0 || *obj.Style.CornerRadius > 10000) {
			return errors.New("invalid cornerRadius")
		}
	}
	if obj.Type == TypeStroke {
		if len(obj.Points) > MaxPointsPerStroke {
			return fmt.Errorf("stroke exceeds maximum of %d points", MaxPointsPerStroke)
		}
		for i, pt := range obj.Points {
			if len(pt) < 2 || len(pt) > 3 {
				return fmt.Errorf("stroke point %d must have 2 or 3 coordinates", i)
			}
			if !isFinite(pt[0]) || !isFinite(pt[1]) || math.Abs(pt[0]) > 2*MaxCoord || math.Abs(pt[1]) > 2*MaxCoord {
				return fmt.Errorf("stroke point %d has out-of-range coordinates", i)
			}
			if len(pt) == 3 && (!isFinite(pt[2]) || pt[2] < 0 || pt[2] > 1) {
				return fmt.Errorf("stroke point %d has invalid pressure", i)
			}
		}
	}
	if obj.Type == TypeConnector {
		if obj.From == nil || obj.To == nil {
			return errors.New("connector requires both from and to endpoints")
		}
		if err := validateConnectorEnd("from", obj.From); err != nil {
			return err
		}
		if err := validateConnectorEnd("to", obj.To); err != nil {
			return err
		}
	}
	if obj.Background != "" {
		if _, err := vault.MediaName(obj.Background); err != nil {
			return fmt.Errorf("invalid frame background media path %q: %w", obj.Background, err)
		}
	}
	if obj.Asset != "" {
		if _, err := vault.MediaName(obj.Asset); err != nil {
			return fmt.Errorf("invalid card asset media path %q: %w", obj.Asset, err)
		}
	}
	if obj.Target != nil && obj.Target.Poster != "" {
		if _, err := vault.MediaName(obj.Target.Poster); err != nil {
			return fmt.Errorf("invalid card poster media path %q: %w", obj.Target.Poster, err)
		}
	}
	if obj.Target != nil && obj.Target.SnapshotAsset != "" {
		if _, err := vault.MediaName(obj.Target.SnapshotAsset); err != nil {
			return fmt.Errorf("invalid card snapshot media path %q: %w", obj.Target.SnapshotAsset, err)
		}
	}
	return nil
}

func validateConnectorEnd(label string, end *ConnectorEnd) error {
	if err := validateCoord(label+".x", end.X); err != nil {
		return err
	}
	if err := validateCoord(label+".y", end.Y); err != nil {
		return err
	}
	if end.AnchorX != nil && (!isFinite(*end.AnchorX) || *end.AnchorX < 0 || *end.AnchorX > 1) {
		return fmt.Errorf("%s.anchorX must be between 0 and 1", label)
	}
	if end.AnchorY != nil && (!isFinite(*end.AnchorY) || *end.AnchorY < 0 || *end.AnchorY > 1) {
		return fmt.Errorf("%s.anchorY must be between 0 and 1", label)
	}
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validateCoord(name string, v float64) error {
	if !isFinite(v) || v < -MaxCoord || v > MaxCoord {
		return fmt.Errorf("%s must be finite within [-%.0f, %.0f]", name, MaxCoord, MaxCoord)
	}
	return nil
}

func validateNonNegCoord(name string, v float64) error {
	if !isFinite(v) || v < 0 || v > MaxCoord {
		return fmt.Errorf("%s must be finite within [0, %.0f]", name, MaxCoord)
	}
	return nil
}

// IsSafeCardURL reports whether raw is a syntactically valid http:// or https://
// URL with a non-empty host and no control characters.
func IsSafeCardURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func styleColorsChanged(a, b *Style) bool {
	var aNote, aFill, aStroke string
	if a != nil {
		aNote, aFill, aStroke = a.NoteColor, a.FillColor, a.StrokeColor
	}
	var bNote, bFill, bStroke string
	if b != nil {
		bNote, bFill, bStroke = b.NoteColor, b.FillColor, b.StrokeColor
	}
	return aNote != bNote || aFill != bFill || aStroke != bStroke
}

// MergePreservedExtra carries forward unknown keys from current into next when
// next omits them, preventing desktop saves from stripping unknown fields.
func MergePreservedExtra(current, next Scene) Scene {
	out := next.Clone()
	out.Extra = mergeRawMaps(current.Extra, out.Extra)
	out.Meta.Extra = mergeRawMaps(current.Meta.Extra, out.Meta.Extra)
	byID := make(map[string]Object, len(current.Objects))
	for _, obj := range current.Objects {
		byID[obj.ID] = obj
	}
	for i := range out.Objects {
		prev, ok := byID[out.Objects[i].ID]
		if !ok {
			continue
		}
		out.Objects[i].Extra = mergeRawMaps(prev.Extra, out.Objects[i].Extra)
		if styleColorsChanged(prev.Style, out.Objects[i].Style) && out.Objects[i].Extra != nil {
			delete(out.Objects[i].Extra, "jcColor")
		}
		if out.Objects[i].Style != nil && prev.Style != nil {
			out.Objects[i].Style.Extra = mergeRawMaps(prev.Style.Extra, out.Objects[i].Style.Extra)
		}
		if out.Objects[i].From != nil && prev.From != nil {
			out.Objects[i].From.Extra = mergeRawMaps(prev.From.Extra, out.Objects[i].From.Extra)
		}
		if out.Objects[i].To != nil && prev.To != nil {
			out.Objects[i].To.Extra = mergeRawMaps(prev.To.Extra, out.Objects[i].To.Extra)
		}
		if out.Objects[i].Target != nil && prev.Target != nil {
			out.Objects[i].Target.Extra = mergeRawMaps(prev.Target.Extra, out.Objects[i].Target.Extra)
		}
	}
	return out
}

func mergeRawMaps(base, override map[string]json.RawMessage) map[string]json.RawMessage {
	if len(base) == 0 {
		return cloneRawMap(override)
	}
	out := cloneRawMap(base)
	for k, v := range override {
		out[k] = slices.Clone(v)
	}
	return out
}

// extractFencedCanvasJSON locates the fenced ```edzet-canvas block inside a
// Markdown document body and returns its raw JSON bytes.
func extractFencedCanvasJSON(body string) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	var payload []string
	for _, line := range lines {
		trimmedLeft := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmedLeft)
		if !inFence {
			if indent <= 3 && len(trimmedLeft) >= 3 && (trimmedLeft[0] == '`' || trimmedLeft[0] == '~') {
				ch := trimmedLeft[0]
				n := 0
				for n < len(trimmedLeft) && trimmedLeft[n] == ch {
					n++
				}
				if n >= 3 {
					info := strings.TrimSpace(trimmedLeft[n:])
					if info == FenceTag || strings.HasPrefix(info, FenceTag+" ") || strings.HasPrefix(info, FenceTag+"\t") {
						inFence = true
						fenceChar = ch
						fenceLen = n
						continue
					}
				}
			}
			continue
		}
		if indent <= 3 && len(trimmedLeft) >= fenceLen && trimmedLeft[0] == fenceChar {
			n := 0
			for n < len(trimmedLeft) && trimmedLeft[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.TrimSpace(trimmedLeft[n:]) == "" {
				return []byte(strings.Join(payload, "\n")), nil
			}
		}
		payload = append(payload, line)
	}
	if inFence {
		return nil, errors.New("unclosed edzet-canvas code fence")
	}
	return nil, errors.New("missing edzet-canvas code fence")
}

// marshalWithExtra marshals known (without HTML escaping) and appends unknown keys
// from extra in deterministic sorted order.
func marshalWithExtra(known any, extra map[string]json.RawMessage) ([]byte, error) {
	var baseBuf bytes.Buffer
	enc := json.NewEncoder(&baseBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(known); err != nil {
		return nil, err
	}
	base := bytes.TrimSpace(baseBuf.Bytes())
	if len(extra) == 0 {
		return base, nil
	}
	if len(base) < 2 || base[0] != '{' || base[len(base)-1] != '}' {
		return base, nil
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var out bytes.Buffer
	out.Write(base[:len(base)-1])
	hasContent := len(bytes.TrimSpace(base[1:len(base)-1])) > 0
	for _, k := range keys {
		val := bytes.TrimSpace(extra[k])
		if len(val) == 0 {
			continue
		}
		var kbBuf bytes.Buffer
		kEnc := json.NewEncoder(&kbBuf)
		kEnc.SetEscapeHTML(false)
		if err := kEnc.Encode(k); err != nil {
			return nil, err
		}
		if hasContent {
			out.WriteByte(',')
		}
		out.Write(bytes.TrimSpace(kbBuf.Bytes()))
		out.WriteByte(':')
		out.Write(val)
		hasContent = true
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// unmarshalWithExtra decodes data into dst and stores any key not in knownKeys
// into *extra as raw JSON.
func unmarshalWithExtra(data []byte, dst any, knownKeys map[string]struct{}, extra *map[string]json.RawMessage) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var unk map[string]json.RawMessage
	for k, v := range raw {
		if _, ok := knownKeys[k]; !ok {
			if unk == nil {
				unk = make(map[string]json.RawMessage)
			}
			unk[k] = slices.Clone(v)
		}
	}
	*extra = unk
	return nil
}

func cloneRawMap(m map[string]json.RawMessage) map[string]json.RawMessage {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		out[k] = slices.Clone(v)
	}
	return out
}

func cloneFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
