package recorder

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const defaultCrossfadeMs int64 = 25

// OutputDimensions maps a supported aspect ratio string to default pixel dimensions.
// For AspectSource without source dimensions, it falls back to 1920x1080; use
// OutputDimensionsForSource when the captured video dimensions are known.
func OutputDimensions(aspectRatio string) (width, height int, err error) {
	switch aspectRatio {
	case Aspect16x9, AspectSource:
		return 1920, 1080, nil
	case Aspect9x16:
		return 1080, 1920, nil
	case Aspect1x1:
		return 1080, 1080, nil
	case Aspect4x3:
		return 1440, 1080, nil
	default:
		return 0, 0, fmt.Errorf("unsupported aspect ratio %q", aspectRatio)
	}
}

func roundEvenDim(v float64) int {
	n := int(math.Round(v/2.0)) * 2
	if n < 2 {
		return 2
	}
	return n
}

// OutputDimensionsForResolution scales OutputDimensions for "original", "source", "1080p", or "720p".
func OutputDimensionsForResolution(aspectRatio, resolution string) (width, height int, err error) {
	return OutputDimensionsForSource(aspectRatio, resolution, 0, 0)
}

// OutputDimensionsForSource computes exact even output pixel dimensions for
// aspectRatio and resolution ("original"|"source"|"1080p"|"720p"), preserving
// the captured source video's exact aspect ratio when aspectRatio == AspectSource.
func OutputDimensionsForSource(aspectRatio, resolution string, srcW, srcH int) (width, height int, err error) {
	if aspectRatio == AspectSource {
		bw, bh := srcW, srcH
		if bw <= 0 || bh <= 0 {
			bw, bh = 1920, 1080
		}
		switch resolution {
		case "", "original", "source":
			return roundEvenDim(float64(bw)), roundEvenDim(float64(bh)), nil
		case "1080p":
			if bw <= 1920 && bh <= 1080 {
				return roundEvenDim(float64(bw)), roundEvenDim(float64(bh)), nil
			}
			scale := math.Min(1920.0/float64(bw), 1080.0/float64(bh))
			return roundEvenDim(float64(bw) * scale), roundEvenDim(float64(bh) * scale), nil
		case "720p":
			if bh <= 720 {
				return roundEvenDim(float64(bw)), roundEvenDim(float64(bh)), nil
			}
			scale := 720.0 / float64(bh)
			return roundEvenDim(float64(bw) * scale), roundEvenDim(float64(bh) * scale), nil
		default:
			return 0, 0, fmt.Errorf("unsupported resolution %q", resolution)
		}
	}

	w, h, err := OutputDimensions(aspectRatio)
	if err != nil {
		return 0, 0, err
	}
	switch resolution {
	case "", "original", "source", "1080p":
		return w, h, nil
	case "720p":
		shortSide := w
		if h < shortSide {
			shortSide = h
		}
		if shortSide <= 720 {
			return w, h, nil
		}
		scale := 720.0 / float64(shortSide)
		return roundEvenDim(float64(w) * scale), roundEvenDim(float64(h) * scale), nil
	default:
		return 0, 0, fmt.Errorf("unsupported resolution %q", resolution)
	}
}

// ValidateAndNormalizeCuts validates and normalizes a CutsSpec for a take of durationMs.
func ValidateAndNormalizeCuts(cuts CutsSpec, durationMs int64) (CutsSpec, error) {
	if durationMs < 0 {
		durationMs = 0
	}
	out := cuts
	out.SchemaVersion = SchemaVersion

	// Canvas normalization.
	if out.Canvas.AspectRatio == "" {
		out.Canvas.AspectRatio = Aspect16x9
	}
	if _, _, err := OutputDimensions(out.Canvas.AspectRatio); err != nil {
		return CutsSpec{}, err
	}
	if out.Canvas.VerticalFraming == "" {
		out.Canvas.VerticalFraming = FramingAutoFollow
	}
	switch out.Canvas.VerticalFraming {
	case FramingAutoFollow, FramingFit, FramingPaneDirector, FramingSplitStack:
	default:
		return CutsSpec{}, fmt.Errorf("unsupported vertical framing %q", out.Canvas.VerticalFraming)
	}
	if out.Canvas.SplitRatio > 0 {
		out.Canvas.SplitRatio = clampFloat(out.Canvas.SplitRatio, 0.30, 0.75)
	} else if out.Canvas.VerticalFraming == FramingSplitStack {
		out.Canvas.SplitRatio = defaultSplitRatio
	}
	if out.Canvas.DirectorHoldMs < 0 {
		out.Canvas.DirectorHoldMs = defaultDirectorHoldMs
	}
	if out.Canvas.VerticalFraming == FramingSplitStack {
		if out.Canvas.SplitTopPane == "" {
			out.Canvas.SplitTopPane = defaultSplitTopPane
		}
		if out.Canvas.SplitBottomPane == "" {
			out.Canvas.SplitBottomPane = defaultSplitBottomPane
		}
	}
	if out.Canvas.Shadow == "" {
		out.Canvas.Shadow = ShadowElevated
	}
	switch out.Canvas.Shadow {
	case ShadowNone, ShadowSubtle, ShadowElevated:
	default:
		return CutsSpec{}, fmt.Errorf("unsupported shadow %q", out.Canvas.Shadow)
	}
	out.Canvas.PaddingPct = clampFloat(out.Canvas.PaddingPct, 0, 0.25)
	out.Canvas.CornerRadiusPx = clampFloat(out.Canvas.CornerRadiusPx, 0, 64)
	if out.Canvas.Background.Kind == "" {
		out.Canvas.Background.Kind = "gradient"
	}
	if len(out.Canvas.Background.Colors) == 0 {
		out.Canvas.Background.PresetID = "twilight"
		out.Canvas.Background.Colors = []string{"#0f172a", "#1e3a5f", "#0d9488"}
		out.Canvas.Background.AngleDeg = 135
	}
	if out.Canvas.Outro != nil {
		normOutro, err := NormalizeOutroSpec(out.Canvas.Outro)
		if err != nil {
			return CutsSpec{}, err
		}
		out.Canvas.Outro = normOutro
	}

	// Audio normalization.
	out.Audio.DesktopVolume = clampFloat(out.Audio.DesktopVolume, 0, 2.0)
	out.Audio.MicVolume = clampFloat(out.Audio.MicVolume, 0, 2.0)
	if out.Audio.MuteAboveSpeed <= 0 {
		out.Audio.MuteAboveSpeed = 2.0
	}

	// Segments normalization: sort, clamp to [0, durationMs], resolve overlaps, fill gaps as keep.
	normalizedSegs := make([]CutSegment, 0, len(cuts.Segments)+2)
	if durationMs > 0 {
		sorted := make([]CutSegment, len(cuts.Segments))
		copy(sorted, cuts.Segments)
		sort.SliceStable(sorted, func(i, j int) bool {
			if sorted[i].SrcStartMs != sorted[j].SrcStartMs {
				return sorted[i].SrcStartMs < sorted[j].SrcStartMs
			}
			return sorted[i].SrcEndMs < sorted[j].SrcEndMs
		})

		cursor := int64(0)
		for _, seg := range sorted {
			start := clampInt64(seg.SrcStartMs, 0, durationMs)
			end := clampInt64(seg.SrcEndMs, 0, durationMs)
			if start < cursor {
				start = cursor
			}
			if end <= start {
				continue
			}
			if start > cursor {
				normalizedSegs = append(normalizedSegs, CutSegment{
					SrcStartMs: cursor,
					SrcEndMs:   start,
					Action:     ActionKeep,
					Speed:      1.0,
				})
			}
			action := seg.Action
			speed := clampFloat(seg.Speed, 1.0, 10.0)
			switch action {
			case ActionCut:
				speed = 1.0
			case ActionSpeed:
				if speed <= 1.0 {
					action = ActionKeep
					speed = 1.0
				}
			default:
				action = ActionKeep
				speed = 1.0
			}
			paneOverride := normalizePaneOverride(seg.PaneOverride)
			customCrop := normalizeCropSlice(seg.CustomCropRect)
			normalizedSegs = append(normalizedSegs, CutSegment{
				ID:             seg.ID,
				SrcStartMs:     start,
				SrcEndMs:       end,
				Action:         action,
				Speed:          speed,
				Reason:         seg.Reason,
				PaneOverride:   paneOverride,
				CustomCropRect: customCrop,
			})
			cursor = end
		}
		if cursor < durationMs {
			normalizedSegs = append(normalizedSegs, CutSegment{
				SrcStartMs: cursor,
				SrcEndMs:   durationMs,
				Action:     ActionKeep,
				Speed:      1.0,
			})
		}
		for i := range normalizedSegs {
			if normalizedSegs[i].ID == "" {
				normalizedSegs[i].ID = fmt.Sprintf("s%d", i+1)
			}
		}
	}
	out.Segments = normalizedSegs

	// Camera keyframes normalization.
	if len(cuts.Camera) == 0 {
		out.Camera = []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 450},
		}
	} else {
		cams := make([]CameraKeyframe, len(cuts.Camera))
		copy(cams, cuts.Camera)
		sort.SliceStable(cams, func(i, j int) bool {
			return cams[i].SrcTimeMs < cams[j].SrcTimeMs
		})
		for i := range cams {
			cams[i].SrcTimeMs = clampInt64(cams[i].SrcTimeMs, 0, durationMs)
			cams[i].Zoom, cams[i].CX, cams[i].CY = clampCamera(cams[i].Zoom, cams[i].CX, cams[i].CY)
			if cams[i].EaseMs < 0 {
				cams[i].EaseMs = 450
			}
			cams[i].CropRect = normalizeCropSlice(cams[i].CropRect)
			cams[i].SplitTopRect = normalizeCropSlice(cams[i].SplitTopRect)
			cams[i].SplitBottomRect = normalizeCropSlice(cams[i].SplitBottomRect)
			cams[i].FocusRect = normalizeCropSlice(cams[i].FocusRect)
		}
		out.Camera = cams
	}

	return out, nil
}

// NormalizeOutroSpec validates and normalizes an optional OutroSpec.
func NormalizeOutroSpec(in *OutroSpec) (*OutroSpec, error) {
	if in == nil {
		return nil, nil
	}
	out := *in
	out.Variant = strings.ToLower(strings.TrimSpace(out.Variant))
	if out.Variant == "" {
		out.Variant = OutroVariantEmeraldBloom
	}
	switch out.Variant {
	case OutroVariantEmeraldBloom, OutroVariantMinimalStamp, OutroVariantSplitReveal, OutroVariantSpotlightGlow, OutroVariantGlassPill:
	default:
		return nil, fmt.Errorf("unsupported outro variant %q", out.Variant)
	}
	if out.DurationMs <= 0 {
		out.DurationMs = DefaultOutroDurationMs
	}
	out.DurationMs = clampInt64(out.DurationMs, MinOutroDurationMs, MaxOutroDurationMs)

	out.Theme = strings.ToLower(strings.TrimSpace(out.Theme))
	if out.Theme == "" {
		out.Theme = OutroThemeBackdrop
	}
	switch out.Theme {
	case OutroThemeBackdrop, OutroThemeLight, OutroThemeDark:
	default:
		return nil, fmt.Errorf("unsupported outro theme %q", out.Theme)
	}
	out.Title = strings.TrimSpace(out.Title)
	if out.Title == "" {
		out.Title = "Made with Edzet"
	}
	out.Subtitle = strings.TrimSpace(out.Subtitle)
	return &out, nil
}

// CompileEDL compiles normalized cuts into a deterministic export timeline.
func CompileEDL(cuts CutsSpec, meta TakeMeta, overrideAspect string, overrideFPS int) (CompiledEDL, error) {
	return CompileEDLWithMarkers(cuts, meta, nil, overrideAspect, overrideFPS)
}

// CompileEDLWithMarkers compiles normalized cuts into a deterministic export
// timeline, using recorded markers (specifically layout_rects) so per-segment
// PaneOverride directives resolve exact recorded pane bounds.
func CompileEDLWithMarkers(cuts CutsSpec, meta TakeMeta, markers []Marker, overrideAspect string, overrideFPS int) (CompiledEDL, error) {
	norm, err := ValidateAndNormalizeCuts(cuts, meta.DurationMediaMs)
	if err != nil {
		return CompiledEDL{}, err
	}
	aspect := norm.Canvas.AspectRatio
	if overrideAspect != "" {
		aspect = overrideAspect
	}
	outW, outH, err := OutputDimensionsForSource(aspect, "original", meta.Capture.Width, meta.Capture.Height)
	if err != nil {
		return CompiledEDL{}, err
	}
	fps := overrideFPS
	if fps <= 0 {
		fps = meta.Capture.FPS
	}
	if fps <= 0 {
		fps = 60
	}
	if fps > 60 {
		fps = 60
	}

	compiled := make([]CompiledSegment, 0, len(norm.Segments))
	var outCursor int64
	for _, seg := range norm.Segments {
		if seg.Action == ActionCut {
			continue
		}
		speed := seg.Speed
		if seg.Action == ActionKeep || speed < 1.0 {
			speed = 1.0
		}
		srcDur := seg.SrcEndMs - seg.SrcStartMs
		if srcDur <= 0 {
			continue
		}
		outDur := int64(math.Round(float64(srcDur) / speed))
		if outDur <= 0 {
			continue
		}
		compiled = append(compiled, CompiledSegment{
			ID:         seg.ID,
			SrcStartMs: seg.SrcStartMs,
			SrcEndMs:   seg.SrcEndMs,
			OutStartMs: outCursor,
			OutEndMs:   outCursor + outDur,
			Speed:      speed,
			MuteAudio:  speed > norm.Audio.MuteAboveSpeed,
		})
		outCursor += outDur
	}

	// Apply 25 ms crossfades at internal segment boundaries, clamped to half segment output duration.
	for i := range compiled {
		outDur := compiled[i].OutEndMs - compiled[i].OutStartMs
		maxFade := outDur / 2
		if i > 0 {
			compiled[i].CrossfadeInMs = minInt64(defaultCrossfadeMs, maxFade)
		}
		if i < len(compiled)-1 {
			compiled[i].CrossfadeOutMs = minInt64(defaultCrossfadeMs, maxFade)
		}
	}

	camera := norm.Camera
	if (aspect == Aspect9x16 && hasAnyPaneOverride(norm.Segments)) || hasAnyCustomCrop(norm.Segments) {
		srcW := float64(meta.Capture.Width)
		srcH := float64(meta.Capture.Height)
		var sortedMarkers []Marker
		if len(markers) > 0 {
			sortedMarkers = make([]Marker, len(markers))
			copy(sortedMarkers, markers)
			sort.SliceStable(sortedMarkers, func(i, j int) bool {
				return sortedMarkers[i].TMs < sortedMarkers[j].TMs
			})
		}
		canvasForOverride := norm.Canvas
		canvasForOverride.AspectRatio = aspect
		camera = applySegmentPaneOverrides(camera, norm.Segments, sortedMarkers, canvasForOverride, srcW, srcH)
	}

	var outroSpec *OutroSpec
	var outroDurMs int64
	if norm.Canvas.Outro != nil && norm.Canvas.Outro.Enabled {
		c := *norm.Canvas.Outro
		outroSpec = &c
		outroDurMs = c.DurationMs
	}

	return CompiledEDL{
		OutWidth:        outW,
		OutHeight:       outH,
		FPS:             fps,
		TotalOutMs:      outCursor + outroDurMs,
		Outro:           outroSpec,
		OutroDurationMs: outroDurMs,
		Segments:        compiled,
		Camera:          camera,
	}, nil
}

// EvalCamera evaluates the eased, edge-clamped camera state at srcTimeMs.
func EvalCamera(keyframes []CameraKeyframe, srcTimeMs int64) (zoom, cx, cy float64) {
	st := EvalCameraState(keyframes, srcTimeMs)
	return st.Zoom, st.CX, st.CY
}

// EvalCameraState evaluates the full eased camera state at srcTimeMs, including
// optional CropRect, SplitTopRect, SplitBottomRect, and active Pane label.
func EvalCameraState(keyframes []CameraKeyframe, srcTimeMs int64) CameraKeyframe {
	if len(keyframes) == 0 {
		return CameraKeyframe{SrcTimeMs: srcTimeMs, Zoom: 1.0, CX: 0.5, CY: 0.5}
	}
	if len(keyframes) == 1 || srcTimeMs <= keyframes[0].SrcTimeMs {
		z, cx, cy := clampCamera(keyframes[0].Zoom, keyframes[0].CX, keyframes[0].CY)
		return CameraKeyframe{
			SrcTimeMs:       srcTimeMs,
			Zoom:            z,
			CX:              cx,
			CY:              cy,
			CropRect:        normalizeCropSlice(keyframes[0].CropRect),
			Pane:            keyframes[0].Pane,
			SplitTopRect:    normalizeCropSlice(keyframes[0].SplitTopRect),
			SplitBottomRect: normalizeCropSlice(keyframes[0].SplitBottomRect),
			FocusRect:       normalizeCropSlice(keyframes[0].FocusRect),
			FocusKind:       keyframes[0].FocusKind,
		}
	}

	// Find the last keyframe with SrcTimeMs <= srcTimeMs.
	idx := 0
	for i := 1; i < len(keyframes); i++ {
		if keyframes[i].SrcTimeMs <= srcTimeMs {
			idx = i
		} else {
			break
		}
	}
	if idx == 0 {
		z, cx, cy := clampCamera(keyframes[0].Zoom, keyframes[0].CX, keyframes[0].CY)
		return CameraKeyframe{
			SrcTimeMs:       srcTimeMs,
			Zoom:            z,
			CX:              cx,
			CY:              cy,
			CropRect:        normalizeCropSlice(keyframes[0].CropRect),
			Pane:            keyframes[0].Pane,
			SplitTopRect:    normalizeCropSlice(keyframes[0].SplitTopRect),
			SplitBottomRect: normalizeCropSlice(keyframes[0].SplitBottomRect),
			FocusRect:       normalizeCropSlice(keyframes[0].FocusRect),
			FocusKind:       keyframes[0].FocusKind,
		}
	}

	prev := keyframes[idx-1]
	cur := keyframes[idx]
	easeMs := cur.EaseMs
	elapsed := srcTimeMs - cur.SrcTimeMs
	if easeMs <= 0 || elapsed >= easeMs {
		z, cx, cy := clampCamera(cur.Zoom, cur.CX, cur.CY)
		return CameraKeyframe{
			SrcTimeMs:       srcTimeMs,
			Zoom:            z,
			CX:              cx,
			CY:              cy,
			CropRect:        normalizeCropSlice(cur.CropRect),
			Pane:            cur.Pane,
			SplitTopRect:    normalizeCropSlice(cur.SplitTopRect),
			SplitBottomRect: normalizeCropSlice(cur.SplitBottomRect),
			FocusRect:       normalizeCropSlice(cur.FocusRect),
			FocusKind:       cur.FocusKind,
		}
	}

	t := float64(elapsed) / float64(easeMs)
	e := easeInOutCubic(t)
	pz, px, py := clampCamera(prev.Zoom, prev.CX, prev.CY)
	cz, cx2, cy2 := clampCamera(cur.Zoom, cur.CX, cur.CY)
	z, x, y := clampCamera(pz+(cz-pz)*e, px+(cx2-px)*e, py+(cy2-py)*e)

	out := CameraKeyframe{
		SrcTimeMs: srcTimeMs,
		Zoom:      z,
		CX:        x,
		CY:        y,
		Pane:      cur.Pane,
		FocusKind: cur.FocusKind,
	}
	if len(cur.CropRect) == 4 {
		if len(prev.CropRect) == 4 {
			out.CropRect = lerpRect4(prev.CropRect, cur.CropRect, e)
		} else {
			out.CropRect = lerpRect4([]float64{0, 0, 1, 1}, cur.CropRect, e)
		}
	} else if len(prev.CropRect) == 4 {
		out.CropRect = lerpRect4(prev.CropRect, []float64{0, 0, 1, 1}, e)
	}
	if len(cur.FocusRect) == 4 {
		if len(prev.FocusRect) == 4 {
			out.FocusRect = lerpRect4(prev.FocusRect, cur.FocusRect, e)
		} else {
			out.FocusRect = normalizeCropSlice(cur.FocusRect)
		}
	}
	if len(cur.SplitTopRect) == 4 && len(cur.SplitBottomRect) == 4 {
		if len(prev.SplitTopRect) == 4 && len(prev.SplitBottomRect) == 4 {
			out.SplitTopRect = lerpRect4(prev.SplitTopRect, cur.SplitTopRect, e)
			out.SplitBottomRect = lerpRect4(prev.SplitBottomRect, cur.SplitBottomRect, e)
		} else {
			out.SplitTopRect = normalizeCropSlice(cur.SplitTopRect)
			out.SplitBottomRect = normalizeCropSlice(cur.SplitBottomRect)
		}
	}
	return out
}

func lerpRect4(a, b []float64, t float64) []float64 {
	return normalizeCropSlice([]float64{
		a[0] + (b[0]-a[0])*t,
		a[1] + (b[1]-a[1])*t,
		a[2] + (b[2]-a[2])*t,
		a[3] + (b[3]-a[3])*t,
	})
}

func easeInOutCubic(t float64) float64 {
	t = clampFloat(t, 0, 1)
	if t < 0.5 {
		return 4 * t * t * t
	}
	p := -2*t + 2
	return 1 - (p*p*p)/2
}

func clampCamera(zoom, cx, cy float64) (float64, float64, float64) {
	zoom = clampFloat(zoom, 1.0, 4.0)
	cx = clampFloat(cx, 0.0, 1.0)
	cy = clampFloat(cy, 0.0, 1.0)
	return zoom, cx, cy
}

func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
