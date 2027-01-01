/** Standalone SVG. Scene text is XML text only, and all images are embedded
 * raster data. Never serialize live HTML, scripts or external references. */
import { encodeMediaPath } from '../media'
import type { DesktopCardPreview } from './api'
import { cardReadiness, computeExportBounds, resolveMissingCardPreviews,
  type CanvasExportSnapshotOptions, type CardExportReadiness } from './exportSnapshot'
import { buildObjectMap, connectorControlPoints, isPureImageMediaCard, isThaanaText, resolveTextDir } from './geometry'
import { resolveFontFamily, traceInkRibbon, wrapTextLinesWithDir } from './renderer'
import { DARK_CANVAS_THEME, LIGHT_CANVAS_THEME, resolveInk, resolveNoteSwatch, resolveShapeSwatch,
  type CanvasObject, type CardObject, type Point, type StrokeObject, type TextDir } from './types'

type Options = Pick<CanvasExportSnapshotOptions, 'scene' | 'canvasId' | 'scope' | 'selectedIds' | 'theme' |
  'includeGrid' | 'includeBackground' | 'cardPreviews' | 'cardImages' | 'mediaVersion'>

function xml(value: string) {
  return value.replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ud800-\udfff\ufffe\uffff]/gu, '')
    .replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;')
}

function paint(value: string | undefined, fallback: string) {
  return value && /^(?:#[a-f\d]{3,8}|[a-z]+|(?:rgba?|hsla?)\([\d.,% +/-]+\))$/i.test(value) ? value : fallback
}

const point = (p: Point) => `${p.x} ${p.y}`
const num = (n: number) => +n.toFixed(4)
const raster = /^data:image\/(?:png|jpeg|gif|webp);base64,[a-z0-9+/]+=*$/i

function strokePath(stroke: StrokeObject) {
  const commands: string[] = []
  traceInkRibbon({
    moveTo: (x, y) => commands.push(`M${num(x)} ${num(y)}`),
    quadraticCurveTo: (x, y, a, b) => commands.push(`Q${num(x)} ${num(y)} ${num(a)} ${num(b)}`),
    closePath: () => commands.push('Z'),
    arc: (x, y, r) => commands.push(`M${x-r} ${y}a${r} ${r} 0 1 0 ${2*r} 0a${r} ${r} 0 1 0 ${-2*r} 0Z`),
  }, stroke.x, stroke.y, stroke.points, stroke.style?.strokeWidth ?? 2.5)
  return commands.join('')
}

function cardSummary(card: CardObject, preview?: DesktopCardPreview) {
  const sheet = preview?.spreadsheet
  if (sheet?.chart) return [sheet.chart.title, ...sheet.chart.series.map(s => s.name + '  ' + s.values.join('  '))].join('\n')
  return preview?.document?.excerpt || preview?.presentation?.slideTitle ||
    preview?.browser?.excerpt || preview?.url?.excerpt || card.target?.excerpt ||
    preview?.subtitle || card.description || card.url || preview?.media?.filename || card.cardKind
}

export function generateCanvasSVG(opts: Options, images: ReadonlyMap<string, string> = new Map()): string {
  const plan = computeExportBounds(opts.scene, opts.scope, opts.selectedIds)
  if (opts.scope === 'selection' && plan.empty) throw new Error('Select objects to export.')
  const theme = opts.theme === 'dark' ? DARK_CANVAS_THEME : LIGHT_CANVAS_THEME
  const targets = buildObjectMap(opts.scene.objects)
  const { x, y, width, height } = plan.paddedBounds
  const box = `x="${x}" y="${y}" width="${width}" height="${height}"`
  const parts = [`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="${x} ${y} ${width} ${height}">`]
  if (opts.includeBackground !== false) {
    parts.push(`<rect ${box} fill="${theme.background}"/>`)
    const bg = opts.scene.meta.background ?? 'dots'
    if (opts.includeGrid !== false && bg !== 'plain') {
      const size = Math.max(1, opts.scene.meta.gridSize || 24)
      const pattern = bg === 'dots' ? `<circle cx="1" cy="1" r="1" fill="${theme.dotColor}"/>`
        : `<path d="M0 ${size}V0H${size}" fill="none" stroke="${theme.gridLineColor}"/>`
      parts.push(`<defs><pattern id="grid" width="${size}" height="${size}" patternUnits="userSpaceOnUse">${pattern}</pattern></defs><rect ${box} fill="url(#grid)"/>`)
    }
  }

  const measure = typeof document !== 'undefined' ? document.createElement('canvas').getContext('2d') : null
  function label(obj: CanvasObject, value: string, x: number, y: number, width: number,
    fontSize: number, color: string, dir: TextDir = 'auto', centered = false) {
    const family = resolveFontFamily(obj.style?.fontFamily, theme)
    if (measure) measure.font = `${fontSize}px ${family}`
    const lines = measure ? wrapTextLinesWithDir(measure, value, width, dir)
      : value.split('\n').map(text => ({ text, dir: resolveTextDir(text, dir) }))
    const leading = isThaanaText(value) ? 1.65 : 1.44
    const align = obj.style?.textAlign ?? (centered ? 'center' : 'start')
    const anchor = align === 'center' ? 'middle' : align
    return lines.map((line, i) => {
      const tx = x + width * (align === 'center' ? 0.5 : (align === 'start') === (line.dir === 'rtl') ? 1 : 0)
      const ty = y + fontSize * ((i - (centered ? (lines.length - 1) / 2 : 0)) * leading + (centered ? 0.35 : 1))
      return `<text x="${tx}" y="${ty}" font-family="${xml(family)}" font-size="${fontSize}" fill="${color}" direction="${line.dir}" unicode-bidi="isolate" text-anchor="${anchor}" xml:space="preserve">${xml(line.text)}</text>`
    }).join('')
  }

  for (const [index, obj] of plan.objects.entries()) {
    const { x, y, width: w, height: h, style: s } = obj
    const cx = x + w / 2, cy = y + h / 2
    const rotation = obj.rotation && obj.type !== 'connector' ? ` transform="rotate(${obj.rotation} ${cx} ${cy})"` : ''
    parts.push(`<g opacity="${s?.opacity ?? 1}"${rotation}>`)
    const dash = s?.dash ?? (obj.type === 'frame' ? 'dashed' : 'solid')
    const outline = (color: string, width: number) => `stroke="${paint(s?.strokeColor, color)}" stroke-width="${s?.strokeWidth ?? width}" stroke-dasharray="${dash === 'dashed' ? '7 5' : dash === 'dotted' ? '2 4' : 'none'}"`
    const rect = (r: number) => `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${s?.cornerRadius ?? r}"`
    const textColor = paint(s?.textColor, theme.ink)
    if (obj.type === 'stroke') {
      parts.push(`<path d="${strokePath(obj)}" fill="${paint(resolveInk(s?.strokeColor, theme), theme.ink)}"/>`)
    } else if (obj.type === 'connector') {
      const path = connectorControlPoints(obj, targets)
      const d = path.cp1 && path.cp2
        ? `M${point(path.from)}C${point(path.cp1)} ${point(path.cp2)} ${point(path.to)}`
        : 'M' + path.waypoints!.map(point).join('L')
      parts.push(`<path d="${d}" fill="none" ${outline(theme.connectorDefault, 1.85)} stroke-linejoin="round" stroke-linecap="round"/>`)
      const color = paint(s?.strokeColor, theme.connectorDefault)
      const weight = s?.strokeWidth ?? 1.85
      for (const [kind, p, tangent, sign] of [[obj.startArrow, path.from, path.startTangent, -1],
        [obj.endArrow ?? 'arrow', path.to, path.endTangent, 1]] as const) {
        if (kind === 'dot') parts.push(`<circle cx="${p.x}" cy="${p.y}" r="${Math.max(3.5, weight * 2)}" fill="${color}"/>`)
        if (kind === 'arrow') {
          const angle = Math.atan2(sign * tangent.y, sign * tangent.x) * 180 / Math.PI
          const length = Math.max(9, weight * 4.5)
          const dx = -length * Math.cos(0.48), dy = length * Math.sin(0.48)
          parts.push(`<path transform="translate(${point(p)}) rotate(${angle})" d="M${dx} ${-dy}L0 0L${dx} ${dy}" fill="none" stroke="${color}" stroke-width="${weight}" stroke-linecap="round" stroke-linejoin="round"/>`)
        }
      }
      if (obj.label) parts.push(label(obj, obj.label, path.midpoint.x - 100, path.midpoint.y - 12, 200, s?.fontSize ?? 13, textColor, obj.dir, true))
    } else if (obj.type === 'shape') {
      const swatch = resolveShapeSwatch('blue', theme.dark)
      const shape = obj.shape === 'ellipse' ? `<ellipse cx="${cx}" cy="${cy}" rx="${w/2}" ry="${h/2}"`
        : obj.shape === 'diamond' ? `<polygon points="${cx},${y} ${x+w},${cy} ${cx},${y+h} ${x},${cy}"`
        : obj.shape === 'triangle' ? `<polygon points="${cx},${y} ${x+w},${y+h} ${x},${y+h}"`
        : rect(obj.shape === 'pill' ? h / 2 : obj.shape === 'rounded' ? 12 : 0)
      parts.push(`${shape} fill="${paint(s?.fillColor, swatch.fill)}" ${outline(swatch.border, 1.75)}/>`)
      if (obj.label) parts.push(label(obj, obj.label, x+10, cy, w-20, s?.fontSize ?? 15, textColor, obj.dir, true))
    } else if (obj.type === 'frame') {
      parts.push(`${rect(14)} fill="${paint(s?.fillColor, theme.frameFill)}" ${outline(theme.frameBorder, 1.5)}/>`)
      parts.push(label(obj, obj.title, x, y - (s?.fontSize ?? 13) - 10, w, s?.fontSize ?? 13, textColor, obj.dir))
    } else if (obj.type === 'note' || obj.type === 'text') {
      const note = obj.type === 'note'
      const swatch = resolveNoteSwatch(s?.noteColor, theme.dark)
      if (note) parts.push(`${rect(8)} fill="${paint(s?.fillColor, swatch.fill)}" ${outline(swatch.border, 1)}/>`)
      const pad = note ? 14 : 2
      parts.push(label(obj, obj.text, x+pad, y+pad, w-pad*2, s?.fontSize ?? (note ? 15 : 18),
        paint(s?.textColor, note ? swatch.text : theme.ink), obj.dir))
    } else if (obj.type === 'card') {
      const preview = opts.cardPreviews?.get(obj.id)
      const image = images.get(obj.id)
      parts.push(`${rect(12)} fill="${theme.cardFill}" ${outline(theme.cardBorder, 1)}/>`)
      parts.push(`<clipPath id="card${index}">${rect(12)}/></clipPath><g clip-path="url(#card${index})">`)
      const full = image && isPureImageMediaCard(obj, preview?.media?.mediaKind)
      if (!full) parts.push(label(obj, preview?.title || obj.title || obj.cardKind, x+12, y+8, w-24, 14, theme.ink))
      if (image && raster.test(image)) {
        const header = full ? 0 : 34
        parts.push(`<image href="${image}" x="${x}" y="${y+header}" width="${w}" height="${Math.max(1,h-header)}" preserveAspectRatio="xMidYMid ${full ? 'slice' : 'meet'}"/>`)
      } else if (preview?.spreadsheet && !preview.spreadsheet.chart) {
        const sheet = preview.spreadsheet
        const columns = Math.max(1, sheet.colLabels.length, sheet.cells[0]?.length ?? 0)
        const cellWidth = Math.max(66, w / columns)
        for (const [row, cells] of sheet.cells.entries()) {
          const top = y + 36 + row * 26
          if (top >= y + h) break
          for (const [col, cell] of cells.entries()) {
            if (col * cellWidth >= w) break
            const left = x + (sheet.rtl ? w - (col + 1) * cellWidth : col * cellWidth)
            parts.push(`<rect x="${left}" y="${top}" width="${cellWidth}" height="26" fill="none" stroke="${theme.cardBorder}"/>`)
            parts.push(`<svg x="${left}" y="${top}" width="${cellWidth}" height="26" overflow="hidden">`)
            parts.push(label(obj, cell.display, 6, 5, cellWidth - 12, 12, theme.ink), '</svg>')
          }
        }
      } else {
        parts.push(label(obj, cardSummary(obj, preview), x+12, y+38, w-24, 13, theme.muted))
      }
      parts.push('</g>')
    }
    parts.push('</g>')
  }
  parts.push('</svg>')
  return parts.join('\n')
}

async function embeddedImage(card: CardObject, preview: DesktopCardPreview | undefined, opts: Options) {
  if (preview?.design) {
    const { renderDesignImage } = await import('../design/canvasRenderer')
    const { width, height } = preview.design.artboard
    const scale = Math.min(1, 4096 / Math.max(width, height))
    const result = await renderDesignImage(preview.design, 'png', { scale })
    return 'data:image/png;base64,' + result.data
  }
  const full = isPureImageMediaCard(card, preview?.media?.mediaKind)
  const asset = full ? card.asset : card.target?.snapshotAsset
  const src = opts.cardImages?.get(card.id)?.src || preview?.presentation?.thumbnailDataUrl ||
    preview?.browser?.snapshotUrl || preview?.url?.snapshotUrl ||
    (full ? preview?.media?.mediaUrl : preview?.media?.posterUrl) ||
    (asset ? '/edzet-media/' + encodeMediaPath(asset) : '')
  if (!src) {
    if (full) throw new Error('Image missing')
    return
  }
  if (raster.test(src)) return src
  const url = new URL(src, location.href)
  if (url.origin !== location.origin || !url.pathname.startsWith('/edzet-media/')) throw new Error('Non-local image')
  if (opts.mediaVersion) url.searchParams.set('v', String(opts.mediaVersion))
  const img = new Image()
  img.src = url.href
  await img.decode()
  const canvas = document.createElement('canvas')
  const scale = Math.min(1, 8192 / Math.max(img.naturalWidth, img.naturalHeight),
    Math.sqrt(16_000_000 / (img.naturalWidth * img.naturalHeight)))
  canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
  canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
  try {
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('Image unavailable')
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    return canvas.toDataURL('image/png')
  } finally {
    canvas.width = 0
  }
}

export async function captureCanvasSVG(opts: Options) {
  const plan = computeExportBounds(opts.scene, opts.scope, opts.selectedIds)
  const cards = plan.objects.filter((o): o is CardObject => o.type === 'card')
  const previews = await resolveMissingCardPreviews(opts.canvasId, cards, opts.cardPreviews)
  const readiness = new Map<string, CardExportReadiness>()
  const images = new Map<string, string>()
  const queue = cards.values()
  // Bound concurrent image decodes and design backing stores on large boards.
  async function worker() {
    for (const card of queue) {
      const preview = previews.get(card.id)
      readiness.set(card.id, cardReadiness(card, preview))
      let timeout: ReturnType<typeof setTimeout> | undefined
      try {
        const image = await Promise.race([
          embeddedImage(card, preview, opts),
          new Promise<never>((_, reject) => { timeout = setTimeout(() => reject(new Error('Image timed out')), 3000) }),
        ])
        if (image && raster.test(image)) {
          images.set(card.id, image)
          readiness.set(card.id, 'ready')
        }
      } catch {
        readiness.set(card.id, 'degraded')
      } finally {
        clearTimeout(timeout)
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, cards.length) }, worker))
  return { svg: generateCanvasSVG({ ...opts, cardPreviews: previews }, images), readiness }
}
