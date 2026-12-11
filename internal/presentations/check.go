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
	allowedColors := themeAllowedColors(theme)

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
		roles := ResolveSlideVariant(deck, slide)
		bgHex := resolveSlideBackgroundHex(theme, roles, slide)
		els := ResolveLayout(deck, slide, extraLayouts)
		if len(slide.Slots) == 0 && !isV2Archetype(slide.Layout, extraLayouts) {
			els = deck.Resolved(slide)
		}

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

		hasVisual := false
		if bg := slide.EffectiveBackground(); bg != nil && bg.Type == "image" && bg.Src != "" {
			hasVisual = true
		}

		var textBoxes []Element
		wordCount := 0
		bulletCount := 0
		emphasisColors := map[string]bool{}
		minX := math.MaxFloat64

		for _, el := range els {
			if el.Type == ElementImage || el.Type == ElementChart || el.Type == ElementTable || el.Type == ElementIcon || el.Type == ElementShape {
				hasVisual = true
			}
			if el.X >= 0 && el.X < minX && el.W < w*0.98 {
				minX = el.X
			}
			// Out of bounds check.
			if el.W > 0 && el.H > 0 {
				if el.X < -2 || el.Y < -2 || el.X+el.W > w+2 || el.Y+el.H > h+2 {
					report.Findings = append(report.Findings, Finding{
						Severity: "warning", Code: "out_of_bounds", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
						Message:    fmt.Sprintf("Element %q extends outside the %.0fx%.0f canvas", el.ID, w, h),
						Suggestion: "Keep element coordinates within slide bounds",
					})
				}
			}

			// Missing alt text on images.
			if el.Type == ElementImage && strings.TrimSpace(el.Src) != "" && strings.TrimSpace(el.Alt) == "" {
				report.Findings = append(report.Findings, Finding{
					Severity: "warning", Code: "missing_alt", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
					Message:    fmt.Sprintf("Image %q has no alt text", el.ID),
					Suggestion: "Add concise descriptive alt text for accessibility",
				})
			}

			if el.Type == ElementText && strings.TrimSpace(el.Text) != "" {
				textBoxes = append(textBoxes, el)
				// Placeholder text check.
				if placeholderRe.MatchString(el.Text) {
					report.Findings = append(report.Findings, Finding{
						Severity: "warning", Code: "placeholder_text", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
						Message:    fmt.Sprintf("Element %q contains leftover placeholder text", el.ID),
						Suggestion: "Replace placeholder copy with real content",
					})
				}

				fontSize := 22.0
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
							report.Findings = append(report.Findings, Finding{
								Severity: "info", Code: "raw_hex_color", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
								Message:    fmt.Sprintf("Raw hex color %s is outside the theme palette", norm),
								Suggestion: "Use a semantic theme role or palette color",
							})
						}
						if fgHex != roles.OnSurface && fgHex != roles.Muted && fgHex != roles.Surface {
							emphasisColors[fgHex] = true
						}
					}
				}

				// Minimum font size.
				if fontSize < 14 {
					report.Findings = append(report.Findings, Finding{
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
					report.Findings = append(report.Findings, Finding{
						Severity: "error", Code: "contrast_low", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
						Message:    fmt.Sprintf("Text contrast %.2f:1 in %q is below %.1f:1 (%s on %s)", ratio, el.ID, threshold, fgHex, effectiveBG),
						Suggestion: "Use a higher-contrast theme role or add a dark/light scrim",
					})
				}

				// Word & bullet density + estimated overflow.
				ps := Paragraphs(el.Text)
				estHeight := 0.0
				for _, p := range ps {
					plain := p.Plain()
					wordCount += len(strings.Fields(plain))
					if p.List == "bullet" || p.List == "number" {
						bulletCount++
					}
					charFactor := 0.56
					lineH := 1.35
					if HasThaana(plain) {
						charFactor = 0.68
						lineH = 1.65
					}
					charsPerLine := math.Max(1, math.Floor(el.W/(fontSize*charFactor)))
					linesNeeded := math.Max(1, math.Ceil(float64(len([]rune(plain)))/charsPerLine))
					estHeight += linesNeeded * fontSize * lineH
				}
				if el.H > 0 && estHeight > el.H*1.18 {
					report.Findings = append(report.Findings, Finding{
						Severity: "warning", Code: "text_overflow", SlideIndex: i, SlideID: slide.ID, ElementID: el.ID,
						Message:    fmt.Sprintf("Estimated text height (%.0fpx) exceeds box %q height (%.0fpx)", estHeight, el.ID, el.H),
						Suggestion: "Shorten copy, split across slides, or enlarge the text box",
					})
				}
			}
		}

		// Overlapping text boxes.
		for a := 0; a < len(textBoxes); a++ {
			for b := a + 1; b < len(textBoxes); b++ {
				if boxesOverlap(textBoxes[a], textBoxes[b]) {
					report.Findings = append(report.Findings, Finding{
						Severity: "warning", Code: "text_overlap", SlideIndex: i, SlideID: slide.ID, ElementID: textBoxes[b].ID,
						Message:    fmt.Sprintf("Text elements %q and %q overlap", textBoxes[a].ID, textBoxes[b].ID),
						Suggestion: "Adjust element positions or use a declarative layout",
					})
				}
			}
		}

		if wordCount > 80 {
			report.Findings = append(report.Findings, Finding{
				Severity: "warning", Code: "too_many_words", SlideIndex: i, SlideID: slide.ID,
				Message:    fmt.Sprintf("Slide %d has %d words (recommended <= 80)", i+1, wordCount),
				Suggestion: "Trim prose or split into two slides",
			})
		}
		if bulletCount > 6 {
			report.Findings = append(report.Findings, Finding{
				Severity: "warning", Code: "too_many_bullets", SlideIndex: i, SlideID: slide.ID,
				Message:    fmt.Sprintf("Slide %d has %d bullet items (recommended <= 6)", i+1, bulletCount),
				Suggestion: "Group points into cards or split the slide",
			})
		}
		if len(emphasisColors) > 1 {
			report.Findings = append(report.Findings, Finding{
				Severity: "warning", Code: "multiple_emphasis", SlideIndex: i, SlideID: slide.ID,
				Message:    fmt.Sprintf("Slide %d uses %d emphasis colors (recommended <= 1)", i+1, len(emphasisColors)),
				Suggestion: "Stick to one accent/emphasis color per slide",
			})
		}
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

// SummarizeSlideDesign returns a short design summary for one slide (used by MCP write results).
func SummarizeSlideDesign(deck Deck, slideIndex int, extraLayouts map[string]LayoutDef) DesignSummary {
	rep := CheckDeck(deck, extraLayouts)
	summary := DesignSummary{
		SlideIndex:            slideIndex,
		Warnings:              []Finding{},
		LongestSameLayoutRun:  rep.Metrics.LongestSameLayoutRun,
		SlidesSinceLastVisual: rep.Metrics.SlidesSinceLastVisual,
	}
	if slideIndex >= 0 && slideIndex < len(deck.Slides) {
		summary.SlideID = deck.Slides[slideIndex].ID
	}
	for _, f := range rep.Findings {
		if f.SlideIndex == slideIndex {
			summary.Warnings = append(summary.Warnings, f)
		}
	}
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
	rt := ResolveTheme(t)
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
