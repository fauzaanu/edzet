package recorder

import (
	"math"
	"sort"
	"strings"
)

const (
	cameraMinSpacingMs    int64   = 160
	cameraMinEaseMs       int64   = 140
	cameraMaxEaseMs       int64   = 340
	cameraInitialAnchorMs int64   = 2500
	cameraPunchHoldMs     int64   = 1600
	cameraBaseZoom        float64 = 1.05
	cameraPunchZoom       float64 = 1.28
	cameraDeadzone        float64 = 0.025
	cameraCursorAlpha     float64 = 0.42
	cameraActionAlpha     float64 = 0.75
	cameraTargetAR9x16    float64 = 9.0 / 16.0

	defaultDirectorHoldMs      int64   = 1500
	directorCursorDwellMs      int64   = 500
	directorSwitchEaseMs       int64   = 280
	directorPanEaseMs          int64   = 200
	smartFocusInactivityHoldMs int64   = 2200
	smartFocusEaseMs           int64   = 320
	smartFocusPullbackEaseMs   int64   = 360
	hudExclusionMarginY        float64 = 0.008
	defaultSplitTopPane                = "workspace"
	defaultSplitBottomPane             = "chat"
	defaultSplitRatio          float64 = 0.58
)

var defaultPaneRects = map[string][4]float64{
	"projects":  {0.00, 0.00, 0.22, 1.00},
	"sidebar":   {0.00, 0.00, 0.22, 1.00},
	"workspace": {0.22, 0.00, 0.50, 1.00},
	"extension": {0.22, 0.00, 0.50, 1.00},
	"chat":      {0.72, 0.00, 0.28, 1.00},
	"composer":  {0.72, 0.72, 0.28, 0.28},
	"usage":     {0.00, 0.65, 0.22, 0.35},
}

// GenerateCamera builds smooth eased camera keyframes from markers.
// For non-9:16 aspect ratios or FramingFit mode, it returns a single full-frame keyframe.
func GenerateCamera(meta TakeMeta, markers []Marker, aspectRatio string, mode string) []CameraKeyframe {
	canvas := CanvasSpec{
		AspectRatio:     aspectRatio,
		VerticalFraming: mode,
		SplitTopPane:    defaultSplitTopPane,
		SplitBottomPane: defaultSplitBottomPane,
		SplitRatio:      defaultSplitRatio,
		DirectorHoldMs:  defaultDirectorHoldMs,
	}
	return GenerateCameraWithCanvas(meta, markers, canvas, nil)
}

// GenerateCameraWithCanvas builds smooth eased camera keyframes honoring full
// CanvasSpec vertical framing parameters (auto-follow, pane-director, split-stack, fit),
// boundary-respecting HTML focus framing, recording HUD exclusion, and per-segment
// PaneOverride / CustomCropRect directives.
func GenerateCameraWithCanvas(meta TakeMeta, markers []Marker, canvas CanvasSpec, segments []CutSegment) []CameraKeyframe {
	mode := canvas.VerticalFraming
	if mode == "" {
		mode = FramingAutoFollow
	}
	srcW := float64(meta.Capture.Width)
	srcH := float64(meta.Capture.Height)
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}

	sorted := make([]Marker, len(markers))
	copy(sorted, markers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TMs < sorted[j].TMs
	})

	if mode == FramingFit || canvas.AspectRatio != Aspect9x16 {
		base := []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 450},
		}
		if hasAnyCustomCrop(segments) {
			return applySegmentPaneOverrides(base, segments, sorted, canvas, srcW, srcH)
		}
		return base
	}

	var keyframes []CameraKeyframe
	switch mode {
	case FramingPaneDirector:
		keyframes = generatePaneDirectorCamera(meta, sorted, canvas, srcW, srcH)
	case FramingSplitStack:
		keyframes = generateSplitStackCamera(meta, sorted, canvas)
	default:
		keyframes = generateAutoFollowCamera(meta, sorted, srcW, srcH)
	}

	if hasAnySegmentCameraOverride(segments) {
		keyframes = applySegmentPaneOverrides(keyframes, segments, sorted, canvas, srcW, srcH)
	}
	return keyframes
}

func generateAutoFollowCamera(meta TakeMeta, sorted []Marker, srcW, srcH float64) []CameraKeyframe {
	// Anchor t=0 to the first cursor/click/target position within the first 2500 ms
	// so the video starts already framed on the user's cursor instead of empty center.
	initZoom := cameraBaseZoom
	initCX, initCY := 0.5, 0.5
	for _, m := range sorted {
		if m.TMs > cameraInitialAnchorMs {
			break
		}
		if cx, cy, ok := markerCameraTarget(m); ok {
			initCX, initCY = cx, cy
			if m.TMs <= 0 && (m.Type == "click" || m.Type == "typing_start") {
				initZoom = cameraPunchZoom
			}
			break
		}
	}
	initCX, initCY = clampCenterForAspect(initZoom, initCX, initCY, srcW, srcH, cameraTargetAR9x16)

	keyframes := []CameraKeyframe{
		{SrcTimeMs: 0, Zoom: initZoom, CX: initCX, CY: initCY, EaseMs: cameraMinEaseMs},
	}

	smoothCX, smoothCY := initCX, initCY
	lastEmitMs := int64(0)
	lastEmitZoom, lastEmitCX, lastEmitCY := initZoom, initCX, initCY
	punchHoldUntilMs := int64(-1)
	if initZoom == cameraPunchZoom {
		punchHoldUntilMs = cameraPunchHoldMs
	}

	for _, m := range sorted {
		targetCX, targetCY, ok := markerCameraTarget(m)
		if !ok {
			continue
		}
		targetCX = clampFloat(targetCX, 0.0, 1.0)
		targetCY = clampFloat(targetCY, 0.0, 1.0)

		tMs := m.TMs
		if tMs < 0 {
			tMs = 0
		}
		if meta.DurationMediaMs > 0 && tMs > meta.DurationMediaMs {
			tMs = meta.DurationMediaMs
		}

		isPunch := m.Type == "click" || m.Type == "typing_start"
		if isPunch {
			punchHoldUntilMs = tMs + cameraPunchHoldMs
		}

		targetZoom := cameraBaseZoom
		if tMs <= punchHoldUntilMs {
			targetZoom = cameraPunchZoom
		}

		alpha := cameraActionAlpha
		if m.Type == "cursor" {
			alpha = cameraCursorAlpha
		}
		smoothCX += alpha * (targetCX - smoothCX)
		smoothCY += alpha * (targetCY - smoothCY)

		clampedCX, clampedCY := clampCenterForAspect(targetZoom, smoothCX, smoothCY, srcW, srcH, cameraTargetAR9x16)

		if tMs == 0 {
			keyframes[0].Zoom = targetZoom
			keyframes[0].CX = clampedCX
			keyframes[0].CY = clampedCY
			lastEmitZoom, lastEmitCX, lastEmitCY = targetZoom, clampedCX, clampedCY
			continue
		}

		dt := tMs - lastEmitMs
		if dt < cameraMinSpacingMs {
			continue
		}

		zoomChanged := math.Abs(targetZoom-lastEmitZoom) >= 0.02
		dist := math.Hypot(clampedCX-lastEmitCX, clampedCY-lastEmitCY)
		if !zoomChanged && dist < cameraDeadzone {
			continue
		}

		easeMs := clampInt64(dt, cameraMinEaseMs, cameraMaxEaseMs)
		if len(keyframes) > 0 {
			prev := &keyframes[len(keyframes)-1]
			gap := tMs - prev.SrcTimeMs
			if prev.EaseMs > gap {
				prev.EaseMs = gap
			}
		}

		keyframes = append(keyframes, CameraKeyframe{
			SrcTimeMs: tMs,
			Zoom:      targetZoom,
			CX:        clampedCX,
			CY:        clampedCY,
			EaseMs:    easeMs,
		})
		lastEmitMs = tMs
		lastEmitZoom, lastEmitCX, lastEmitCY = targetZoom, clampedCX, clampedCY
	}

	return keyframes
}

func canvasSmartHtmlFocus(canvas CanvasSpec) bool {
	return canvas.SmartHtmlFocus == nil || *canvas.SmartHtmlFocus
}

func canvasExcludeRecordingHud(canvas CanvasSpec) bool {
	return canvas.ExcludeRecordingHud == nil || *canvas.ExcludeRecordingHud
}

func isSmartFocusKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "composer", "form", "dialog", "media", "card":
		return true
	default:
		return false
	}
}

func generatePaneDirectorCamera(meta TakeMeta, sorted []Marker, canvas CanvasSpec, srcW, srcH float64) []CameraKeyframe {
	hasLayoutRects := false
	hasSemanticPane := false
	for _, m := range sorted {
		if len(m.LayoutRects) > 0 {
			hasLayoutRects = true
		}
		if m.Pane != "" || m.Zone != "" || isAIMarkerType(m.Type) ||
			m.Type == "browser_focus_rect" || m.Type == "browser_focus_blur" {
			hasSemanticPane = true
		}
	}
	// Graceful fallback for older takes with neither layout_rects nor semantic pane/zone hints.
	if !hasLayoutRects && !hasSemanticPane {
		return generateAutoFollowCamera(meta, sorted, srcW, srcH)
	}

	holdMs := canvas.DirectorHoldMs
	if holdMs <= 0 {
		holdMs = defaultDirectorHoldMs
	}
	smartFocusEnabled := canvasSmartHtmlFocus(canvas)
	excludeHud := canvasExcludeRecordingHud(canvas)

	currentRects := initialLayoutRects(sorted)

	// Anchor initial pane from earliest meaningful marker within initial anchor window.
	activePane := "workspace"
	focusX, focusY := 0.5, 0.5
	for _, m := range sorted {
		if len(m.LayoutRects) > 0 {
			mergeLayoutRects(currentRects, m.LayoutRects)
		}
		if m.TMs > cameraInitialAnchorMs {
			break
		}
		if pane, ok := resolveMarkerPane(m, currentRects); ok {
			activePane = pane
			if fx, fy, fok := markerFocusPoint(m); fok {
				focusX, focusY = fx, fy
			}
			break
		}
	}

	initCrop := computePaneCropRectWithHud(activePane, currentRects, focusX, focusY, srcW, srcH, excludeHud)
	initKF := keyframeFromCropRect(0, initCrop, activePane, directorPanEaseMs, srcW, srcH)
	keyframes := []CameraKeyframe{initKF}

	lastEmitMs := int64(0)
	lastSwitchMs := int64(0)
	lastCrop := initCrop
	lastFocusKind := ""
	pendingCursorPane := ""
	pendingCursorSinceMs := int64(-1)

	var activeFocusRect []float64
	activeFocusKind := ""
	activeFocusLastActivityMs := int64(-1)

	emitKeyframe := func(tMs int64, crop []float64, pane string, easeMs int64, focusRect []float64, focusKind string) {
		if tMs <= 0 {
			kf := keyframeFromCropRect(0, crop, pane, easeMs, srcW, srcH)
			kf.FocusRect = normalizeCropSlice(focusRect)
			kf.FocusKind = focusKind
			keyframes[0] = kf
			lastCrop = crop
			lastFocusKind = focusKind
			return
		}
		if len(keyframes) > 0 {
			prev := &keyframes[len(keyframes)-1]
			gap := tMs - prev.SrcTimeMs
			if gap < cameraMinSpacingMs {
				if pane != prev.Pane || focusKind != prev.FocusKind {
					if gap == 0 {
						kf := keyframeFromCropRect(tMs, crop, pane, easeMs, srcW, srcH)
						kf.FocusRect = normalizeCropSlice(focusRect)
						kf.FocusKind = focusKind
						*prev = kf
						lastCrop = crop
						lastFocusKind = focusKind
						return
					}
				} else {
					return
				}
			}
			if prev.EaseMs > gap {
				prev.EaseMs = gap
			}
			if easeMs > gap {
				easeMs = gap
			}
		}
		kf := keyframeFromCropRect(tMs, crop, pane, easeMs, srcW, srcH)
		kf.FocusRect = normalizeCropSlice(focusRect)
		kf.FocusKind = focusKind
		keyframes = append(keyframes, kf)
		lastEmitMs = tMs
		lastCrop = crop
		lastFocusKind = focusKind
	}

	maybePullBackOnInactivity := func(currentTMs int64) {
		if activePane != "workspace" || len(activeFocusRect) != 4 || activeFocusLastActivityMs < 0 {
			return
		}
		pullbackAt := activeFocusLastActivityMs + smartFocusInactivityHoldMs
		if currentTMs < pullbackAt {
			return
		}
		if meta.DurationMediaMs > 0 && pullbackAt > meta.DurationMediaMs {
			return
		}
		activeFocusRect = nil
		activeFocusKind = ""
		activeFocusLastActivityMs = -1
		wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
		if rectDelta(wsCrop, lastCrop) >= 0.01 || lastFocusKind != "" {
			emitKeyframe(pullbackAt, wsCrop, "workspace", smartFocusPullbackEaseMs, nil, "")
		}
	}

	// Re-initialize currentRects from initial state before full forward walk.
	currentRects = initialLayoutRects(sorted)

	for _, m := range sorted {
		tMs := m.TMs
		if tMs < 0 {
			tMs = 0
		}
		if meta.DurationMediaMs > 0 && tMs > meta.DurationMediaMs {
			tMs = meta.DurationMediaMs
		}

		maybePullBackOnInactivity(tMs)

		layoutChanged := false
		if len(m.LayoutRects) > 0 {
			layoutChanged = mergeLayoutRects(currentRects, m.LayoutRects)
		}

		if fx, fy, fok := markerFocusPoint(m); fok {
			focusX = clampFloat(fx, 0, 1)
			focusY = clampFloat(fy, 0, 1)
		}

		// Handle semantic HTML boundary focus & blur markers inside workspace.
		if m.Type == "browser_focus_blur" || (m.Type == "browser_focus_rect" && strings.EqualFold(strings.TrimSpace(m.FocusKind), "page")) {
			if activePane == "workspace" && len(activeFocusRect) == 4 {
				activeFocusRect = nil
				activeFocusKind = ""
				activeFocusLastActivityMs = -1
				wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
				emitKeyframe(tMs, wsCrop, "workspace", smartFocusPullbackEaseMs, nil, "")
			}
			continue
		}

		if m.Type == "browser_focus_rect" {
			if smartFocusEnabled && len(m.Rect) == 4 && isSmartFocusKind(m.FocusKind) {
				wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
				focusCrop := computeBoundaryRespectingFocusCrop(wsCrop, m.Rect, srcW, srcH)
				normFocus := normalizeCropSlice(m.Rect)
				kind := strings.ToLower(strings.TrimSpace(m.FocusKind))
				switchedPane := activePane != "workspace"
				activePane = "workspace"
				if switchedPane {
					lastSwitchMs = tMs
				}
				pendingCursorPane = ""
				pendingCursorSinceMs = -1
				activeFocusRect = normFocus
				activeFocusKind = kind
				activeFocusLastActivityMs = tMs
				if switchedPane || rectDelta(focusCrop, lastCrop) >= 0.015 || lastFocusKind != kind {
					emitKeyframe(tMs, focusCrop, "workspace", smartFocusEaseMs, normFocus, kind)
				}
			}
			continue
		}

		pane, hasPane := resolveMarkerPane(m, currentRects)
		if !hasPane {
			if layoutChanged {
				var newCrop []float64
				if activePane == "workspace" && len(activeFocusRect) == 4 && smartFocusEnabled {
					wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
					newCrop = computeBoundaryRespectingFocusCrop(wsCrop, activeFocusRect, srcW, srcH)
				} else {
					newCrop = computePaneCropRectWithHud(activePane, currentRects, focusX, focusY, srcW, srcH, excludeHud)
				}
				if rectDelta(newCrop, lastCrop) >= 0.015 {
					emitKeyframe(tMs, newCrop, activePane, directorPanEaseMs, activeFocusRect, activeFocusKind)
				}
			}
			continue
		}

		if pane == activePane {
			pendingCursorPane = ""
			pendingCursorSinceMs = -1
			if activePane == "workspace" && len(activeFocusRect) == 4 {
				// Keep smart focus alive while user types or clicks inside the focused element.
				if m.Type == "typing_start" || m.Type == "typing_end" || m.Type == "click" {
					activeFocusLastActivityMs = tMs
				}
				if layoutChanged {
					wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
					newCrop := computeBoundaryRespectingFocusCrop(wsCrop, activeFocusRect, srcW, srcH)
					if rectDelta(newCrop, lastCrop) >= 0.015 {
						emitKeyframe(tMs, newCrop, activePane, directorPanEaseMs, activeFocusRect, activeFocusKind)
					}
				}
				continue
			}
			newCrop := computePaneCropRectWithHud(activePane, currentRects, focusX, focusY, srcW, srcH, excludeHud)
			if rectDelta(newCrop, lastCrop) >= cameraDeadzone && tMs-lastEmitMs >= cameraMinSpacingMs {
				emitKeyframe(tMs, newCrop, activePane, directorPanEaseMs, nil, "")
			}
			continue
		}

		// Candidate switch to a different pane.
		isExplicit := m.Type == "click" || m.Type == "typing_start"
		isAIOrTool := isAIMarkerType(m.Type) || m.Type == "tool_start" || m.Type == "manual_marker"
		shouldSwitch := false

		switch {
		case isExplicit:
			// Explicit typing or click into a different pane switches immediately.
			shouldSwitch = true
		case isAIOrTool:
			// AI/tool transitions respect DirectorHoldMs hysteresis unless no switch has happened yet.
			if lastSwitchMs == 0 || tMs-lastSwitchMs >= holdMs {
				shouldSwitch = true
			}
		case m.Type == "cursor":
			// Passive cursor crossings require both DirectorHoldMs since last switch
			// and sustained dwell inside the new pane to prevent camera whiplash.
			if pendingCursorPane != pane {
				pendingCursorPane = pane
				pendingCursorSinceMs = tMs
			} else if tMs-lastSwitchMs >= holdMs && tMs-pendingCursorSinceMs >= directorCursorDwellMs {
				shouldSwitch = true
			}
		default:
			if tMs-lastSwitchMs >= holdMs {
				shouldSwitch = true
			}
		}

		if shouldSwitch {
			activePane = pane
			lastSwitchMs = tMs
			pendingCursorPane = ""
			pendingCursorSinceMs = -1
			activeFocusRect = nil
			activeFocusKind = ""
			activeFocusLastActivityMs = -1
			newCrop := computePaneCropRectWithHud(activePane, currentRects, focusX, focusY, srcW, srcH, excludeHud)
			emitKeyframe(tMs, newCrop, activePane, directorSwitchEaseMs, nil, "")
		} else if layoutChanged {
			var newCrop []float64
			if activePane == "workspace" && len(activeFocusRect) == 4 && smartFocusEnabled {
				wsCrop := computePaneCropRectWithHud("workspace", currentRects, focusX, focusY, srcW, srcH, excludeHud)
				newCrop = computeBoundaryRespectingFocusCrop(wsCrop, activeFocusRect, srcW, srcH)
			} else {
				newCrop = computePaneCropRectWithHud(activePane, currentRects, focusX, focusY, srcW, srcH, excludeHud)
			}
			if rectDelta(newCrop, lastCrop) >= 0.015 {
				emitKeyframe(tMs, newCrop, activePane, directorPanEaseMs, activeFocusRect, activeFocusKind)
			}
		}
	}

	// Pull back cleanly to Full Browser if focus was still active and sufficient tail time remains.
	if meta.DurationMediaMs > 0 {
		maybePullBackOnInactivity(meta.DurationMediaMs)
	}

	return keyframes
}

func generateSplitStackCamera(meta TakeMeta, sorted []Marker, canvas CanvasSpec) []CameraKeyframe {
	topPane := normalizePaneName(canvas.SplitTopPane)
	if topPane == "" {
		topPane = defaultSplitTopPane
	}
	bottomPane := normalizePaneName(canvas.SplitBottomPane)
	if bottomPane == "" {
		bottomPane = defaultSplitBottomPane
	}

	excludeHud := canvasExcludeRecordingHud(canvas)
	currentRects := initialLayoutRects(sorted)
	topRect := rectSliceForPaneWithHud(topPane, currentRects, excludeHud)
	botRect := rectSliceForPaneWithHud(bottomPane, currentRects, excludeHud)

	keyframes := []CameraKeyframe{{
		SrcTimeMs:       0,
		Zoom:            1.0,
		CX:              0.5,
		CY:              0.5,
		EaseMs:          260,
		Pane:            FramingSplitStack,
		SplitTopRect:    topRect,
		SplitBottomRect: botRect,
	}}

	lastTop := topRect
	lastBot := botRect

	for _, m := range sorted {
		if len(m.LayoutRects) == 0 {
			continue
		}
		mergeLayoutRects(currentRects, m.LayoutRects)
		tMs := m.TMs
		if tMs < 0 {
			tMs = 0
		}
		if meta.DurationMediaMs > 0 && tMs > meta.DurationMediaMs {
			tMs = meta.DurationMediaMs
		}
		nextTop := rectSliceForPaneWithHud(topPane, currentRects, excludeHud)
		nextBot := rectSliceForPaneWithHud(bottomPane, currentRects, excludeHud)
		if rectDelta(nextTop, lastTop) < 0.01 && rectDelta(nextBot, lastBot) < 0.01 {
			continue
		}
		if tMs == 0 {
			keyframes[0].SplitTopRect = nextTop
			keyframes[0].SplitBottomRect = nextBot
			lastTop, lastBot = nextTop, nextBot
			continue
		}
		easeMs := int64(260)
		prev := &keyframes[len(keyframes)-1]
		gap := tMs - prev.SrcTimeMs
		if gap < cameraMinSpacingMs {
			continue
		}
		if prev.EaseMs > gap {
			prev.EaseMs = gap
		}
		if easeMs > gap {
			easeMs = gap
		}
		keyframes = append(keyframes, CameraKeyframe{
			SrcTimeMs:       tMs,
			Zoom:            1.0,
			CX:              0.5,
			CY:              0.5,
			EaseMs:          easeMs,
			Pane:            FramingSplitStack,
			SplitTopRect:    nextTop,
			SplitBottomRect: nextBot,
		})
		lastTop, lastBot = nextTop, nextBot
	}

	return keyframes
}

func hasAnyPaneOverride(segments []CutSegment) bool {
	for _, seg := range segments {
		if strings.TrimSpace(seg.PaneOverride) != "" {
			return true
		}
	}
	return false
}

func hasAnyCustomCrop(segments []CutSegment) bool {
	for _, seg := range segments {
		if len(seg.CustomCropRect) == 4 {
			return true
		}
	}
	return false
}

func hasAnySegmentCameraOverride(segments []CutSegment) bool {
	return hasAnyPaneOverride(segments) || hasAnyCustomCrop(segments)
}

// applySegmentPaneOverrides overlays per-segment CustomCropRect and PaneOverride
// directives onto a compiled or generated camera keyframe track.
// CustomCropRect takes priority over PaneOverride and auto-framing.
func applySegmentPaneOverrides(base []CameraKeyframe, segments []CutSegment, sortedMarkers []Marker, canvas CanvasSpec, srcW, srcH float64) []CameraKeyframe {
	if !hasAnySegmentCameraOverride(segments) {
		return base
	}
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}
	excludeHud := canvasExcludeRecordingHud(canvas)

	// Build timeline of layout_rects snapshots from markers (or fall back to default rects).
	type layoutSnap struct {
		tMs   int64
		rects map[string][4]float64
	}
	snaps := make([]layoutSnap, 0)
	cur := initialLayoutRects(sortedMarkers)
	snaps = append(snaps, layoutSnap{tMs: 0, rects: cloneRectMap(cur)})
	for _, m := range sortedMarkers {
		if len(m.LayoutRects) > 0 {
			if mergeLayoutRects(cur, m.LayoutRects) {
				snaps = append(snaps, layoutSnap{tMs: m.TMs, rects: cloneRectMap(cur)})
			}
		}
	}
	rectsAt := func(tMs int64) map[string][4]float64 {
		chosen := snaps[0].rects
		for _, s := range snaps[1:] {
			if s.tMs <= tMs {
				chosen = s.rects
			} else {
				break
			}
		}
		return chosen
	}

	// Collect override ranges.
	type overrideSpan struct {
		start      int64
		end        int64
		pane       string
		customCrop []float64
	}
	allowPaneOverrides := canvas.AspectRatio == "" || canvas.AspectRatio == Aspect9x16
	overrides := make([]overrideSpan, 0)
	for _, seg := range segments {
		if seg.Action == ActionCut || seg.SrcEndMs <= seg.SrcStartMs {
			continue
		}
		if crop := normalizeCropSlice(seg.CustomCropRect); len(crop) == 4 {
			overrides = append(overrides, overrideSpan{
				start:      seg.SrcStartMs,
				end:        seg.SrcEndMs,
				pane:       "custom",
				customCrop: crop,
			})
			continue
		}
		if !allowPaneOverrides {
			continue
		}
		p := normalizePaneOverride(seg.PaneOverride)
		if p == "" {
			continue
		}
		overrides = append(overrides, overrideSpan{
			start: seg.SrcStartMs,
			end:   seg.SrcEndMs,
			pane:  p,
		})
	}
	if len(overrides) == 0 {
		return base
	}
	sort.Slice(overrides, func(i, j int) bool {
		return overrides[i].start < overrides[j].start
	})

	inOverride := func(tMs int64) bool {
		for _, ov := range overrides {
			if tMs >= ov.start && tMs < ov.end {
				return true
			}
		}
		return false
	}

	out := make([]CameraKeyframe, 0, len(base)+len(overrides)*2)
	for _, kf := range base {
		if !inOverride(kf.SrcTimeMs) {
			out = append(out, kf)
		}
	}

	topPane := normalizePaneName(canvas.SplitTopPane)
	if topPane == "" {
		topPane = defaultSplitTopPane
	}
	botPane := normalizePaneName(canvas.SplitBottomPane)
	if botPane == "" {
		botPane = defaultSplitBottomPane
	}

	for _, ov := range overrides {
		rects := rectsAt(ov.start)
		var kf CameraKeyframe
		switch {
		case len(ov.customCrop) == 4:
			kf = keyframeFromCropRect(ov.start, ov.customCrop, "custom", directorSwitchEaseMs, srcW, srcH)
		case ov.pane == "full":
			kf = keyframeFromCropRect(ov.start, []float64{0, 0, 1, 1}, "full", directorSwitchEaseMs, srcW, srcH)
		case ov.pane == FramingSplitStack:
			kf = CameraKeyframe{
				SrcTimeMs:       ov.start,
				Zoom:            1.0,
				CX:              0.5,
				CY:              0.5,
				EaseMs:          directorSwitchEaseMs,
				Pane:            FramingSplitStack,
				SplitTopRect:    rectSliceForPaneWithHud(topPane, rects, excludeHud),
				SplitBottomRect: rectSliceForPaneWithHud(botPane, rects, excludeHud),
			}
		default:
			r := rectSliceForPaneWithHud(ov.pane, rects, excludeHud)
			fx := r[0] + r[2]*0.5
			fy := r[1] + r[3]*0.5
			crop := computePaneCropRectWithHud(ov.pane, rects, fx, fy, srcW, srcH, excludeHud)
			kf = keyframeFromCropRect(ov.start, crop, ov.pane, directorSwitchEaseMs, srcW, srcH)
		}
		out = append(out, kf)

		// Restore base camera at ov.end if no other override starts immediately at ov.end.
		if !inOverride(ov.end) {
			restored := EvalCameraState(base, ov.end)
			restored.SrcTimeMs = ov.end
			restored.EaseMs = directorSwitchEaseMs
			out = append(out, restored)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return out[i].SrcTimeMs < out[j].SrcTimeMs
	})
	// Deduplicate identical timestamps (keeping the latest appended override).
	dedup := make([]CameraKeyframe, 0, len(out))
	for _, kf := range out {
		if len(dedup) > 0 && dedup[len(dedup)-1].SrcTimeMs == kf.SrcTimeMs {
			dedup[len(dedup)-1] = kf
			continue
		}
		dedup = append(dedup, kf)
	}
	for i := 1; i < len(dedup); i++ {
		gap := dedup[i].SrcTimeMs - dedup[i-1].SrcTimeMs
		if dedup[i-1].EaseMs > gap {
			dedup[i-1].EaseMs = gap
		}
	}
	return dedup
}

func initialLayoutRects(sorted []Marker) map[string][4]float64 {
	rects := cloneRectMap(defaultPaneRects)
	for _, m := range sorted {
		if len(m.LayoutRects) > 0 {
			mergeLayoutRects(rects, m.LayoutRects)
			break
		}
	}
	return rects
}

func cloneRectMap(in map[string][4]float64) map[string][4]float64 {
	out := make(map[string][4]float64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mergeLayoutRects(dst map[string][4]float64, src map[string][4]float64) bool {
	changed := false
	for rawKey, r := range src {
		norm := normalizeRect4(r)
		rawLower := strings.ToLower(strings.TrimSpace(rawKey))
		if rawLower == "" {
			continue
		}
		minH := 0.02
		if rawLower == "hud" {
			minH = 0.008
		}
		if norm[2] <= 0.02 || norm[3] <= minH {
			continue
		}
		// Keep "composer" and "hud" under their own keys so neither overwrites
		// the full pane bounds.
		key := rawLower
		if rawLower != "composer" && rawLower != "hud" {
			if normKey := normalizePaneName(rawLower); normKey != "" {
				key = normKey
			}
		}
		prev, exists := dst[key]
		if !exists || rect4Delta(prev, norm) >= 0.005 {
			dst[key] = norm
			changed = true
		}
		if key == "projects" {
			dst["sidebar"] = norm
		}
	}
	return changed
}

func normalizePaneName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chat", "composer":
		return "chat"
	case "projects", "sidebar":
		return "projects"
	case "workspace":
		return "workspace"
	case "extension":
		return "extension"
	case "usage":
		return "usage"
	default:
		return ""
	}
}

func normalizePaneOverride(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "":
		return ""
	case "full":
		return "full"
	case FramingSplitStack:
		return FramingSplitStack
	default:
		return normalizePaneName(name)
	}
}

func isAIMarkerType(typ string) bool {
	switch typ {
	case "ai_start", "ai_thinking_start", "ai_thinking_end", "ai_response", "ai_token", "ai_delta", "ai_text", "ai_end", "ai_done", "ai_error", "ai_cancelled":
		return true
	default:
		return false
	}
}

func resolveMarkerPane(m Marker, rects map[string][4]float64) (string, bool) {
	// 1. Explicit Pane tag on marker.
	if p := normalizePaneName(m.Pane); p != "" {
		return p, true
	}

	// 2. AI lifecycle markers always belong to chat.
	if isAIMarkerType(m.Type) {
		return "chat", true
	}
	if (m.Type == "typing_start" || m.Type == "typing_end") && m.Zone == "chat" {
		return "chat", true
	}

	// 3. Coordinate hit-testing against active layout_rects.
	if m.X != nil && m.Y != nil {
		x, y := *m.X, *m.Y
		// Check extension before workspace so side-by-side or nested extension panes match accurately.
		for _, key := range []string{"extension", "chat", "projects", "workspace"} {
			r, ok := rects[key]
			if !ok || r[2] <= 0.02 || r[3] <= 0.02 {
				continue
			}
			// Skip synthetic fallback extension rect when it's identical to workspace unless explicitly present.
			if key == "extension" {
				if wr, wok := rects["workspace"]; wok && r == wr {
					continue
				}
			}
			if x >= r[0] && x <= r[0]+r[2] && y >= r[1] && y <= r[1]+r[3] {
				return key, true
			}
		}
	}

	// 4. Semantic Zone fallback.
	if p := normalizePaneName(m.Zone); p != "" {
		return p, true
	}
	return "", false
}

func markerFocusPoint(m Marker) (float64, float64, bool) {
	if m.X != nil && m.Y != nil {
		return *m.X, *m.Y, true
	}
	if len(m.Rect) == 4 && m.Rect[2] > 0 && m.Rect[3] > 0 {
		return m.Rect[0] + m.Rect[2]*0.5, m.Rect[1] + m.Rect[3]*0.5, true
	}
	return 0, 0, false
}

func rectSliceForPane(pane string, rects map[string][4]float64) []float64 {
	return rectSliceForPaneWithHud(pane, rects, false)
}

func rectSliceForPaneWithHud(pane string, rects map[string][4]float64, excludeHud bool) []float64 {
	var out []float64
	if r, ok := rects[pane]; ok && r[2] > 0.02 && r[3] > 0.02 {
		out = []float64{r[0], r[1], r[2], r[3]}
	} else if r, ok := defaultPaneRects[pane]; ok {
		out = []float64{r[0], r[1], r[2], r[3]}
	} else {
		out = []float64{0, 0, 1, 1}
	}
	if excludeHud && pane == "workspace" {
		out = applyHudExclusionToWorkspace(out, rects)
	}
	return out
}

// applyHudExclusionToWorkspace clamps the workspace bottom edge cleanly above
// Edzet's bottom recording HUD pill when layoutRects["hud"] sits in the bottom
// 15% of the window and overlaps workspace horizontally.
func applyHudExclusionToWorkspace(ws []float64, rects map[string][4]float64) []float64 {
	if len(ws) != 4 {
		return ws
	}
	hud, ok := rects["hud"]
	if !ok || hud[2] <= 0.01 || hud[3] <= 0.005 {
		return ws
	}
	if hud[1] < 0.85 {
		return ws
	}
	if hud[0] >= ws[0]+ws[2] || hud[0]+hud[2] <= ws[0] {
		return ws
	}
	maxBottom := hud[1] - hudExclusionMarginY
	if maxBottom <= ws[1]+0.10 {
		return ws
	}
	if ws[1]+ws[3] > maxBottom {
		return normalizeCropSlice([]float64{ws[0], ws[1], ws[2], maxBottom - ws[1]})
	}
	return ws
}

// computePaneCropRect returns the full normalized [x, y, w, h] bounds of the
// target pane for 9:16 portrait video without bleeding into neighboring panes.
func computePaneCropRect(pane string, rects map[string][4]float64, fx, fy, srcW, srcH float64) []float64 {
	return computePaneCropRectWithHud(pane, rects, fx, fy, srcW, srcH, true)
}

func computePaneCropRectWithHud(pane string, rects map[string][4]float64, _, _, srcW, srcH float64, excludeHud bool) []float64 {
	r := rectSliceForPaneWithHud(pane, rects, excludeHud)
	rx, ry, rw, rh := r[0], r[1], r[2], r[3]
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}

	panePxW := rw * srcW
	panePxH := rh * srcH
	if panePxW <= 1 || panePxH <= 1 {
		return []float64{0, 0, 1, 1}
	}

	return normalizeCropSlice([]float64{rx, ry, rw, rh})
}

// computeBoundaryRespectingFocusCrop computes a 9:16-friendly crop inside wsRect
// that GUARANTEES 100% of containerRect (plus 4% horizontal breathing margin on
// each side when workspace width permits) stays completely inside the frame,
// positioning containerRect in the lower-middle third (~60% breathing context
// above it so previews/results above a prompt composer remain visible).
func computeBoundaryRespectingFocusCrop(wsRect []float64, containerRect []float64, srcW, srcH float64) []float64 {
	ws := normalizeCropSlice(wsRect)
	if len(ws) != 4 || len(containerRect) != 4 {
		return ws
	}
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}
	wx, wy, ww, wh := ws[0], ws[1], ws[2], ws[3]

	// Clamp containerRect cleanly within workspace bounds.
	left := clampFloat(containerRect[0], wx, wx+ww)
	top := clampFloat(containerRect[1], wy, wy+wh)
	right := clampFloat(containerRect[0]+containerRect[2], left, wx+ww)
	bottom := clampFloat(containerRect[1]+containerRect[3], top, wy+wh)
	cw := right - left
	ch := bottom - top
	if cw <= 0.01 || ch <= 0.01 {
		return ws
	}

	marginX := 0.04 * ww
	marginY := 0.04 * wh
	minCropW := math.Min(ww, math.Max(0.28*ww, 0.14))
	cropW := clampFloat(cw+2.0*marginX, minCropW, ww)
	if cropW < cw {
		cropW = math.Min(ww, cw)
	}

	idealCropH := cropW * srcW / (cameraTargetAR9x16 * srcH)
	minCropH := math.Min(wh, ch+2.0*marginY)
	if minCropH < ch {
		minCropH = math.Min(wh, ch)
	}
	cropH := clampFloat(idealCropH, minCropH, wh)

	// Center horizontally on containerRect and enforce 100% horizontal containment.
	cropX := (left + cw*0.5) - cropW*0.5
	cropX = clampFloat(cropX, wx, wx+ww-cropW)
	if cropX > left {
		cropX = left
	}
	if cropX+cropW < right {
		cropX = right - cropW
	}
	cropX = clampFloat(cropX, wx, wx+ww-cropW)

	// Position vertically with ~60% breathing context ABOVE containerRect
	// (lower-middle third) and enforce 100% vertical containment.
	extraY := cropH - ch
	if extraY < 0 {
		extraY = 0
	}
	cropY := top - 0.60*extraY
	cropY = clampFloat(cropY, wy, wy+wh-cropH)
	if cropY > top {
		cropY = top
	}
	if cropY+cropH < bottom {
		cropY = bottom - cropH
	}
	cropY = clampFloat(cropY, wy, wy+wh-cropH)

	return normalizeCropSlice([]float64{cropX, cropY, cropW, cropH})
}

func keyframeFromCropRect(tMs int64, crop []float64, pane string, easeMs int64, srcW, srcH float64) CameraKeyframe {
	c := normalizeCropSlice(crop)
	cx := c[0] + c[2]*0.5
	cy := c[1] + c[3]*0.5
	baseW := math.Min(1.0, (srcH*cameraTargetAR9x16)/srcW)
	zoom := 1.0
	if c[2] > 0.01 && baseW > 0 {
		zoom = clampFloat(baseW/c[2], 1.0, 4.0)
	}
	return CameraKeyframe{
		SrcTimeMs: tMs,
		Zoom:      zoom,
		CX:        clampFloat(cx, 0, 1),
		CY:        clampFloat(cy, 0, 1),
		EaseMs:    easeMs,
		CropRect:  c,
		Pane:      pane,
	}
}

func normalizeRect4(r [4]float64) [4]float64 {
	x := clampFloat(r[0], 0, 1)
	y := clampFloat(r[1], 0, 1)
	w := clampFloat(r[2], 0, 1-x)
	h := clampFloat(r[3], 0, 1-y)
	return [4]float64{x, y, w, h}
}

func normalizeCropSlice(in []float64) []float64 {
	if len(in) != 4 {
		return nil
	}
	x := clampFloat(in[0], 0, 0.95)
	y := clampFloat(in[1], 0, 0.95)
	w := clampFloat(in[2], 0.05, 1.0-x)
	h := clampFloat(in[3], 0.05, 1.0-y)
	return []float64{x, y, w, h}
}

func rect4Delta(a, b [4]float64) float64 {
	m := 0.0
	for i := range 4 {
		if d := math.Abs(a[i] - b[i]); d > m {
			m = d
		}
	}
	return m
}

func rectDelta(a, b []float64) float64 {
	if len(a) != 4 || len(b) != 4 {
		return 1.0
	}
	m := 0.0
	for i := range 4 {
		if d := math.Abs(a[i] - b[i]); d > m {
			m = d
		}
	}
	return m
}

func clampCenterForAspect(zoom, cx, cy, srcW, srcH, targetAR float64) (float64, float64) {
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}
	if targetAR <= 0 {
		targetAR = cameraTargetAR9x16
	}
	zoom = clampFloat(zoom, 1.0, 4.0)
	halfX := 0.5 * math.Min(1.0, (srcH*targetAR)/srcW) / zoom
	halfY := 0.5 * math.Min(1.0, (srcW/targetAR)/srcH) / zoom
	return clampFloat(cx, halfX, 1.0-halfX), clampFloat(cy, halfY, 1.0-halfY)
}

func markerCameraTarget(m Marker) (cx, cy float64, ok bool) {
	// 1. Always prefer exact (X, Y) coordinates first (cursor, click).
	if m.X != nil && m.Y != nil {
		return *m.X, *m.Y, true
	}

	// 2. Fall back to Rect center (typing_start, typing_end) when X/Y are nil.
	if len(m.Rect) == 4 && m.Rect[2] > 0 && m.Rect[3] > 0 {
		return m.Rect[0] + m.Rect[2]/2, m.Rect[1] + m.Rect[3]/2, true
	}

	// 3. Fall back to semantic zone only when neither X/Y nor Rect is set.
	switch m.Zone {
	case "sidebar":
		return 0.14, 0.50, true
	case "chat":
		return 0.86, 0.50, true
	case "workspace":
		return 0.50, 0.50, true
	}

	return 0, 0, false
}
