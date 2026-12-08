// One HTML renderer for slides, used by the canvas, thumbnails, the slide
// show, the audience window and print/PDF. Every value from the deck is
// escaped or validated here, so callers can insert the result with {@html}.
import { dimensions, paragraphs, resolved, type Chart, type Deck, type ResolvedElement, type Slide, type Theme } from './deck'
import { localMarkdownMedia } from '../media'

export type MediaMode = 'live' | 'static'

export interface RenderOptions {
  /** live renders audio and video with controls; static shows a labelled placeholder. */
  media?: MediaMode
  /** Maps a vault media path to a URL. Defaults to the desktop media route. */
  mediaURL?: (src: string) => string | undefined
  /** Adds data-element ids so the editor can find drawn elements. */
  ids?: boolean
  /** Busts cached loads of vault media after the vault's media changes. Ignored with a custom mediaURL. */
  mediaVersion?: number
}

const html = (value: unknown) => String(value ?? '').replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`)

/** Accepts #rgb, #rrggbb and #rrggbbaa colours only. */
export function safeColor(value: string | undefined, fallback = '') {
  return value && /^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(value.trim()) ? value.trim() : fallback
}

/** A font family list without characters that could leave the CSS value. */
export function safeFont(value: string | undefined) {
  return (value ?? '').replace(/[^\p{L}\p{N} ,'\-_.]/gu, '').trim()
}

const num = (value: unknown, fallback = 0) => Number.isFinite(Number(value)) ? Number(value) : fallback

export function defaultMediaURL(src: string) {
  return localMarkdownMedia(src)?.url
}

function fontStack(family: string | undefined) {
  const font = safeFont(family)
  return font ? `${font}, var(--ez-font)` : 'var(--ez-font)'
}

function runsHTML(text: string) {
  return paragraphs(text).map(p => {
    const content = p.runs.map(run => {
      let out = html(run.text)
      if (run.italic) out = `<em>${out}</em>`
      if (run.bold) out = `<strong>${out}</strong>`
      return out
    }).join('') || '<br>'
    const marker = p.list === 'bullet' ? '<span class="ez-marker" aria-hidden="true">•</span>'
      : p.list === 'number' ? `<span class="ez-marker" aria-hidden="true">${p.number}.</span>` : ''
    const cls = ['ez-p', p.list && 'ez-li', p.heading && `ez-h${p.heading}`].filter(Boolean).join(' ')
    return `<p class="${cls}" dir="auto" style="--ez-level:${p.level}">${marker}${content}</p>`
  }).join('')
}

function boxStyle(el: ResolvedElement, theme: Theme, heading: boolean) {
  const style = el.style ?? {}
  const align = style.align === 'center' ? 'center' : style.align === 'end' ? 'end' : style.align === 'justify' ? 'justify' : 'start'
  const parts = [
    `left:${num(el.x)}px`, `top:${num(el.y)}px`, `width:${Math.max(1, num(el.w))}px`, `height:${Math.max(1, num(el.h))}px`,
    `font-size:${num(style.fontSize, 24)}px`, `text-align:${align}`,
    `font-family:${fontStack(style.fontFamily || (heading ? theme.headingFont : theme.bodyFont))}`,
  ]
  if (style.bold) parts.push('font-weight:700')
  if (style.italic) parts.push('font-style:italic')
  const color = safeColor(style.color)
  if (color) parts.push(`color:${color}`)
  return parts
}

function elementHTML(deck: Deck, el: ResolvedElement, options: RenderOptions) {
  const theme = deck.settings.theme
  const heading = el.placeholder === 'title'
  const style = boxStyle(el, theme, heading)
  const id = options.ids ? ` data-element="${html(el.id)}"${el.master ? ' data-master="1"' : ''}` : ''
  const fill = safeColor(el.style?.fill)
  const stroke = safeColor(el.style?.stroke)
  const strokeWidth = Math.max(0, num(el.style?.strokeWidth, 0))
  const version = options.mediaVersion ?? 0
  const mediaURL = options.mediaURL ?? (version > 0
    ? (src: string) => { const url = defaultMediaURL(src); return url ? `${url}${url.includes('?') ? '&' : '?'}v=${version}` : url }
    : defaultMediaURL)
  switch (el.type) {
    case 'image': {
      const url = el.src ? mediaURL(el.src) : undefined
      const body = url ? `<img src="${html(url)}" alt="${html(el.alt ?? '')}" draggable="false">`
        : `<span class="ez-missing" dir="auto">${html(el.alt || el.src || 'Image')}</span>`
      return `<div class="ez-el ez-image"${id} style="${style.join(';')}">${body}</div>`
    }
    case 'audio': case 'video': {
      const url = el.src ? mediaURL(el.src) : undefined
      const label = el.alt || (el.src ?? '').split('/').pop() || el.type
      let body = `<span class="ez-missing" dir="auto">${el.type === 'audio' ? 'Audio' : 'Video'}: ${html(decodeName(label))}</span>`
      if (url && options.media === 'live') {
        body = el.type === 'audio' ? `<audio src="${html(url)}" controls preload="metadata"></audio>`
          : `<video src="${html(url)}" controls preload="metadata" playsinline></video>`
      }
      return `<div class="ez-el ez-media"${id} style="${style.join(';')}">${body}</div>`
    }
    case 'shape': {
      const shape = el.shape === 'ellipse' ? 'ez-ellipse' : el.shape === 'roundRect' ? 'ez-round' : 'ez-rect'
      style.push(`background:${fill || 'var(--ez-accent)'}`, `color:${safeColor(el.style?.color) || '#ffffff'}`)
      if (stroke) style.push(`border:${Math.max(1, strokeWidth)}px solid ${stroke}`)
      return `<div class="ez-el ez-shape ${shape}"${id} style="${style.join(';')}"><div class="ez-text">${runsHTML(el.text ?? '')}</div></div>`
    }
    case 'line': {
      const w = Math.max(1, num(el.w)), h = Math.max(1, num(el.h))
      const width = Math.max(1, strokeWidth || 2)
      return `<div class="ez-el ez-line"${id} style="${style.slice(0, 4).join(';')}"><svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" preserveAspectRatio="none" aria-hidden="true"><line x1="0" y1="${num(el.h) ? 0 : h / 2}" x2="${w}" y2="${num(el.h) ? h : h / 2}" stroke="${stroke || 'var(--ez-text)'}" stroke-width="${width}" stroke-linecap="round"/></svg></div>`
    }
    case 'table': {
      const rows = el.table ?? []
      const columns = Math.max(1, ...rows.map(row => row.length))
      const body = rows.map((row, r) => `<tr>${Array.from({ length: columns }, (_, c) => {
        const tag = r === 0 ? 'th' : 'td'
        return `<${tag} dir="auto">${runsHTML(row[c] ?? '')}</${tag}>`
      }).join('')}</tr>`).join('')
      if (stroke) style.push(`--ez-table-line:${stroke}`)
      return `<div class="ez-el ez-table"${id} style="${style.join(';')}"><table>${body}</table></div>`
    }
    case 'chart':
      return `<div class="ez-el ez-chart"${id} style="${style.slice(0, 4).join(';')}">${chartSVG(el.chart, num(el.w), num(el.h), theme)}</div>`
    default: {
      if (fill) style.push(`background:${fill}`)
      if (stroke) style.push(`border:${Math.max(1, strokeWidth)}px solid ${stroke}`)
      const empty = !(el.text ?? '').trim()
      return `<div class="ez-el ez-textbox${heading ? ' ez-title' : ''}${empty ? ' ez-empty' : ''}"${id} style="${style.join(';')}"><div class="ez-text">${runsHTML(el.text ?? '')}</div></div>`
    }
  }
}

function decodeName(name: string) {
  try { return decodeURIComponent(name) } catch { return name }
}

/** Renders one slide at its natural size in slide units. */
export function renderSlide(deck: Deck, slide: Slide, options: RenderOptions = {}) {
  const [width, height] = dimensions(deck.settings.size)
  const theme = deck.settings.theme
  const background = safeColor(slide.background) || safeColor(deck.settings.masters[slide.layout]?.background) ||
    safeColor(theme.background, '#ffffff')
  const vars = [`width:${width}px`, `height:${height}px`, `background:${background}`,
    `--ez-text:${safeColor(theme.text, '#1f2328')}`, `--ez-accent:${safeColor(theme.accent, '#0f766e')}`,
    `--ez-accent2:${safeColor(theme.accent2, '#b45309')}`, `color:${safeColor(theme.text, '#1f2328')}`]
  return `<div class="ez-slide" style="${vars.join(';')}">${resolved(deck, slide).map(el => elementHTML(deck, el, options)).join('')}</div>`
}

const palette = (theme: Theme) => [safeColor(theme.accent, '#0f766e'), safeColor(theme.accent2, '#b45309'), '#2563eb', '#7c3aed', '#db2777', '#65a30d']

/** Draws a bar, line or pie chart as crisp SVG. */
export function chartSVG(chart: Chart | undefined, width: number, height: number, theme: Theme) {
  const w = Math.max(40, width), h = Math.max(40, height)
  if (!chart || !chart.labels?.length || !chart.series?.length) {
    return `<svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" role="img" aria-label="Empty chart"><rect x="0.5" y="0.5" width="${w - 1}" height="${h - 1}" fill="none" stroke="currentColor" stroke-dasharray="6 6" opacity=".4"/></svg>`
  }
  const colors = palette(theme)
  const parts: string[] = []
  let top = 8
  if (chart.title) {
    parts.push(`<text x="${w / 2}" y="28" text-anchor="middle" font-size="22" font-weight="700" fill="currentColor" direction="${/[ހ-޿؀-ۿ]/.test(chart.title) ? 'rtl' : 'ltr'}">${html(chart.title)}</text>`)
    top = 44
  }
  const legendHeight = chart.series.length > 1 || chart.type === 'pie' ? 28 : 0
  const legendItems = chart.type === 'pie' ? chart.labels : chart.series.map(s => s.name)
  if (legendHeight) {
    const step = w / Math.max(1, legendItems.length)
    legendItems.forEach((name, i) => {
      const x = step * i + 8
      parts.push(`<rect x="${x}" y="${h - 20}" width="12" height="12" rx="2" fill="${colors[i % colors.length]}"/><text x="${x + 18}" y="${h - 9}" font-size="14" fill="currentColor">${html(name)}</text>`)
    })
  }
  const bottom = h - legendHeight - 4
  if (chart.type === 'pie') {
    const values = chart.labels.map((_, i) => Math.max(0, num(chart.series[0].values?.[i])))
    const total = values.reduce((a, b) => a + b, 0) || 1
    const r = Math.max(10, Math.min(w, bottom - top) / 2 - 8)
    const cx = w / 2, cy = top + (bottom - top) / 2
    let angle = -Math.PI / 2
    values.forEach((value, i) => {
      const sweep = value / total * Math.PI * 2
      if (sweep <= 0) return
      const end = angle + sweep
      const large = sweep > Math.PI ? 1 : 0
      const p = (a: number) => `${(cx + r * Math.cos(a)).toFixed(2)} ${(cy + r * Math.sin(a)).toFixed(2)}`
      const d = sweep >= Math.PI * 2 - 1e-6 ? `M ${cx - r} ${cy} a ${r} ${r} 0 1 0 ${r * 2} 0 a ${r} ${r} 0 1 0 ${-r * 2} 0`
        : `M ${cx} ${cy} L ${p(angle)} A ${r} ${r} 0 ${large} 1 ${p(end)} Z`
      parts.push(`<path d="${d}" fill="${colors[i % colors.length]}" stroke="#ffffff" stroke-width="2"><title>${html(chart.labels[i])}: ${value}</title></path>`)
      angle = end
    })
  } else {
    const max = Math.max(1e-9, ...chart.series.flatMap(s => (s.values ?? []).map(v => num(v))))
    const left = 44, right = w - 8, labelBand = 26
    const plotBottom = bottom - labelBand
    const plotHeight = Math.max(1, plotBottom - top)
    const group = (right - left) / chart.labels.length
    const y = (v: number) => plotBottom - plotHeight * Math.max(0, num(v)) / max
    for (let i = 0; i <= 4; i++) {
      const gy = plotBottom - plotHeight * i / 4
      parts.push(`<line x1="${left}" x2="${right}" y1="${gy}" y2="${gy}" stroke="currentColor" opacity="${i ? .12 : .4}"/><text x="${left - 6}" y="${gy + 4}" font-size="12" text-anchor="end" fill="currentColor" opacity=".7">${+(max * i / 4).toPrecision(3)}</text>`)
    }
    chart.labels.forEach((label, i) => {
      parts.push(`<text x="${left + group * (i + .5)}" y="${plotBottom + 18}" font-size="14" text-anchor="middle" fill="currentColor">${html(label)}</text>`)
    })
    chart.series.forEach((series, s) => {
      const color = colors[s % colors.length]
      if (chart.type === 'line') {
        const points = chart.labels.map((_, i) => `${(left + group * (i + .5)).toFixed(2)},${y(series.values?.[i] ?? 0).toFixed(2)}`)
        parts.push(`<polyline points="${points.join(' ')}" fill="none" stroke="${color}" stroke-width="3" stroke-linejoin="round" stroke-linecap="round"/>`)
        points.forEach(point => { const [px, py] = point.split(','); parts.push(`<circle cx="${px}" cy="${py}" r="4" fill="${color}"/>`) })
      } else {
        const bar = group * .8 / chart.series.length
        chart.labels.forEach((label, i) => {
          const value = num(series.values?.[i])
          const top = y(value)
          parts.push(`<rect x="${(left + group * i + group * .1 + bar * s).toFixed(2)}" y="${top.toFixed(2)}" width="${Math.max(1, bar - 2).toFixed(2)}" height="${Math.max(0, plotBottom - top).toFixed(2)}" fill="${color}" rx="2"><title>${html(series.name)} ${html(label)}: ${value}</title></rect>`)
        })
      }
    })
  }
  return `<svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" role="img" aria-label="${html(chart.title || chart.type + ' chart')}" font-family="var(--ez-font)">${parts.join('')}</svg>`
}

const defaultWritingFont = "'MV Faseyha', Faruma, 'Noto Sans Thaana', system-ui, sans-serif"

/** Styles for rendered slides, injected once into the page and into print documents. */
export const slideCSS = `
.ez-slide { position: relative; overflow: hidden; box-sizing: border-box; line-height: 1.48; letter-spacing: -0.005em; --ez-font: var(--writing-font, ${defaultWritingFont}); font-family: var(--ez-font); }
.ez-slide *, .ez-slide *::before, .ez-slide *::after { box-sizing: border-box; }
.ez-el { position: absolute; overflow: hidden; }
.ez-text { inline-size: 100%; }
.ez-textbox, .ez-shape { padding: .2em .35em; }
.ez-shape { display: flex; align-items: center; justify-content: center; text-align: center; }
.ez-round { border-radius: 18px; }
.ez-ellipse { border-radius: 50%; }
.ez-p { margin: 0 0 .45em; padding-inline-start: calc(var(--ez-level) * 1.4em); overflow-wrap: anywhere; }
.ez-p:last-child { margin-block-end: 0; }
.ez-li { position: relative; margin-block-end: .3em; padding-inline-start: calc(var(--ez-level) * 1.4em + 1.25em); }
.ez-marker { position: absolute; inset-inline-start: calc(var(--ez-level) * 1.4em); color: var(--ez-accent); }
/* Body text in Thaana: more leading and no tracking, so fili never collide. */
.ez-p:dir(rtl), [dir="rtl"] .ez-p { line-height: 1.65; letter-spacing: 0; }
/* Display headings: tight leading, slight negative tracking, balanced lines. */
.ez-h1, .ez-h2, .ez-h3, .ez-title .ez-p { margin-block-end: .32em; letter-spacing: -0.02em; text-wrap: balance; }
.ez-h1 { font-size: 1.6em; font-weight: 700; line-height: 1.18; } .ez-h2 { font-size: 1.4em; font-weight: 700; line-height: 1.2; } .ez-h3 { font-size: 1.25em; font-weight: 700; line-height: 1.24; }
.ez-h4, .ez-h5, .ez-h6 { font-weight: 700; line-height: 1.3; }
.ez-title .ez-p { margin: 0; line-height: 1.18; }
:is(.ez-h1, .ez-h2, .ez-h3, .ez-h4, .ez-h5, .ez-h6, .ez-title .ez-p):dir(rtl),
[dir="rtl"] :is(.ez-h1, .ez-h2, .ez-h3, .ez-h4, .ez-h5, .ez-h6, .ez-title .ez-p) { line-height: 1.5; letter-spacing: 0; }
.ez-image img { display: block; inline-size: 100%; block-size: 100%; object-fit: contain; }
.ez-media { display: flex; align-items: center; justify-content: center; }
.ez-media video { inline-size: 100%; block-size: 100%; background: #000; }
.ez-media audio { inline-size: 100%; }
.ez-missing { display: flex; align-items: center; justify-content: center; inline-size: 100%; block-size: 100%; padding: 8px; font-size: 16px; text-align: center; border: 1px dashed currentColor; opacity: .55; }
.ez-table table { inline-size: 100%; block-size: 100%; border-collapse: collapse; table-layout: fixed; }
.ez-table th, .ez-table td { padding: .25em .4em; border: 1px solid var(--ez-table-line, color-mix(in srgb, currentColor 35%, transparent)); vertical-align: top; text-align: start; }
.ez-table th { background: var(--ez-accent); color: #fff; font-weight: 700; }
.ez-table { line-height: 1.38; }
.ez-table .ez-p { margin: 0; }
.ez-table .ez-p:dir(rtl) { line-height: 1.55; }
.ez-chart svg, .ez-line svg { display: block; overflow: visible; }
`

/** Adds the slide styles to the page once. */
export function ensureSlideCSS() {
  if (typeof document === 'undefined' || document.getElementById('ez-slide-css')) return
  const style = document.createElement('style')
  style.id = 'ez-slide-css'
  style.textContent = slideCSS
  document.head.append(style)
}

export type PrintMode = 'slides' | 'handouts' | 'notes'
export interface PrintOptions {
  mode: PrintMode
  /** Slides per handout page: 1, 2, 3, 4 or 6. */
  perPage?: number
  /** Lines for the audience's own notes beside handout slides. */
  noteLines?: boolean
  slideNumbers?: boolean
  /** Handouts without slide images list the slide titles and text only. */
  thumbnails?: boolean
  includeHidden?: boolean
  mediaURL?: (src: string) => string | undefined
  /** The writer's `--writing-font` stack. Defaults to the system Thaana and sans fallbacks. */
  writingFont?: string
}

/** A font stack for the print stylesheet; one that could leave the declaration is ignored. */
function printFont(stack: string | undefined) {
  const value = stack?.trim()
  return value && !/[;{}<>\\\p{Cc}]/u.test(value) ? value : defaultWritingFont
}

function plainText(slide: Slide) {
  return slide.elements.filter(el => el.type === 'text' || el.type === 'shape').map(el => el.text ?? '').join('\n')
}

/** Builds a self-contained HTML document for printing or saving as PDF. */
export function printDocument(deck: Deck, title: string, options: PrintOptions) {
  const [width, height] = dimensions(deck.settings.size)
  const slides = deck.slides.filter(slide => options.includeHidden || !slide.hidden)
  const numbers = options.slideNumbers !== false
  const render = (slide: Slide, scale: number) =>
    `<div class="frame" style="width:${width * scale}px;height:${height * scale}px"><div style="transform:scale(${scale});transform-origin:0 0">${renderSlide(deck, slide, { media: 'static', mediaURL: options.mediaURL })}</div></div>`
  const pages: string[] = []
  const landscape = options.mode === 'slides'
  if (options.mode === 'slides') {
    const scale = 1000 / width
    slides.forEach(slide => pages.push(`<section class="page slides">${render(slide, scale)}${numbers ? `<footer>${deck.slides.indexOf(slide) + 1}</footer>` : ''}</section>`))
  } else if (options.mode === 'notes') {
    const scale = 620 / width
    slides.forEach(slide => {
      const notes = slide.notes.trim() ? runsHTML(slide.notes) : '<p class="muted">No speaker notes.</p>'
      pages.push(`<section class="page notes">${render(slide, scale)}<div class="speaker" dir="auto">${notes}</div>${numbers ? `<footer>${deck.slides.indexOf(slide) + 1}</footer>` : ''}</section>`)
    })
  } else {
    const perPage = [1, 2, 3, 4, 6].includes(options.perPage ?? 0) ? options.perPage! : 3
    const thumbs = options.thumbnails !== false
    const lines = options.noteLines !== false && (perPage === 3 || perPage <= 2)
    const scale = (perPage <= 2 ? 520 : perPage === 3 ? 300 : 320) / width
    for (let i = 0; i < slides.length; i += perPage) {
      const items = slides.slice(i, i + perPage).map(slide => {
        const number = numbers ? `<span class="number">${deck.slides.indexOf(slide) + 1}</span>` : ''
        const visual = thumbs ? render(slide, scale) : `<div class="outline" dir="auto">${runsHTML(plainText(slide))}</div>`
        const ruled = lines ? `<div class="lines">${'<span></span>'.repeat(perPage === 3 ? 7 : 5)}</div>` : ''
        return `<div class="handout">${number}${visual}${ruled}</div>`
      }).join('')
      pages.push(`<section class="page handouts per-${perPage}${lines ? ' ruled' : ''}">${items}</section>`)
    }
  }
  return `<!doctype html><html lang="en" dir="ltr"><head><meta charset="utf-8"><title>${html(title)}</title><style>
@page { size: ${landscape ? 'A4 landscape' : 'A4 portrait'}; margin: 12mm; }
:root { --writing-font: ${printFont(options.writingFont)}; }
html, body { margin: 0; background: #fff; color: #1f2328; font-family: system-ui, -apple-system, 'Segoe UI', sans-serif; }
.page { break-after: page; position: relative; display: flex; flex-direction: column; align-items: center; gap: 14px; }
.page:last-child { break-after: auto; }
.frame { overflow: hidden; border: 1px solid #d0d4da; flex: none; }
footer { font-size: 11px; color: #6b7280; align-self: flex-end; }
.notes .speaker { align-self: stretch; font-family: var(--writing-font); font-size: 14px; line-height: 1.6; }
.speaker .ez-p { margin: 0 0 .5em; }
.muted { color: #6b7280; }
.handouts { display: grid; gap: 14px; align-items: start; justify-items: stretch; }
.per-1, .per-2 { grid-template-columns: 1fr; }
.per-3 { grid-template-columns: 1fr; }
.per-3 .handout { grid-template-columns: auto 1fr; }
.per-4, .per-6 { grid-template-columns: 1fr 1fr; }
.handout { display: grid; gap: 10px; align-items: start; }
.handout .number { grid-column: 1 / -1; font-size: 11px; color: #6b7280; }
.lines { display: grid; gap: 22px; padding-top: 8px; min-inline-size: 180px; }
.lines span { border-bottom: 1px solid #c4c8ce; }
.outline { font-family: var(--writing-font); font-size: 13px; border: 1px solid #d0d4da; padding: 8px; min-block-size: 80px; }
.outline .ez-p { margin: 0 0 .3em; }
${slideCSS}
</style></head><body>${pages.join('')}</body></html>`
}
