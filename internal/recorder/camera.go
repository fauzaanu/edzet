package recorder

import (
	"math"
	"sort"
)

const (
	cameraMinDwellMs int64 = 2000
	cameraDefaultEaseMs int64 = 500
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

	keyframes := []CameraKeyframe{
		{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 450},
	}

	lastEmitMs := int64(-cameraMinDwellMs)
	lastZoom, lastCX, lastCY := 1.0, 0.5, 0.5

	for _, m := range sorted {
		zoom, cx, cy, ok := markerCameraTarget(m)
		if !ok {
			continue
		}
		zoom, cx, cy = clampCamera(zoom, cx, cy)

		// Enforce >= 2000 ms dwell hysteresis between transitions.
		if m.TMs-lastEmitMs < cameraMinDwellMs {
			continue
		}
		// Skip negligible moves.
		if math.Abs(zoom-lastZoom) < 0.05 && math.Abs(cx-lastCX) < 0.04 && math.Abs(cy-lastCY) < 0.04 {
			continue
		}

		tMs := m.TMs
		if tMs < 0 {
			tMs = 0
		}
		if meta.DurationMediaMs > 0 && tMs > meta.DurationMediaMs {
			tMs = meta.DurationMediaMs
		}

		kf := CameraKeyframe{
			SrcTimeMs: tMs,
			Zoom:      zoom,
			CX:        cx,
			CY:        cy,
			EaseMs:    cameraDefaultEaseMs,
		}
		if len(keyframes) == 1 && tMs == 0 {
			keyframes[0] = kf
		} else {
			keyframes = append(keyframes, kf)
		}
		lastEmitMs = tMs
		lastZoom, lastCX, lastCY = zoom, cx, cy
	}

	return keyframes
}

func markerCameraTarget(m Marker) (zoom, cx, cy float64, ok bool) {
	switch m.Zone {
	case "chat":
		zoom, cx, cy, ok = 1.85, 0.82, 0.58, true
	case "sidebar":
		zoom, cx, cy, ok = 1.85, 0.18, 0.50, true
	case "workspace":
		zoom, cx, cy, ok = 1.65, 0.44, 0.50, true
	}

	if len(m.Rect) == 4 && m.Rect[2] > 0 && m.Rect[3] > 0 {
		cx = m.Rect[0] + m.Rect[2]/2
		cy = m.Rect[1] + m.Rect[3]/2
		if !ok {
			zoom = 1.75
			ok = true
		}
	} else if m.X != nil && m.Y != nil {
		cx = *m.X
		cy = *m.Y
		if !ok {
			zoom = 1.75
			ok = true
		}
	}

	return zoom, cx, cy, ok
}
