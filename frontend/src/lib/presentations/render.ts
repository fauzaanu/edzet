// One HTML renderer for slides, used by the canvas, thumbnails, the slide
// show, the audience window and print/PDF. Every value from the deck is
// escaped or validated here, so callers can insert the result with {@html}.
import {
  dimensions, effectiveBackground, hasThaana, paragraphs, resolveColor, resolved,
  resolveSlideVariant, resolveTheme, validateAssetPath, validateIconName,
  type Background, type Chart, type Deck, type ResolvedElement, type ResolvedRoles,
  type ResolvedTheme, type Slide, type Theme,
} from './deck'
import { isV2Archetype, resolveLayout } from './layout'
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

/**
 * Strict SafePaint resolver: accepts #rgb/#rrggbb/#rrggbbaa, semantic role
 * names, or theme palette aliases. Rejects all raw CSS (url(), rgb(), ;, etc.).
 */
export function safePaint(value: string | undefined, theme: Theme, roles: ResolvedRoles, fallback = ''): string {
  const v = (value ?? '').trim()
  if (!v) return fallback
  if (/[;{}()<>]/.test(v)) return fallback
  if (/^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(v)) return v
  return resolveColor(theme, roles, v, fallback)
}

/** Validates a CSS object-position / focal point value. */
export function safeFocus(value: string | undefined, fallback = 'center'): string {
  const v = (value ?? '').trim().toLowerCase()
  if (!v) return fallback
  if (/^(?:center|top|bottom|left|right|\d{1,3}%)(?:\s+(?:center|top|bottom|left|right|\d{1,3}%))?$/.test(v)) {
    return v
  }
  return fallback
}

/** A font family list without characters that could leave the CSS value. */
export function safeFont(value: string | undefined) {
  return (value ?? '').replace(/[^\p{L}\p{N} ,'\-_.]/gu, '').trim()
}

const num = (value: unknown, fallback = 0) => Number.isFinite(Number(value)) ? Number(value) : fallback

export function defaultMediaURL(src: string) {
  return localMarkdownMedia(src)?.url
}

function fontStack(family: string | undefined, scriptFont?: { latin?: string; thaana?: string }, isThaanaText = false) {
  const parts: string[] = []
  const explicit = safeFont(family)
  if (explicit) parts.push(explicit)
  if (isThaanaText && scriptFont?.thaana) {
    const th = safeFont(scriptFont.thaana)
    if (th) parts.push(th)
  }
  if (scriptFont?.latin) {
    const la = safeFont(scriptFont.latin)
    if (la) parts.push(la)
  }
  if (!isThaanaText && scriptFont?.thaana) {
    const th = safeFont(scriptFont.thaana)
    if (th) parts.push(th)
  }
  parts.push('var(--ez-font)')
  return parts.join(', ')
}

function shadowCSS(shadow: string | undefined): string {
  switch (shadow) {
    case 'soft': return '0 8px 24px rgba(15,23,42,0.10)'
    case 'lifted': return '0 18px 42px rgba(15,23,42,0.18)'
    default: return ''
  }
}

/** Offline inline Lucide SVG paths (24x24 viewBox, stroke="currentColor"). */
const ICON_PATHS: Record<string, string> = {
  'image': '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>',
  'sparkles': '<path d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"/><path d="M20 3v4"/><path d="M22 5h-4"/>',
  'check': '<path d="M20 6 9 17l-5-5"/>',
  'check-circle': '<circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/>',
  'star': '<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>',
  'zap': '<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>',
  'globe': '<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>',
  'layers': '<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65"/><path d="m22 12.65-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>',
  'shield': '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>',
  'rocket': '<path d="M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09z"/><path d="m12 15-3-3a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.35 22.35 0 0 1-4 2z"/>',
  'heart': '<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>',
  'clock': '<circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/>',
  'calendar': '<path d="M8 2v4"/><path d="M16 2v4"/><rect width="18" height="18" x="3" y="4" rx="2"/><path d="M3 10h18"/>',
  'users': '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
  'trending-up': '<polyline points="22 7 13.5 15.5 8.5 10.5 2 17"/><polyline points="16 7 22 7 22 13"/>',
  'bar-chart': '<line x1="12" x2="12" y1="20" y2="10"/><line x1="18" x2="18" y1="20" y2="4"/><line x1="6" x2="6" y1="20" y2="16"/>',
  'target': '<circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="6"/><circle cx="12" cy="12" r="2"/>',
  'compass': '<circle cx="12" cy="12" r="10"/><polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76"/>',
  'award': '<circle cx="12" cy="8" r="6"/><path d="M15.477 12.89 17 22l-5-3-5 3 1.523-9.11"/>',
  'lightbulb': '<path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/><path d="M9 18h6"/><path d="M10 22h4"/>',
  'book-open': '<path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"/><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"/>',
  'code': '<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>',
  'cpu': '<rect width="16" height="16" x="4" y="4" rx="2"/><rect width="6" height="6" x="9" y="9" rx="1"/><path d="M15 2v2"/><path d="M15 20v2"/><path d="M2 15h2"/><path d="M2 9h2"/><path d="M20 15h2"/><path d="M20 9h2"/><path d="M9 2v2"/><path d="M9 20v2"/>',
  'database': '<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5V19A9 3 0 0 0 21 19V5"/><path d="M3 12A9 3 0 0 0 21 12"/>',
  'lock': '<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  'mail': '<rect width="20" height="16" x="2" y="4" rx="2"/><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>',
  'map-pin': '<path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0Z"/><circle cx="12" cy="10" r="3"/>',
  'arrow-right': '<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>',
  'info': '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  'file-text': '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/>',
  'search': '<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>',
}

function iconSVG(name: string | undefined, w: number, h: number, color: string): string {
  const safeName = name && !validateIconName(name) ? name : ''
  const body = (safeName && ICON_PATHS[safeName]) || '<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="3"/>'
  const size = Math.max(12, Math.min(w, h))
  return `<svg viewBox="0 0 24 24" width="${size}" height="${size}" fill="none" stroke="${html(color)}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`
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

function boxRestStyle(el: ResolvedElement, theme: Theme, roles: ResolvedRoles, rt: ResolvedTheme, heading: boolean) {
  const style = el.style ?? {}
  const align = style.align === 'center' ? 'center' : style.align === 'end' ? 'end' : style.align === 'justify' ? 'justify' : 'start'
  const isThaana = hasThaana(el.text ?? '')
  const scriptFont = heading ? rt.type.heading : rt.type.body
  const parts = [
    `font-size:${num(style.fontSize, rt.type.scale.body || 24)}px`, `text-align:${align}`,
    `font-family:${fontStack(style.fontFamily || (heading ? theme.headingFont : theme.bodyFont), scriptFont, isThaana)}`,
  ]
  if (isThaana) parts.push(`line-height:${rt.type.lineHeight.thaana}`)
  if (style.bold) parts.push('font-weight:700')
  if (style.italic) parts.push('font-style:italic')
  const color = safePaint(style.color, theme, roles)
  if (color) parts.push(`color:${color}`)
  if (el.radius && el.radius > 0) parts.push(`border-radius:${num(el.radius)}px`)
  const shadow = shadowCSS(el.shadow)
  if (shadow) parts.push(`box-shadow:${shadow}`)
  if (el.opacity && el.opacity > 0 && el.opacity < 1) parts.push(`opacity:${num(el.opacity)}`)
  if (el.rotation && Number.isFinite(el.rotation)) parts.push(`transform:rotate(${num(el.rotation)}deg)`)
  return parts
}

export interface RenderedElementPart {
  className: string
  /** CSS declarations other than left/top/width/height. */
  restStyle: string
  /** Escaped/validated inner HTML of the element wrapper. */
  innerHTML: string
}

/** Renders one element into wrapper class, non-geometry style, and inner HTML. */
export function renderElementParts(
  deck: Deck,
  el: ResolvedElement,
  roles: ResolvedRoles,
  rt: ResolvedTheme,
  options: RenderOptions,
): RenderedElementPart {
  const theme = deck.settings.theme
  const heading = el.placeholder === 'title'
  const fill = safePaint(el.style?.fill, theme, roles)
  const stroke = safePaint(el.style?.stroke, theme, roles)
  const strokeWidth = Math.max(0, num(el.style?.strokeWidth, 0))
  const version = options.mediaVersion ?? 0
  const mediaURL = options.mediaURL ?? (version > 0
    ? (src: string) => { const url = defaultMediaURL(src); return url ? `${url}${url.includes('?') ? '&' : '?'}v=${version}` : url }
    : defaultMediaURL)
  switch (el.type) {
    case 'image': {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      const validSrc = el.src && !validateAssetPath(el.src) ? el.src : ''
      const url = validSrc ? mediaURL(validSrc) : undefined
      const fit = el.fit === 'cover' || el.fit === 'fill' ? el.fit : 'contain'
      const focus = safeFocus(el.focus, 'center')
      const frame = el.frame === 'circle' ? ' ez-frame-circle' : el.frame === 'rounded' ? ' ez-frame-rounded' : ''
      const imgStyle = `object-fit:${fit};object-position:${focus}`
      const body = url ? `<img src="${html(url)}" alt="${html(el.alt ?? '')}" style="${imgStyle}" draggable="false">`
        : `<span class="ez-missing" dir="auto">${html(el.alt || el.src || 'Image')}</span>`
      return { className: `ez-el ez-image${frame}`, restStyle: style.join(';'), innerHTML: body }
    }
    case 'audio': case 'video': {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      const validSrc = el.src && !validateAssetPath(el.src) ? el.src : ''
      const url = validSrc ? mediaURL(validSrc) : undefined
      const label = el.alt || (el.src ?? '').split('/').pop() || el.type
      let body = `<span class="ez-missing" dir="auto">${el.type === 'audio' ? 'Audio' : 'Video'}: ${html(decodeName(label))}</span>`
      if (url && options.media === 'live') {
        body = el.type === 'audio' ? `<audio src="${html(url)}" controls preload="metadata"></audio>`
          : `<video src="${html(url)}" controls preload="metadata" playsinline></video>`
      }
      return { className: 'ez-el ez-media', restStyle: style.join(';'), innerHTML: body }
    }
    case 'icon': {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      const color = safePaint(el.style?.color, theme, roles, roles.primary)
      const w = Math.max(12, num(el.w, 32)), h = Math.max(12, num(el.h, 32))
      return { className: 'ez-el ez-icon', restStyle: style.join(';'), innerHTML: iconSVG(el.icon, w, h, color) }
    }
    case 'shape': {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      const shape = el.shape === 'ellipse' ? 'ez-ellipse' : el.shape === 'roundRect' ? 'ez-round' : 'ez-rect'
      style.push(`background:${fill || 'var(--ez-primary, var(--ez-accent))'}`, `color:${safePaint(el.style?.color, theme, roles, '#ffffff')}`)
      if (stroke) style.push(`border:${Math.max(1, strokeWidth)}px solid ${stroke}`)
      return { className: `ez-el ez-shape ${shape}`, restStyle: style.join(';'), innerHTML: `<div class="ez-text">${runsHTML(el.text ?? '')}</div>` }
    }
    case 'line': {
      const w = Math.max(1, num(el.w)), h = Math.max(1, num(el.h))
      const width = Math.max(1, strokeWidth || 2)
      return {
        className: 'ez-el ez-line',
        restStyle: '',
        innerHTML: `<svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" preserveAspectRatio="none" aria-hidden="true"><line x1="0" y1="${num(el.h) ? 0 : h / 2}" x2="${w}" y2="${num(el.h) ? h : h / 2}" stroke="${stroke || 'var(--ez-text)'}" stroke-width="${width}" stroke-linecap="round"/></svg>`,
      }
    }
    case 'table': {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      const rows = el.table ?? []
      const columns = Math.max(1, ...rows.map(row => row.length))
      const body = rows.map((row, r) => `<tr>${Array.from({ length: columns }, (_, c) => {
        const tag = r === 0 ? 'th' : 'td'
        return `<${tag} dir="auto">${runsHTML(row[c] ?? '')}</${tag}>`
      }).join('')}</tr>`).join('')
      if (stroke) style.push(`--ez-table-line:${stroke}`)
      return { className: 'ez-el ez-table', restStyle: style.join(';'), innerHTML: `<table>${body}</table>` }
    }
    case 'chart':
      return { className: 'ez-el ez-chart', restStyle: '', innerHTML: chartSVG(el.chart, num(el.w), num(el.h), theme, roles) }
    default: {
      const style = boxRestStyle(el, theme, roles, rt, heading)
      if (fill) style.push(`background:${fill}`)
      if (stroke) style.push(`border:${Math.max(1, strokeWidth)}px solid ${stroke}`)
      const empty = !(el.text ?? '').trim()
      return {
        className: `ez-el ez-textbox${heading ? ' ez-title' : ''}${empty ? ' ez-empty' : ''}`,
        restStyle: style.join(';'),
        innerHTML: `<div class="ez-text">${runsHTML(el.text ?? '')}</div>`,
      }
    }
  }
}

export function elementBoxGeometry(x: number, y: number, w: number, h: number, restStyle: string): string {
  const geom = `left:${num(x)}px;top:${num(y)}px;width:${Math.max(1, num(w))}px;height:${Math.max(1, num(h))}px`
  return restStyle ? `${geom};${restStyle}` : geom
}

function elementHTML(deck: Deck, el: ResolvedElement, roles: ResolvedRoles, rt: ResolvedTheme, options: RenderOptions) {
  const id = options.ids ? ` data-element="${html(el.id)}"${el.master ? ' data-master="1"' : ''}` : ''
  const part = renderElementParts(deck, el, roles, rt, options)
  const style = elementBoxGeometry(el.x, el.y, el.w, el.h, part.restStyle)
  return `<div class="${part.className}"${id} style="${style}">${part.innerHTML}</div>`
}

function decodeName(name: string) {
  try { return decodeURIComponent(name) } catch { return name }
}

function renderBackground(
  bg: Background | undefined, theme: Theme, roles: ResolvedRoles, options: RenderOptions,
): { css: string; layer: string } {
  if (!bg) return { css: roles.surface, layer: '' }
  switch (bg.type) {
    case '':
    case 'solid':
      return { css: safePaint(bg.color, theme, roles, roles.surface), layer: '' }
    case 'gradient': {
      const stops = (bg.stops ?? []).map(s => safePaint(s, theme, roles)).filter(Boolean)
      if (stops.length < 2) return { css: roles.surface, layer: '' }
      const angle = Number.isFinite(bg.angle) ? ((num(bg.angle) % 360) + 360) % 360 : 135
      return { css: `linear-gradient(${angle}deg, ${stops.join(', ')})`, layer: '' }
    }
    case 'image': {
      const validSrc = bg.src && !validateAssetPath(bg.src) ? bg.src : ''
      const version = options.mediaVersion ?? 0
      const mediaURL = options.mediaURL ?? (version > 0
        ? (src: string) => { const url = defaultMediaURL(src); return url ? `${url}${url.includes('?') ? '&' : '?'}v=${version}` : url }
        : defaultMediaURL)
      const url = validSrc ? mediaURL(validSrc) : undefined
      const fit = bg.fit === 'contain' ? 'contain' : 'cover'
      const focus = safeFocus(bg.focus, 'center')
      let layer = ''
      if (url) {
        layer += `<div class="ez-bg-image" aria-hidden="true"><img src="${html(url)}" alt="" style="object-fit:${fit};object-position:${focus}" draggable="false"></div>`
      }
      if (bg.scrim && Number.isFinite(bg.scrim.opacity) && bg.scrim.opacity > 0) {
        const scrimColor = safePaint(bg.scrim.color, theme, roles, '#000000')
        const opacity = Math.max(0, Math.min(1, bg.scrim.opacity))
        layer += `<div class="ez-bg-scrim" aria-hidden="true" style="background:${scrimColor};opacity:${opacity}"></div>`
      }
      return { css: roles.surface, layer }
    }
    default:
      return { css: roles.surface, layer: '' }
  }
}

export interface SlideFrame {
  width: number
  height: number
  rt: ResolvedTheme
  roles: ResolvedRoles
  style: string
  bgLayer: string
}

/** Resolves theme, CSS variables, and background layer once for a slide. */
export function renderSlideFrame(deck: Deck, slide: Slide, options: RenderOptions = {}, preResolvedTheme?: ResolvedTheme): SlideFrame {
  const [width, height] = dimensions(deck.settings.size)
  const theme = deck.settings.theme
  const rt = preResolvedTheme ?? resolveTheme(theme)
  const roles = resolveSlideVariant(deck, slide, rt)
  const bgObj = effectiveBackground(slide.background)
    ?? effectiveBackground(deck.settings.masters[slide.layout]?.background)
    ?? theme.motif?.background
  const bg = renderBackground(bgObj, theme, roles, options)
  const vars = [
    `width:${width}px`, `height:${height}px`, `background:${bg.css}`,
    `--ez-surface:${roles.surface}`, `--ez-on-surface:${roles.onSurface}`, `--ez-surface-alt:${roles.surfaceAlt}`,
    `--ez-primary:${roles.primary}`, `--ez-secondary:${roles.secondary}`, `--ez-emphasis:${roles.emphasis}`,
    `--ez-muted:${roles.muted}`,
    `--ez-bg:${roles.surface}`, `--ez-text:${roles.onSurface}`, `--ez-accent:${roles.primary}`,
    `--ez-accent2:${roles.secondary}`, `color:${roles.onSurface}`,
  ]
  return { width, height, rt, roles, style: vars.join(';'), bgLayer: bg.layer }
}

/** Renders one slide at its natural size in slide units. */
export function renderSlide(deck: Deck, slide: Slide, options: RenderOptions = {}, preResolvedTheme?: ResolvedTheme) {
  const frame = renderSlideFrame(deck, slide, options, preResolvedTheme)
  const hasSlots = !!(slide.slots && Object.keys(slide.slots).length)
  const elements = (hasSlots || isV2Archetype(slide.layout, deck.settings.layouts))
    ? resolveLayout(deck, slide, deck.settings.layouts)
    : resolved(deck, slide)
  return `<div class="ez-slide" style="${frame.style}">${frame.bgLayer}${elements.map(el => elementHTML(deck, el, frame.roles, frame.rt, options)).join('')}</div>`
}

const palette = (theme: Theme, roles?: ResolvedRoles) => {
  const r = roles ?? resolveTheme(theme).roles
  if (r.chart.length) return r.chart
  return [safeColor(theme.accent, '#0f766e'), safeColor(theme.accent2, '#b45309'), '#2563eb', '#7c3aed', '#059669', '#dc2626']
}

/** Draws a bar, line or pie chart as crisp SVG. */
export function chartSVG(chart: Chart | undefined, width: number, height: number, theme: Theme, roles?: ResolvedRoles) {
  const w = Math.max(40, width), h = Math.max(40, height)
  if (!chart || !chart.labels?.length || !chart.series?.length) {
    return `<svg viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" role="img" aria-label="Empty chart"><rect x="0.5" y="0.5" width="${w - 1}" height="${h - 1}" fill="none" stroke="currentColor" stroke-dasharray="6 6" opacity=".4"/></svg>`
  }
  const colors = palette(theme, roles)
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
.ez-bg-image, .ez-bg-scrim { position: absolute; inset: 0; pointer-events: none; }
.ez-bg-image img { display: block; inline-size: 100%; block-size: 100%; }
.ez-el { position: absolute; overflow: hidden; }
.ez-text { inline-size: 100%; }
.ez-textbox, .ez-shape { padding: .2em .35em; }
.ez-shape { display: flex; align-items: center; justify-content: center; text-align: center; }
.ez-icon { display: flex; align-items: center; justify-content: center; }
.ez-round { border-radius: 18px; }
.ez-ellipse { border-radius: 50%; }
.ez-frame-rounded { border-radius: 12px; }
.ez-frame-circle { border-radius: 50%; }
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

function plainText(deck: Deck, slide: Slide) {
  const hasSlots = !!(slide.slots && Object.keys(slide.slots).length)
  const elements = (hasSlots || isV2Archetype(slide.layout, deck.settings.layouts))
    ? resolveLayout(deck, slide, deck.settings.layouts)
    : resolved(deck, slide)
  return elements
    .filter(el => !el.master && (el.type === 'text' || el.type === 'shape'))
    .map(el => el.text ?? '')
    .filter(Boolean)
    .join('\n')
}

/**
 * Collects every vault image `src` referenced by a deck for print/PDF inlining:
 * resolved v2 slot & classic elements, explicit slide/master elements, and
 * image backgrounds on slides, masters, and theme motif.
 */
export function collectDeckImageSources(deck: Deck): Set<string> {
  const sources = new Set<string>()
  const addBg = (bg?: Background) => {
    if (bg?.type === 'image' && bg.src) sources.add(bg.src)
  }
  addBg(effectiveBackground(deck.settings.theme.motif?.background))
  for (const master of Object.values(deck.settings.masters ?? {})) {
    addBg(effectiveBackground(master.background))
    for (const el of master.elements ?? []) {
      if (el.type === 'image' && el.src) sources.add(el.src)
    }
  }
  for (const slide of deck.slides) {
    addBg(effectiveBackground(slide.background))
    const hasSlots = !!(slide.slots && Object.keys(slide.slots).length)
    const elements = (hasSlots || isV2Archetype(slide.layout, deck.settings.layouts))
      ? resolveLayout(deck, slide, deck.settings.layouts)
      : resolved(deck, slide)
    for (const el of elements) {
      if (el.type === 'image' && el.src) sources.add(el.src)
    }
    for (const el of slide.elements ?? []) {
      if (el.type === 'image' && el.src) sources.add(el.src)
    }
  }
  return sources
}

/**
 * Builds a self-contained print/PDF HTML document with all slide, master, v2
 * slot, and background vault images inlined as data URIs.
 */
export async function buildPrintLayout(deck: Deck, title: string, options: PrintOptions) {
  const sources = collectDeckImageSources(deck)
  const inline = new Map<string, string>()
  await Promise.all([...sources].map(async src => {
    const url = localMarkdownMedia(src)?.url
    if (!url) return
    try {
      const blob = await (await fetch(url)).blob()
      if (blob.size > 8 << 20) return
      inline.set(src, await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result))
        reader.onerror = () => reject(reader.error)
        reader.readAsDataURL(blob)
      }))
    } catch { /* A missing image prints as its label. */ }
  }))
  return printDocument(deck, title, { ...options, mediaURL: src => inline.get(src) })
}

/** Builds a self-contained HTML document for printing or saving as PDF. */
export function printDocument(deck: Deck, title: string, options: PrintOptions) {
  const [width, height] = dimensions(deck.settings.size)
  const rt = resolveTheme(deck.settings.theme)
  const slides = deck.slides
    .map((slide, i) => ({ slide, num: i + 1 }))
    .filter(({ slide }) => options.includeHidden || !slide.hidden)
  const numbers = options.slideNumbers !== false
  const render = (slide: Slide, scale: number) =>
    `<div class="frame" style="width:${width * scale}px;height:${height * scale}px"><div style="transform:scale(${scale});transform-origin:0 0">${renderSlide(deck, slide, { media: 'static', mediaURL: options.mediaURL }, rt)}</div></div>`
  const pages: string[] = []
  const landscape = options.mode === 'slides'
  if (options.mode === 'slides') {
    const scale = 1000 / width
    slides.forEach(({ slide, num }) => pages.push(`<section class="page slides">${render(slide, scale)}${numbers ? `<footer>${num}</footer>` : ''}</section>`))
  } else if (options.mode === 'notes') {
    const scale = 620 / width
    slides.forEach(({ slide, num }) => {
      const notes = slide.notes.trim() ? runsHTML(slide.notes) : '<p class="muted">No speaker notes.</p>'
      pages.push(`<section class="page notes">${render(slide, scale)}<div class="speaker" dir="auto">${notes}</div>${numbers ? `<footer>${num}</footer>` : ''}</section>`)
    })
  } else {
    const perPage = [1, 2, 3, 4, 6].includes(options.perPage ?? 0) ? options.perPage! : 3
    const thumbs = options.thumbnails !== false
    const lines = options.noteLines !== false && (perPage === 3 || perPage <= 2)
    const scale = (perPage <= 2 ? 520 : perPage === 3 ? 300 : 320) / width
    for (let i = 0; i < slides.length; i += perPage) {
      const items = slides.slice(i, i + perPage).map(({ slide, num }) => {
        const number = numbers ? `<span class="number">${num}</span>` : ''
        const visual = thumbs ? render(slide, scale) : `<div class="outline" dir="auto">${runsHTML(plainText(deck, slide))}</div>`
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
