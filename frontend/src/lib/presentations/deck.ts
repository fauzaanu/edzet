// The deck model and its portable Markdown format. This mirrors
// internal/presentations/{deck,markdown,ops,text}.go byte for byte; both sides
// are tested against internal/presentations/testdata/deck.md.

export const LAYOUTS = ['title', 'title-content', 'two-column', 'section', 'blank'] as const
export type LayoutName = (typeof LAYOUTS)[number]
export const LAYOUT_LABELS: Record<string, string> = {
  'title': 'Title', 'title-content': 'Title and Content', 'two-column': 'Two Column', 'section': 'Section Header', 'blank': 'Blank',
}

export type ElementType = 'text' | 'image' | 'shape' | 'line' | 'table' | 'chart' | 'audio' | 'video'
export type SlideSize = '16:9' | '4:3'
export type TransitionType = 'none' | 'fade' | 'slide'
export type Advance = 'click' | 'delay' | 'media'

export interface Theme {
  name?: string
  background: string
  text: string
  accent: string
  accent2?: string
  headingFont?: string
  bodyFont?: string
}
export interface Transition { type: TransitionType | string; durationMs?: number; advance?: Advance | string; delaySeconds?: number }
export interface Style {
  fontFamily?: string; fontSize?: number; bold?: boolean; italic?: boolean; align?: string
  color?: string; fill?: string; stroke?: string; strokeWidth?: number
}
export interface Series { name: string; values: number[] }
export interface Chart { type: 'bar' | 'line' | 'pie' | string; title?: string; labels: string[]; series: Series[] }
export interface SlideElement {
  id: string; type: ElementType | string; placeholder?: string
  x?: number; y?: number; w?: number; h?: number
  shape?: string; style?: Style; chart?: Chart; text?: string; src?: string; alt?: string; table?: string[][]
}
export interface Master { name?: string; background?: string; elements: SlideElement[] }
export interface Settings { size: SlideSize | string; theme: Theme; transition: Transition; masters: Record<string, Master> }
export interface Slide {
  id: string; layout: string; background?: string; hidden?: boolean; transition?: Transition
  elements: SlideElement[]; notes: string
}
export interface Deck { settings: Settings; slides: Slide[] }

export const MAX_SLIDES = 500

export function dimensions(size: string): [number, number] {
  return size === '4:3' ? [960, 720] : [1280, 720]
}

export function newId() {
  const bytes = new Uint8Array(5)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
}

export const defaultTheme = (): Theme => ({ name: 'Edzet', background: '#ffffff', text: '#1f2328', accent: '#0f766e', accent2: '#b45309' })

function placeholder(name: string, x: number, y: number, w: number, h: number, fontSize: number, bold: boolean, align: string): SlideElement {
  return { id: name, type: 'text', placeholder: name, x, y, w, h, style: { fontSize, bold, align } }
}

export function defaultMasters(size: string): Record<string, Master> {
  const s = dimensions(size)[0] / 1280
  const m = (name: string, ...elements: SlideElement[]): Master =>
    ({ name, elements: elements.map(el => ({ ...el, x: (el.x ?? 0) * s, w: (el.w ?? 0) * s })) })
  return {
    'title': m('Title', placeholder('title', 80, 220, 1120, 150, 56, true, 'center'), placeholder('subtitle', 80, 390, 1120, 90, 28, false, 'center')),
    'title-content': m('Title and Content', placeholder('title', 64, 40, 1152, 110, 40, true, 'start'), placeholder('body', 64, 170, 1152, 500, 26, false, 'start')),
    'two-column': m('Two Column', placeholder('title', 64, 40, 1152, 110, 40, true, 'start'),
      placeholder('left', 64, 170, 560, 500, 24, false, 'start'), placeholder('right', 656, 170, 560, 500, 24, false, 'start')),
    'section': m('Section Header', placeholder('title', 80, 250, 1120, 130, 50, true, 'start'), placeholder('subtitle', 80, 390, 1120, 70, 24, false, 'start')),
    'blank': m('Blank'),
  }
}

export function defaultSettings(size = '16:9'): Settings {
  const s = size === '4:3' ? '4:3' : '16:9'
  return { size: s, theme: defaultTheme(), transition: { type: 'none', advance: 'click' }, masters: defaultMasters(s) }
}

/** Fills in missing settings and gives slides and elements unique IDs. */
export function normalize(deck: Deck) {
  const s = deck.settings
  if (s.size !== '4:3') s.size = '16:9'
  const defaults = defaultSettings(s.size)
  s.theme ??= defaultTheme()
  s.theme.background ||= defaults.theme.background
  s.theme.text ||= defaults.theme.text
  s.theme.accent ||= defaults.theme.accent
  s.transition ??= { type: 'none' }
  s.transition.type ||= 'none'
  s.transition.advance ||= 'click'
  s.masters ??= {}
  for (const [name, master] of Object.entries(defaults.masters)) s.masters[name] ??= master
  for (const master of Object.values(s.masters)) master.elements ??= []
  const seen = new Set<string>()
  for (const slide of deck.slides) {
    if (!slide.id || seen.has(slide.id)) slide.id = newId()
    seen.add(slide.id)
    if (!s.masters[slide.layout]) slide.layout = 'title-content'
    slide.elements ??= []
    slide.notes ??= ''
    const ids = new Set<string>()
    for (const el of slide.elements) {
      if (!el.id || ids.has(el.id)) el.id = newId()
      ids.add(el.id)
      el.type ||= 'text'
    }
  }
}

export function newSlide(deck: Deck, layout: string): Slide {
  let master = deck.settings.masters[layout]
  if (!master) {
    layout = 'title-content'
    master = deck.settings.masters[layout]
  }
  return {
    id: newId(), layout, notes: '',
    elements: (master?.elements ?? []).filter(el => el.placeholder).map(el => ({ id: el.placeholder!, type: 'text', placeholder: el.placeholder })),
  }
}

export function mergeStyle(base?: Style, own?: Style): Style | undefined {
  if (!base) return own
  const merged: Style = { ...base }
  if (!own) return merged
  if (own.fontFamily) merged.fontFamily = own.fontFamily
  if (own.fontSize) merged.fontSize = own.fontSize
  merged.bold = !!(merged.bold || own.bold)
  merged.italic = !!(merged.italic || own.italic)
  for (const key of ['align', 'color', 'fill', 'stroke'] as const) if (own[key]) merged[key] = own[key]
  if (own.strokeWidth) merged.strokeWidth = own.strokeWidth
  return merged
}

export interface ResolvedElement extends SlideElement { x: number; y: number; w: number; h: number; master?: boolean }

/**
 * The elements to draw for a slide: master decorations first, then the
 * slide's own, with placeholders taking position and style from the master
 * unless the slide sets them.
 */
export function resolved(deck: Deck, slide: Slide): ResolvedElement[] {
  const master = deck.settings.masters[slide.layout]
  const out: ResolvedElement[] = []
  const byName = new Map<string, SlideElement>()
  for (const el of master?.elements ?? []) {
    if (el.placeholder) byName.set(el.placeholder, el)
    else out.push({ ...el, x: el.x ?? 0, y: el.y ?? 0, w: el.w ?? 0, h: el.h ?? 0, master: true })
  }
  const [width, height] = dimensions(deck.settings.size)
  for (const own of slide.elements) {
    const el: ResolvedElement = { ...own, x: own.x ?? 0, y: own.y ?? 0, w: own.w ?? 0, h: own.h ?? 0 }
    const base = own.placeholder ? byName.get(own.placeholder) : undefined
    if (base) {
      if (!el.w && !el.h) Object.assign(el, { x: base.x ?? 0, y: base.y ?? 0, w: base.w ?? 0, h: base.h ?? 0 })
      el.style = mergeStyle(base.style, own.style)
    }
    if (!el.w || !el.h) Object.assign(el, { x: width * 0.05, y: height * 0.2, w: width * 0.9, h: height * 0.7 })
    out.push(el)
  }
  return out
}

function firstLine(text: string) {
  return (text.trim().split('\n')[0] ?? '').replace(/^[#\-*0-9. ]+/, '').trim()
}

export function slideTitle(slide: Slide) {
  const title = slide.elements.find(el => el.placeholder === 'title')
  if (title) return firstLine(title.text ?? '')
  const text = slide.elements.find(el => el.type === 'text' && (el.text ?? '').trim())
  return text ? firstLine(text.text ?? '') : ''
}

export function setPlaceholder(slide: Slide, name: string, text: string) {
  text = trimNewlines(text)
  const el = slide.elements.find(item => item.placeholder === name)
  if (el) el.text = text
  else slide.elements.push({ id: name, type: 'text', placeholder: name, text })
}

// ---- plugin view of a slide ----

/** A slide as plugins see it: its text, never its geometry or styling. */
export function describeSlide(slide: Slide, index: number) {
  return {
    id: slide.id, index, layout: slide.layout, title: slideTitle(slide), notes: slide.notes ?? '', hidden: !!slide.hidden,
    elements: slide.elements.map(el => ({ id: el.id, type: String(el.type),
      ...(el.placeholder ? { placeholder: el.placeholder } : {}), ...(typeof el.text === 'string' ? { text: el.text } : {}) })),
  }
}

/** Applies a plugin's text changes to a slide. Unknown placeholders and non-text elements are left alone. */
export function patchSlide(slide: Slide, patch: { title?: unknown; body?: unknown; notes?: unknown; hidden?: unknown; text?: unknown }) {
  const text = (value: unknown) => (typeof value === 'string' ? value.replace(/\r\n?/g, '\n').slice(0, 100_000) : null)
  const title = text(patch.title)
  if (title !== null) setPlaceholder(slide, 'title', title)
  const body = text(patch.body)
  if (body !== null) {
    // The body goes to the layout's main text placeholder, or to a new one.
    const target = ['body', 'left', 'subtitle'].find(name => slide.elements.some(el => el.placeholder === name)) ?? 'body'
    setPlaceholder(slide, target, body)
  }
  const notes = text(patch.notes)
  if (notes !== null) slide.notes = notes
  if (typeof patch.hidden === 'boolean') slide.hidden = patch.hidden || undefined
  if (patch.text && typeof patch.text === 'object' && !Array.isArray(patch.text)) {
    for (const [name, value] of Object.entries(patch.text as Record<string, unknown>)) {
      const next = text(value)
      if (next === null) continue
      const el = slide.elements.find(item => item.placeholder === name) ?? slide.elements.find(item => item.id === name)
      if (el && (el.type === 'text' || el.placeholder)) el.text = trimNewlines(next)
    }
  }
}

// ---- operations ----

export function insertSlide(deck: Deck, slide: Slide, position = -1) {
  if (deck.slides.length >= MAX_SLIDES) throw new Error(`a deck holds at most ${MAX_SLIDES} slides`)
  if (position < 0 || position > deck.slides.length) position = deck.slides.length
  if (!slide.id || deck.slides.some(item => item.id === slide.id)) slide.id = newId()
  deck.slides.splice(position, 0, slide)
  normalize(deck)
  return position
}

export function duplicateSlide(deck: Deck, index: number) {
  const source = deck.slides[index]
  if (!source) throw new Error('slide index out of range')
  const copy: Slide = JSON.parse(JSON.stringify(source))
  copy.id = ''
  return insertSlide(deck, copy, index + 1)
}

export function deleteSlide(deck: Deck, index: number) {
  if (!deck.slides[index]) throw new Error('slide index out of range')
  deck.slides.splice(index, 1)
}

/** Moves the slide at from to position to (both 0-based). */
export function moveSlide(deck: Deck, from: number, to: number) {
  if (!deck.slides[from]) return from
  to = Math.max(0, Math.min(deck.slides.length - 1, to))
  const [slide] = deck.slides.splice(from, 1)
  deck.slides.splice(to, 0, slide)
  return to
}

export function setSize(deck: Deck, size: string) {
  const next = size === '4:3' ? '4:3' : '16:9'
  if (next === deck.settings.size) return
  const ratio = dimensions(next)[0] / dimensions(deck.settings.size)[0]
  const scale = (elements: SlideElement[]) => {
    for (const el of elements) {
      if (el.x) el.x *= ratio
      if (el.w) el.w *= ratio
    }
  }
  for (const master of Object.values(deck.settings.masters)) scale(master.elements)
  for (const slide of deck.slides) scale(slide.elements)
  deck.settings.size = next
}

// ---- Markdown format ----

const deckPrefix = '<!-- edzet:deck '
const slidePrefix = '<!-- slide '
const elPrefix = '<!-- el '
const notesOpen = '<!-- notes'
const commentEnd = ' -->'

const trimNewlines = (text: string) => text.replace(/^\n+|\n+$/g, '')
const trimRightSpace = (text: string) => text.replace(/[ \t]+$/, '')

/** JSON the way Go's encoding/json writes it, so both sides store the same bytes. */
export function goJSON(value: unknown) {
  return JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))
}

function clean<T extends object>(entries: [string, unknown, boolean?][]): T {
  const out: Record<string, unknown> = {}
  for (const [key, value, keep] of entries) {
    if (keep || !(value === undefined || value === null || value === '' || value === 0 || value === false ||
        (Array.isArray(value) && value.length === 0))) out[key] = value
  }
  return out as T
}

const styleJSON = (s?: Style) => s && clean<Style>([['fontFamily', s.fontFamily], ['fontSize', s.fontSize], ['bold', s.bold], ['italic', s.italic],
  ['align', s.align], ['color', s.color], ['fill', s.fill], ['stroke', s.stroke], ['strokeWidth', s.strokeWidth]])
const chartJSON = (c?: Chart) => c && clean<Chart>([['type', c.type ?? '', true], ['title', c.title], ['labels', c.labels ?? null, true],
  ['series', (c.series ?? null)?.map(s => ({ name: s.name ?? '', values: s.values ?? null })) ?? null, true]])
const transitionJSON = (t?: Transition) => t && clean<Transition>([['type', t.type ?? '', true], ['durationMs', t.durationMs], ['advance', t.advance], ['delaySeconds', t.delaySeconds]])

function elementJSON(el: SlideElement, header: boolean) {
  return clean<SlideElement>([['id', el.id ?? '', true], ['type', el.type ?? '', true], ['placeholder', el.placeholder],
    ['x', el.x], ['y', el.y], ['w', el.w], ['h', el.h], ['shape', el.shape], ['style', styleJSON(el.style)], ['chart', chartJSON(el.chart)],
    ...(header ? [] : [['text', el.text], ['src', el.src], ['alt', el.alt], ['table', el.table]] as [string, unknown][])])
}

function settingsJSON(s: Settings) {
  const masters: Record<string, unknown> = {}
  for (const name of Object.keys(s.masters ?? {}).sort()) {
    const m = s.masters[name]
    masters[name] = clean([['name', m.name], ['background', m.background], ['elements', (m.elements ?? null)?.map(el => elementJSON(el, false)) ?? null, true]])
  }
  const t = s.theme
  return clean([['size', s.size ?? '', true],
    ['theme', clean([['name', t.name], ['background', t.background ?? '', true], ['text', t.text ?? '', true], ['accent', t.accent ?? '', true],
      ['accent2', t.accent2], ['headingFont', t.headingFont], ['bodyFont', t.bodyFont]]), true],
    ['transition', transitionJSON(s.transition), true],
    ['masters', Object.keys(masters).length ? masters : undefined]])
}

export function isDeckBody(body: string) { return body.startsWith(deckPrefix) }

export function splitBody(body: string): { settings: Settings; slides: string } {
  if (!isDeckBody(body)) return { settings: defaultSettings(), slides: body }
  const newline = body.indexOf('\n')
  let line = newline < 0 ? body : body.slice(0, newline)
  const rest = newline < 0 ? '' : body.slice(newline + 1)
  line = line.replace(/\r$/, '')
  if (line.endsWith(commentEnd)) line = line.slice(0, -commentEnd.length)
  const settings = JSON.parse(line.slice(deckPrefix.length)) as Settings
  return { settings, slides: rest.replace(/^[\r\n]+/, '') }
}

export function joinBody(settings: Settings, slides: string) {
  return deckPrefix + goJSON(settingsJSON(settings)) + commentEnd + '\n\n' + slides.replace(/^[\r\n]+/, '')
}

function isMarker(line: string) {
  const trimmed = trimRightSpace(line)
  return trimmed === '---' || trimmed === '-->' || line.startsWith(slidePrefix) || line.startsWith(elPrefix) ||
    line.startsWith(notesOpen) || line.startsWith(deckPrefix)
}

function escapeLines(text: string) {
  return text.split('\n').map(line => isMarker(line.replace(/^\\+/, '')) ? '\\' + line : line).join('\n')
}

function unescapeLine(line: string) {
  return line.startsWith('\\') && isMarker(line.replace(/^\\+/, '')) ? line.slice(1) : line
}

const mediaPattern = /^!\[((?:\\.|[^\]\\])*)\]\((<[^<>\n]*>|[^()\s]*)\)$/
const escapeAlt = (alt: string) => alt.replace(/\\/g, '\\\\').replace(/]/g, '\\]').replace(/\n/g, ' ')
const unescapeAlt = (alt: string) => alt.replace(/\\]/g, ']').replace(/\\\\/g, '\\')

function elementContent(el: SlideElement) {
  switch (el.type) {
    case 'image': case 'audio': case 'video': {
      if (!el.src) return trimNewlines(el.text ?? '')
      const src = /[ ()]/.test(el.src) ? `<${el.src}>` : el.src
      return `![${escapeAlt(el.alt ?? '')}](${src})`
    }
    case 'table': return formatTable(el.table ?? [])
    case 'chart': return ''
    default: return trimNewlines(el.text ?? '')
  }
}

function setContent(el: SlideElement, content: string) {
  switch (el.type) {
    case 'image': case 'audio': case 'video': {
      const match = mediaPattern.exec(content.trim())
      if (match) {
        el.alt = unescapeAlt(match[1])
        el.src = match[2].replace(/^</, '').replace(/>$/, '')
        if (!el.alt) delete el.alt
      } else if (content) el.text = content
      return
    }
    case 'table': el.table = parseTable(content); return
    case 'chart': return
    default: if (content) el.text = content
  }
}

export function formatTable(rows: string[][]) {
  const columns = Math.max(0, ...rows.map(row => row.length))
  if (!rows.length || !columns) return ''
  const cell = (value: string) => value.replace(/\\/g, '\\\\').replace(/\|/g, '\\|').replace(/\r\n|\n/g, '<br>')
  const lines: string[] = []
  rows.forEach((row, i) => {
    lines.push('|' + Array.from({ length: columns }, (_, c) => ' ' + cell(row[c] ?? '') + ' |').join(''))
    if (i === 0) lines.push('|' + ' --- |'.repeat(columns))
  })
  return lines.join('\n')
}

function splitRow(line: string) {
  line = line.replace(/^\|/, '')
  const cells: string[] = []
  let cell = ''
  for (let i = 0; i < line.length; i++) {
    if (line[i] === '\\' && (line[i + 1] === '|' || line[i + 1] === '\\')) {
      cell += line[++i]
    } else if (line[i] === '|') {
      cells.push(cell)
      cell = ''
    } else cell += line[i]
  }
  if (cell.trim()) cells.push(cell)
  return cells.map(value => value.replace(/^ /, '').replace(/ $/, '').replaceAll('<br>', '\n'))
}

export function parseTable(content: string) {
  const rows: string[][] = []
  content.split('\n').forEach((raw, i) => {
    const line = raw.trim()
    if (!line.startsWith('|')) return
    if (i === 1 && !line.replace(/[|\-: ]/g, '')) return
    rows.push(splitRow(line))
  })
  return rows
}

function decodeComment<T>(line: string, prefix: string): T {
  const payload = trimRightSpace(line.slice(prefix.length)).replace(/\r$/, '').replace(/-->$/, '').trim()
  return JSON.parse(payload) as T
}

function parseSlide(lines: string[]): Slide {
  const slide: Slide = { id: '', layout: '', elements: [], notes: '' }
  let current: SlideElement | null = null
  let content: string[] = []
  const loose: string[] = []
  const finish = () => {
    if (current) {
      setContent(current, trimNewlines(content.join('\n')))
      slide.elements.push(current)
    }
    current = null
    content = []
  }
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (line.startsWith(slidePrefix)) {
      finish()
      const meta = decodeComment<Partial<Slide>>(line, slidePrefix)
      slide.id = meta.id ?? ''
      slide.layout = meta.layout ?? ''
      if (meta.background) slide.background = meta.background
      if (meta.hidden) slide.hidden = true
      if (meta.transition) slide.transition = meta.transition
    } else if (line.startsWith(elPrefix)) {
      finish()
      current = decodeComment<SlideElement>(line, elPrefix)
    } else if (line.startsWith(notesOpen)) {
      finish()
      const notes: string[] = []
      let first = line.slice(notesOpen.length)
      const closed = trimRightSpace(first).endsWith('-->')
      if (closed) first = trimRightSpace(first).slice(0, -3)
      if (first.trim()) notes.push(first.trim())
      while (!closed && i + 1 < lines.length) {
        i++
        if (trimRightSpace(lines[i]) === '-->') break
        notes.push(unescapeLine(lines[i]))
      }
      slide.notes = trimNewlines(notes.join('\n')).replaceAll('--&gt;', '-->')
    } else if (current) {
      content.push(unescapeLine(line))
    } else {
      loose.push(unescapeLine(line))
    }
  }
  finish()
  const text = trimNewlines(loose.join('\n'))
  if (text) {
    const plain = !slide.layout
    const looseLines = text.split('\n')
    let extra: SlideElement[]
    if (plain && looseLines[0].startsWith('# ')) {
      const rest = trimNewlines(looseLines.slice(1).join('\n'))
      extra = [{ id: 'title', type: 'text', placeholder: 'title', text: looseLines[0].slice(2) }]
      if (rest) extra.push({ id: 'body', type: 'text', placeholder: 'body', text: rest })
    } else extra = [{ id: 'body', type: 'text', placeholder: 'body', text }]
    slide.elements = [...extra, ...slide.elements]
    if (plain) slide.layout = 'title-content'
  }
  return slide
}

/** Reads a stored presentation body. Plain Marp Markdown opens too. */
export function parse(body: string): Deck {
  const { settings, slides } = splitBody(body)
  const deck: Deck = { settings, slides: [] }
  normalize(deck)
  let chunk: string[] = []
  const flush = () => {
    if (chunk.join('').trim()) deck.slides.push(parseSlide(chunk))
    chunk = []
  }
  let inNotes = false
  for (const line of slides.replaceAll('\r\n', '\n').split('\n')) {
    const trimmed = trimRightSpace(line)
    if (inNotes) inNotes = trimmed !== '-->'
    else if (line.startsWith(notesOpen)) inNotes = !trimmed.endsWith('-->')
    else if (trimmed === '---') {
      flush()
      continue
    }
    chunk.push(line)
  }
  flush()
  normalize(deck)
  return deck
}

/** Writes a deck in the stored body format. serialize(parse(x)) === x for bodies it wrote. */
export function serialize(deck: Deck) {
  const parts: string[] = []
  deck.slides.forEach((slide, i) => {
    if (i > 0) parts.push('\n---\n\n')
    const meta = clean([['id', slide.id ?? '', true], ['layout', slide.layout ?? '', true], ['background', slide.background],
      ['hidden', slide.hidden], ['transition', transitionJSON(slide.transition)]])
    parts.push(slidePrefix + goJSON(meta) + commentEnd + '\n')
    for (const el of slide.elements) {
      parts.push('\n' + elPrefix + goJSON(elementJSON(el, true)) + commentEnd + '\n')
      const content = elementContent(el)
      if (content) parts.push(escapeLines(content) + '\n')
    }
    const notes = trimNewlines(slide.notes ?? '')
    if (notes) parts.push('\n' + notesOpen + '\n' + escapeLines(notes.replaceAll('-->', '--&gt;')) + '\n-->\n')
  })
  return joinBody(deck.settings, parts.join(''))
}

// ---- text ----

export interface Run { text: string; bold?: boolean; italic?: boolean }
export interface Paragraph { heading: number; list: '' | 'bullet' | 'number'; level: number; runs: Run[]; number?: number }

const RTL_LETTER = /[֐-׿؀-ۿݐ-ݿހ-޿ࢠ-ࣿיִ-﷿ﹰ-﻿]/u

export function isRTL(text: string) {
  for (const ch of text) {
    if (RTL_LETTER.test(ch)) return true
    if (/\p{L}/u.test(ch)) return false
  }
  return false
}

export function runs(line: string): Run[] {
  const out: Run[] = []
  let text = ''
  let bold = false, italic = false
  const emit = () => {
    if (text) out.push({ text, ...(bold && { bold }), ...(italic && { italic }) })
    text = ''
  }
  const word = (c?: string) => !!c && /[\w]/.test(c)
  for (let i = 0; i < line.length; i++) {
    const c = line[i]
    if (c === '\\' && i + 1 < line.length && '\\*_`[]#-+.!|'.includes(line[i + 1])) {
      text += line[++i]
    } else if ((c === '*' || c === '_') && line[i + 1] === c && (bold || line.slice(i + 2).includes(c + c))) {
      emit()
      bold = !bold
      i++
    } else if ((c === '*' || c === '_') && (italic || line.slice(i + 1).includes(c)) && !(c === '_' && word(line[i - 1]) && word(line[i + 1]))) {
      emit()
      italic = !italic
    } else text += c
  }
  emit()
  return out
}

/** Reads a text element's Markdown into paragraphs with list numbering. */
export function paragraphs(text: string): Paragraph[] {
  const out: Paragraph[] = []
  const counters: number[] = []
  for (const raw of (text ?? '').replaceAll('\r\n', '\n').split('\n')) {
    if (!raw.trim()) continue
    const indent = raw.length - raw.replace(/^[ \t]+/, '').length
    let line = raw.trim()
    const p: Paragraph = { heading: 0, list: '', level: Math.min(Math.floor(indent / 2), 8), runs: [] }
    const heading = /^(#{1,6}) (.*)$/.exec(line)
    const bullet = /^[-*+] (.*)$/.exec(line)
    const number = /^(\d{1,3})[.)] (.*)$/.exec(line)
    if (heading) { p.heading = heading[1].length; line = heading[2].trim() }
    else if (bullet) { p.list = 'bullet'; line = bullet[1].trim() }
    else if (number) { p.list = 'number'; line = number[2].trim() }
    counters.length = p.level + 1
    if (p.list === 'number') p.number = counters[p.level] = (counters[p.level] ?? 0) + 1
    else counters[p.level] = 0
    p.runs = runs(line)
    out.push(p)
  }
  return out
}

/** Rewrites the line(s) touched by a selection, e.g. to toggle a list. */
export function mapLines(text: string, start: number, end: number, map: (line: string) => string) {
  const from = text.lastIndexOf('\n', Math.max(0, start - 1)) + 1
  let to = text.indexOf('\n', end)
  if (to < 0) to = text.length
  const block = text.slice(from, to).split('\n').map(map).join('\n')
  return { text: text.slice(0, from) + block + text.slice(to), start: from, end: from + block.length }
}

export function toggleList(line: string, kind: 'bullet' | 'number') {
  const indent = /^\s*/.exec(line)![0]
  const rest = line.slice(indent.length)
  if (kind === 'bullet') return /^[-*+] /.test(rest) ? indent + rest.slice(2) : indent + '- ' + rest.replace(/^\d{1,3}[.)] /, '')
  return /^\d{1,3}[.)] /.test(rest) ? indent + rest.replace(/^\d{1,3}[.)] /, '') : indent + '1. ' + rest.replace(/^[-*+] /, '')
}

export function indentLine(line: string, delta: 1 | -1) {
  return delta > 0 ? '  ' + line : line.replace(/^ {1,2}/, '')
}

/**
 * Where an element's text sits in a stored body, for inline AI actions that
 * edit the body directly. Returns null when the slide or element is missing
 * or its text was escaped (so offsets would not match the text).
 */
export function elementRange(body: string, slideId: string, elementId: string, deck: Deck) {
  const slide = deck.slides.find(item => item.id === slideId)
  const el = slide?.elements.find(item => item.id === elementId)
  if (!slide || !el) return null
  const slideAt = body.indexOf(slidePrefix + goJSON({ id: slide.id, layout: slide.layout }).slice(0, -1))
  if (slideAt < 0) return null
  const header = elPrefix + goJSON(elementJSON(el, true)) + commentEnd + '\n'
  const at = body.indexOf(header, slideAt)
  if (at < 0) return null
  const content = elementContent(el)
  const start = at + header.length
  if (escapeLines(content) !== content || body.slice(start, start + content.length) !== content) return null
  return { start, end: start + content.length, text: content }
}

/** The body of a new deck: one title slide carrying the deck title. */
export function newDeckBody(title: string, size = '16:9') {
  const deck: Deck = { settings: defaultSettings(size), slides: [] }
  const slide = newSlide(deck, 'title')
  if (title.trim()) setPlaceholder(slide, 'title', title.trim())
  deck.slides.push(slide)
  return serialize(deck)
}
