package recorder

import "sort"

const (
	autoTrimBufferMs         int64 = 250
	manualMarkerProtectMs    int64 = 500
	minIdleCutMs             int64 = 400
	typingCutLeadInMs        int64 = 100
	maxUnclosedTypingCapMs   int64 = 3000
	maxUnclosedThinkingCapMs int64 = 8000
	chatClickCloseGapMs      int64 = 1500
)

type spanEdit struct {
	start  int64
	end    int64
	action string
	speed  float64
	reason string
}

type resolvedAutoTrimRules struct {
	typing     AutoTrimRule
	aiThinking AutoTrimRule
	idle       AutoTrimRule
	unfocused  AutoTrimRule
}

type detectedActivitySpan struct {
	start  int64
	end    int64
	zone   string
	pane   string
	closed bool
}

// AutoTrim computes non-destructive cut/speed segments from markers.jsonl using
// granular per-category rules or presets ("punchy", "balanced", "tutorial",
// "tight", "gentle", "raw").
func AutoTrim(meta TakeMeta, markers []Marker, current CutsSpec, opts AutoTrimOptions) CutsSpec {
	return AutoTrimWithStaticSpans(meta, markers, current, opts, nil)
}

// AutoTrimWithStaticSpans computes non-destructive cut/speed segments from
// markers.jsonl combined with optional visual static spans from freezedetect.
func AutoTrimWithStaticSpans(meta TakeMeta, markers []Marker, current CutsSpec, opts AutoTrimOptions, staticSpans []StaticSpan) CutsSpec {
	dur := meta.DurationMediaMs
	out := current
	if out.TakeID == "" {
		out.TakeID = meta.TakeID
	}
	if out.SchemaVersion == 0 {
		out.SchemaVersion = SchemaVersion
	}

	rules := resolveAutoTrimRules(opts)

	sorted := make([]Marker, len(markers))
	copy(sorted, markers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TMs < sorted[j].TMs
	})

	if dur <= 0 {
		norm, _ := ValidateAndNormalizeCuts(out, 0)
		return norm
	}

	// Raw preset with no overrides keeps the full recording untouched.
	if rules.typing.Action == ActionKeep &&
		rules.aiThinking.Action == ActionKeep &&
		rules.idle.Action == ActionKeep &&
		rules.unfocused.Action == ActionKeep {
		out.Segments = []CutSegment{{
			ID:         "s1",
			SrcStartMs: 0,
			SrcEndMs:   dur,
			Action:     ActionKeep,
			Speed:      1.0,
			Reason:     "raw",
		}}
		if opts.RegenerateCamera || out.Canvas.AspectRatio == Aspect9x16 {
			out.Camera = GenerateCameraWithCanvas(meta, markers, out.Canvas, out.Segments)
		}
		norm, err := ValidateAndNormalizeCuts(out, dur)
		if err != nil {
			return out
		}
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

	// Pair unfocused (app_blur -> app_focus) spans first so leaked AI spans can also see them.
	unfocusedSpans := extractUnfocusedSpans(sorted, dur)

	// Clean normalized visual static spans (when enabled).
	useVisualStatic := opts.UseVisualStatic == nil || *opts.UseVisualStatic
	var normStatic []StaticSpan
	if useVisualStatic && len(staticSpans) > 0 {
		normStatic = normalizeStaticSpans(staticSpans, dur, 1)
	}

	// 1. Extract typing and ai_thinking spans cleanly without leaking across dead gaps.
	typingSpans, thinkingSpans := extractActivitySpans(sorted, dur, unfocusedSpans, normStatic)

	// Collect properly closed activity windows so marker-based idle & static detection
	// do not mistake an active, closed typing/AI span for dead silence.
	closedActivityWindows := make([][2]int64, 0, len(typingSpans)+len(thinkingSpans))
	for _, sp := range typingSpans {
		if sp.closed && sp.end > sp.start {
			closedActivityWindows = append(closedActivityWindows, [2]int64{sp.start, sp.end})
		}
	}
	for _, sp := range thinkingSpans {
		if sp.closed && sp.end > sp.start {
			closedActivityWindows = append(closedActivityWindows, [2]int64{sp.start, sp.end})
		}
	}

	edits := make([]spanEdit, 0)

	// Apply typing rule.
	if rules.typing.Action != ActionKeep {
		for _, sp := range typingSpans {
			if !matchesTypingScope(rules.typing.Scope, sp.zone, sp.pane) {
				continue
			}
			for _, e := range buildActivityEdit(sp.start, sp.end, rules.typing, "typing", protected) {
				edits = applySpanOverlay(edits, e)
			}
		}
	}

	// Apply AI thinking rule.
	if rules.aiThinking.Action != ActionKeep {
		for _, sp := range thinkingSpans {
			for _, e := range buildActivityEdit(sp.start, sp.end, rules.aiThinking, "ai_thinking", protected) {
				edits = applySpanOverlay(edits, e)
			}
		}
	}

	// 2. Detect idle gaps (marker-based + visual static) and overlay on top of leaked spans.
	if rules.idle.Action != ActionKeep {
		idleMinMs := rules.idle.MinMs
		if idleMinMs <= 0 {
			idleMinMs = 2000
		}
		idleBufMs := rules.idle.BufferMs
		if idleBufMs < 0 {
			idleBufMs = autoTrimBufferMs
		}

		// Build event anchor timestamps: all non-passive markers plus capped ends of
		// unclosed spans so dead silence after an unclosed span is always detected.
		anchors := make([]int64, 0, len(sorted)+len(typingSpans)+len(thinkingSpans)+2)
		anchors = append(anchors, 0)
		for _, m := range sorted {
			if isPassiveMarkerType(m.Type) {
				continue
			}
			anchors = append(anchors, clampInt64(m.TMs, 0, dur))
		}
		for _, sp := range typingSpans {
			if !sp.closed {
				anchors = append(anchors, sp.end)
			}
		}
		for _, sp := range thinkingSpans {
			if !sp.closed {
				anchors = append(anchors, sp.end)
			}
		}
		anchors = append(anchors, dur)
		sort.Slice(anchors, func(i, j int) bool { return anchors[i] < anchors[j] })

		// Marker-based idle gaps between consecutive anchors.
		for i := 1; i < len(anchors); i++ {
			a0, a1 := anchors[i-1], anchors[i]
			if a1-a0 <= idleMinMs {
				continue
			}
			// Subtract properly closed typing / ai_thinking spans so we never mark
			// genuine closed typing/thinking as idle.
			pieces := subtractRanges([2]int64{a0, a1}, closedActivityWindows)
			for _, p := range pieces {
				if p[1]-p[0] <= idleMinMs {
					continue
				}
				cutStart := p[0] + idleBufMs
				cutEnd := p[1] - idleBufMs
				if cutEnd-cutStart < minIdleCutMs {
					continue
				}
				for _, e := range buildIdleEdit(cutStart, cutEnd, rules.idle, "idle", protected) {
					edits = applySpanOverlay(edits, e)
				}
			}
		}

		// Merge visual static spans detected via ffmpeg freezedetect.
		if len(normStatic) > 0 {
			// Protect small windows around active non-passive markers inside a static span
			// so clicks/highlights are never clipped out.
			markerProtect := make([][2]int64, 0, len(closedActivityWindows)+len(protected))
			markerProtect = append(markerProtect, closedActivityWindows...)
			for _, m := range sorted {
				if isPassiveMarkerType(m.Type) || m.Type == "app_blur" || m.Type == "app_focus" {
					continue
				}
				t := clampInt64(m.TMs, 0, dur)
				markerProtect = append(markerProtect, [2]int64{
					clampInt64(t-idleBufMs, 0, dur),
					clampInt64(t+idleBufMs, 0, dur),
				})
			}

			for _, st := range normStatic {
				if st.EndMs-st.StartMs < idleMinMs {
					continue
				}
				cutStart := st.StartMs + idleBufMs
				cutEnd := st.EndMs - idleBufMs
				if cutEnd-cutStart < minIdleCutMs {
					continue
				}
				pieces := subtractRanges([2]int64{cutStart, cutEnd}, markerProtect)
				for _, p := range pieces {
					if p[1]-p[0] < minIdleCutMs {
						continue
					}
					for _, e := range buildIdleEdit(p[0], p[1], rules.idle, "static", protected) {
						edits = applySpanOverlay(edits, e)
					}
				}
			}
		}
	}

	// 3. Apply unfocused (app_blur -> app_focus) spans on top of everything.
	if rules.unfocused.Action != ActionKeep {
		unfocusedMinMs := rules.unfocused.MinMs
		if unfocusedMinMs <= 0 {
			unfocusedMinMs = 1000
		}
		unfocusedBufMs := rules.unfocused.BufferMs
		if unfocusedBufMs < 0 {
			unfocusedBufMs = 200
		}
		for _, sp := range unfocusedSpans {
			if sp[1]-sp[0] < unfocusedMinMs {
				continue
			}
			s := sp[0] + unfocusedBufMs
			e := sp[1] - unfocusedBufMs
			if rules.unfocused.Action == ActionSpeed {
				s, e = sp[0], sp[1]
			}
			if e-s < minIdleCutMs {
				continue
			}
			for _, ed := range buildIdleEdit(s, e, rules.unfocused, "unfocused", protected) {
				edits = applySpanOverlay(edits, ed)
			}
		}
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
		out.Camera = GenerateCameraWithCanvas(meta, markers, out.Canvas, out.Segments)
	}

	norm, err := ValidateAndNormalizeCuts(out, dur)
	if err != nil {
		return out
	}
	return norm
}

func isPassiveMarkerType(typ string) bool {
	switch typ {
	case "cursor", "layout_rects", "layout":
		return true
	default:
		return false
	}
}

func extractUnfocusedSpans(sorted []Marker, dur int64) [][2]int64 {
	spans := make([][2]int64, 0)
	var blurStart int64 = -1
	for _, m := range sorted {
		t := clampInt64(m.TMs, 0, dur)
		switch m.Type {
		case "app_blur":
			if blurStart < 0 {
				blurStart = t
			}
		case "app_focus":
			if blurStart >= 0 {
				if t > blurStart {
					spans = append(spans, [2]int64{blurStart, t})
				}
				blurStart = -1
			}
		}
	}
	if blurStart >= 0 && dur > blurStart {
		spans = append(spans, [2]int64{blurStart, dur})
	}
	return spans
}

func extractActivitySpans(sorted []Marker, dur int64, unfocusedSpans [][2]int64, staticSpans []StaticSpan) (typing []detectedActivitySpan, thinking []detectedActivitySpan) {
	var typingStart int64 = -1
	var typingLast int64 = -1
	var typingZone, typingPane string

	var thinkingStart int64 = -1

	closeUnclosedTyping := func(limitMs int64) {
		if typingStart < 0 {
			return
		}
		capEnd := minInt64(dur, typingLast+maxUnclosedTypingCapMs)
		end := minInt64(limitMs, capEnd)
		if end > typingStart {
			typing = append(typing, detectedActivitySpan{
				start:  typingStart,
				end:    end,
				zone:   typingZone,
				pane:   typingPane,
				closed: false,
			})
		}
		typingStart = -1
		typingLast = -1
		typingZone = ""
		typingPane = ""
	}

	closeUnclosedThinking := func(limitMs int64, closed bool) {
		if thinkingStart < 0 {
			return
		}
		end := clampInt64(limitMs, 0, dur)
		if !closed {
			// Also cap at the start of any long static/unfocused span after thinkingStart
			// and maxUnclosedThinkingCapMs so an unclosed ai_thinking_start never swallows
			// minutes of dead silence.
			capEnd := minInt64(dur, thinkingStart+maxUnclosedThinkingCapMs)
			for _, u := range unfocusedSpans {
				if u[0] > thinkingStart && u[0] < capEnd {
					capEnd = u[0]
				}
			}
			for _, st := range staticSpans {
				if st.StartMs > thinkingStart && st.StartMs < capEnd {
					capEnd = st.StartMs
				}
			}
			end = minInt64(end, capEnd)
		}
		if end > thinkingStart {
			thinking = append(thinking, detectedActivitySpan{
				start:  thinkingStart,
				end:    end,
				zone:   "chat",
				pane:   "chat",
				closed: closed,
			})
		}
		thinkingStart = -1
	}

	for _, m := range sorted {
		t := clampInt64(m.TMs, 0, dur)
		switch m.Type {
		case "typing_start":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, false)
			}
			typingStart = t
			typingLast = t
			typingZone = m.Zone
			typingPane = m.Pane
		case "typing", "typing_activity", "keystroke":
			if typingStart >= 0 {
				typingLast = t
			}
		case "typing_end":
			if typingStart >= 0 {
				if t > typingStart {
					typing = append(typing, detectedActivitySpan{
						start:  typingStart,
						end:    t,
						zone:   typingZone,
						pane:   typingPane,
						closed: true,
					})
				}
				typingStart = -1
				typingLast = -1
				typingZone = ""
				typingPane = ""
			}
		case "ai_thinking_start":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, false)
			}
			thinkingStart = t
		case "ai_thinking_end", "ai_response", "ai_end", "ai_error", "ai_cancelled", "ai_done":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, true)
			}
		case "ai_start":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, false)
			}
		case "app_blur":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, false)
			}
		case "click":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 && (m.Zone == "chat" || m.Pane == "chat" || m.Pane == "composer") && t-thinkingStart >= chatClickCloseGapMs {
				closeUnclosedThinking(t, false)
			}
		default:
			if !isPassiveMarkerType(m.Type) && typingStart >= 0 {
				closeUnclosedTyping(t)
			}
		}
	}

	// Never stretch unclosed typing_start or ai_thinking_start all the way to dur.
	if typingStart >= 0 {
		closeUnclosedTyping(dur)
	}
	if thinkingStart >= 0 {
		closeUnclosedThinking(dur, false)
	}

	return typing, thinking
}

func matchesTypingScope(scope, zone, pane string) bool {
	switch scope {
	case "", "all":
		return true
	case "chat":
		return zone == "chat" || pane == "chat" || pane == "composer"
	case "workspace":
		return zone == "workspace" || pane == "workspace" || pane == "extension"
	default:
		return true
	}
}

func buildActivityEdit(start, end int64, rule AutoTrimRule, reason string, protected [][2]int64) []spanEdit {
	if end <= start {
		return nil
	}
	if rule.MinMs > 0 && end-start < rule.MinMs {
		return nil
	}
	switch rule.Action {
	case ActionSpeed:
		speed := clampFloat(rule.Speed, 1.25, 10.0)
		return []spanEdit{{
			start:  start,
			end:    end,
			action: ActionSpeed,
			speed:  speed,
			reason: reason,
		}}
	case ActionCut:
		cutStart := start + typingCutLeadInMs
		cutEnd := end
		if rule.EndBufferMs > 0 {
			cutEnd = end - rule.EndBufferMs
		}
		if cutEnd <= cutStart {
			return nil
		}
		pieces := subtractRanges([2]int64{cutStart, cutEnd}, protected)
		out := make([]spanEdit, 0, len(pieces))
		for _, p := range pieces {
			if p[1] > p[0] {
				out = append(out, spanEdit{
					start:  p[0],
					end:    p[1],
					action: ActionCut,
					speed:  1.0,
					reason: reason,
				})
			}
		}
		return out
	default:
		return nil
	}
}

func buildIdleEdit(start, end int64, rule AutoTrimRule, reason string, protected [][2]int64) []spanEdit {
	if end <= start {
		return nil
	}
	switch rule.Action {
	case ActionCut:
		pieces := subtractRanges([2]int64{start, end}, protected)
		out := make([]spanEdit, 0, len(pieces))
		for _, p := range pieces {
			if p[1]-p[0] >= minIdleCutMs {
				out = append(out, spanEdit{
					start:  p[0],
					end:    p[1],
					action: ActionCut,
					speed:  1.0,
					reason: reason,
				})
			}
		}
		return out
	case ActionSpeed:
		speed := clampFloat(rule.Speed, 1.25, 10.0)
		return []spanEdit{{
			start:  start,
			end:    end,
			action: ActionSpeed,
			speed:  speed,
			reason: reason,
		}}
	default:
		return nil
	}
}

// applySpanOverlay inserts overlay into base, trimming or splitting any existing
// lower-priority spans that overlap [overlay.start, overlay.end].
func applySpanOverlay(base []spanEdit, overlay spanEdit) []spanEdit {
	if overlay.end <= overlay.start {
		return base
	}
	out := make([]spanEdit, 0, len(base)+2)
	for _, b := range base {
		if b.end <= overlay.start || b.start >= overlay.end {
			out = append(out, b)
			continue
		}
		if b.start < overlay.start {
			left := b
			left.end = overlay.start
			if left.end > left.start {
				out = append(out, left)
			}
		}
		if b.end > overlay.end {
			right := b
			right.start = overlay.end
			if right.end > right.start {
				out = append(out, right)
			}
		}
	}
	out = append(out, overlay)
	return out
}

// subtractRanges removes all intervals in cuts from target, returning remaining non-empty pieces.
func subtractRanges(target [2]int64, cuts [][2]int64) [][2]int64 {
	if target[1] <= target[0] {
		return nil
	}
	if len(cuts) == 0 {
		return [][2]int64{target}
	}
	cur := [][2]int64{target}
	for _, c := range cuts {
		if c[1] <= c[0] {
			continue
		}
		next := make([][2]int64, 0, len(cur)+1)
		for _, seg := range cur {
			if seg[1] <= c[0] || seg[0] >= c[1] {
				next = append(next, seg)
				continue
			}
			if seg[0] < c[0] {
				next = append(next, [2]int64{seg[0], c[0]})
			}
			if seg[1] > c[1] {
				next = append(next, [2]int64{c[1], seg[1]})
			}
		}
		cur = next
		if len(cur) == 0 {
			break
		}
	}
	return cur
}

func resolveAutoTrimRules(opts AutoTrimOptions) resolvedAutoTrimRules {
	var r resolvedAutoTrimRules
	switch opts.Preset {
	case "punchy":
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionCut, MinMs: 800, EndBufferMs: 250, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionCut, MinMs: 800, EndBufferMs: 200},
			idle:       AutoTrimRule{Action: ActionCut, MinMs: 1500, BufferMs: 220},
			unfocused:  AutoTrimRule{Action: ActionCut, MinMs: 1000, BufferMs: 200},
		}
	case "tutorial":
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionSpeed, Speed: 2.0, MinMs: 1000, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionSpeed, Speed: 4.0, MinMs: 800},
			idle:       AutoTrimRule{Action: ActionCut, MinMs: 2500, BufferMs: 300},
			unfocused:  AutoTrimRule{Action: ActionCut, MinMs: 1500, BufferMs: 250},
		}
	case "tight":
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionSpeed, Speed: 6.0, MinMs: 600, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionSpeed, Speed: 8.0, MinMs: 600},
			idle:       AutoTrimRule{Action: ActionCut, MinMs: 1200, BufferMs: 200},
			unfocused:  AutoTrimRule{Action: ActionCut, MinMs: 800, BufferMs: 150},
		}
	case "gentle":
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionSpeed, Speed: 2.5, MinMs: 1000, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionSpeed, Speed: 4.0, MinMs: 1000},
			idle:       AutoTrimRule{Action: ActionCut, MinMs: 4000, BufferMs: 300},
			unfocused:  AutoTrimRule{Action: ActionCut, MinMs: 2000, BufferMs: 300},
		}
	case "raw":
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionKeep, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionKeep},
			idle:       AutoTrimRule{Action: ActionKeep},
			unfocused:  AutoTrimRule{Action: ActionKeep},
		}
	default: // "balanced"
		r = resolvedAutoTrimRules{
			typing:     AutoTrimRule{Action: ActionSpeed, Speed: 3.0, MinMs: 800, Scope: "all"},
			aiThinking: AutoTrimRule{Action: ActionSpeed, Speed: 5.0, MinMs: 800},
			idle:       AutoTrimRule{Action: ActionCut, MinMs: 2000, BufferMs: 250},
			unfocused:  AutoTrimRule{Action: ActionCut, MinMs: 1200, BufferMs: 200},
		}
	}

	// Legacy flat override fields (backwards compatibility).
	if opts.CutIdleMs > 0 && opts.Idle == nil {
		r.idle.MinMs = opts.CutIdleMs
		if r.idle.Action == "" || (r.idle.Action == ActionKeep && opts.Preset != "raw") {
			r.idle.Action = ActionCut
		}
		if r.idle.BufferMs == 0 {
			r.idle.BufferMs = autoTrimBufferMs
		}
	}
	if opts.SpeedTyping > 0 && opts.Typing == nil {
		r.typing.Action = ActionSpeed
		r.typing.Speed = clampFloat(opts.SpeedTyping, 1.25, 10.0)
	}
	if opts.SpeedAIThinking > 0 && opts.AIThinking == nil {
		r.aiThinking.Action = ActionSpeed
		r.aiThinking.Speed = clampFloat(opts.SpeedAIThinking, 1.25, 10.0)
	}

	// Granular rule overrides.
	if opts.Typing != nil {
		r.typing = mergeAutoTrimRule(r.typing, *opts.Typing, 3.0, 800, 0)
	}
	if opts.AIThinking != nil {
		r.aiThinking = mergeAutoTrimRule(r.aiThinking, *opts.AIThinking, 5.0, 800, 0)
	}
	if opts.Idle != nil {
		r.idle = mergeAutoTrimRule(r.idle, *opts.Idle, 4.0, 2000, autoTrimBufferMs)
	}
	if opts.Unfocused != nil {
		r.unfocused = mergeAutoTrimRule(r.unfocused, *opts.Unfocused, 6.0, 1200, 200)
	}

	return r
}

func mergeAutoTrimRule(base, override AutoTrimRule, fallbackSpeed float64, fallbackMinMs, fallbackBufMs int64) AutoTrimRule {
	out := base
	explicitAction := override.Action != ""
	if explicitAction {
		switch override.Action {
		case ActionKeep, ActionSpeed, ActionCut:
			out.Action = override.Action
		}
		// When the caller explicitly passes Action == "cut", take their EndBufferMs
		// verbatim (so 0 means hard-cut right to end, while e.g. 250 keeps a 250ms tail beat).
		if override.Action == ActionCut {
			if override.EndBufferMs >= 0 {
				out.EndBufferMs = override.EndBufferMs
			} else {
				out.EndBufferMs = 0
			}
		}
	} else if override.EndBufferMs > 0 {
		out.EndBufferMs = override.EndBufferMs
	}
	if override.Speed > 0 {
		out.Speed = clampFloat(override.Speed, 1.25, 10.0)
	}
	if out.Action == ActionSpeed && out.Speed < 1.25 {
		out.Speed = fallbackSpeed
	}
	if override.MinMs > 0 {
		out.MinMs = override.MinMs
	} else if out.MinMs <= 0 && out.Action != ActionKeep {
		out.MinMs = fallbackMinMs
	}
	if override.BufferMs > 0 {
		out.BufferMs = override.BufferMs
	} else if out.BufferMs <= 0 && fallbackBufMs > 0 && out.Action != ActionKeep {
		out.BufferMs = fallbackBufMs
	}
	if override.Scope != "" {
		out.Scope = override.Scope
	}
	return out
}
