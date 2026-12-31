package recorder

import (
	"sort"
	"strings"
)

const (
	autoTrimBufferMs              int64 = 250
	postTransitionDwellMs         int64 = 750
	endOfTakeHoldMs               int64 = 1200
	manualMarkerProtectMs         int64 = 500
	minIdleCutMs                  int64 = 400
	typingCutLeadInMs             int64 = 100
	maxUnclosedTypingCapMs        int64 = 3000
	maxUnclosedThinkingCapMs      int64 = 8000
	maxUnclosedAgentBrowsingCapMs int64 = 6000
	maxUnclosedAgentToolCapMs     int64 = 5000
	maxUnclosedBrowsingCapMs      int64 = 4000
	agentBrowsingCoalesceGapMs    int64 = 4000
	agentToolsCoalesceGapMs       int64 = 3000
	manualBrowsingCoalesceGapMs   int64 = 2500
	pointToolDurationMs           int64 = 800
	pointBrowsingLeadMs           int64 = 250
	pointBrowsingTailMs           int64 = 1000
	chatClickCloseGapMs           int64 = 1500
)

type categoryDef struct {
	id            string
	label         string
	defaultAction string
	defaultSpeed  float64
}

var canonicalCategories = []categoryDef{
	{id: CategoryTyping, label: "Typing", defaultAction: ActionSpeed, defaultSpeed: 3.0},
	{id: CategoryAIThinking, label: "AI Thinking", defaultAction: ActionSpeed, defaultSpeed: 5.0},
	{id: CategoryAgentBrowsing, label: "Agent Browsing", defaultAction: ActionSpeed, defaultSpeed: 2.5},
	{id: CategoryAgentTools, label: "AI Tool Actions", defaultAction: ActionSpeed, defaultSpeed: 2.5},
	{id: CategoryUnfocused, label: "Away from Edzet", defaultAction: ActionCut, defaultSpeed: 6.0},
	{id: CategoryIdle, label: "Idle & Static Screen", defaultAction: ActionCut, defaultSpeed: 4.0},
	{id: CategoryBrowsing, label: "Manual Browsing", defaultAction: ActionKeep, defaultSpeed: 2.0},
	{id: CategoryActivity, label: "General Activity", defaultAction: ActionKeep, defaultSpeed: 2.0},
}

type resolvedAutoTrimRules struct {
	typing        AutoTrimRule
	aiThinking    AutoTrimRule
	agentBrowsing AutoTrimRule
	agentTools    AutoTrimRule
	unfocused     AutoTrimRule
	idle          AutoTrimRule
	browsing      AutoTrimRule
	activity      AutoTrimRule
}

func (r resolvedAutoTrimRules) forCategory(cat string) AutoTrimRule {
	switch cat {
	case CategoryTyping:
		return r.typing
	case CategoryAIThinking:
		return r.aiThinking
	case CategoryAgentBrowsing:
		return r.agentBrowsing
	case CategoryAgentTools:
		return r.agentTools
	case CategoryUnfocused:
		return r.unfocused
	case CategoryIdle:
		return r.idle
	case CategoryBrowsing:
		return r.browsing
	default:
		return r.activity
	}
}

func (r resolvedAutoTrimRules) allKeep() bool {
	return r.typing.Action == ActionKeep &&
		r.aiThinking.Action == ActionKeep &&
		r.agentBrowsing.Action == ActionKeep &&
		r.agentTools.Action == ActionKeep &&
		r.unfocused.Action == ActionKeep &&
		r.idle.Action == ActionKeep &&
		r.browsing.Action == ActionKeep &&
		r.activity.Action == ActionKeep
}

type detectedActivitySpan struct {
	start  int64
	end    int64
	zone   string
	pane   string
	closed bool
}

type classifiedSpan struct {
	start    int64
	end      int64
	category string
	zone     string
	pane     string
}

type emittedSegment struct {
	start  int64
	end    int64
	action string
	speed  float64
	reason string
}

// AnalyzeCategories partitions [0, meta.DurationMediaMs] into canonical activity
// categories using markers and optional visual static spans, returning only the
// categories actually present in this take (SpanCount > 0, TotalMs > 0).
// The sum of TotalMs across returned categories always equals meta.DurationMediaMs.
func AnalyzeCategories(meta TakeMeta, markers []Marker, staticSpans []StaticSpan, opts AutoTrimOptions) []DetectedCategory {
	dur := meta.DurationMediaMs
	if dur <= 0 {
		return []DetectedCategory{}
	}

	rules := resolveAutoTrimRules(opts)
	sorted := sortMarkersStable(markers)

	useVisualStatic := opts.UseVisualStatic == nil || *opts.UseVisualStatic
	var normStatic []StaticSpan
	if useVisualStatic && len(staticSpans) > 0 {
		normStatic = normalizeStaticSpans(staticSpans, dur, 1)
	}

	spans := partitionTimeline(dur, sorted, normStatic, rules)
	return summarizeDetectedCategories(spans, rules)
}

// AutoTrim computes non-destructive cut/speed segments from markers.jsonl using
// granular per-category rules or presets ("demo", "punchy", "balanced",
// "tutorial", "tight", "gentle", "raw").
func AutoTrim(meta TakeMeta, markers []Marker, current CutsSpec, opts AutoTrimOptions) CutsSpec {
	return AutoTrimWithStaticSpans(meta, markers, current, opts, nil)
}

// AutoTrimWithStaticSpans computes non-destructive cut/speed segments from
// markers.jsonl combined with optional visual static spans from freezedetect.
// Every millisecond in [0, dur] is partitioned into an explicit canonical
// category so no hidden uncontrollable "keep" segments remain.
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
	sorted := sortMarkersStable(markers)

	if dur <= 0 {
		norm, _ := ValidateAndNormalizeCuts(out, 0)
		return norm
	}

	// Raw preset with no non-keep overrides keeps the full recording as one clean segment.
	if strings.EqualFold(strings.TrimSpace(opts.Preset), AutoTrimPresetRaw) && rules.allKeep() {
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

	// Collect protected windows around manual_marker events (respected ONLY on ActionCut).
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

	useVisualStatic := opts.UseVisualStatic == nil || *opts.UseVisualStatic
	var normStatic []StaticSpan
	if useVisualStatic && len(staticSpans) > 0 {
		normStatic = normalizeStaticSpans(staticSpans, dur, 1)
	}

	// Partition 100% of [0, dur] into contiguous canonical category spans.
	partition := partitionTimeline(dur, sorted, normStatic, rules)

	emitted := make([]emittedSegment, 0, len(partition)*2)
	emitRuleSpan := func(start, end int64, category string, rule AutoTrimRule) {
		if end <= start {
			return
		}
		switch rule.Action {
		case ActionSpeed:
			speed := clampFloat(rule.Speed, 1.25, 10.0)
			emitted = append(emitted, emittedSegment{
				start:  start,
				end:    end,
				action: ActionSpeed,
				speed:  speed,
				reason: category,
			})
		case ActionCut:
			emitted = append(emitted, emitCutWithProtection(start, end, category, protected)...)
		default:
			emitted = append(emitted, emittedSegment{
				start:  start,
				end:    end,
				action: ActionKeep,
				speed:  1.0,
				reason: category,
			})
		}
	}

	for _, sp := range partition {
		if sp.end <= sp.start {
			continue
		}
		rule := rules.forCategory(sp.category)

		// Typing scope filtering ("chat" / "workspace"): spans outside the chosen
		// scope stay kept under CategoryTyping.
		if sp.category == CategoryTyping && !matchesTypingScope(rule.Scope, sp.zone, sp.pane) {
			emitted = append(emitted, emittedSegment{
				start:  sp.start,
				end:    sp.end,
				action: ActionKeep,
				speed:  1.0,
				reason: CategoryTyping,
			})
			continue
		}

		if rule.Action == ActionCut && (sp.category == CategoryTyping || sp.category == CategoryAIThinking) {
			// When activity itself is also set to cut (e.g. user set all categories to cut),
			// cut the entire span without leaving keep lead-in/tail beats.
			if rules.activity.Action == ActionCut {
				emitted = append(emitted, emitCutWithProtection(sp.start, sp.end, sp.category, protected)...)
				continue
			}
			cutStart := sp.start + typingCutLeadInMs
			cutEnd := sp.end
			if rule.EndBufferMs > 0 {
				cutEnd = sp.end - rule.EndBufferMs
			}
			if cutEnd <= cutStart {
				emitRuleSpan(sp.start, sp.end, CategoryActivity, rules.activity)
				continue
			}
			if cutStart > sp.start {
				emitRuleSpan(sp.start, cutStart, CategoryActivity, rules.activity)
			}
			emitted = append(emitted, emitCutWithProtection(cutStart, cutEnd, sp.category, protected)...)
			if sp.end > cutEnd {
				emitRuleSpan(cutEnd, sp.end, CategoryActivity, rules.activity)
			}
			continue
		}

		emitRuleSpan(sp.start, sp.end, sp.category, rule)
	}

	// Merge adjacent segments with identical (action, speed, reason) for a clean timeline.
	merged := make([]emittedSegment, 0, len(emitted))
	for _, seg := range emitted {
		if seg.end <= seg.start {
			continue
		}
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.end == seg.start && last.action == seg.action && last.speed == seg.speed && last.reason == seg.reason {
				last.end = seg.end
				continue
			}
		}
		merged = append(merged, seg)
	}

	segments := make([]CutSegment, 0, len(merged))
	for _, seg := range merged {
		segments = append(segments, CutSegment{
			SrcStartMs: seg.start,
			SrcEndMs:   seg.end,
			Action:     seg.action,
			Speed:      seg.speed,
			Reason:     seg.reason,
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

// partitionTimeline partitions [0, dur] into contiguous, non-overlapping spans
// using the strict priority order:
//  1. unfocused
//  2. typing
//  3. agent_browsing
//  4. agent_tools
//  5. ai_thinking
//  6. idle
//  7. browsing
//  8. activity (all remaining uncovered milliseconds)
func partitionTimeline(dur int64, sorted []Marker, normStatic []StaticSpan, rules resolvedAutoTrimRules) []classifiedSpan {
	if dur <= 0 {
		return nil
	}

	// 1. Unfocused spans (app_blur -> app_focus).
	rawUnfocused := extractUnfocusedSpans(sorted, dur)
	unfocusedMinMs := rules.unfocused.MinMs
	if unfocusedMinMs <= 0 {
		unfocusedMinMs = 1000
	}
	unfocusedBufMs := rules.unfocused.BufferMs
	if unfocusedBufMs < 0 {
		unfocusedBufMs = 200
	}
	unfocusedRanges := make([][2]int64, 0, len(rawUnfocused))
	for _, sp := range rawUnfocused {
		if sp[1]-sp[0] < unfocusedMinMs {
			continue
		}
		s, e := sp[0], sp[1]
		if rules.unfocused.Action == ActionCut && unfocusedBufMs > 0 {
			s = sp[0] + unfocusedBufMs
			e = sp[1] - unfocusedBufMs
			if e-s < minIdleCutMs {
				continue
			}
		}
		if e > s {
			unfocusedRanges = append(unfocusedRanges, [2]int64{s, e})
		}
	}

	// 2. Typing and AI Thinking spans (bounded against leaked unclosed spans).
	typingSpans, thinkingSpans := extractActivitySpans(sorted, dur, rawUnfocused, normStatic)

	filteredTyping := make([]detectedActivitySpan, 0, len(typingSpans))
	typingRanges := make([][2]int64, 0, len(typingSpans))
	for _, sp := range typingSpans {
		if sp.end <= sp.start {
			continue
		}
		if rules.typing.MinMs > 0 && sp.end-sp.start < rules.typing.MinMs {
			continue
		}
		filteredTyping = append(filteredTyping, sp)
		typingRanges = append(typingRanges, [2]int64{sp.start, sp.end})
	}

	filteredThinking := make([]detectedActivitySpan, 0, len(thinkingSpans))
	thinkingRanges := make([][2]int64, 0, len(thinkingSpans))
	for _, sp := range thinkingSpans {
		if sp.end <= sp.start {
			continue
		}
		if rules.aiThinking.MinMs > 0 && sp.end-sp.start < rules.aiThinking.MinMs {
			continue
		}
		filteredThinking = append(filteredThinking, sp)
		thinkingRanges = append(thinkingRanges, [2]int64{sp.start, sp.end})
	}

	// 3 & 4. Agent Browsing and AI Tool Actions spans.
	agentBrowsingRanges, agentToolsRanges := extractAgentToolSpans(sorted, dur, rawUnfocused, typingRanges, normStatic)
	if rules.agentBrowsing.MinMs > 0 {
		agentBrowsingRanges = filterRangesMinMs(agentBrowsingRanges, rules.agentBrowsing.MinMs)
	}
	if rules.agentTools.MinMs > 0 {
		agentToolsRanges = filterRangesMinMs(agentToolsRanges, rules.agentTools.MinMs)
	}

	// Collect all higher-priority active windows (1..5) so idle/static detection
	// never chops into active unfocused, typing, agent browsing, agent tools, or AI thinking.
	activeProtected := make([][2]int64, 0, len(unfocusedRanges)+len(typingRanges)+len(agentBrowsingRanges)+len(agentToolsRanges)+len(thinkingRanges))
	activeProtected = append(activeProtected, unfocusedRanges...)
	activeProtected = append(activeProtected, typingRanges...)
	activeProtected = append(activeProtected, agentBrowsingRanges...)
	activeProtected = append(activeProtected, agentToolsRanges...)
	activeProtected = append(activeProtected, thinkingRanges...)

	// 6. Idle & Static Screen spans.
	idleRanges := extractIdleRanges(sorted, dur, normStatic, rules.idle, typingSpans, thinkingSpans, activeProtected)

	// 7. Manual Browsing spans (human browser interaction outside AI runs & idle).
	manualBlockers := make([][2]int64, 0, len(activeProtected)+len(idleRanges))
	manualBlockers = append(manualBlockers, activeProtected...)
	manualBlockers = append(manualBlockers, idleRanges...)
	browsingRanges := extractManualBrowsingSpans(sorted, dur, agentBrowsingRanges, manualBlockers)
	if rules.browsing.MinMs > 0 {
		browsingRanges = filterRangesMinMs(browsingRanges, rules.browsing.MinMs)
	}

	// Assemble strict 100% partition by overlaying from lowest (#8) to highest (#1) priority.
	spans := []classifiedSpan{{start: 0, end: dur, category: CategoryActivity}}

	for _, r := range browsingRanges {
		spans = overlayClassified(spans, classifiedSpan{start: r[0], end: r[1], category: CategoryBrowsing})
	}
	for _, r := range idleRanges {
		spans = overlayClassified(spans, classifiedSpan{start: r[0], end: r[1], category: CategoryIdle})
	}
	for _, sp := range filteredThinking {
		spans = overlayClassified(spans, classifiedSpan{start: sp.start, end: sp.end, category: CategoryAIThinking, zone: sp.zone, pane: sp.pane})
	}
	for _, r := range agentToolsRanges {
		spans = overlayClassified(spans, classifiedSpan{start: r[0], end: r[1], category: CategoryAgentTools})
	}
	for _, r := range agentBrowsingRanges {
		spans = overlayClassified(spans, classifiedSpan{start: r[0], end: r[1], category: CategoryAgentBrowsing})
	}
	for _, sp := range filteredTyping {
		spans = overlayClassified(spans, classifiedSpan{start: sp.start, end: sp.end, category: CategoryTyping, zone: sp.zone, pane: sp.pane})
	}
	for _, r := range unfocusedRanges {
		spans = overlayClassified(spans, classifiedSpan{start: r[0], end: r[1], category: CategoryUnfocused})
	}

	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end < spans[j].end
	})

	// Coalesce adjacent spans that share the same category (and scope for typing).
	coalesced := make([]classifiedSpan, 0, len(spans))
	for _, sp := range spans {
		if sp.end <= sp.start {
			continue
		}
		if len(coalesced) > 0 {
			last := &coalesced[len(coalesced)-1]
			if last.end == sp.start && last.category == sp.category {
				if sp.category != CategoryTyping || (last.zone == sp.zone && last.pane == sp.pane) {
					last.end = sp.end
					continue
				}
			}
		}
		coalesced = append(coalesced, sp)
	}
	return coalesced
}

func summarizeDetectedCategories(spans []classifiedSpan, rules resolvedAutoTrimRules) []DetectedCategory {
	type stats struct {
		spanCount    int
		totalMs      int64
		hasChatScope bool
		hasWorkScope bool
	}
	byCat := make(map[string]*stats, len(canonicalCategories))
	var prevCat string
	for _, sp := range spans {
		dur := sp.end - sp.start
		if dur <= 0 {
			continue
		}
		st := byCat[sp.category]
		if st == nil {
			st = &stats{}
			byCat[sp.category] = st
		}
		if sp.category != prevCat {
			st.spanCount++
			prevCat = sp.category
		}
		st.totalMs += dur
		if sp.category == CategoryTyping {
			if isChatScope(sp.zone, sp.pane) {
				st.hasChatScope = true
			}
			if isWorkspaceScope(sp.zone, sp.pane) {
				st.hasWorkScope = true
			}
		}
	}

	out := make([]DetectedCategory, 0, len(byCat))
	for _, def := range canonicalCategories {
		st := byCat[def.id]
		if st == nil || st.spanCount == 0 || st.totalMs <= 0 {
			continue
		}
		rule := rules.forCategory(def.id)
		defaultAction := rule.Action
		if defaultAction == "" {
			defaultAction = def.defaultAction
		}
		defaultSpeed := rule.Speed
		if defaultSpeed <= 0 {
			defaultSpeed = def.defaultSpeed
		}
		dc := DetectedCategory{
			ID:            def.id,
			Label:         def.label,
			SpanCount:     st.spanCount,
			TotalMs:       st.totalMs,
			DefaultAction: defaultAction,
			DefaultSpeed:  defaultSpeed,
		}
		if def.id == CategoryTyping {
			dc.HasChatScope = st.hasChatScope
			dc.HasWorkScope = st.hasWorkScope
		}
		out = append(out, dc)
	}
	return out
}

func sortMarkersStable(markers []Marker) []Marker {
	sorted := make([]Marker, len(markers))
	copy(sorted, markers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TMs < sorted[j].TMs
	})
	return sorted
}

func isPassiveMarkerType(typ string) bool {
	switch typ {
	case "cursor", "layout_rects", "layout":
		return true
	default:
		return false
	}
}

func isBrowserToolName(tool string) bool {
	low := strings.ToLower(strings.TrimSpace(tool))
	return strings.HasPrefix(low, "edzet_browser_") || strings.HasPrefix(low, "browser_")
}

func isToolStartMarker(typ string) bool {
	switch typ {
	case "tool_start", "ai_tool_start", "tool_call_start":
		return true
	default:
		return false
	}
}

func isToolPointMarker(typ string) bool {
	switch typ {
	case "tool_call", "ai_tool", "ai_tool_call":
		return true
	default:
		return false
	}
}

func isToolEndMarker(typ string) bool {
	switch typ {
	case "tool_end", "ai_tool_end", "tool_call_end", "tool_result":
		return true
	default:
		return false
	}
}

func isPostTransitionDwellMarker(typ string) bool {
	if isToolEndMarker(typ) {
		return true
	}
	switch typ {
	case "view_switch", "ai_done", "ai_end", "done", "ai_response":
		return true
	default:
		return false
	}
}

func isBrowserFocusMarker(typ string) bool {
	return typ == "browser_focus_rect" || typ == "browser_focus_blur"
}

func isBrowserViewSwitch(m Marker) bool {
	return m.Type == "view_switch" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.Label)), "browser:")
}

func isManualBrowserZoneMarker(m Marker) bool {
	if isBrowserFocusMarker(m.Type) || isBrowserViewSwitch(m) {
		return true
	}
	if m.Type == "click" || m.Type == "scroll" || m.Type == "wheel" {
		return strings.EqualFold(m.Pane, "browser") || strings.EqualFold(m.Zone, "browser")
	}
	return false
}

func isChatScope(zone, pane string) bool {
	return zone == "chat" || pane == "chat" || pane == "composer"
}

func isWorkspaceScope(zone, pane string) bool {
	return zone == "workspace" || pane == "workspace" || pane == "extension"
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
		case "ai_thinking_end", "ai_response", "ai_token", "ai_delta", "ai_text", "ai_end", "ai_error", "ai_cancelled", "ai_done", "done":
			if typingStart >= 0 {
				closeUnclosedTyping(t)
			}
			if thinkingStart >= 0 {
				closeUnclosedThinking(t, true)
			}
		case "agent_browsing", "agent_browsing_start", "agent_browsing_end":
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
		case "browser_focus_rect":
			// Close AI thinking when an active AI run focuses the browser, while never
			// prematurely breaking human form typing.
			if m.RunID != "" && thinkingStart >= 0 {
				closeUnclosedThinking(t, true)
			}
		default:
			if isToolStartMarker(m.Type) || isToolPointMarker(m.Type) || isToolEndMarker(m.Type) {
				if typingStart >= 0 {
					closeUnclosedTyping(t)
				}
				if thinkingStart >= 0 {
					closeUnclosedThinking(t, true)
				}
			} else if !isPassiveMarkerType(m.Type) && typingStart >= 0 {
				closeUnclosedTyping(t)
			}
		}
	}

	if typingStart >= 0 {
		closeUnclosedTyping(dur)
	}
	if thinkingStart >= 0 {
		closeUnclosedThinking(dur, false)
	}

	return typing, thinking
}

func extractAgentToolSpans(
	sorted []Marker,
	dur int64,
	unfocusedSpans [][2]int64,
	typingRanges [][2]int64,
	staticSpans []StaticSpan,
) (agentBrowsing [][2]int64, agentTools [][2]int64) {
	type openCall struct {
		start     int64
		tool      string
		runID     string
		isBrowser bool
	}

	var open []openCall
	var rawBrowser [][2]int64
	var rawTools [][2]int64

	// Track active AI runs to associate browser_focus_rect/blur and browser view_switch
	// markers emitted during an active AI browsing run.
	activeRuns := make(map[string]int64)
	var lastBrowserToolEnd int64 = -1

	hasOpenBrowserTool := func() bool {
		for _, oc := range open {
			if oc.isBrowser {
				return true
			}
		}
		return false
	}

	appendSpan := func(isBrowser bool, start, end int64) {
		start = clampInt64(start, 0, dur)
		end = clampInt64(end, 0, dur)
		if end <= start {
			return
		}
		if isBrowser {
			rawBrowser = append(rawBrowser, [2]int64{start, end})
			if end > lastBrowserToolEnd {
				lastBrowserToolEnd = end
			}
		} else {
			rawTools = append(rawTools, [2]int64{start, end})
		}
	}

	capUnclosedEnd := func(start int64, capMs int64) int64 {
		end := minInt64(dur, start+capMs)
		// Never stretch an unclosed tool call across a long > 6000ms static freeze.
		for _, st := range staticSpans {
			if st.StartMs > start && st.EndMs-st.StartMs > maxUnclosedAgentBrowsingCapMs && st.StartMs < end {
				end = st.StartMs
			}
		}
		return end
	}

	for _, m := range sorted {
		t := clampInt64(m.TMs, 0, dur)
		switch {
		case m.Type == "ai_start" || m.Type == "ai_thinking_start":
			if m.RunID != "" {
				activeRuns[m.RunID] = t
			}
		case m.Type == "ai_end" || m.Type == "ai_error" || m.Type == "ai_cancelled" || m.Type == "ai_done" || m.Type == "done":
			if m.RunID != "" {
				delete(activeRuns, m.RunID)
			}
			// Close any still-open tool calls belonging to this run.
			remaining := open[:0]
			for _, oc := range open {
				if m.RunID == "" || oc.runID == "" || oc.runID == m.RunID {
					capMs := maxUnclosedAgentToolCapMs
					if oc.isBrowser {
						capMs = maxUnclosedAgentBrowsingCapMs
					}
					end := minInt64(t, capUnclosedEnd(oc.start, capMs))
					if end <= oc.start {
						end = minInt64(dur, oc.start+200)
					}
					appendSpan(oc.isBrowser, oc.start, end)
				} else {
					remaining = append(remaining, oc)
				}
			}
			open = remaining

		case m.Type == "agent_browsing_start":
			if m.RunID != "" {
				activeRuns[m.RunID] = t
			}
			open = append(open, openCall{
				start:     t,
				tool:      m.Tool,
				runID:     m.RunID,
				isBrowser: true,
			})

		case m.Type == "agent_browsing":
			if m.RunID != "" {
				activeRuns[m.RunID] = t
			}
			appendSpan(true, t, minInt64(dur, t+pointToolDurationMs))

		case m.Type == "agent_browsing_end":
			matchIdx := -1
			for i := len(open) - 1; i >= 0; i-- {
				if open[i].isBrowser {
					matchIdx = i
					break
				}
			}
			if matchIdx >= 0 {
				oc := open[matchIdx]
				open = append(open[:matchIdx], open[matchIdx+1:]...)
				end := t
				if end <= oc.start {
					end = minInt64(dur, oc.start+200)
				}
				appendSpan(true, oc.start, end)
			} else {
				appendSpan(true, clampInt64(t-pointToolDurationMs, 0, dur), t)
			}

		case isToolStartMarker(m.Type):
			isBrowser := isBrowserToolName(m.Tool)
			if !isBrowser && m.Tool == "" && m.RunID == "" {
				continue
			}
			if m.RunID != "" {
				activeRuns[m.RunID] = t
			}
			open = append(open, openCall{
				start:     t,
				tool:      m.Tool,
				runID:     m.RunID,
				isBrowser: isBrowser,
			})

		case isToolPointMarker(m.Type):
			isBrowser := isBrowserToolName(m.Tool)
			if !isBrowser && m.Tool == "" && m.RunID == "" {
				continue
			}
			if m.RunID != "" {
				activeRuns[m.RunID] = t
			}
			appendSpan(isBrowser, t, minInt64(dur, t+pointToolDurationMs))

		case isToolEndMarker(m.Type):
			isBrowser := isBrowserToolName(m.Tool)
			matchIdx := -1
			for i := len(open) - 1; i >= 0; i-- {
				if m.Tool != "" && open[i].tool == m.Tool {
					matchIdx = i
					break
				}
			}
			if matchIdx < 0 && m.Tool != "" {
				for i := len(open) - 1; i >= 0; i-- {
					if open[i].isBrowser == isBrowser {
						matchIdx = i
						break
					}
				}
			}
			if matchIdx < 0 && m.Tool == "" && len(open) > 0 {
				matchIdx = len(open) - 1
			}
			if matchIdx >= 0 {
				oc := open[matchIdx]
				open = append(open[:matchIdx], open[matchIdx+1:]...)
				end := t
				if end <= oc.start {
					end = minInt64(dur, oc.start+200)
				}
				appendSpan(oc.isBrowser, oc.start, end)
			} else if isBrowser || m.Tool != "" || m.RunID != "" {
				appendSpan(isBrowser, clampInt64(t-pointToolDurationMs, 0, dur), t)
			}

		case isBrowserFocusMarker(m.Type) || isBrowserViewSwitch(m):
			// Browser focus telemetry explicitly tagged with an AI RunID, emitted while
			// a browser tool call is running, or emitted shortly after an AI browser tool
			// during the same active AI run belongs to agent_browsing.
			recentAIBrowser := len(activeRuns) > 0 && lastBrowserToolEnd >= 0 && t-lastBrowserToolEnd <= agentBrowsingCoalesceGapMs
			if m.RunID != "" || hasOpenBrowserTool() || recentAIBrowser {
				appendSpan(true, clampInt64(t-pointBrowsingLeadMs, 0, dur), minInt64(dur, t+pointBrowsingTailMs))
			}
		}
	}

	// Safely cap any unclosed tool calls so they never swallow dead silence.
	for _, oc := range open {
		capMs := maxUnclosedAgentToolCapMs
		if oc.isBrowser {
			capMs = maxUnclosedAgentBrowsingCapMs
		}
		end := capUnclosedEnd(oc.start, capMs)
		if end <= oc.start {
			end = minInt64(dur, oc.start+200)
		}
		appendSpan(oc.isBrowser, oc.start, end)
	}

	// Collect long static freezes (> 6000ms) so coalescing never bridges across a genuine freeze.
	longFreezes := make([][2]int64, 0)
	for _, st := range staticSpans {
		if st.EndMs-st.StartMs > maxUnclosedAgentBrowsingCapMs {
			longFreezes = append(longFreezes, [2]int64{st.StartMs, st.EndMs})
		}
	}

	// Coalesce agent_browsing spans within 4000ms without bridging across unfocused,
	// typing, non-browser tool calls, or >6000ms freezes.
	browserBlockers := make([][2]int64, 0, len(unfocusedSpans)+len(typingRanges)+len(rawTools)+len(longFreezes))
	browserBlockers = append(browserBlockers, unfocusedSpans...)
	browserBlockers = append(browserBlockers, typingRanges...)
	browserBlockers = append(browserBlockers, rawTools...)
	browserBlockers = append(browserBlockers, longFreezes...)
	agentBrowsing = coalesceRangesWithBlockers(rawBrowser, agentBrowsingCoalesceGapMs, browserBlockers)

	// Coalesce agent_tools spans within 3000ms without bridging across unfocused,
	// typing, agent_browsing, or >6000ms freezes.
	toolBlockers := make([][2]int64, 0, len(unfocusedSpans)+len(typingRanges)+len(agentBrowsing)+len(longFreezes))
	toolBlockers = append(toolBlockers, unfocusedSpans...)
	toolBlockers = append(toolBlockers, typingRanges...)
	toolBlockers = append(toolBlockers, agentBrowsing...)
	toolBlockers = append(toolBlockers, longFreezes...)
	agentTools = coalesceRangesWithBlockers(rawTools, agentToolsCoalesceGapMs, toolBlockers)

	return agentBrowsing, agentTools
}

func extractIdleRanges(
	sorted []Marker,
	dur int64,
	normStatic []StaticSpan,
	idleRule AutoTrimRule,
	typingSpans []detectedActivitySpan,
	thinkingSpans []detectedActivitySpan,
	activeProtected [][2]int64,
) [][2]int64 {
	idleMinMs := idleRule.MinMs
	if idleMinMs <= 0 {
		idleMinMs = 2000
	}
	idleBufMs := idleRule.BufferMs
	if idleBufMs < 0 {
		idleBufMs = autoTrimBufferMs
	}

	anchors := make([]int64, 0, len(sorted)+len(typingSpans)+len(thinkingSpans)+len(activeProtected)*2+2)
	anchors = append(anchors, 0, dur)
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
	for _, r := range activeProtected {
		anchors = append(anchors, r[0], r[1])
	}
	sort.Slice(anchors, func(i, j int) bool { return anchors[i] < anchors[j] })

	var rawIdle [][2]int64

	// Protect post-transition visual dwell windows (after tool_end, view_switch,
	// ai_response, ai_done) and a clean end-of-take settle hold beat so live edits,
	// charts, theme switches, and final assistant replies remain readable instead
	// of collapsing to a couple of frames before an idle cut or EOF.
	dwellProtect := make([][2]int64, 0, len(sorted)+1)
	if dur > 0 {
		holdStart := clampInt64(dur-endOfTakeHoldMs, 0, dur)
		if dur > holdStart {
			dwellProtect = append(dwellProtect, [2]int64{holdStart, dur})
		}
	}
	for _, m := range sorted {
		if !isPostTransitionDwellMarker(m.Type) {
			continue
		}
		t := clampInt64(m.TMs, 0, dur)
		dwellEnd := minInt64(dur, t+postTransitionDwellMs)
		if dwellEnd > t {
			dwellProtect = append(dwellProtect, [2]int64{t, dwellEnd})
		}
	}
	dwellProtect = mergeOverlappingRanges(dwellProtect)

	// 1. Marker-based idle gaps between consecutive anchors.
	for i := 1; i < len(anchors); i++ {
		a0, a1 := anchors[i-1], anchors[i]
		if a1-a0 <= idleMinMs {
			continue
		}
		pieces := subtractRanges([2]int64{a0, a1}, activeProtected)
		for _, p := range pieces {
			if p[1]-p[0] <= idleMinMs {
				continue
			}
			cutStart := p[0] + idleBufMs
			cutEnd := p[1] - idleBufMs
			if cutEnd-cutStart < minIdleCutMs {
				continue
			}
			for _, trimmed := range subtractRanges([2]int64{cutStart, cutEnd}, dwellProtect) {
				if trimmed[1]-trimmed[0] < minIdleCutMs {
					continue
				}
				rawIdle = append(rawIdle, trimmed)
			}
		}
	}

	// 2. Visual static spans from ffmpeg freezedetect.
	if len(normStatic) > 0 {
		markerProtect := make([][2]int64, 0, len(activeProtected)+len(sorted)+len(dwellProtect))
		markerProtect = append(markerProtect, activeProtected...)
		markerProtect = append(markerProtect, dwellProtect...)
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
				rawIdle = append(rawIdle, p)
			}
		}
	}

	return mergeOverlappingRanges(rawIdle)
}

func extractManualBrowsingSpans(
	sorted []Marker,
	dur int64,
	agentBrowsing [][2]int64,
	blockers [][2]int64,
) [][2]int64 {
	var raw [][2]int64
	var focusStart int64 = -1
	var focusLast int64 = -1

	closeFocus := func(end int64) {
		if focusStart < 0 {
			return
		}
		capEnd := minInt64(dur, focusLast+maxUnclosedBrowsingCapMs)
		e := minInt64(end, capEnd)
		if e <= focusStart {
			e = minInt64(dur, focusStart+pointBrowsingTailMs)
		}
		if e > focusStart {
			raw = append(raw, [2]int64{focusStart, e})
		}
		focusStart = -1
		focusLast = -1
	}

	for _, m := range sorted {
		t := clampInt64(m.TMs, 0, dur)
		// Ignore browser markers that belong to an AI run or fall inside agent_browsing.
		if m.RunID != "" || timeInsideRanges(t, agentBrowsing) {
			if focusStart >= 0 {
				closeFocus(t)
			}
			continue
		}
		switch {
		case m.Type == "browser_focus_rect":
			if focusStart < 0 {
				focusStart = clampInt64(t-pointBrowsingLeadMs, 0, dur)
			}
			focusLast = t
		case m.Type == "browser_focus_blur":
			if focusStart >= 0 {
				closeFocus(minInt64(dur, t+pointBrowsingLeadMs))
			} else {
				raw = append(raw, [2]int64{
					clampInt64(t-pointBrowsingLeadMs, 0, dur),
					minInt64(dur, t+pointBrowsingTailMs),
				})
			}
		case isManualBrowserZoneMarker(m):
			if focusStart >= 0 {
				focusLast = t
			}
			raw = append(raw, [2]int64{
				clampInt64(t-pointBrowsingLeadMs, 0, dur),
				minInt64(dur, t+pointBrowsingTailMs),
			})
		case m.Type == "app_blur" || m.Type == "typing_start" || m.Type == "ai_start":
			if focusStart >= 0 {
				closeFocus(t)
			}
		}
	}
	if focusStart >= 0 {
		closeFocus(dur)
	}
	return coalesceRangesWithBlockers(raw, manualBrowsingCoalesceGapMs, blockers)
}

func timeInsideRanges(t int64, ranges [][2]int64) bool {
	for _, r := range ranges {
		if t >= r[0] && t <= r[1] {
			return true
		}
	}
	return false
}

func filterRangesMinMs(ranges [][2]int64, minMs int64) [][2]int64 {
	if minMs <= 0 || len(ranges) == 0 {
		return ranges
	}
	out := make([][2]int64, 0, len(ranges))
	for _, r := range ranges {
		if r[1]-r[0] >= minMs {
			out = append(out, r)
		}
	}
	return out
}

func mergeOverlappingRanges(ranges [][2]int64) [][2]int64 {
	if len(ranges) == 0 {
		return nil
	}
	cp := make([][2]int64, 0, len(ranges))
	for _, r := range ranges {
		if r[1] > r[0] {
			cp = append(cp, r)
		}
	}
	if len(cp) == 0 {
		return nil
	}
	sort.Slice(cp, func(i, j int) bool {
		if cp[i][0] != cp[j][0] {
			return cp[i][0] < cp[j][0]
		}
		return cp[i][1] < cp[j][1]
	})
	merged := make([][2]int64, 0, len(cp))
	for _, r := range cp {
		if len(merged) == 0 || r[0] > merged[len(merged)-1][1] {
			merged = append(merged, r)
		} else if r[1] > merged[len(merged)-1][1] {
			merged[len(merged)-1][1] = r[1]
		}
	}
	return merged
}

// coalesceRangesWithBlockers merges overlapping ranges and bridges gaps <= maxGapMs
// unless any blocker range overlaps the gap (a, b).
func coalesceRangesWithBlockers(ranges [][2]int64, maxGapMs int64, blockers [][2]int64) [][2]int64 {
	merged := mergeOverlappingRanges(ranges)
	if len(merged) <= 1 || maxGapMs <= 0 {
		return merged
	}
	out := make([][2]int64, 0, len(merged))
	out = append(out, merged[0])
	for i := 1; i < len(merged); i++ {
		prev := &out[len(out)-1]
		cur := merged[i]
		gap := cur[0] - prev[1]
		if gap <= maxGapMs && !anyRangeOverlaps(prev[1], cur[0], blockers) {
			if cur[1] > prev[1] {
				prev[1] = cur[1]
			}
		} else {
			out = append(out, cur)
		}
	}
	return out
}

func anyRangeOverlaps(start, end int64, ranges [][2]int64) bool {
	if end <= start {
		return false
	}
	for _, r := range ranges {
		if r[1] > start && r[0] < end {
			return true
		}
	}
	return false
}

func overlayClassified(base []classifiedSpan, ov classifiedSpan) []classifiedSpan {
	if ov.end <= ov.start {
		return base
	}
	out := make([]classifiedSpan, 0, len(base)+2)
	for _, b := range base {
		if b.end <= ov.start || b.start >= ov.end {
			out = append(out, b)
			continue
		}
		if b.start < ov.start {
			left := b
			left.end = ov.start
			if left.end > left.start {
				out = append(out, left)
			}
		}
		if b.end > ov.end {
			right := b
			right.start = ov.end
			if right.end > right.start {
				out = append(out, right)
			}
		}
	}
	out = append(out, ov)
	return out
}

func emitCutWithProtection(start, end int64, category string, protected [][2]int64) []emittedSegment {
	if end <= start {
		return nil
	}
	if len(protected) == 0 {
		return []emittedSegment{{
			start:  start,
			end:    end,
			action: ActionCut,
			speed:  1.0,
			reason: category,
		}}
	}
	cutPieces := subtractRanges([2]int64{start, end}, protected)
	out := make([]emittedSegment, 0, len(cutPieces)*2+1)
	cursor := start
	for _, p := range cutPieces {
		if p[0] > cursor {
			out = append(out, emittedSegment{
				start:  cursor,
				end:    p[0],
				action: ActionKeep,
				speed:  1.0,
				reason: category,
			})
		}
		if p[1] > p[0] {
			out = append(out, emittedSegment{
				start:  p[0],
				end:    p[1],
				action: ActionCut,
				speed:  1.0,
				reason: category,
			})
		}
		cursor = p[1]
	}
	if cursor < end {
		out = append(out, emittedSegment{
			start:  cursor,
			end:    end,
			action: ActionKeep,
			speed:  1.0,
			reason: category,
		})
	}
	return out
}

func matchesTypingScope(scope, zone, pane string) bool {
	switch scope {
	case "", "all":
		return true
	case "chat":
		return isChatScope(zone, pane)
	case "workspace":
		return isWorkspaceScope(zone, pane)
	default:
		return true
	}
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

func normalizeCategoryID(raw string) string {
	switch strings.TrimSpace(raw) {
	case CategoryTyping:
		return CategoryTyping
	case CategoryAIThinking, "aiThinking":
		return CategoryAIThinking
	case CategoryAgentBrowsing, "agentBrowsing":
		return CategoryAgentBrowsing
	case CategoryAgentTools, "agentTools":
		return CategoryAgentTools
	case CategoryUnfocused:
		return CategoryUnfocused
	case CategoryIdle:
		return CategoryIdle
	case CategoryBrowsing:
		return CategoryBrowsing
	case CategoryActivity:
		return CategoryActivity
	default:
		return ""
	}
}

func resolveAutoTrimRules(opts AutoTrimOptions) resolvedAutoTrimRules {
	var r resolvedAutoTrimRules
	preset := strings.ToLower(strings.TrimSpace(opts.Preset))
	switch preset {
	case AutoTrimPresetDemo:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionSpeed, Speed: 3.0, MinMs: 600, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionSpeed, Speed: 6.0, MinMs: 600},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 3.0},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 2.0},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 1500, BufferMs: 250},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 1000, BufferMs: 200},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	case AutoTrimPresetPunchy:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionCut, Speed: 3.0, MinMs: 800, EndBufferMs: 250, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionCut, Speed: 5.0, MinMs: 800, EndBufferMs: 200},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 3.0},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 3.0},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 1500, BufferMs: 220},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 1000, BufferMs: 200},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	case AutoTrimPresetTutorial:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionSpeed, Speed: 2.0, MinMs: 1000, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionSpeed, Speed: 4.0, MinMs: 800},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 2.0},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 2.0},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 2500, BufferMs: 300},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 1500, BufferMs: 250},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	case AutoTrimPresetTight:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionSpeed, Speed: 6.0, MinMs: 600, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionSpeed, Speed: 8.0, MinMs: 600},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 4.0},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 4.0},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 1200, BufferMs: 200},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 800, BufferMs: 150},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	case AutoTrimPresetGentle:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionSpeed, Speed: 2.5, MinMs: 1000, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionSpeed, Speed: 4.0, MinMs: 1000},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 1.5},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 1.5},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 4000, BufferMs: 300},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 2000, BufferMs: 300},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	case AutoTrimPresetRaw:
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionKeep, Speed: 3.0, MinMs: 800, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionKeep, Speed: 5.0, MinMs: 800},
			agentBrowsing: AutoTrimRule{Action: ActionKeep, Speed: 2.5},
			agentTools:    AutoTrimRule{Action: ActionKeep, Speed: 2.5},
			idle:          AutoTrimRule{Action: ActionKeep, Speed: 4.0, MinMs: 2000, BufferMs: 250},
			unfocused:     AutoTrimRule{Action: ActionKeep, Speed: 6.0, MinMs: 1200, BufferMs: 200},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	default: // AutoTrimPresetBalanced
		r = resolvedAutoTrimRules{
			typing:        AutoTrimRule{Action: ActionSpeed, Speed: 3.0, MinMs: 800, Scope: "all"},
			aiThinking:    AutoTrimRule{Action: ActionSpeed, Speed: 5.0, MinMs: 800},
			agentBrowsing: AutoTrimRule{Action: ActionSpeed, Speed: 2.5},
			agentTools:    AutoTrimRule{Action: ActionSpeed, Speed: 2.5},
			idle:          AutoTrimRule{Action: ActionCut, Speed: 4.0, MinMs: 2000, BufferMs: 250},
			unfocused:     AutoTrimRule{Action: ActionCut, Speed: 6.0, MinMs: 1200, BufferMs: 200},
			browsing:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
			activity:      AutoTrimRule{Action: ActionKeep, Speed: 2.0},
		}
	}

	// Legacy flat override fields (backwards compatibility).
	if opts.CutIdleMs > 0 && opts.Idle == nil {
		r.idle.MinMs = opts.CutIdleMs
		if r.idle.Action == "" || (r.idle.Action == ActionKeep && preset != AutoTrimPresetRaw) {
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

	// Granular legacy pointer overrides.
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

	// Dynamic Categories map overrides (highest priority).
	for rawKey, override := range opts.Categories {
		switch normalizeCategoryID(rawKey) {
		case CategoryTyping:
			r.typing = mergeAutoTrimRule(r.typing, override, 3.0, 800, 0)
		case CategoryAIThinking:
			r.aiThinking = mergeAutoTrimRule(r.aiThinking, override, 5.0, 800, 0)
		case CategoryAgentBrowsing:
			r.agentBrowsing = mergeAutoTrimRule(r.agentBrowsing, override, 2.5, 0, 0)
		case CategoryAgentTools:
			r.agentTools = mergeAutoTrimRule(r.agentTools, override, 2.5, 0, 0)
		case CategoryUnfocused:
			r.unfocused = mergeAutoTrimRule(r.unfocused, override, 6.0, 1200, 200)
		case CategoryIdle:
			r.idle = mergeAutoTrimRule(r.idle, override, 4.0, 2000, autoTrimBufferMs)
		case CategoryBrowsing:
			r.browsing = mergeAutoTrimRule(r.browsing, override, 2.0, 0, 0)
		case CategoryActivity:
			r.activity = mergeAutoTrimRule(r.activity, override, 2.0, 0, 0)
		}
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
	} else if out.MinMs <= 0 && fallbackMinMs > 0 && out.Action != ActionKeep {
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
