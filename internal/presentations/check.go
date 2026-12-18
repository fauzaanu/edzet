package presentations

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Finding is one actionable design issue discovered by CheckDeck.
type Finding struct {
	Severity   string `json:"severity"` // error, warning, info
	Code       string `json:"code"`
	SlideIndex int    `json:"slideIndex"` // 0-based; -1 for deck-level findings
	SlideID    string `json:"slideId,omitempty"`
	ElementID  string `json:"elementId,omitempty"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// CheckMetrics summarizes deck-wide variety and visual cadence.
type CheckMetrics struct {
	DistinctLayouts       int     `json:"distinctLayouts"`
	LongestSameLayoutRun  int     `json:"longestSameLayoutRun"`
	MostUsedLayoutShare   float64 `json:"mostUsedLayoutShare"`
	TitleBulletsShare     float64 `json:"titleBulletsShare"`
	LongestNoVisualRun    int     `json:"longestNoVisualRun"`
	SlidesSinceLastVisual int     `json:"slidesSinceLastVisual"`
}

// CheckReport is the deterministic design report produced by CheckDeck.
type CheckReport struct {
	Score      int          `json:"score"`
	SlideCount int          `json:"slideCount"`
	Metrics    CheckMetrics `json:"metrics"`
	Findings   []Finding    `json:"findings"`
}

// DesignSummary is the compact per-slide summary attached to MCP write results.
type DesignSummary struct {
	SlideIndex            int       `json:"slideIndex"`
	SlideID               string    `json:"slideId"`
	Warnings              []Finding `json:"warnings"`
	LongestSameLayoutRun  int       `json:"longestSameLayoutRun"`
	SlidesSinceLastVisual int       `json:"slidesSinceLastVisual"`
}

var placeholderRe = regexp.MustCompile(`(?i)(lorem\s+ipsum|\btbd\b|click\s+to\s+edit|\[insert\b[^\]]*\])`)

// CheckDeck runs all deterministic model-only design checks on a deck.
func CheckDeck(deck Deck, extraLayouts map[string]LayoutDef) CheckReport {
	deck.Normalize()
	if extraLayouts == nil {
		extraLayouts = deck.Settings.Layouts
	}
	w, h := Dimensions(deck.Settings.Size)
	theme := deck.Settings.Theme
	rt := ResolveTheme(theme)
	allowedColors := themeAllowedColorsWith(theme, rt)

	report := CheckReport{
		SlideCount: len(deck.Slides),
		Findings:   []Finding{},
	}
	if len(deck.Slides) == 0 {
		report.Score = 100
		return report
	}

	layoutCounts := map[string]int{}
	curLayoutRun, longestLayoutRun := 0, 0
	prevLayout := ""
	titleBulletsCount := 0
	curNoVisualRun, longestNoVisualRun := 0, 0
	slidesSinceVisual := 0
	hasSectionDivider := false
	var leftMargins []float64

	for i, slide := range deck.Slides {
		// Layout variety tracking.
		layoutCounts[slide.Layout]++
		if slide.Layout == prevLayout {
			curLayoutRun++
		} else {
			curLayoutRun = 1
			prevLayout = slide.Layout
		}
		if curLayoutRun > longestLayoutRun {
			longestLayoutRun = curLayoutRun
		}
		if slide.Layout == LayoutTitleContent {
			titleBulletsCount++
		}
		if slide.Layout == LayoutSection {
			hasSectionDivider = true
		}

		hasVisual, minX := checkSlide(&deck, slide, i, w, h, theme, rt, allowedColors, extraLayouts, &report.Findings)
		if minX < math.MaxFloat64 && minX > 0 {
			leftMargins = append(leftMargins, minX)
		}

		if hasVisual {
			curNoVisualRun = 0
			slidesSinceVisual = 0
		} else {
			curNoVisualRun++
			slidesSinceVisual++
			if curNoVisualRun > longestNoVisualRun {
				longestNoVisualRun = curNoVisualRun
			}
		}
	}

	// Deck-wide metrics.
	mostUsed := 0
	for _, c := range layoutCounts {
		if c > mostUsed {
			mostUsed = c
		}
	}
	n := float64(len(deck.Slides))
	report.Metrics = CheckMetrics{
		DistinctLayouts:       len(layoutCounts),
		LongestSameLayoutRun:  longestLayoutRun,
		MostUsedLayoutShare:   math.Round((float64(mostUsed)/n)*1000) / 1000,
		TitleBulletsShare:     math.Round((float64(titleBulletsCount)/n)*1000) / 1000,
		LongestNoVisualRun:    longestNoVisualRun,
		SlidesSinceLastVisual: slidesSinceVisual,
	}

	if longestLayoutRun >= 3 || (len(deck.Slides) >= 4 && report.Metrics.MostUsedLayoutShare > 0.5) {
		report.Findings = append(report.Findings, Finding{
			Severity: "warning", Code: "layout_repetition", SlideIndex: -1,
			Message:    fmt.Sprintf("Layout repetition detected (longest run %d, top share %.0f%%)", longestLayoutRun, report.Metrics.MostUsedLayoutShare*100),
			Suggestion: "Vary slide archetypes (stat, cards, image-end, quote, timeline)",
		})
	}
	if longestNoVisualRun >= 3 {
		report.Findings = append(report.Findings, Finding{
			Severity: "warning", Code: "no_visual_run", SlideIndex: -1,
			Message:    fmt.Sprintf("%d consecutive slides have no visual elements", longestNoVisualRun),
			Suggestion: "Break up text-heavy runs with an image, chart, table, or icon cards",
		})
	}

	// Structure checks.
	firstLayout := deck.Slides[0].Layout
	if firstLayout != LayoutCover && firstLayout != LayoutTitle {
		report.Findings = append(report.Findings, Finding{
			Severity: "info", Code: "missing_cover", SlideIndex: 0, SlideID: deck.Slides[0].ID,
			Message:    "First slide is not a cover or title slide",
			Suggestion: "Start the deck with a cover layout",
		})
	}
	last := deck.Slides[len(deck.Slides)-1]
	if len(deck.Slides) >= 3 && last.Layout != LayoutClosing && last.Layout != LayoutTitle {
		report.Findings = append(report.Findings, Finding{
			Severity: "info", Code: "missing_closing", SlideIndex: len(deck.Slides) - 1, SlideID: last.ID,
			Message:    "Last slide is not a closing slide",
			Suggestion: "End with a closing layout for a clear call to action",
		})
	}
	if len(deck.Slides) >= 7 && !hasSectionDivider && len(deck.Settings.Sections) == 0 {
		report.Findings = append(report.Findings, Finding{
			Severity: "info", Code: "missing_sections", SlideIndex: -1,
			Message:    fmt.Sprintf("Deck has %d slides with no section dividers", len(deck.Slides)),
			Suggestion: "Add section slides to pace longer presentations",
		})
	}

	// Inconsistent margin check (variance > 32px across >= 3 slides).
	if len(leftMargins) >= 3 {
		minM, maxM := leftMargins[0], leftMargins[0]
		for _, m := range leftMargins[1:] {
			if m < minM {
				minM = m
			}
			if m > maxM {
				maxM = m
			}
		}
		if maxM-minM > 48 {
			report.Findings = append(report.Findings, Finding{
				Severity: "info", Code: "margin_inconsistent", SlideIndex: -1,
				Message:    fmt.Sprintf("Left margins vary by %.0fpx across slides (%.0fpx to %.0fpx)", maxM-minM, minM, maxM),
				Suggestion: "Align slide elements to a consistent grid margin",
			})
		}
	}

	// Compute score (100 - 12*errors - 4*warnings - 1*infos, clamped [0,100]).
	score := 100
	for _, f := range report.Findings {
		switch f.Severity {
		case "error":
			score -= 12
		case "warning":
			score -= 4
		case "info":
			score -= 1
		}
	}
	if score < 0 {
		score = 0
	}
	report.Score = score
	return report
}

func isVisualElementType(t string) bool {
	return t == ElementImage || t == ElementChart || t == ElementTable || t == ElementIcon || t == ElementShape
}

func checkSlide(deck *Deck, slide Slide, i int, w, h float64, theme Theme, rt ResolvedTheme, allowedColors map[string]bool, extraLayouts map[string]LayoutDef, findings *[]Finding) (bool, float64) {
	roles := resolveSlideVariantWith(*deck, slide, rt)
	bgHex := resolveSlideBackgroundHex(theme, roles, slide)
	var els []Element
	if len(slide.Slots) > 0 || isV2Archetype(slide.Layout, extraLayouts) {
		els = resolveLayoutWith(*deck, slide, extraLayouts, rt, roles)
	} else {
		els = deck.resolvedMaster(slide)
	}

	hasVisual := false
	if bg := slide.EffectiveBackground(); bg != nil && bg.Type == "image" && bg.Src != "" {
		hasVisual = true
	}

	typography := rt.Type
	var textBoxes []Element
	wordCount := 0
	bulletCount := 0
	var emphasisColors map[string]bool
	minX := math.MaxFloat64

	for _, el := range els {
		if isVisualElementType(el.Type) {
			hasVisual = true
		}
		if el.X >= 0 && el.X < minX && el.W < w*0.98 {
			minX = el.X
		}
		// Out of bounds check.
		if el.W > 0 && el.H > 0 {
			if el.X < -2 || el.Y < -2 || el.X+el.W > w+2 || el.Y+el.H > h+2 {
				*findings = append(*findings, Finding{
					Severity: "warning", Code: "out_of_bounds", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
					Message:    fmt.Sprintf("Element %q extends outside the %.0fx%.0f canvas", el.ID, w, h),
					Suggestion: "Keep element coordinates within slide bounds",
				})
			}
		}

		// Missing alt text on images.
		if el.Type == ElementImage && strings.TrimSpace(el.Src) != "" && strings.TrimSpace(el.Alt) == "" {
			*findings = append(*findings, Finding{
				Severity: "warning", Code: "missing_alt", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
				Message:    fmt.Sprintf("Image %q has no alt text", el.ID),
				Suggestion: "Add concise descriptive alt text for accessibility",
			})
		}

		if el.Type == ElementText && strings.TrimSpace(el.Text) != "" {
			textBoxes = append(textBoxes, el)
			// Placeholder text check.
			if placeholderRe.MatchString(el.Text) {
				*findings = append(*findings, Finding{
					Severity: "warning", Code: "placeholder_text", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
					Message:    fmt.Sprintf("Element %q contains leftover placeholder text", el.ID),
					Suggestion: "Replace placeholder copy with real content",
				})
			}

			fontSize := typography.Scale.Body
			bold := false
			fgHex := roles.OnSurface
			if el.Style != nil {
				if el.Style.FontSize > 0 {
					fontSize = el.Style.FontSize
				}
				bold = el.Style.Bold
				if el.Style.Color != "" {
					fgHex = ResolveColor(theme, roles, el.Style.Color, roles.OnSurface)
					if norm, ok := normalizeHex(el.Style.Color); ok && !allowedColors[norm] {
						*findings = append(*findings, Finding{
							Severity: "info", Code: "raw_hex_color", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
							Message:    fmt.Sprintf("Raw hex color %s is outside the theme palette", norm),
							Suggestion: "Use a semantic theme role or palette color",
						})
					}
					if fgHex != roles.OnSurface && fgHex != roles.Muted && fgHex != roles.Surface {
						if emphasisColors == nil {
							emphasisColors = map[string]bool{}
						}
						emphasisColors[fgHex] = true
					}
				}
			}

			// Minimum font size.
			if fontSize < 14 {
				*findings = append(*findings, Finding{
					Severity: "warning", Code: "font_too_small", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
					Message:    fmt.Sprintf("Font size %.0fpx in %q is below the 14px minimum", fontSize, el.ID),
					Suggestion: "Increase font size to at least 14px for legibility",
				})
			}

			// WCAG contrast check.
			effectiveBG := bgHex
			if el.Style != nil && el.Style.Fill != "" {
				effectiveBG = ResolveColor(theme, roles, el.Style.Fill, bgHex)
			}
			ratio := ContrastRatio(fgHex, effectiveBG)
			threshold := 4.5
			if fontSize >= 24 || (bold && fontSize >= 18.66) {
				threshold = 3.0
			}
			if ratio < threshold {
				*findings = append(*findings, Finding{
					Severity: "error", Code: "contrast_low", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
					Message:    fmt.Sprintf("Text contrast %.2f:1 in %q is below %.1f:1 (%s on %s)", ratio, el.ID, threshold, fgHex, effectiveBG),
					Suggestion: "Use a higher-contrast theme role or add a dark/light scrim",
				})
			}

			ps := Paragraphs(el.Text)
			for _, p := range ps {
				wordCount += countWords(p.Plain())
				if p.List != "" {
					bulletCount++
				}
			}
			for _, issue := range checkTextFit(el, ps, fontSize, bold, typography) {
				issue.SlideIndex, issue.SlideID, issue.ElementID = i, slide.ID, el.ID
				*findings = append(*findings, issue)
			}
		}
	}

	// Overlapping text boxes.
	for a := 0; a < len(textBoxes); a++ {
		for b := a + 1; b < len(textBoxes); b++ {
			if boxesOverlap(textBoxes[a], textBoxes[b]) {
				*findings = append(*findings, Finding{
					Severity: "warning", Code: "text_overlap", SlideIndex: i, SlideID: slide.ID, ElementID: textBoxes[b].ID,
					Message:    fmt.Sprintf("Text elements %q and %q overlap", textBoxes[a].ID, textBoxes[b].ID),
					Suggestion: "Adjust element positions or use a declarative layout",
				})
			}
		}
	}

	if wordCount > 80 {
		*findings = append(*findings, Finding{
			Severity: "warning", Code: "too_many_words", SlideIndex: i, SlideID: slide.ID,
			Message:    fmt.Sprintf("Slide %d has %d words (recommended <= 80)", i+1, wordCount),
			Suggestion: "Trim prose or split into two slides",
		})
	}
	if bulletCount > 6 {
		*findings = append(*findings, Finding{
			Severity: "warning", Code: "too_many_bullets", SlideIndex: i, SlideID: slide.ID,
			Message:    fmt.Sprintf("Slide %d has %d bullet items (recommended <= 6)", i+1, bulletCount),
			Suggestion: "Group points into cards or split the slide",
		})
	}
	if len(emphasisColors) > 1 {
		*findings = append(*findings, Finding{
			Severity: "warning", Code: "multiple_emphasis", SlideIndex: i, SlideID: slide.ID,
			Message:    fmt.Sprintf("Slide %d uses %d emphasis colors (recommended <= 1)", i+1, len(emphasisColors)),
			Suggestion: "Stick to one accent/emphasis color per slide",
		})
	}
	return hasVisual, minX
}

func slideHasVisual(deck *Deck, slide Slide, extraLayouts map[string]LayoutDef) bool {
	if bg := slide.EffectiveBackground(); bg != nil && bg.Type == "image" && bg.Src != "" {
		return true
	}
	if len(slide.Slots) == 0 && !isV2Archetype(slide.Layout, extraLayouts) {
		for _, el := range slide.Elements {
			if isVisualElementType(el.Type) {
				return true
			}
		}
		for _, el := range deck.Settings.Masters[slide.Layout].Elements {
			if el.Placeholder == "" && isVisualElementType(el.Type) {
				return true
			}
		}
		return false
	}
	for _, el := range slide.Elements {
		if el.Pinned && isVisualElementType(el.Type) {
			return true
		}
	}
	def, ok := lookupLayout(slide.Layout, extraLayouts)
	if !ok {
		for _, el := range slide.Elements {
			if isVisualElementType(el.Type) {
				return true
			}
		}
		return false
	}
	emitted := false
	for _, reg := range def.Regions {
		val := slide.Slots[reg.Slot]
		switch reg.Role {
		case "image":
			if def.ID != LayoutCover {
				return true
			}
			if src, _ := extractImageSlot(val); src != "" {
				return true
			}
		case "cards":
			if len(toAnySlice(val)) > 0 {
				return true
			}
		case "timeline":
			if len(toAnySlice(val)) > 0 {
				return true
			}
		case "chart":
			if extractChartSlot(val) != nil {
				return true
			}
		case "table":
			if len(extractTableSlot(val)) > 0 {
				return true
			}
		default:
			if extractTextSlot(val) != "" {
				emitted = true
			}
		}
	}
	if def.ID == LayoutAgenda && !emitted && (slide.Slots["sections"] != nil || len(deck.Settings.Sections) > 0) {
		emitted = true
	}
	if len(slide.Slots) == 0 && !emitted {
		for _, el := range slide.Elements {
			if isVisualElementType(el.Type) {
				return true
			}
		}
	}
	return false
}

// SummarizeSlideDesign returns a short design summary for one slide (used by MCP write results).
func SummarizeSlideDesign(deck Deck, slideIndex int, extraLayouts map[string]LayoutDef) DesignSummary {
	if slideIndex < 0 {
		rep := CheckDeck(deck, extraLayouts)
		summary := DesignSummary{
			SlideIndex:            slideIndex,
			Warnings:              []Finding{},
			LongestSameLayoutRun:  rep.Metrics.LongestSameLayoutRun,
			SlidesSinceLastVisual: rep.Metrics.SlidesSinceLastVisual,
		}
		for _, f := range rep.Findings {
			if f.SlideIndex == slideIndex {
				summary.Warnings = append(summary.Warnings, f)
			}
		}
		return summary
	}
	deck.Normalize()
	if extraLayouts == nil {
		extraLayouts = deck.Settings.Layouts
	}
	summary := DesignSummary{
		SlideIndex: slideIndex,
		Warnings:   []Finding{},
	}
	if len(deck.Slides) == 0 {
		return summary
	}
	if slideIndex < len(deck.Slides) {
		summary.SlideID = deck.Slides[slideIndex].ID
	}

	w, h := Dimensions(deck.Settings.Size)
	theme := deck.Settings.Theme
	rt := ResolveTheme(theme)
	var allowedColors map[string]bool
	if slideIndex < len(deck.Slides) {
		allowedColors = themeAllowedColorsWith(theme, rt)
	}

	curLayoutRun, longestLayoutRun := 0, 0
	prevLayout := ""
	slidesSinceVisual := 0
	for i, slide := range deck.Slides {
		if slide.Layout == prevLayout {
			curLayoutRun++
		} else {
			curLayoutRun = 1
			prevLayout = slide.Layout
		}
		if curLayoutRun > longestLayoutRun {
			longestLayoutRun = curLayoutRun
		}
		var hasVisual bool
		if i == slideIndex {
			hasVisual, _ = checkSlide(&deck, slide, i, w, h, theme, rt, allowedColors, extraLayouts, &summary.Warnings)
		} else {
			hasVisual = slideHasVisual(&deck, slide, extraLayouts)
		}
		if hasVisual {
			slidesSinceVisual = 0
		} else {
			slidesSinceVisual++
		}
	}
	if slideIndex == 0 {
		firstLayout := deck.Slides[0].Layout
		if firstLayout != LayoutCover && firstLayout != LayoutTitle {
			summary.Warnings = append(summary.Warnings, Finding{
				Severity: "info", Code: "missing_cover", SlideIndex: 0, SlideID: deck.Slides[0].ID,
				Message:    "First slide is not a cover or title slide",
				Suggestion: "Start the deck with a cover layout",
			})
		}
	}
	if len(deck.Slides) >= 3 && slideIndex == len(deck.Slides)-1 {
		last := deck.Slides[slideIndex]
		if last.Layout != LayoutClosing && last.Layout != LayoutTitle {
			summary.Warnings = append(summary.Warnings, Finding{
				Severity: "info", Code: "missing_closing", SlideIndex: slideIndex, SlideID: last.ID,
				Message:    "Last slide is not a closing slide",
				Suggestion: "End with a closing layout for a clear call to action",
			})
		}
	}
	summary.LongestSameLayoutRun = longestLayoutRun
	summary.SlidesSinceLastVisual = slidesSinceVisual
	return summary
}

func resolveSlideBackgroundHex(t Theme, roles ResolvedRoles, slide Slide) string {
	bg := slide.EffectiveBackground()
	if bg == nil {
		return roles.Surface
	}
	switch bg.Type {
	case "", "solid":
		return ResolveColor(t, roles, bg.Color, roles.Surface)
	case "gradient":
		if len(bg.Stops) > 0 {
			return ResolveColor(t, roles, bg.Stops[0], roles.Surface)
		}
		return roles.Surface
	case "image":
		base := roles.Surface
		if bg.Scrim != nil && bg.Scrim.Opacity > 0 {
			scrimHex := ResolveColor(t, roles, bg.Scrim.Color, "#000000")
			return blendHex(base, scrimHex, bg.Scrim.Opacity)
		}
		return base
	default:
		return roles.Surface
	}
}

func themeAllowedColors(t Theme) map[string]bool {
	return themeAllowedColorsWith(t, ResolveTheme(t))
}

func themeAllowedColorsWith(t Theme, rt ResolvedTheme) map[string]bool {
	allowed := map[string]bool{}
	add := func(c string) {
		if n, ok := normalizeHex(c); ok {
			allowed[n] = true
		}
	}
	add(t.Background)
	add(t.Text)
	add(t.Accent)
	add(t.Accent2)
	for _, c := range t.Colors {
		add(c)
	}
	for _, v := range rt.Variants {
		add(v.Surface)
		add(v.OnSurface)
		add(v.SurfaceAlt)
		add(v.Primary)
		add(v.Secondary)
		add(v.Emphasis)
		add(v.Muted)
		for _, ch := range v.Chart {
			add(ch)
		}
	}
	return allowed
}

func boxesOverlap(a, b Element) bool {
	if a.W <= 0 || a.H <= 0 || b.W <= 0 || b.H <= 0 {
		return false
	}
	// Require at least 4px overlap to ignore hairline touching borders.
	return a.X < b.X+b.W-4 && a.X+a.W > b.X+4 && a.Y < b.Y+b.H-4 && a.Y+a.H > b.Y+4
}
