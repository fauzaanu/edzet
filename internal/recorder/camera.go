package recorder

import (
	"math"
	"sort"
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
)

// GenerateCamera builds smooth eased camera keyframes from markers.
// For non-9:16 aspect ratios or FramingFit mode, it returns a single full-frame keyframe.
func GenerateCamera(meta TakeMeta, markers []Marker, aspectRatio string, mode string) []CameraKeyframe {
	if mode == FramingFit || aspectRatio != Aspect9x16 {
		return []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 450},
		}
	}

	sorted := make([]Marker, len(markers))
	copy(sorted, markers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TMs < sorted[j].TMs
	})

	srcW := float64(meta.Capture.Width)
	srcH := float64(meta.Capture.Height)
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = 16.0, 9.0
	}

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
