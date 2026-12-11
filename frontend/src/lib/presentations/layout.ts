// Declarative layout registry and logical geometry engine.
// Mirrors internal/presentations/layout.go 1-to-1.
import {
  dimensions, hasThaana, isRTL, resolveSlideVariant, resolveTheme, slideTitle,
  type Chart, type Deck, type LayoutDef, type LayoutRegion, type ResolvedElement,
  type ResolvedRoles, type ResolvedTheme, type Slide, type Style, type TypeScale,
} from './deck'

/** All 14 built-in v2 slide archetypes in canonical order. */
export function builtInLayouts(): LayoutDef[] {
  return [
    {
      id: 'cover', name: 'Cover', description: 'Opening title slide with optional eyebrow, subtitle, meta and hero visual',
      slots: {
        eyebrow: { type: 'text', max: 60 },
        title: { type: 'text', required: true, max: 120 },
        subtitle: { type: 'text', max: 200 },
        meta: { type: 'text', max: 120 },
        image: { type: 'image' },
      },
      regions: [
        { slot: 'eyebrow', x: 80, y: 160, w: 720, h: 36, role: 'eyebrow', align: 'start' },
        { slot: 'title', x: 80, y: 208, w: 760, h: 160, role: 'display', align: 'start' },
        { slot: 'subtitle', x: 80, y: 384, w: 720, h: 96, role: 'h2', align: 'start' },
        { slot: 'meta', x: 80, y: 600, w: 720, h: 40, role: 'caption', align: 'start' },
        { slot: 'image', x: 860, y: 80, w: 340, h: 560, role: 'image' },
      ],
    },
    {
      id: 'agenda', name: 'Agenda', description: 'Numbered agenda list, auto-populated from deck sections when items are omitted',
      slots: {
        title: { type: 'text', max: 100 },
        items: { type: 'items', min: 1, max: 8 },
        sections: { type: 'items', min: 1, max: 8 },
      },
      regions: [
        { slot: 'title', x: 72, y: 56, w: 1136, h: 84, role: 'h1', align: 'start' },
        { slot: 'items', x: 72, y: 168, w: 1136, h: 480, role: 'body', align: 'start' },
      ],
    },
    {
      id: 'statement', name: 'Statement', description: 'High-impact centered statement with optional eyebrow and attribution',
      slots: {
        eyebrow: { type: 'text', max: 60 },
        statement: { type: 'text', required: true, max: 220 },
        attribution: { type: 'text', max: 100 },
      },
      regions: [
        { slot: 'eyebrow', x: 140, y: 170, w: 1000, h: 36, role: 'eyebrow', align: 'center' },
        { slot: 'statement', x: 120, y: 224, w: 1040, h: 260, role: 'display', align: 'center' },
        { slot: 'attribution', x: 140, y: 510, w: 1000, h: 44, role: 'caption', align: 'center' },
      ],
    },
    {
      id: 'stat', name: 'Stat', description: 'Hero metric callout or row of up to 3 key metrics',
      slots: {
        eyebrow: { type: 'text', max: 60 },
        title: { type: 'text', max: 120 },
        value: { type: 'text', required: true, max: 32 },
        label: { type: 'text', required: true, max: 100 },
        detail: { type: 'text', max: 240 },
        stats: { type: 'stats', min: 1, max: 3 },
      },
      regions: [
        { slot: 'eyebrow', x: 72, y: 56, w: 1136, h: 34, role: 'eyebrow', align: 'start' },
        { slot: 'title', x: 72, y: 96, w: 1136, h: 76, role: 'h1', align: 'start' },
        { slot: 'value', x: 72, y: 220, w: 1136, h: 150, role: 'display', align: 'start' },
        { slot: 'label', x: 72, y: 380, w: 900, h: 64, role: 'h2', align: 'start' },
        { slot: 'detail', x: 72, y: 456, w: 900, h: 140, role: 'body', align: 'start' },
      ],
    },
    {
      id: 'quote', name: 'Quote', description: 'Pull quote with author and role',
      slots: {
        quote: { type: 'text', required: true, max: 360 },
        author: { type: 'text', max: 100 },
        role: { type: 'text', max: 100 },
      },
      regions: [
        { slot: 'quote', x: 120, y: 180, w: 1040, h: 280, role: 'h1', align: 'start' },
        { slot: 'author', x: 120, y: 488, w: 1040, h: 44, role: 'h2', align: 'start' },
        { slot: 'role', x: 120, y: 536, w: 1040, h: 36, role: 'caption', align: 'start' },
      ],
    },
    {
      id: 'image-start', name: 'Image Start', description: 'Media on the start side, text on the end side',
      slots: {
        image: { type: 'image' },
        eyebrow: { type: 'text', max: 60 },
        title: { type: 'text', required: true, max: 120 },
        body: { type: 'text', max: 600 },
      },
      regions: [
        { slot: 'image', x: 64, y: 56, w: 560, h: 608, role: 'image' },
        { slot: 'eyebrow', x: 664, y: 72, w: 552, h: 32, role: 'eyebrow', align: 'start' },
        { slot: 'title', x: 664, y: 112, w: 552, h: 112, role: 'h1', align: 'start' },
        { slot: 'body', x: 664, y: 240, w: 552, h: 400, role: 'body', align: 'start' },
      ],
    },
    {
      id: 'image-end', name: 'Image End', description: 'Text on the start side, media on the end side',
      slots: {
        eyebrow: { type: 'text', max: 60 },
        title: { type: 'text', required: true, max: 120 },
        body: { type: 'text', max: 600 },
        image: { type: 'image' },
      },
      regions: [
        { slot: 'eyebrow', x: 64, y: 72, w: 552, h: 32, role: 'eyebrow', align: 'start' },
        { slot: 'title', x: 64, y: 112, w: 552, h: 112, role: 'h1', align: 'start' },
        { slot: 'body', x: 64, y: 240, w: 552, h: 400, role: 'body', align: 'start' },
        { slot: 'image', x: 656, y: 56, w: 560, h: 608, role: 'image' },
      ],
    },
    {
      id: 'image-full', name: 'Image Full', description: 'Full-bleed image with overlaid title and subtitle',
      slots: {
        image: { type: 'image' },
        eyebrow: { type: 'text', max: 60 },
        title: { type: 'text', required: true, max: 120 },
        subtitle: { type: 'text', max: 200 },
      },
      regions: [
        { slot: 'image', x: 0, y: 0, w: 1280, h: 720, role: 'image', noMirror: true },
        { slot: 'eyebrow', x: 80, y: 420, w: 1120, h: 34, role: 'eyebrow', align: 'start' },
        { slot: 'title', x: 80, y: 462, w: 1120, h: 110, role: 'display', align: 'start' },
        { slot: 'subtitle', x: 80, y: 580, w: 1000, h: 72, role: 'h2', align: 'start' },
      ],
    },
    {
      id: 'cards', name: 'Cards', description: 'Title with 2 to 6 structured cards',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        subtitle: { type: 'text', max: 180 },
        cards: { type: 'cards', required: true, min: 2, max: 6 },
      },
      regions: [
        { slot: 'title', x: 64, y: 48, w: 1152, h: 80, role: 'h1', align: 'start' },
        { slot: 'subtitle', x: 64, y: 128, w: 1152, h: 40, role: 'caption', align: 'start' },
        { slot: 'cards', x: 64, y: 188, w: 1152, h: 472, role: 'cards' },
      ],
    },
    {
      id: 'comparison', name: 'Comparison', description: 'Side-by-side comparison columns',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        leftTitle: { type: 'text', required: true, max: 80 },
        leftBody: { type: 'text', required: true, max: 500 },
        rightTitle: { type: 'text', required: true, max: 80 },
        rightBody: { type: 'text', required: true, max: 500 },
      },
      regions: [
        { slot: 'title', x: 64, y: 48, w: 1152, h: 84, role: 'h1', align: 'start' },
        { slot: 'leftTitle', x: 64, y: 164, w: 556, h: 52, role: 'h2', align: 'start' },
        { slot: 'leftBody', x: 64, y: 224, w: 556, h: 432, role: 'body', align: 'start' },
        { slot: 'rightTitle', x: 660, y: 164, w: 556, h: 52, role: 'h2', align: 'start' },
        { slot: 'rightBody', x: 660, y: 224, w: 556, h: 432, role: 'body', align: 'start' },
      ],
    },
    {
      id: 'timeline', name: 'Timeline', description: 'Ordered horizontal timeline of 2 to 6 steps (never mirrored)',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        steps: { type: 'steps', required: true, min: 2, max: 6 },
      },
      regions: [
        { slot: 'title', x: 64, y: 48, w: 1152, h: 84, role: 'h1', align: 'start' },
        { slot: 'steps', x: 64, y: 200, w: 1152, h: 440, role: 'timeline', noMirror: true },
      ],
    },
    {
      id: 'chart-focus', name: 'Chart Focus', description: 'Chart with headline and takeaway (chart is never mirrored)',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        takeaway: { type: 'text', max: 240 },
        chart: { type: 'chart', required: true },
      },
      regions: [
        { slot: 'title', x: 64, y: 48, w: 1152, h: 76, role: 'h1', align: 'start' },
        { slot: 'takeaway', x: 64, y: 128, w: 1152, h: 48, role: 'caption', align: 'start' },
        { slot: 'chart', x: 64, y: 192, w: 1152, h: 468, role: 'chart', noMirror: true },
      ],
    },
    {
      id: 'table', name: 'Table', description: 'Structured data table with title and optional caption',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        caption: { type: 'text', max: 180 },
        table: { type: 'table', required: true },
      },
      regions: [
        { slot: 'title', x: 64, y: 48, w: 1152, h: 76, role: 'h1', align: 'start' },
        { slot: 'table', x: 64, y: 152, w: 1152, h: 460, role: 'table' },
        { slot: 'caption', x: 64, y: 628, w: 1152, h: 40, role: 'caption', align: 'start' },
      ],
    },
    {
      id: 'closing', name: 'Closing', description: 'Closing slide with call to action and contact details',
      slots: {
        title: { type: 'text', required: true, max: 120 },
        subtitle: { type: 'text', max: 200 },
        cta: { type: 'text', max: 120 },
        contact: { type: 'text', max: 160 },
      },
      regions: [
        { slot: 'title', x: 100, y: 200, w: 1080, h: 140, role: 'display', align: 'center' },
        { slot: 'subtitle', x: 140, y: 356, w: 1000, h: 84, role: 'h2', align: 'center' },
        { slot: 'cta', x: 340, y: 468, w: 600, h: 60, role: 'h2', align: 'center' },
        { slot: 'contact', x: 140, y: 564, w: 1000, h: 44, role: 'caption', align: 'center' },
      ],
    },
  ]
}

const BUILT_IN_MAP = new Map<string, LayoutDef>(builtInLayouts().map(l => [l.id, l]))

export function isV2Archetype(name: string, extra?: Record<string, LayoutDef>): boolean {
  if (extra && name in extra) return true
  return BUILT_IN_MAP.has(name)
}

export function lookupLayout(id: string, extra?: Record<string, LayoutDef>): LayoutDef | undefined {
  if (extra && id in extra) return extra[id]
  return BUILT_IN_MAP.get(id)
}

/** Validates a slide's slots map against a LayoutDef schema. */
export function validateSlots(layout: LayoutDef, slots: Record<string, unknown> = {}): string[] {
  const errs: string[] = []
  const allowed = Object.keys(layout.slots).sort()
  for (const k of Object.keys(slots)) {
    if (!(k in layout.slots)) {
      errs.push(`layout "${layout.id}": unknown slot "${k}" (allowed: ${allowed.join(', ')})`)
    }
  }
  for (const name of allowed) {
    const spec = layout.slots[name]
    const val = slots[name]
    if (val === undefined || val === null) {
      if (spec.required) {
        errs.push(`layout "${layout.id}": required slot "${name}" (${spec.type}) is missing`)
      }
      continue
    }
    if (spec.type === 'text') {
      if (typeof val !== 'string') {
        errs.push(`layout "${layout.id}": slot "${name}" must be a string`)
        continue
      }
      const n = Array.from(val.trim()).length
      if (spec.required && n === 0) {
        errs.push(`layout "${layout.id}": required slot "${name}" cannot be empty`)
      }
      if (spec.min && n < spec.min) {
        errs.push(`layout "${layout.id}": slot "${name}" length ${n} is below minimum ${spec.min}`)
      }
      if (spec.max && n > spec.max) {
        errs.push(`layout "${layout.id}": slot "${name}" length ${n} exceeds maximum ${spec.max}`)
      }
    } else if (spec.type === 'items' || spec.type === 'cards' || spec.type === 'steps' || spec.type === 'stats') {
      if (!Array.isArray(val)) {
        errs.push(`layout "${layout.id}": slot "${name}" must be an array`)
        continue
      }
      if (spec.min && val.length < spec.min) {
        errs.push(`layout "${layout.id}": slot "${name}" has ${val.length} items, minimum is ${spec.min}`)
      }
      if (spec.max && val.length > spec.max) {
        errs.push(`layout "${layout.id}": slot "${name}" has ${val.length} items, maximum is ${spec.max}`)
      }
    }
  }
  return errs
}

const round2 = (v: number) => Math.round(v * 100) / 100

/** Resolves a v2 declarative slide into concrete positioned elements. */
export function resolveLayout(deck: Deck, slide: Slide, extraLayouts?: Record<string, LayoutDef>): ResolvedElement[] {
  const [width] = dimensions(deck.settings.size)
  const scaleX = width / 1280
  const rt = resolveTheme(deck.settings.theme)
  const roles = resolveSlideVariant(deck, slide)
  const rtl = detectSlideRTL(slide)

  const def = lookupLayout(slide.layout, extraLayouts ?? deck.settings.layouts)
  if (!def) {
    return (slide.elements ?? []).map(el => ({ ...el, x: el.x ?? 0, y: el.y ?? 0, w: el.w ?? 0, h: el.h ?? 0 }))
  }

  const slots: Record<string, unknown> = { ...(slide.slots ?? {}) }
  if (def.id === 'agenda' && slots.items == null && slots.sections == null && deck.settings.sections?.length) {
    slots.items = deck.settings.sections.map(sec => sec.title)
  }
  if (def.id === 'agenda' && slots.items == null && slots.sections != null) {
    slots.items = slots.sections
  }

  const pinned: ResolvedElement[] = (slide.elements ?? [])
    .filter(el => el.pinned)
    .map(el => ({ ...el, x: el.x ?? 0, y: el.y ?? 0, w: el.w ?? 0, h: el.h ?? 0 }))

  const out: ResolvedElement[] = []
  const scale = rt.type.scale
  const mirror = (x: number, w: number, noMirror?: boolean) => {
    const sx = x * scaleX
    const sw = w * scaleX
    return rtl && !noMirror ? round2(width - (sx + sw)) : round2(sx)
  }
  const sw = (w: number) => round2(w * scaleX)

  for (const reg of def.regions ?? []) {
    const val = slots[reg.slot]
    const x = mirror(reg.x, reg.w, reg.noMirror)
    const w = sw(reg.w)

    switch (reg.role) {
      case 'image': {
        const { src, alt } = extractImageSlot(val)
        if (src) {
          out.push({
            id: reg.slot, type: 'image', placeholder: reg.slot,
            x, y: reg.y, w, h: reg.h,
            src, alt, fit: 'cover', frame: rt.motif.imageFrame, radius: rt.motif.radius,
          })
        } else if (def.id !== 'cover') {
          out.push(
            {
              id: `${reg.slot}-motif`, type: 'shape', shape: 'roundRect',
              x, y: reg.y, w, h: reg.h,
              radius: rt.motif.radius, shadow: rt.motif.shadow,
              style: { fill: roles.surfaceAlt, stroke: roles.primary, strokeWidth: 1 },
            },
            {
              id: `${reg.slot}-icon`, type: 'icon', icon: 'image',
              x: round2(x + w / 2 - 24), y: round2(reg.y + reg.h / 2 - 24), w: 48, h: 48,
              style: { color: roles.muted },
            },
          )
        }
        break
      }
      case 'cards': {
        if (Array.isArray(val) && val.length) {
          out.push(...resolveCards(val, reg, width, scaleX, rtl, roles, rt))
        }
        break
      }
      case 'timeline': {
        if (Array.isArray(val) && val.length) {
          out.push(...resolveTimeline(val, reg, scaleX, roles, rt))
        }
        break
      }
      case 'chart': {
        const ch = extractChartSlot(val)
        if (ch) {
          out.push({ id: reg.slot, type: 'chart', placeholder: reg.slot, x, y: reg.y, w, h: reg.h, chart: ch })
        }
        break
      }
      case 'table': {
        const tbl = extractTableSlot(val)
        if (tbl?.length) {
          out.push({ id: reg.slot, type: 'table', placeholder: reg.slot, x, y: reg.y, w, h: reg.h, table: tbl })
        }
        break
      }
      default: {
        const text = extractTextSlot(val)
        if (!text) break
        out.push({
          id: reg.slot, type: 'text', placeholder: reg.slot,
          x, y: reg.y, w, h: reg.h,
          text, style: styleForRole(reg.role ?? 'body', reg.align ?? 'start', roles, scale),
        })
      }
    }
  }

  if ((!slide.slots || !Object.keys(slide.slots).length) && !out.length) {
    out.push(...(slide.elements ?? []).map(el => ({ ...el, x: el.x ?? 0, y: el.y ?? 0, w: el.w ?? 0, h: el.h ?? 0 })))
  } else {
    out.push(...pinned)
  }
  return out
}

function resolveCards(
  cards: unknown[], reg: LayoutRegion, canvasW: number, scaleX: number, rtl: boolean,
  roles: ResolvedRoles, rt: ResolvedTheme,
): ResolvedElement[] {
  const n = cards.length
  const cols = n > 3 ? Math.floor((n + 1) / 2) : n
  const rows = n > 3 ? 2 : 1
  const gap = 24 * scaleX
  const totalW = reg.w * scaleX
  const cardW = (totalW - gap * (cols - 1)) / cols
  const cardH = (reg.h - 24 * (rows - 1)) / rows
  const startX = reg.x * scaleX

  const out: ResolvedElement[] = []
  cards.forEach((item, i) => {
    const r = Math.floor(i / cols)
    const c = i % cols
    let cx = startX + c * (cardW + gap)
    if (rtl) cx = canvasW - (cx + cardW)
    const cy = reg.y + r * (cardH + 24)
    cx = round2(cx)
    const cw = round2(cardW)
    const ch = round2(cardH)

    const cardStyle: Style = rt.motif.card === 'outline'
      ? { fill: roles.surface, stroke: roles.muted, strokeWidth: 1.5 }
      : { fill: roles.surfaceAlt }

    out.push({
      id: `card-${i + 1}-bg`, type: 'shape', shape: 'roundRect',
      x: cx, y: cy, w: cw, h: ch, radius: rt.motif.radius, shadow: rt.motif.shadow,
      style: cardStyle,
    })

    const m = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>
    let title = typeof m.title === 'string' ? m.title : ''
    const body = typeof m.body === 'string' ? m.body : ''
    const icon = typeof m.icon === 'string' ? m.icon : ''
    if (!title && !body && typeof item === 'string') title = item

    const pad = 20
    let topY = cy + pad
    if (icon) {
      const ix = rtl ? cx + cw - pad - 28 : cx + pad
      out.push({
        id: `card-${i + 1}-icon`, type: 'icon', icon,
        x: round2(ix), y: topY, w: 28, h: 28,
        style: { color: roles.primary },
      })
      topY += 40
    }
    if (title) {
      out.push({
        id: `card-${i + 1}-title`, type: 'text',
        x: cx + pad, y: topY, w: cw - 2 * pad, h: 40,
        text: title,
        style: { fontSize: rt.type.scale.h2 - 4, bold: true, color: roles.onSurface, align: 'start' },
      })
      topY += 46
    }
    if (body) {
      out.push({
        id: `card-${i + 1}-body`, type: 'text',
        x: cx + pad, y: topY, w: cw - 2 * pad, h: Math.max(40, cy + ch - topY - pad),
        text: body,
        style: { fontSize: rt.type.scale.body - 2, color: roles.muted, align: 'start' },
      })
    }
  })
  return out
}

function resolveTimeline(
  steps: unknown[], reg: LayoutRegion, scaleX: number, roles: ResolvedRoles, rt: ResolvedTheme,
): ResolvedElement[] {
  const n = steps.length
  const totalW = reg.w * scaleX
  const startX = reg.x * scaleX
  const stepW = totalW / n
  const lineY = reg.y + 64

  const out: ResolvedElement[] = [
    {
      id: 'timeline-axis', type: 'line',
      x: round2(startX), y: lineY, w: round2(totalW), h: 0,
      style: { stroke: roles.primary, strokeWidth: 3 },
    },
  ]
  steps.forEach((item, i) => {
    const sx = startX + i * stepW
    const cx = sx + stepW / 2
    const m = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>
    const date = typeof m.date === 'string' ? m.date : ''
    let title = typeof m.title === 'string' ? m.title : ''
    const detail = typeof m.detail === 'string' ? m.detail : ''
    if (!title && typeof item === 'string') title = item

    out.push({
      id: `step-${i + 1}-dot`, type: 'shape', shape: 'ellipse',
      x: round2(cx - 10), y: lineY - 10, w: 20, h: 20,
      style: { fill: roles.primary },
    })
    if (date) {
      out.push({
        id: `step-${i + 1}-date`, type: 'text',
        x: round2(sx + 8), y: reg.y, w: round2(stepW - 16), h: 36,
        text: date,
        style: { fontSize: rt.type.scale.caption, bold: true, color: roles.primary, align: 'center' },
      })
    }
    if (title) {
      out.push({
        id: `step-${i + 1}-title`, type: 'text',
        x: round2(sx + 8), y: lineY + 28, w: round2(stepW - 16), h: 48,
        text: title,
        style: { fontSize: rt.type.scale.body, bold: true, color: roles.onSurface, align: 'center' },
      })
    }
    if (detail) {
      out.push({
        id: `step-${i + 1}-detail`, type: 'text',
        x: round2(sx + 8), y: lineY + 84, w: round2(stepW - 16), h: 180,
        text: detail,
        style: { fontSize: rt.type.scale.caption + 2, color: roles.muted, align: 'center' },
      })
    }
  })
  return out
}

function styleForRole(role: string, align: string, roles: ResolvedRoles, scale: Required<TypeScale>): Style {
  const a = align || 'start'
  switch (role) {
    case 'display': return { fontSize: scale.display, bold: true, color: roles.onSurface, align: a }
    case 'h1': return { fontSize: scale.h1, bold: true, color: roles.onSurface, align: a }
    case 'h2': return { fontSize: scale.h2, bold: true, color: roles.onSurface, align: a }
    case 'eyebrow': return { fontSize: scale.caption, bold: true, color: roles.primary, align: a }
    case 'caption': return { fontSize: scale.caption, color: roles.muted, align: a }
    default: return { fontSize: scale.body, color: roles.onSurface, align: a }
  }
}

export function detectSlideRTL(slide: Slide): boolean {
  const title = slideTitle(slide)
  if (title && (hasThaana(title) || isRTL(title))) return true
  if (slide.slots) {
    for (const v of Object.values(slide.slots)) {
      if (typeof v === 'string' && hasThaana(v)) return true
    }
  }
  for (const el of slide.elements ?? []) {
    if (el.type === 'text' && el.text && hasThaana(el.text)) return true
  }
  return false
}

function extractTextSlot(v: unknown): string {
  if (typeof v === 'string') return v
  if (Array.isArray(v)) {
    const lines: string[] = []
    v.forEach((item, i) => {
      if (typeof item === 'string') {
        lines.push(`${i + 1}. ${item}`)
      } else if (item && typeof item === 'object') {
        const m = item as Record<string, unknown>
        const title = typeof m.title === 'string' ? m.title : ''
        const detail = typeof m.detail === 'string' ? m.detail : ''
        if (detail) lines.push(`${i + 1}. **${title}** — ${detail}`)
        else if (title) lines.push(`${i + 1}. ${title}`)
      }
    })
    return lines.join('\n')
  }
  return ''
}

function extractImageSlot(v: unknown): { src: string; alt: string } {
  if (typeof v === 'string') return { src: v, alt: '' }
  if (v && typeof v === 'object') {
    const m = v as Record<string, unknown>
    return { src: typeof m.src === 'string' ? m.src : '', alt: typeof m.alt === 'string' ? m.alt : '' }
  }
  return { src: '', alt: '' }
}

function extractChartSlot(v: unknown): Chart | undefined {
  if (!v || typeof v !== 'object') return undefined
  const c = v as Partial<Chart>
  if (!c.type) return undefined
  return { type: c.type, title: c.title, labels: c.labels ?? [], series: c.series ?? [] }
}

function extractTableSlot(v: unknown): string[][] | undefined {
  if (!Array.isArray(v)) return undefined
  return v.map(row => Array.isArray(row) ? row.map(cell => String(cell ?? '')) : [])
}
