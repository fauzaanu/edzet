package annotations

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// BindingName is the CDP Runtime.addBinding function name invoked by overlay.js
// with JSON-encoded OverlayEvent payloads.
const BindingName = "__edzetAnnotationEvent"

// Annotation highlight colors shared across the overlay, trail store, and UI.
const (
	ColorAmber  = "amber"
	ColorBlue   = "blue"
	ColorGreen  = "green"
	ColorRose   = "rose"
	ColorViolet = "violet"
)

// Anchor statuses reported by overlay.js in "anchor_status" events.
const (
	AnchorStatusAnchored   = "anchored"
	AnchorStatusUnanchored = "unanchored"
	AnchorStatusPageLevel  = "page_level"
)

// Event types emitted by overlay.js over BindingName.
const (
	EventReady          = "ready"
	EventCreate         = "create"
	EventUpdate         = "update"
	EventDelete         = "delete"
	EventRepin          = "repin"
	EventHeal           = "heal"
	EventAnchorStatus   = "anchor_status"
	EventPinModeChanged = "pin_mode_changed"
	EventContextTarget  = "context_target"
	EventSelect         = "select"
	EventClipElement    = "clip_element"
)

// ClipModeToken is passed as repinAnnotationID to StartPinMode to enter
// one-shot element clipping mode (hover & click any DOM element to screenshot
// and send it to a Canvas board without creating a page annotation).
const ClipModeToken = "__edzet_clip__"

//go:embed overlay.js
var overlayScript string

// OverlayScript returns the self-contained Shadow DOM annotation overlay IIFE.
// It is idempotent and safe to inject via Page.addScriptToEvaluateOnNewDocument
// or Runtime.evaluate.
func OverlayScript() string {
	return overlayScript
}

// NormalizeColor returns a canonical annotation color, defaulting to ColorAmber
// for empty or unrecognized inputs.
func NormalizeColor(color string) string {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case ColorAmber:
		return ColorAmber
	case ColorBlue:
		return ColorBlue
	case ColorGreen:
		return ColorGreen
	case ColorRose:
		return ColorRose
	case ColorViolet:
		return ColorViolet
	default:
		return ColorAmber
	}
}

// AnchorRect represents normalized (0..1) coordinates within an anchored
// element's bounding box where a pin marker attaches.
type AnchorRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// OverlayAnnotation matches the shared annotation JSON contract exchanged
// between the page overlay, trail store, and frontend UI.
type OverlayAnnotation struct {
	ID           string      `json:"id"`
	Node         string      `json:"node,omitempty"`
	Selector     string      `json:"selector,omitempty"`
	Exact        string      `json:"exact,omitempty"`
	ElementLabel string      `json:"elementLabel,omitempty"`
	Prefix       string      `json:"prefix,omitempty"`
	Suffix       string      `json:"suffix,omitempty"`
	Rect         *AnchorRect `json:"rect,omitempty"`
	Color        string      `json:"color,omitempty"`
	PageLevel    bool        `json:"pageLevel"`
	Unanchored   bool        `json:"unanchored"`
	Quote        string      `json:"quote,omitempty"`
	Body         string      `json:"body,omitempty"`
}

// OverlayEvent represents a single JSON payload emitted by overlay.js through
// the CDP binding (__edzetAnnotationEvent).
type OverlayEvent struct {
	Type         string             `json:"type"`
	ID           string             `json:"id,omitempty"`
	Annotation   *OverlayAnnotation `json:"annotation,omitempty"`
	Body         string             `json:"body,omitempty"`
	Color        string             `json:"color,omitempty"`
	Selector     string             `json:"selector,omitempty"`
	ElementLabel string             `json:"elementLabel,omitempty"`
	Exact        string             `json:"exact,omitempty"`
	Prefix       string             `json:"prefix,omitempty"`
	Suffix       string             `json:"suffix,omitempty"`
	Rect         *AnchorRect        `json:"rect,omitempty"`
	Statuses     map[string]string  `json:"statuses,omitempty"`
	Active       bool               `json:"active,omitempty"`
	RepinID      string             `json:"repinId,omitempty"`
	X            float64            `json:"x,omitempty"`
	Y            float64            `json:"y,omitempty"`
}

// ParseOverlayEvent parses and validates a JSON event string delivered by the
// CDP Runtime.bindingCalled payload for BindingName.
func ParseOverlayEvent(raw string) (OverlayEvent, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return OverlayEvent{}, errors.New("annotations: empty overlay event payload")
	}

	var evt OverlayEvent
	if err := json.Unmarshal([]byte(trimmed), &evt); err != nil {
		return OverlayEvent{}, fmt.Errorf("annotations: decode overlay event: %w", err)
	}
	evt.Type = strings.TrimSpace(evt.Type)
	if evt.Type == "" {
		return OverlayEvent{}, errors.New("annotations: overlay event missing type")
	}

	if evt.Color != "" {
		evt.Color = NormalizeColor(evt.Color)
	}
	if evt.Annotation != nil {
		evt.Annotation.Color = NormalizeColor(evt.Annotation.Color)
	}

	switch evt.Type {
	case EventCreate:
		if evt.Annotation == nil {
			return OverlayEvent{}, errors.New("annotations: create event missing annotation")
		}
	case EventUpdate, EventDelete, EventRepin, EventHeal:
		if strings.TrimSpace(evt.ID) == "" {
			return OverlayEvent{}, fmt.Errorf("annotations: %s event missing id", evt.Type)
		}
	}

	return evt, nil
}

type setAnnotationsOpts struct {
	Visible      bool   `json:"visible"`
	ActiveNodeID string `json:"activeNodeId,omitempty"`
}

// BuildSetAnnotationsJS returns a safe JS expression that reconciles the
// overlay annotations and options on window.__edzetOverlay.
func BuildSetAnnotationsJS(anns []OverlayAnnotation, visible bool, activeNodeID string) (string, error) {
	normalized := make([]OverlayAnnotation, len(anns))
	for i, ann := range anns {
		ann.Color = NormalizeColor(ann.Color)
		normalized[i] = ann
	}

	annsJSON, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("annotations: marshal annotations: %w", err)
	}
	optsJSON, err := json.Marshal(setAnnotationsOpts{
		Visible:      visible,
		ActiveNodeID: activeNodeID,
	})
	if err != nil {
		return "", fmt.Errorf("annotations: marshal options: %w", err)
	}
	return fmt.Sprintf("window.__edzetOverlay && window.__edzetOverlay.setAnnotations(%s, %s)", annsJSON, optsJSON), nil
}

// BuildStartPinModeJS returns a safe JS expression entering one-shot crosshair
// pin mode. If repinID is non-empty, clicking an element emits a "repin" event
// for that annotation instead of opening the new-note composer.
func BuildStartPinModeJS(repinID string) (string, error) {
	if repinID == "" {
		return "window.__edzetOverlay && window.__edzetOverlay.startPinMode()", nil
	}
	idJSON, err := json.Marshal(repinID)
	if err != nil {
		return "", fmt.Errorf("annotations: marshal repin id: %w", err)
	}
	return fmt.Sprintf("window.__edzetOverlay && window.__edzetOverlay.startPinMode(%s)", idJSON), nil
}

// BuildCancelPinModeJS returns a safe JS expression exiting pin mode cleanly.
func BuildCancelPinModeJS() string {
	return "window.__edzetOverlay && window.__edzetOverlay.cancelPinMode()"
}

func sanitizeCoord(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// BuildAddNoteAtPointJS returns a safe JS expression opening the inline note
// composer anchored to the deepest DOM element at viewport DIP coordinates (x, y).
func BuildAddNoteAtPointJS(x, y float64) string {
	xs := strconv.FormatFloat(sanitizeCoord(x), 'f', -1, 64)
	ys := strconv.FormatFloat(sanitizeCoord(y), 'f', -1, 64)
	return fmt.Sprintf("window.__edzetOverlay && window.__edzetOverlay.addNoteAtPoint(%s, %s)", xs, ys)
}

// BuildFocusAnnotationJS returns a safe JS expression scrolling to, pulsing,
// and opening the popover for the given annotation ID.
func BuildFocusAnnotationJS(id string) (string, error) {
	idJSON, err := json.Marshal(id)
	if err != nil {
		return "", fmt.Errorf("annotations: marshal annotation id: %w", err)
	}
	return fmt.Sprintf("window.__edzetOverlay && window.__edzetOverlay.focusAnnotation(%s)", idJSON), nil
}

// BuildSetPinsVisibleJS returns a safe JS expression toggling pin visibility on
// the page (quiet view).
func BuildSetPinsVisibleJS(visible bool) string {
	if visible {
		return "window.__edzetOverlay && window.__edzetOverlay.setPinsVisible(true)"
	}
	return "window.__edzetOverlay && window.__edzetOverlay.setPinsVisible(false)"
}

// BuildSetCosmeticCSSJS returns a safe JS expression injecting or clearing the
// cosmetic container-hiding stylesheet in the page.
func BuildSetCosmeticCSSJS(css string) (string, error) {
	cssJSON, err := json.Marshal(css)
	if err != nil {
		return "", fmt.Errorf("annotations: marshal cosmetic css: %w", err)
	}
	return fmt.Sprintf("window.__edzetOverlay && window.__edzetOverlay.setCosmeticCSS(%s)", cssJSON), nil
}
