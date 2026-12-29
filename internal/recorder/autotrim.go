package recorder

import "sort"

const (
	autoTrimBufferMs      int64 = 250
	manualMarkerProtectMs int64 = 500
	minIdleCutMs          int64 = 400
)

type spanEdit struct {
	start  int64
	end    int64
	action string
	speed  float64
	reason string
}

// AutoTrim computes non-destructive cut/speed segments from markers.jsonl using
// the selected preset ("balanced", "tight", "gentle") and optional overrides.
func AutoTrim(meta TakeMeta, markers []Marker, current CutsSpec, opts AutoTrimOptions) CutsSpec {
	dur := meta.DurationMediaMs
	out := current
	if out.TakeID == "" {
		out.TakeID = meta.TakeID
	}
	if out.SchemaVersion == 0 {
		out.SchemaVersion = SchemaVersion
	}

	cutIdleMs, speedTyping, speedAIThinking := resolveAutoTrimPreset(opts)

	sorted := make([]Marker, len(markers))
	copy(sorted, markers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TMs < sorted[j].TMs
	})

	if dur <= 0 {
		norm, _ := ValidateAndNormalizeCuts(out, 0)
		return norm
	}

	// Collect protected windows around manual_marker events (never cut).
	protected := make([][2]int64, 0)
	for _, m := range sorted {
		if m.Type == "manual_marker" {
			pStart := clampInt64(m.TMs-manualMarkerProtectMs, 0, dur)
			pEnd := clampInt64(m.TMs+manualMarkerProtectMs, 0, dur)
			if pEnd > pStart {
				protected = append(protected, [2]int64{pStart, pEnd})
			}
		}
	}

	edits := make([]spanEdit, 0)

	// 1. Pair typing_start -> typing_end and ai_thinking_start -> ai_thinking_end.
	var typingStart int64 = -1
	var thinkingStart int64 = -1
	for _, m := range sorted {
		switch m.Type {
		case "typing_start":
			if typingStart < 0 {
				typingStart = clampInt64(m.TMs, 0, dur)
			}
		case "typing_end":
			if typingStart >= 0 {
				end := clampInt64(m.TMs, 0, dur)
				if end > typingStart {
					edits = append(edits, spanEdit{
						start:  typingStart,
						end:    end,
						action: ActionSpeed,
						speed:  speedTyping,
						reason: "typing",
					})
				}
				typingStart = -1
			}
		case "ai_thinking_start":
			if thinkingStart < 0 {
				thinkingStart = clampInt64(m.TMs, 0, dur)
			}
		case "ai_thinking_end":
			if thinkingStart >= 0 {
				end := clampInt64(m.TMs, 0, dur)
				if end > thinkingStart {
					edits = append(edits, spanEdit{
						start:  thinkingStart,
						end:    end,
						action: ActionSpeed,
						speed:  speedAIThinking,
						reason: "ai_thinking",
					})
				}
				thinkingStart = -1
			}
		}
	}
	if typingStart >= 0 && dur > typingStart {
		edits = append(edits, spanEdit{
			start:  typingStart,
			end:    dur,
			action: ActionSpeed,
			speed:  speedTyping,
			reason: "typing",
		})
	}
	if thinkingStart >= 0 && dur > thinkingStart {
		edits = append(edits, spanEdit{
			start:  thinkingStart,
			end:    dur,
			action: ActionSpeed,
			speed:  speedAIThinking,
			reason: "ai_thinking",
		})
	}

	// 2. Detect long idle gaps (> cutIdleMs) between consecutive markers.
	addIdleCut := func(cutStart, cutEnd int64) {
		for _, p := range protected {
			if cutStart < p[1] && cutEnd > p[0] {
				if cutEnd > p[0] && cutStart < p[0] {
					cutEnd = p[0]
				} else if cutStart < p[1] && cutEnd > p[1] {
					cutStart = p[1]
				} else {
					return
				}
			}
		}
		if cutEnd-cutStart >= minIdleCutMs && !overlapsAny(cutStart, cutEnd, edits) && !overlapsProtected(cutStart, cutEnd, protected) {
			edits = append(edits, spanEdit{
				start:  cutStart,
				end:    cutEnd,
				action: ActionCut,
				speed:  1.0,
				reason: "idle",
			})
		}
	}

	prevT := int64(0)
	for _, m := range sorted {
		if m.Type == "cursor" {
			continue
		}
		t := clampInt64(m.TMs, 0, dur)
		gap := t - prevT
		if gap > cutIdleMs {
			addIdleCut(prevT+autoTrimBufferMs, t-autoTrimBufferMs)
		}
		if t > prevT {
			prevT = t
		}
	}
	// Trailing idle gap at end of recording.
	if dur-prevT > cutIdleMs {
		addIdleCut(prevT+autoTrimBufferMs, dur-autoTrimBufferMs)
	}

	sort.SliceStable(edits, func(i, j int) bool {
		return edits[i].start < edits[j].start
	})

	segments := make([]CutSegment, 0, len(edits)*2+1)
	for _, e := range edits {
		segments = append(segments, CutSegment{
			SrcStartMs: e.start,
			SrcEndMs:   e.end,
			Action:     e.action,
			Speed:      e.speed,
			Reason:     e.reason,
		})
	}
	out.Segments = segments

	if opts.RegenerateCamera || out.Canvas.AspectRatio == Aspect9x16 {
		out.Camera = GenerateCamera(meta, markers, out.Canvas.AspectRatio, out.Canvas.VerticalFraming)
	}

	norm, err := ValidateAndNormalizeCuts(out, dur)
	if err != nil {
		return out
	}
	return norm
}

func resolveAutoTrimPreset(opts AutoTrimOptions) (cutIdleMs int64, speedTyping, speedAIThinking float64) {
	switch opts.Preset {
	case "tight":
		cutIdleMs, speedTyping, speedAIThinking = 1200, 6.0, 8.0
	case "gentle":
		cutIdleMs, speedTyping, speedAIThinking = 4000, 2.5, 4.0
	default: // "balanced"
		cutIdleMs, speedTyping, speedAIThinking = 2500, 4.0, 6.0
	}
	if opts.CutIdleMs > 0 {
		cutIdleMs = opts.CutIdleMs
	}
	if opts.SpeedTyping > 0 {
		speedTyping = opts.SpeedTyping
	}
	if opts.SpeedAIThinking > 0 {
		speedAIThinking = opts.SpeedAIThinking
	}
	return cutIdleMs, speedTyping, speedAIThinking
}

func overlapsAny(start, end int64, edits []spanEdit) bool {
	for _, e := range edits {
		if start < e.end && end > e.start {
			return true
		}
	}
	return false
}

func overlapsProtected(start, end int64, protected [][2]int64) bool {
	for _, p := range protected {
		if start < p[1] && end > p[0] {
			return true
		}
	}
	return false
}
