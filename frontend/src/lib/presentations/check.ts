// Deterministic model-only design checker.
// Mirrors internal/presentations/check.go 1-to-1.
import {
  blendHex, contrastRatio, dimensions, effectiveBackground, hasThaana, normalize,
  normalizeHex, paragraphPlain, paragraphs, resolveColor, resolved, resolveSlideVariant,
  resolveTheme, type Deck, type LayoutDef, type ResolvedElement, type ResolvedRoles,
  type Slide, type Theme,
} from './deck'
import { isV2Archetype, resolveLayout } from './layout'

export interface Finding {
  severity: 'error' | 'warning' | 'info'
  code: string
  slideIndex: number
  slideId?: string
  elementId?: string
  message: string
  suggestion?: string
}

export interface CheckMetrics {
  distinctLayouts: number
  longestSameLayoutRun: number
  mostUsedLayoutShare: number
  titleBulletsShare: number
  longestNoVisualRun: number
  slidesSinceLastVisual: number
}

export interface CheckReport {
  score: number
  slideCount: number
  metrics: CheckMetrics
  findings: Finding[]
}

export interface DesignSummary {
  slideIndex: number
  slideId: string
  warnings: Finding[]
  longestSameLayoutRun: number
  slidesSinceLastVisual: number
}

const PLACEHOLDER_RE = /(lorem\s+ipsum|\btbd\b|click\s+to\s+edit|\[insert\b[^\]]*\])/i

/** Runs all deterministic model-only design checks on a deck. */
export function checkDeck(inputDeck: Deck, extraLayouts?: Record<string, LayoutDef>): CheckReport {
  const deck: Deck = JSON.parse(JSON.stringify(inputDeck))
  normalize(deck)
  const layouts = extraLayouts ?? deck.settings.layouts
  const [w, h] = dimensions(deck.settings.size)
  const theme = deck.settings.theme
  const allowedColors = themeAllowedColors(theme)

  const report: CheckReport = {
    score: 100,
    slideCount: deck.slides.length,
    metrics: {
      distinctLayouts: 0,
      longestSameLayoutRun: 0,
      mostUsedLayoutShare: 0,
      titleBulletsShare: 0,
      longestNoVisualRun: 0,
      slidesSinceLastVisual: 0,
    },
    findings: [],
  }
  if (!deck.slides.length) return report

  const layoutCounts = new Map<string, number>()
  let curLayoutRun = 0
  let longestLayoutRun = 0
  let prevLayout = ''
  let titleBulletsCount = 0
  let curNoVisualRun = 0
  let longestNoVisualRun = 0
  let slidesSinceVisual = 0
  let hasSectionDivider = false
  const leftMargins: number[] = []

  deck.slides.forEach((slide, i) => {
    const roles = resolveSlideVariant(deck, slide)
    const bgHex = resolveSlideBackgroundHex(theme, roles, slide)
    const hasSlots = !!(slide.slots && Object.keys(slide.slots).length)
    const els = (hasSlots || isV2Archetype(slide.layout, layouts))
      ? resolveLayout(deck, slide, layouts)
      : resolved(deck, slide)

    layoutCounts.set(slide.layout, (layoutCounts.get(slide.layout) ?? 0) + 1)
    if (slide.layout === prevLayout) curLayoutRun++
    else {
      curLayoutRun = 1
      prevLayout = slide.layout
    }
    if (curLayoutRun > longestLayoutRun) longestLayoutRun = curLayoutRun
    if (slide.layout === 'title-content') titleBulletsCount++
    if (slide.layout === 'section') hasSectionDivider = true

    const bg = effectiveBackground(slide.background)
    let hasVisual = !!(bg && bg.type === 'image' && bg.src)

    const textBoxes: ResolvedElement[] = []
    let wordCount = 0
    let bulletCount = 0
    const emphasisColors = new Set<string>()
    let minX = Number.MAX_VALUE

    for (const el of els) {
      if (el.type === 'image' || el.type === 'chart' || el.type === 'table' || el.type === 'icon' || el.type === 'shape') {
        hasVisual = true
      }
      if (el.x >= 0 && el.x < minX && el.w < w * 0.98) minX = el.x

      if (el.w > 0 && el.h > 0) {
        if (el.x < -2 || el.y < -2 || el.x + el.w > w + 2 || el.y + el.h > h + 2) {
          report.findings.push({
            severity: 'warning', code: 'out_of_bounds', slideIndex: i, slideId: slide.id, elementId: el.id,
            message: `Element "${el.id}" extends outside the ${Math.round(w)}x${Math.round(h)} canvas`,
            suggestion: 'Keep element coordinates within slide bounds',
          })
        }
      }

      if (el.type === 'image' && (el.src ?? '').trim() !== '' && (el.alt ?? '').trim() === '') {
        report.findings.push({
          severity: 'warning', code: 'missing_alt', slideIndex: i, slideId: slide.id, elementId: el.id,
          message: `Image "${el.id}" has no alt text`,
          suggestion: 'Add concise descriptive alt text for accessibility',
        })
      }

      if (el.type === 'text' && (el.text ?? '').trim() !== '') {
        textBoxes.push(el)
        if (PLACEHOLDER_RE.test(el.text!)) {
          report.findings.push({
            severity: 'warning', code: 'placeholder_text', slideIndex: i, slideId: slide.id, elementId: el.id,
            message: `Element "${el.id}" contains leftover placeholder text`,
            suggestion: 'Replace placeholder copy with real content',
          })
        }

        let fontSize = 22
        let bold = false
        let fgHex = roles.onSurface
        if (el.style) {
          if (el.style.fontSize && el.style.fontSize > 0) fontSize = el.style.fontSize
          bold = !!el.style.bold
          if (el.style.color) {
            fgHex = resolveColor(theme, roles, el.style.color, roles.onSurface)
            const norm = normalizeHex(el.style.color)
            if (norm && !allowedColors.has(norm)) {
              report.findings.push({
                severity: 'info', code: 'raw_hex_color', slideIndex: i, slideId: slide.id, elementId: el.id,
                message: `Raw hex color ${norm} is outside the theme palette`,
                suggestion: 'Use a semantic theme role or palette color',
              })
            }
            if (fgHex !== roles.onSurface && fgHex !== roles.muted && fgHex !== roles.surface) {
              emphasisColors.add(fgHex)
            }
          }
        }

        if (fontSize < 14) {
          report.findings.push({
            severity: 'warning', code: 'font_too_small', slideIndex: i, slideId: slide.id, elementId: el.id,
            message: `Font size ${Math.round(fontSize)}px in "${el.id}" is below the 14px minimum`,
            suggestion: 'Increase font size to at least 14px for legibility',
          })
        }

        let effectiveBG = bgHex
        if (el.style?.fill) {
          effectiveBG = resolveColor(theme, roles, el.style.fill, bgHex)
        }
        const ratio = contrastRatio(fgHex, effectiveBG)
        const threshold = (fontSize >= 24 || (bold && fontSize >= 18.66)) ? 3.0 : 4.5
        if (ratio < threshold) {
          report.findings.push({
            severity: 'error', code: 'contrast_low', slideIndex: i, slideId: slide.id, elementId: el.id,
            message: `Text contrast ${ratio.toFixed(2)}:1 in "${el.id}" is below ${threshold.toFixed(1)}:1 (${fgHex} on ${effectiveBG})`,
            suggestion: 'Use a higher-contrast theme role or add a dark/light scrim',
          })
        }

        const ps = paragraphs(el.text!)
        let estHeight = 0
        for (const p of ps) {
          const plain = paragraphPlain(p)
          wordCount += plain.trim() ? plain.trim().split(/\s+/).length : 0
          if (p.list === 'bullet' || p.list === 'number') bulletCount++
          const thaana = hasThaana(plain)
          const charFactor = thaana ? 0.68 : 0.56
          const lineH = thaana ? 1.65 : 1.35
          const charsPerLine = Math.max(1, Math.floor(el.w / (fontSize * charFactor)))
          const linesNeeded = Math.max(1, Math.ceil(Array.from(plain).length / charsPerLine))
          estHeight += linesNeeded * fontSize * lineH
        }
        if (el.h > 0 && estHeight > el.h * 1.18) {
          report.findings.push({
            severity: 'warning', code: 'text_overflow', slideIndex: i, slideId: slide.id, elementId: el.id,
            message: `Estimated text height (${Math.round(estHeight)}px) exceeds box "${el.id}" height (${Math.round(el.h)}px)`,
            suggestion: 'Shorten copy, split across slides, or enlarge the text box',
          })
        }
      }
    }

    for (let a = 0; a < textBoxes.length; a++) {
      for (let b = a + 1; b < textBoxes.length; b++) {
        if (boxesOverlap(textBoxes[a], textBoxes[b])) {
          report.findings.push({
            severity: 'warning', code: 'text_overlap', slideIndex: i, slideId: slide.id, elementId: textBoxes[b].id,
            message: `Text elements "${textBoxes[a].id}" and "${textBoxes[b].id}" overlap`,
            suggestion: 'Adjust element positions or use a declarative layout',
          })
        }
      }
    }

    if (wordCount > 80) {
      report.findings.push({
        severity: 'warning', code: 'too_many_words', slideIndex: i, slideId: slide.id,
        message: `Slide ${i + 1} has ${wordCount} words (recommended <= 80)`,
        suggestion: 'Trim prose or split into two slides',
      })
    }
    if (bulletCount > 6) {
      report.findings.push({
        severity: 'warning', code: 'too_many_bullets', slideIndex: i, slideId: slide.id,
        message: `Slide ${i + 1} has ${bulletCount} bullet items (recommended <= 6)`,
        suggestion: 'Group points into cards or split the slide',
      })
    }
    if (emphasisColors.size > 1) {
      report.findings.push({
        severity: 'warning', code: 'multiple_emphasis', slideIndex: i, slideId: slide.id,
        message: `Slide ${i + 1} uses ${emphasisColors.size} emphasis colors (recommended <= 1)`,
        suggestion: 'Stick to one accent/emphasis color per slide',
      })
    }
    if (minX < Number.MAX_VALUE && minX > 0) leftMargins.push(minX)

    if (hasVisual) {
      curNoVisualRun = 0
      slidesSinceVisual = 0
    } else {
      curNoVisualRun++
      slidesSinceVisual++
      if (curNoVisualRun > longestNoVisualRun) longestNoVisualRun = curNoVisualRun
    }
  })

  let mostUsed = 0
  for (const c of layoutCounts.values()) if (c > mostUsed) mostUsed = c
  const n = deck.slides.length
  report.metrics = {
    distinctLayouts: layoutCounts.size,
    longestSameLayoutRun: longestLayoutRun,
    mostUsedLayoutShare: Math.round((mostUsed / n) * 1000) / 1000,
    titleBulletsShare: Math.round((titleBulletsCount / n) * 1000) / 1000,
    longestNoVisualRun,
    slidesSinceLastVisual: slidesSinceVisual,
  }

  if (longestLayoutRun >= 3 || (n >= 4 && report.metrics.mostUsedLayoutShare > 0.5)) {
    report.findings.push({
      severity: 'warning', code: 'layout_repetition', slideIndex: -1,
      message: `Layout repetition detected (longest run ${longestLayoutRun}, top share ${Math.round(report.metrics.mostUsedLayoutShare * 100)}%)`,
      suggestion: 'Vary slide archetypes (stat, cards, image-end, quote, timeline)',
    })
  }
  if (longestNoVisualRun >= 3) {
    report.findings.push({
      severity: 'warning', code: 'no_visual_run', slideIndex: -1,
      message: `${longestNoVisualRun} consecutive slides have no visual elements`,
      suggestion: 'Break up text-heavy runs with an image, chart, table, or icon cards',
    })
  }

  const firstLayout = deck.slides[0].layout
  if (firstLayout !== 'cover' && firstLayout !== 'title') {
    report.findings.push({
      severity: 'info', code: 'missing_cover', slideIndex: 0, slideId: deck.slides[0].id,
      message: 'First slide is not a cover or title slide',
      suggestion: 'Start the deck with a cover layout',
    })
  }
  const last = deck.slides[n - 1]
  if (n >= 3 && last.layout !== 'closing' && last.layout !== 'title') {
    report.findings.push({
      severity: 'info', code: 'missing_closing', slideIndex: n - 1, slideId: last.id,
      message: 'Last slide is not a closing slide',
      suggestion: 'End with a closing layout for a clear call to action',
    })
  }
  if (n >= 7 && !hasSectionDivider && !(deck.settings.sections?.length)) {
    report.findings.push({
      severity: 'info', code: 'missing_sections', slideIndex: -1,
      message: `Deck has ${n} slides with no section dividers`,
      suggestion: 'Add section slides to pace longer presentations',
    })
  }

  if (leftMargins.length >= 3) {
    const minM = Math.min(...leftMargins)
    const maxM = Math.max(...leftMargins)
    if (maxM - minM > 48) {
      report.findings.push({
        severity: 'info', code: 'margin_inconsistent', slideIndex: -1,
        message: `Left margins vary by ${Math.round(maxM - minM)}px across slides (${Math.round(minM)}px to ${Math.round(maxM)}px)`,
        suggestion: 'Align slide elements to a consistent grid margin',
      })
    }
  }

  let score = 100
  for (const f of report.findings) {
    if (f.severity === 'error') score -= 12
    else if (f.severity === 'warning') score -= 4
    else if (f.severity === 'info') score -= 1
  }
  report.score = Math.max(0, score)
  return report
}

/** Returns a short design summary for one slide. */
export function summarizeSlideDesign(deck: Deck, slideIndex: number, extraLayouts?: Record<string, LayoutDef>): DesignSummary {
  const rep = checkDeck(deck, extraLayouts)
  return {
    slideIndex,
    slideId: deck.slides[slideIndex]?.id ?? '',
    warnings: rep.findings.filter(f => f.slideIndex === slideIndex),
    longestSameLayoutRun: rep.metrics.longestSameLayoutRun,
    slidesSinceLastVisual: rep.metrics.slidesSinceLastVisual,
  }
}

function resolveSlideBackgroundHex(t: Theme, roles: ResolvedRoles, slide: Slide): string {
  const bg = effectiveBackground(slide.background)
  if (!bg) return roles.surface
  switch (bg.type) {
    case '':
    case 'solid':
      return resolveColor(t, roles, bg.color, roles.surface)
    case 'gradient':
      return bg.stops?.length ? resolveColor(t, roles, bg.stops[0], roles.surface) : roles.surface
    case 'image': {
      const base = roles.surface
      if (bg.scrim && bg.scrim.opacity > 0) {
        const scrimHex = resolveColor(t, roles, bg.scrim.color, '#000000')
        return blendHex(base, scrimHex, bg.scrim.opacity)
      }
      return base
    }
    default:
      return roles.surface
  }
}

function themeAllowedColors(t: Theme): Set<string> {
  const rt = resolveTheme(t)
  const allowed = new Set<string>()
  const add = (c?: string) => {
    const n = normalizeHex(c)
    if (n) allowed.add(n)
  }
  add(t.background)
  add(t.text)
  add(t.accent)
  add(t.accent2)
  if (t.colors) for (const c of Object.values(t.colors)) add(c)
  for (const v of Object.values(rt.variants)) {
    add(v.surface)
    add(v.onSurface)
    add(v.surfaceAlt)
    add(v.primary)
    add(v.secondary)
    add(v.emphasis)
    add(v.muted)
    for (const ch of v.chart) add(ch)
  }
  return allowed
}

function boxesOverlap(a: ResolvedElement, b: ResolvedElement): boolean {
  if (a.w <= 0 || a.h <= 0 || b.w <= 0 || b.h <= 0) return false
  return a.x < b.x + b.w - 4 && a.x + a.w > b.x + 4 && a.y < b.y + b.h - 4 && a.y + a.h > b.y + 4
}
