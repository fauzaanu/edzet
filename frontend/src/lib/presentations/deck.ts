// The deck model and its portable Markdown format. This mirrors
// internal/presentations/{deck,extra,markdown,theme,ops,text}.go byte for byte;
// both sides are tested against internal/presentations/testdata/*.

export const LAYOUTS = ['title', 'title-content', 'two-column', 'section', 'blank'] as const
export type LayoutName = (typeof LAYOUTS)[number]

export const V2_LAYOUTS = [
  'cover', 'agenda', 'statement', 'stat', 'quote',
  'image-start', 'image-end', 'image-full',
  'cards', 'comparison', 'timeline', 'chart-focus', 'table', 'closing',
] as const
export type V2LayoutName = (typeof V2_LAYOUTS)[number]

export const LAYOUT_LABELS: Record<string, string> = {
  'title': 'Title', 'title-content': 'Title and Content', 'two-column': 'Two Column', 'section': 'Section Header', 'blank': 'Blank',
  'cover': 'Cover', 'agenda': 'Agenda', 'statement': 'Statement', 'stat': 'Stat', 'quote': 'Quote',
  'image-start': 'Image Start', 'image-end': 'Image End', 'image-full': 'Image Full',
  'cards': 'Cards', 'comparison': 'Comparison', 'timeline': 'Timeline', 'chart-focus': 'Chart Focus',
  'table': 'Table', 'closing': 'Closing',
}

export type ElementType = 'text' | 'image' | 'shape' | 'line' | 'table' | 'chart' | 'audio' | 'video' | 'icon'
export type SlideSize = '16:9' | '4:3'
export type TransitionType = 'none' | 'fade' | 'slide'
export type Advance = 'click' | 'delay' | 'media'

export interface Section {
  id: string
  title: string
  variant?: string
}

export interface ThemeRoles {
  surface?: string
  onSurface?: string
  surfaceAlt?: string
  primary?: string
  secondary?: string
  emphasis?: string
  muted?: string
  chart?: string[]
}

export interface ScriptFont {
  latin?: string
  thaana?: string
}

export interface TypeScale {
  display?: number
  h1?: number
  h2?: number
  body?: number
  caption?: number
}

export interface ScriptLineHeight {
  latin?: number
  thaana?: number
}

export interface ThemeType {
  heading?: ScriptFont
  body?: ScriptFont
  scale?: TypeScale
  lineHeight?: ScriptLineHeight
}

export interface Scrim {
  color: string
  opacity: number
}

export interface Background {
  type: 'solid' | 'gradient' | 'image' | string
  color?: string
  angle?: number
  stops?: string[]
  src?: string
  fit?: 'cover' | 'contain' | string
  focus?: string
  scrim?: Scrim
}

export type BackgroundValue = string | Background

export interface ThemeMotif {
  radius?: number
  shadow?: 'none' | 'soft' | 'lifted' | string
  imageFrame?: 'none' | 'rounded' | 'circle' | string
  card?: 'tint' | 'outline' | 'shadow' | string
  background?: Background
}

export interface SlotSpec {
  type: string
  required?: boolean
  min?: number
  max?: number
}

export interface LayoutRegion {
  slot: string
  x: number
  y: number
  w: number
  h: number
  role?: string
  align?: string
  noMirror?: boolean
}

export interface LayoutDef {
  id: string
  name: string
  description?: string
  slots: Record<string, SlotSpec>
  regions?: LayoutRegion[]
}

export interface Theme {
  name?: string
  background: string
  text: string
  accent: string
  accent2?: string
  headingFont?: string
  bodyFont?: string
  source?: string
  colors?: Record<string, string>
  roles?: ThemeRoles
  variants?: Record<string, ThemeRoles>
  type?: ThemeType
  motif?: ThemeMotif
  extra?: Record<string, unknown>
}

export interface Transition {
  type: TransitionType | string
  durationMs?: number
  advance?: Advance | string
  delaySeconds?: number
}

export interface Style {
  fontFamily?: string
  fontSize?: number
  bold?: boolean
  italic?: boolean
  align?: string
  color?: string
  fill?: string
  stroke?: string
  strokeWidth?: number
  extra?: Record<string, unknown>
}

export interface Series { name: string; values: number[] }
export interface Chart { type: 'bar' | 'line' | 'pie' | string; title?: string; labels: string[]; series: Series[] }

export interface SlideElement {
  id: string
  type: ElementType | string
  placeholder?: string
  x?: number
  y?: number
  w?: number
  h?: number
  shape?: string
  icon?: string
  radius?: number
  shadow?: 'none' | 'soft' | 'lifted' | string
  opacity?: number
  rotation?: number
  fit?: 'cover' | 'contain' | string
  focus?: string
  frame?: 'none' | 'rounded' | 'circle' | string
  pinned?: boolean
  style?: Style
  chart?: Chart
  text?: string
  src?: string
  alt?: string
  table?: string[][]
  extra?: Record<string, unknown>
}

export interface Master {
  name?: string
  background?: BackgroundValue
  elements: SlideElement[]
  extra?: Record<string, unknown>
}

export interface Settings {
  design?: number
  size: SlideSize | string
  theme: Theme
  transition: Transition
  sections?: Section[]
  layouts?: Record<string, LayoutDef>
  masters: Record<string, Master>
  extra?: Record<string, unknown>
}

export interface Slide {
  id: string
  layout: string
  variant?: string
  section?: string
  background?: BackgroundValue
  hidden?: boolean
  transition?: Transition
  slots?: Record<string, unknown>
  elements: SlideElement[]
  notes: string
  extra?: Record<string, unknown>
}

export interface Deck { settings: Settings; slides: Slide[] }

export interface ResolvedRoles {
  surface: string
  onSurface: string
  surfaceAlt: string
  primary: string
  secondary: string
  emphasis: string
  muted: string
  chart: string[]
}

export interface ResolvedTheme {
  name: string
  roles: ResolvedRoles
  variants: Record<string, ResolvedRoles>
  type: {
    heading: ScriptFont
    body: ScriptFont
    scale: Required<TypeScale>
    lineHeight: Required<ScriptLineHeight>
  }
  motif: {
    radius: number
    shadow: string
    imageFrame: string
    card: string
    background?: Background
  }
}

export const MAX_SLIDES = 500

export function dimensions(size: string): [number, number] {
  return size === '4:3' ? [960, 720] : [1280, 720]
}

export function newId() {
  const bytes = new Uint8Array(5)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
}

export function effectiveBackground(bg?: BackgroundValue): Background | undefined {
  if (!bg) return undefined
  if (typeof bg === 'string') return bg ? { type: 'solid', color: bg } : undefined
  return bg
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

const V2_LAYOUT_SET = new Set<string>(V2_LAYOUTS)

export function isKnownLayout(name: string, masters?: Record<string, Master>, custom?: Record<string, LayoutDef>): boolean {
  if (masters && name in masters) return true
  if (custom && name in custom) return true
  return V2_LAYOUT_SET.has(name)
}

/** Fills in missing settings and gives slides and elements unique IDs. */
export function normalize(deck: Deck) {
  const s = deck.settings
  if (s.size !== '4:3') s.size = '16:9'
  const defaults = defaultSettings(s.size)
  s.theme ??= defaultTheme()
  if (s.theme.roles) syncThemeV1(s.theme)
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
    if (!isKnownLayout(slide.layout, s.masters, s.layouts)) slide.layout = 'title-content'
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
  const master = deck.settings.masters[layout]
  if (master) {
    return {
      id: newId(), layout, notes: '',
      elements: (master.elements ?? []).filter(el => el.placeholder).map(el => ({ id: el.placeholder!, type: 'text', placeholder: el.placeholder })),
    }
  }
  if (isKnownLayout(layout, deck.settings.masters, deck.settings.layouts)) {
    return { id: newId(), layout, slots: {}, elements: [], notes: '' }
  }
  const fallback = deck.settings.masters['title-content']
  return {
    id: newId(), layout: 'title-content', notes: '',
    elements: (fallback?.elements ?? []).filter(el => el.placeholder).map(el => ({ id: el.placeholder!, type: 'text', placeholder: el.placeholder })),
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
  const els = slide.elements ?? []
  const title = els.find(el => el.placeholder === 'title')
  if (title) return firstLine(title.text ?? '')
  if (slide.slots && typeof slide.slots.title === 'string' && slide.slots.title.trim()) {
    return firstLine(slide.slots.title)
  }
  const text = els.find(el => el.type === 'text' && (el.text ?? '').trim())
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

// ---- Unknown-key preservation helpers ----

const SETTINGS_KNOWN = new Set(['design', 'size', 'theme', 'transition', 'sections', 'layouts', 'masters'])
const THEME_KNOWN = new Set(['name', 'background', 'text', 'accent', 'accent2', 'headingFont', 'bodyFont', 'source', 'colors', 'roles', 'variants', 'type', 'motif'])
const MASTER_KNOWN = new Set(['name', 'background', 'elements'])
const SLIDE_KNOWN = new Set(['id', 'layout', 'variant', 'section', 'background', 'hidden', 'transition', 'slots', 'elements', 'notes'])
const ELEMENT_KNOWN = new Set(['id', 'type', 'placeholder', 'x', 'y', 'w', 'h', 'shape', 'icon', 'radius', 'shadow', 'opacity', 'rotation', 'fit', 'focus', 'frame', 'pinned', 'style', 'chart', 'text', 'src', 'alt', 'table'])
const STYLE_KNOWN = new Set(['fontFamily', 'fontSize', 'bold', 'italic', 'align', 'color', 'fill', 'stroke', 'strokeWidth'])

function extractExtra(raw: Record<string, unknown>, known: Set<string>): Record<string, unknown> | undefined {
  let extra: Record<string, unknown> | undefined
  for (const [k, v] of Object.entries(raw)) {
    if (!known.has(k)) {
      extra ??= {}
      extra[k] = v
      delete raw[k]
    }
  }
  return extra
}

function hydrateStyle(raw: unknown): Style | undefined {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return undefined
  const obj = { ...(raw as Record<string, unknown>) }
  const extra = extractExtra(obj, STYLE_KNOWN)
  const st = obj as unknown as Style
  if (extra) st.extra = extra
  return st
}

function hydrateElement(raw: unknown): SlideElement {
  const obj = { ...((raw ?? {}) as Record<string, unknown>) }
  const extra = extractExtra(obj, ELEMENT_KNOWN)
  if (obj.style) obj.style = hydrateStyle(obj.style)
  const el = obj as unknown as SlideElement
  if (extra) el.extra = extra
  return el
}

function hydrateMaster(raw: unknown): Master {
  const obj = { ...((raw ?? {}) as Record<string, unknown>) }
  const extra = extractExtra(obj, MASTER_KNOWN)
  if (Array.isArray(obj.elements)) obj.elements = obj.elements.map(hydrateElement)
  const m = obj as unknown as Master
  if (extra) m.extra = extra
  return m
}

function hydrateTheme(raw: unknown): Theme {
  const obj = { ...((raw ?? {}) as Record<string, unknown>) }
  const extra = extractExtra(obj, THEME_KNOWN)
  const t = obj as unknown as Theme
  if (extra) t.extra = extra
  return t
}

function hydrateSettings(raw: unknown): Settings {
  const obj = { ...((raw ?? {}) as Record<string, unknown>) }
  const extra = extractExtra(obj, SETTINGS_KNOWN)
  if (obj.theme) obj.theme = hydrateTheme(obj.theme)
  if (obj.masters && typeof obj.masters === 'object' && !Array.isArray(obj.masters)) {
    const masters: Record<string, Master> = {}
    for (const [k, v] of Object.entries(obj.masters as Record<string, unknown>)) {
      masters[k] = hydrateMaster(v)
    }
    obj.masters = masters
  }
  const s = obj as unknown as Settings
  if (extra) s.extra = extra
  return s
}

function withExtra<T extends Record<string, unknown>>(obj: T, extra?: Record<string, unknown>): T {
  if (!extra) return obj
  const keys = Object.keys(extra).sort()
  if (!keys.length) return obj
  const out: Record<string, unknown> = { ...obj }
  for (const k of keys) out[k] = extra[k]
  return out as T
}

function sortedRecord(rec?: Record<string, unknown>): Record<string, unknown> | undefined {
  if (!rec) return undefined
  const keys = Object.keys(rec).sort()
  if (!keys.length) return undefined
  const out: Record<string, unknown> = {}
  for (const k of keys) out[k] = rec[k]
  return out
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

function clean<T extends Record<string, unknown>>(entries: [string, unknown, boolean?][]): T {
  const out: Record<string, unknown> = {}
  for (const [key, value, keep] of entries) {
    if (keep || !(value === undefined || value === null || value === '' || value === 0 || value === false ||
        (Array.isArray(value) && value.length === 0))) out[key] = value
  }
  return out as T
}

const styleJSON = (s?: Style) => s && withExtra(clean([
  ['fontFamily', s.fontFamily], ['fontSize', s.fontSize], ['bold', s.bold], ['italic', s.italic],
  ['align', s.align], ['color', s.color], ['fill', s.fill], ['stroke', s.stroke], ['strokeWidth', s.strokeWidth],
]), s.extra)

const chartJSON = (c?: Chart) => c && clean([
  ['type', c.type ?? '', true], ['title', c.title], ['labels', c.labels ?? null, true],
  ['series', (c.series ?? null)?.map(s => ({ name: s.name ?? '', values: s.values ?? null })) ?? null, true],
])

const transitionJSON = (t?: Transition) => t && clean([
  ['type', t.type ?? '', true], ['durationMs', t.durationMs], ['advance', t.advance], ['delaySeconds', t.delaySeconds],
])

const scrimJSON = (s?: Scrim) => s && clean([['color', s.color ?? '', true], ['opacity', s.opacity ?? 0, true]])

const backgroundJSON = (bg?: BackgroundValue): unknown => {
  if (!bg) return undefined
  if (typeof bg === 'string') return bg
  return clean([
    ['type', bg.type ?? '', true], ['color', bg.color], ['angle', bg.angle], ['stops', bg.stops],
    ['src', bg.src], ['fit', bg.fit], ['focus', bg.focus], ['scrim', scrimJSON(bg.scrim)],
  ])
}

const rolesJSON = (r?: ThemeRoles) => r && clean([
  ['surface', r.surface], ['onSurface', r.onSurface], ['surfaceAlt', r.surfaceAlt],
  ['primary', r.primary], ['secondary', r.secondary], ['emphasis', r.emphasis],
  ['muted', r.muted], ['chart', r.chart],
])

const scriptFontJSON = (sf?: ScriptFont) => sf && clean([['latin', sf.latin], ['thaana', sf.thaana]])
const typeScaleJSON = (ts?: TypeScale) => ts && clean([
  ['display', ts.display], ['h1', ts.h1], ['h2', ts.h2], ['body', ts.body], ['caption', ts.caption],
])
const lineHeightJSON = (lh?: ScriptLineHeight) => lh && clean([['latin', lh.latin], ['thaana', lh.thaana]])

const themeTypeJSON = (tt?: ThemeType) => tt && clean([
  ['heading', scriptFontJSON(tt.heading)], ['body', scriptFontJSON(tt.body)],
  ['scale', typeScaleJSON(tt.scale)], ['lineHeight', lineHeightJSON(tt.lineHeight)],
])

const themeMotifJSON = (m?: ThemeMotif) => m && clean([
  ['radius', m.radius], ['shadow', m.shadow], ['imageFrame', m.imageFrame],
  ['card', m.card], ['background', backgroundJSON(m.background)],
])

function themeJSON(t: Theme) {
  let variants: Record<string, unknown> | undefined
  if (t.variants && Object.keys(t.variants).length) {
    variants = {}
    for (const k of Object.keys(t.variants).sort()) {
      variants[k] = rolesJSON(t.variants[k])
    }
  }
  return withExtra(clean([
    ['name', t.name], ['background', t.background ?? '', true], ['text', t.text ?? '', true], ['accent', t.accent ?? '', true],
    ['accent2', t.accent2], ['headingFont', t.headingFont], ['bodyFont', t.bodyFont],
    ['source', t.source], ['colors', sortedRecord(t.colors)], ['roles', rolesJSON(t.roles)],
    ['variants', variants], ['type', themeTypeJSON(t.type)], ['motif', themeMotifJSON(t.motif)],
  ]), t.extra)
}

function sectionJSON(s: Section) {
  return clean([['id', s.id ?? '', true], ['title', s.title ?? '', true], ['variant', s.variant]])
}

function elementJSON(el: SlideElement, header: boolean) {
  return withExtra(clean([
    ['id', el.id ?? '', true], ['type', el.type ?? '', true], ['placeholder', el.placeholder],
    ['x', el.x], ['y', el.y], ['w', el.w], ['h', el.h],
    ['shape', el.shape], ['icon', el.icon], ['radius', el.radius], ['shadow', el.shadow],
    ['opacity', el.opacity], ['rotation', el.rotation], ['fit', el.fit], ['focus', el.focus],
    ['frame', el.frame], ['pinned', el.pinned],
    ['style', styleJSON(el.style)], ['chart', chartJSON(el.chart)],
    ...(header ? [] : [['text', el.text], ['src', el.src], ['alt', el.alt], ['table', el.table]] as [string, unknown][]),
  ]), el.extra)
}

function settingsJSON(s: Settings) {
  const masters: Record<string, unknown> = {}
  for (const name of Object.keys(s.masters ?? {}).sort()) {
    const m = s.masters[name]
    masters[name] = withExtra(clean([
      ['name', m.name], ['background', backgroundJSON(m.background)],
      ['elements', (m.elements ?? null)?.map(el => elementJSON(el, false)) ?? null, true],
    ]), m.extra)
  }
  return withExtra(clean([
    ['design', s.design],
    ['size', s.size ?? '', true],
    ['theme', themeJSON(s.theme), true],
    ['transition', transitionJSON(s.transition), true],
    ['sections', s.sections?.length ? s.sections.map(sectionJSON) : undefined],
    ['layouts', sortedRecord(s.layouts)],
    ['masters', Object.keys(masters).length ? masters : undefined],
  ]), s.extra)
}

export function isDeckBody(body: string) { return body.startsWith(deckPrefix) }

export function splitBody(body: string): { settings: Settings; slides: string } {
  if (!isDeckBody(body)) return { settings: defaultSettings(), slides: body }
  const newline = body.indexOf('\n')
  let line = newline < 0 ? body : body.slice(0, newline)
  const rest = newline < 0 ? '' : body.slice(newline + 1)
  line = line.replace(/\r$/, '')
  if (line.endsWith(commentEnd)) line = line.slice(0, -commentEnd.length)
  const settings = hydrateSettings(JSON.parse(line.slice(deckPrefix.length)))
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
      const raw = decodeComment<Record<string, unknown>>(line, slidePrefix)
      const extra = extractExtra(raw, SLIDE_KNOWN)
      const meta = raw as Partial<Slide>
      slide.id = meta.id ?? ''
      slide.layout = meta.layout ?? ''
      if (meta.variant) slide.variant = meta.variant
      if (meta.section) slide.section = meta.section
      if (meta.background) slide.background = meta.background
      if (meta.hidden) slide.hidden = true
      if (meta.transition) slide.transition = meta.transition
      if (meta.slots) slide.slots = meta.slots
      if (extra) slide.extra = extra
    } else if (line.startsWith(elPrefix)) {
      finish()
      current = hydrateElement(decodeComment<Record<string, unknown>>(line, elPrefix))
    } else if (line.startsWith(notesOpen)) {
      finish()
      const notes: string[] = []
      let first = line.slice(notesOpen.length)
      const closed = trimRightSpace(first).endsWith('-->')
      if (closed) first = trimRightSpace(first).slice(0, -3)
      if (first.trim()) notes.push(unescapeLine(first.trim()))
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
  forEachSlide(slides, lines => deck.slides.push(parseSlide(lines)))
  normalize(deck)
  return deck
}

import { countSlides } from './count'
export { countSlides }

function forEachSlide(slides: string, visit: (lines: string[]) => void) {
  let chunk: string[] = []
  const flush = () => {
    if (chunk.join('').trim()) visit(chunk)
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
}

/** Writes a deck in the stored body format. serialize(parse(x)) === x for bodies it wrote. */
export function serialize(deck: Deck) {
  const parts: string[] = []
  deck.slides.forEach((slide, i) => {
    if (i > 0) parts.push('\n---\n\n')
    const meta = withExtra(clean([
      ['id', slide.id ?? '', true], ['layout', slide.layout ?? '', true],
      ['variant', slide.variant], ['section', slide.section],
      ['background', backgroundJSON(slide.background)],
      ['hidden', slide.hidden], ['transition', transitionJSON(slide.transition)],
      ['slots', sortedRecord(slide.slots)],
    ]), slide.extra)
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

// ---- Theme v2 resolution & SafePaint ----

export function normalizeHex(s: string | undefined): string | null {
  if (!s) return null
  let v = s.trim()
  if (v.startsWith('#')) v = v.slice(1)
  if (v.length === 3) v = v[0] + v[0] + v[1] + v[1] + v[2] + v[2]
  if (v.length !== 6 || !/^[0-9a-f]{6}$/i.test(v)) return null
  return '#' + v.toLowerCase()
}

function parseRGB(hex: string): [number, number, number] | null {
  const norm = normalizeHex(hex)
  if (!norm) return null
  const n = parseInt(norm.slice(1), 16)
  return [(n >> 16) & 0xff, (n >> 8) & 0xff, n & 0xff]
}

function formatRGB(r: number, g: number, b: number): string {
  const h = (v: number) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0')
  return `#${h(r)}${h(g)}${h(b)}`
}

export function blendHex(a: string, b: string, t: number): string {
  const rgbA = parseRGB(a)
  const rgbB = parseRGB(b)
  if (!rgbA || !rgbB) return a
  return formatRGB(
    rgbA[0] * (1 - t) + rgbB[0] * t,
    rgbA[1] * (1 - t) + rgbB[1] * t,
    rgbA[2] * (1 - t) + rgbB[2] * t,
  )
}

function lightenHex(hex: string, amount: number): string {
  return blendHex(hex, '#ffffff', amount)
}

function relativeLuminance(hex: string): number {
  const rgb = parseRGB(hex)
  if (!rgb) return 0.5
  const lin = (c: number) => {
    const v = c / 255
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)
  }
  return 0.2126 * lin(rgb[0]) + 0.7152 * lin(rgb[1]) + 0.0722 * lin(rgb[2])
}

/** WCAG 2.1 contrast ratio between two hex colors (1..21). */
export function contrastRatio(fg: string, bg: string): number {
  let l1 = relativeLuminance(fg)
  let l2 = relativeLuminance(bg)
  if (l1 < l2) [l1, l2] = [l2, l1]
  return (l1 + 0.05) / (l2 + 0.05)
}

function resolveToken(t: Theme, raw: string | undefined, fallback: string): string {
  const v = (raw ?? '').trim()
  if (!v) return fallback
  const hex = normalizeHex(v)
  if (hex) return hex
  if (t.colors && v in t.colors) {
    const c = normalizeHex(t.colors[v])
    if (c) return c
  }
  return fallback
}

function resolveBaseRoles(t: Theme): ResolvedRoles {
  const bg = resolveToken(t, t.background, '#ffffff')
  const txt = resolveToken(t, t.text, '#1f2328')
  const acc = resolveToken(t, t.accent, '#0f766e')
  let acc2 = resolveToken(t, t.accent2, '#b45309')
  if (!t.accent2) acc2 = acc

  const r: ResolvedRoles = {
    surface: bg, onSurface: txt, surfaceAlt: '', primary: acc, secondary: acc2, emphasis: acc2, muted: '', chart: [],
  }
  if (t.roles) {
    r.surface = resolveToken(t, t.roles.surface, r.surface)
    r.onSurface = resolveToken(t, t.roles.onSurface, r.onSurface)
    r.primary = resolveToken(t, t.roles.primary, r.primary)
    r.secondary = resolveToken(t, t.roles.secondary, r.secondary)
    r.emphasis = resolveToken(t, t.roles.emphasis, r.secondary)
    if (t.roles.surfaceAlt) r.surfaceAlt = resolveToken(t, t.roles.surfaceAlt, '')
    if (t.roles.muted) r.muted = resolveToken(t, t.roles.muted, '')
    for (const c of t.roles.chart ?? []) {
      const hex = resolveToken(t, c, '')
      if (hex) r.chart.push(hex)
    }
  }
  if (!r.surfaceAlt) r.surfaceAlt = blendHex(r.surface, r.onSurface, 0.08)
  if (!r.muted) r.muted = blendHex(r.onSurface, r.surface, 0.42)
  if (!r.chart.length) r.chart = [r.primary, r.secondary, '#2563eb', '#7c3aed', '#059669', '#dc2626']
  return r
}

function applyRoleOverrides(t: Theme, base: ResolvedRoles, ov: ThemeRoles): ResolvedRoles {
  const out: ResolvedRoles = { ...base, chart: [...base.chart] }
  if (ov.surface) out.surface = resolveToken(t, ov.surface, out.surface)
  if (ov.onSurface) out.onSurface = resolveToken(t, ov.onSurface, out.onSurface)
  if (ov.surfaceAlt) out.surfaceAlt = resolveToken(t, ov.surfaceAlt, out.surfaceAlt)
  if (ov.primary) out.primary = resolveToken(t, ov.primary, out.primary)
  if (ov.secondary) out.secondary = resolveToken(t, ov.secondary, out.secondary)
  if (ov.emphasis) out.emphasis = resolveToken(t, ov.emphasis, out.emphasis)
  if (ov.muted) out.muted = resolveToken(t, ov.muted, out.muted)
  if (ov.chart?.length) {
    out.chart = []
    for (const c of ov.chart) {
      const hex = resolveToken(t, c, '')
      if (hex) out.chart.push(hex)
    }
  }
  return out
}

function deriveDarkVariant(base: ResolvedRoles): ResolvedRoles {
  return {
    surface: '#0f172a',
    onSurface: '#f8fafc',
    surfaceAlt: '#1e293b',
    primary: lightenHex(base.primary, 0.35),
    secondary: lightenHex(base.secondary, 0.35),
    emphasis: lightenHex(base.emphasis, 0.35),
    muted: '#94a3b8',
    chart: [...base.chart],
  }
}

function deriveAccentVariant(base: ResolvedRoles): ResolvedRoles {
  const onAcc = relativeLuminance(base.primary) > 0.45 ? '#0f172a' : '#ffffff'
  return {
    surface: base.primary,
    onSurface: onAcc,
    surfaceAlt: blendHex(base.primary, onAcc, 0.14),
    primary: onAcc,
    secondary: base.secondary,
    emphasis: base.secondary,
    muted: blendHex(onAcc, base.primary, 0.3),
    chart: [...base.chart],
  }
}

export function resolveTheme(t: Theme): ResolvedTheme {
  const base = resolveBaseRoles(t)
  const variants: Record<string, ResolvedRoles> = {
    default: base,
    dark: deriveDarkVariant(base),
    accent: deriveAccentVariant(base),
  }
  if (t.variants) {
    for (const [name, ov] of Object.entries(t.variants)) {
      variants[name] = applyRoleOverrides(t, base, ov)
    }
  }

  const tt: ResolvedTheme['type'] = {
    heading: { latin: t.headingFont },
    body: { latin: t.bodyFont },
    scale: { display: 56, h1: 40, h2: 28, body: 22, caption: 15 },
    lineHeight: { latin: 1.35, thaana: 1.65 },
  }
  if (t.type) {
    if (t.type.heading?.latin) tt.heading.latin = t.type.heading.latin
    if (t.type.heading?.thaana) tt.heading.thaana = t.type.heading.thaana
    if (t.type.body?.latin) tt.body.latin = t.type.body.latin
    if (t.type.body?.thaana) tt.body.thaana = t.type.body.thaana
    if (t.type.scale) {
      if (t.type.scale.display && t.type.scale.display > 0) tt.scale.display = t.type.scale.display
      if (t.type.scale.h1 && t.type.scale.h1 > 0) tt.scale.h1 = t.type.scale.h1
      if (t.type.scale.h2 && t.type.scale.h2 > 0) tt.scale.h2 = t.type.scale.h2
      if (t.type.scale.body && t.type.scale.body > 0) tt.scale.body = t.type.scale.body
      if (t.type.scale.caption && t.type.scale.caption > 0) tt.scale.caption = t.type.scale.caption
    }
    if (t.type.lineHeight) {
      if (t.type.lineHeight.latin && t.type.lineHeight.latin > 0) tt.lineHeight.latin = t.type.lineHeight.latin
      if (t.type.lineHeight.thaana && t.type.lineHeight.thaana > 0) tt.lineHeight.thaana = t.type.lineHeight.thaana
    }
  }

  const motif: ResolvedTheme['motif'] = {
    radius: 12, shadow: 'soft', imageFrame: 'rounded', card: 'tint',
  }
  if (t.motif) {
    if (t.motif.radius && t.motif.radius > 0) motif.radius = t.motif.radius
    if (t.motif.shadow) motif.shadow = t.motif.shadow
    if (t.motif.imageFrame) motif.imageFrame = t.motif.imageFrame
    if (t.motif.card) motif.card = t.motif.card
    if (t.motif.background) motif.background = t.motif.background
  }

  return { name: t.name ?? '', roles: base, variants, type: tt, motif }
}

export function resolveVariant(t: Theme, variant = ''): ResolvedRoles {
  const rt = resolveTheme(t)
  if (!variant || variant === 'default') return rt.roles
  return rt.variants[variant] ?? rt.roles
}

export function resolveSlideVariant(deck: Deck, slide: Slide, rt?: ResolvedTheme): ResolvedRoles {
  let variant = slide.variant ?? ''
  if (!variant && slide.section && deck.settings.sections) {
    const sec = deck.settings.sections.find(s => s.id === slide.section && s.variant)
    if (sec?.variant) variant = sec.variant
  }
  const resolvedTheme = rt ?? resolveTheme(deck.settings.theme)
  if (!variant || variant === 'default') return resolvedTheme.roles
  return resolvedTheme.variants[variant] ?? resolvedTheme.roles
}

export function resolveColor(t: Theme, roles: ResolvedRoles, value: string | undefined, fallback: string): string {
  const v = (value ?? '').trim()
  if (!v) return fallback
  const hex = normalizeHex(v)
  if (hex) return hex
  switch (v.toLowerCase()) {
    case 'surface': return roles.surface
    case 'onsurface': case 'on-surface': case 'text': return roles.onSurface
    case 'surfacealt': case 'surface-alt': return roles.surfaceAlt
    case 'primary': case 'accent': return roles.primary
    case 'secondary': case 'accent2': return roles.secondary
    case 'emphasis': return roles.emphasis
    case 'muted': return roles.muted
  }
  if (t.colors && v in t.colors) {
    const c = normalizeHex(t.colors[v])
    if (c) return c
  }
  return fallback
}

export function syncThemeV1(t: Theme): void {
  const r = resolveVariant(t, '')
  if (r.surface) t.background = r.surface
  if (r.onSurface) t.text = r.onSurface
  if (r.primary) t.accent = r.primary
  if (r.secondary) t.accent2 = r.secondary
  if (t.type) {
    if (t.type.heading?.latin && !t.headingFont) t.headingFont = t.type.heading.latin
    if (t.type.body?.latin && !t.bodyFont) t.bodyFont = t.type.body.latin
  }
}

/**
 * Applies Customize Theme edits (or a v1 preset) cleanly to a v1 or v2 Theme
 * so v2 `roles` and `type` fonts stay in sync instead of overwriting v1 fields
 * on normalize/resolveTheme.
 */
export function customizeTheme(base: Theme, edits: Theme, options?: { preset?: boolean }): Theme {
  const prevResolved = resolveTheme(base)
  const next: Theme = JSON.parse(JSON.stringify(edits))
  next.headingFont = next.headingFont?.trim() || undefined
  next.bodyFont = next.bodyFont?.trim() || undefined

  if (options?.preset) {
    delete next.roles
    delete next.colors
    delete next.variants
    delete next.source
  } else if (next.roles) {
    const bgChanged = normalizeHex(next.background) !== normalizeHex(prevResolved.roles.surface)
    const textChanged = normalizeHex(next.text) !== normalizeHex(prevResolved.roles.onSurface)
    const accChanged = normalizeHex(next.accent) !== normalizeHex(prevResolved.roles.primary)
    const acc2Changed = normalizeHex(next.accent2) !== normalizeHex(prevResolved.roles.secondary)

    next.roles = {
      ...next.roles,
      surface: next.background,
      onSurface: next.text,
      primary: next.accent,
      secondary: next.accent2 || next.accent,
    }
    if (bgChanged || textChanged) {
      delete next.roles.surfaceAlt
      delete next.roles.muted
    }
    if (acc2Changed && (!next.roles.emphasis || resolveColor(base, prevResolved.roles, next.roles.emphasis, '') === prevResolved.roles.secondary)) {
      next.roles.emphasis = next.accent2 || next.accent
    }
    if ((accChanged || acc2Changed) && next.roles.chart?.length) {
      const chart = [...next.roles.chart]
      if (accChanged) chart[0] = next.accent
      if (acc2Changed && chart.length > 1) chart[1] = next.accent2 || next.accent
      next.roles.chart = chart
    }
  }

  if (next.type) {
    if (next.headingFont) {
      next.type.heading = { ...(next.type.heading ?? {}), latin: next.headingFont }
    } else if (next.type.heading) {
      delete next.type.heading.latin
    }
    if (next.bodyFont) {
      next.type.body = { ...(next.type.body ?? {}), latin: next.bodyFont }
    } else if (next.type.body) {
      delete next.type.body.latin
    }
  }

  return next
}

// --- SafePaint validation ---

const ICON_NAME_RE = /^[a-z0-9-]+$/
const ROLE_NAMES = new Set([
  'surface', 'onsurface', 'on-surface', 'text', 'surfacealt', 'surface-alt',
  'primary', 'accent', 'secondary', 'accent2', 'emphasis', 'muted',
])

export function validateIconName(name: string): string | null {
  if (!ICON_NAME_RE.test(name)) return `invalid icon name "${name}": must match ^[a-z0-9-]+$`
  return null
}

function cleanPosixPath(p: string): string {
  const parts = p.replaceAll('\\', '/').split('/')
  const stack: string[] = []
  const abs = p.startsWith('/')
  for (const part of parts) {
    if (!part || part === '.') continue
    if (part === '..') {
      if (stack.length && stack[stack.length - 1] !== '..') stack.pop()
      else if (!abs) stack.push('..')
    } else stack.push(part)
  }
  return (abs ? '/' : '') + stack.join('/')
}

export function validateAssetPath(src: string): string | null {
  const s = src.trim()
  if (!s) return null
  const lower = s.toLowerCase()
  if (lower.startsWith('http://') || lower.startsWith('https://') || lower.startsWith('data:') || lower.startsWith('javascript:')) {
    return `remote or inline URL not allowed in asset path: "${src}"`
  }
  const clean = cleanPosixPath(s)
  if (clean.startsWith('/') || clean.startsWith('..') || clean.includes('/../')) {
    return `path traversal not allowed in asset path: "${src}"`
  }
  if (!clean.startsWith('assets/')) {
    return `asset path must live under assets/: "${src}"`
  }
  return null
}

export function validateColor(t: Theme, value: string): string | null {
  const v = value.trim()
  if (!v) return null
  if (/[;{}()<>]/.test(v)) return `raw CSS not allowed in color: "${value}"`
  if (normalizeHex(v)) return null
  if (ROLE_NAMES.has(v.toLowerCase())) return null
  if (t.colors && v in t.colors) return null
  return `unknown color or role "${value}"`
}

export function validateBackground(t: Theme, bg?: Background): string | null {
  if (!bg) return null
  switch (bg.type) {
    case '':
    case 'solid':
      return bg.color ? validateColor(t, bg.color) : null
    case 'gradient':
      if (!bg.stops || bg.stops.length < 2) return 'gradient background requires at least 2 stops'
      if (bg.angle !== undefined && !Number.isFinite(bg.angle)) return 'gradient angle must be finite'
      for (const stop of bg.stops) {
        const err = validateColor(t, stop)
        if (err) return `gradient stop: ${err}`
      }
      return null
    case 'image': {
      if (bg.src) {
        const err = validateAssetPath(bg.src)
        if (err) return err
      }
      if (bg.scrim) {
        if (!Number.isFinite(bg.scrim.opacity) || bg.scrim.opacity < 0 || bg.scrim.opacity > 1) {
          return `scrim opacity ${bg.scrim.opacity} must be in [0, 1]`
        }
        const err = validateColor(t, bg.scrim.color)
        if (err) return `scrim color: ${err}`
      }
      return null
    }
    default:
      return `unsupported background type "${bg.type}"`
  }
}

export function validateDeckPaint(deck: Deck): string[] {
  const errs: string[] = []
  const t = deck.settings.theme
  if (t.motif?.background) {
    const err = validateBackground(t, t.motif.background)
    if (err) errs.push(err)
  }
  deck.slides.forEach((s, i) => {
    const bg = effectiveBackground(s.background)
    if (bg) {
      const err = validateBackground(t, bg)
      if (err) errs.push(`slide ${i + 1} (${s.id}): ${err}`)
    }
    for (const el of s.elements) {
      if (el.type === 'icon' && el.icon) {
        const err = validateIconName(el.icon)
        if (err) errs.push(`slide ${i + 1} element ${el.id}: ${err}`)
      }
      if ((el.type === 'image' || el.type === 'audio' || el.type === 'video') && el.src) {
        const err = validateAssetPath(el.src)
        if (err) errs.push(`slide ${i + 1} element ${el.id}: ${err}`)
      }
    }
  })
  return errs
}

export function builtInCoreThemes(): Theme[] {
  return [
    {
      name: 'Edzet', background: '#ffffff', text: '#1f2328', accent: '#0f766e', accent2: '#b45309',
      source: 'builtin:edzet',
      colors: { paper: '#ffffff', ink: '#1f2328', mist: '#f1f5f9', teal: '#0f766e', amber: '#b45309', slate: '#64748b' },
      roles: {
        surface: 'paper', onSurface: 'ink', surfaceAlt: 'mist',
        primary: 'teal', secondary: 'amber', emphasis: 'amber', muted: 'slate',
        chart: ['#0f766e', '#b45309', '#2563eb', '#7c3aed', '#059669', '#dc2626'],
      },
      type: { scale: { display: 56, h1: 40, h2: 28, body: 22, caption: 15 }, lineHeight: { latin: 1.35, thaana: 1.65 } },
      motif: { radius: 12, shadow: 'soft', imageFrame: 'rounded', card: 'tint' },
    },
    {
      name: 'Atoll Slate', background: '#f8fafc', text: '#0f172a', accent: '#0284c7', accent2: '#0f766e',
      source: 'builtin:atoll-slate',
      colors: { paper: '#f8fafc', ink: '#0f172a', mist: '#e2e8f0', ocean: '#0284c7', lagoon: '#0f766e', slate: '#475569' },
      roles: {
        surface: 'paper', onSurface: 'ink', surfaceAlt: 'mist',
        primary: 'ocean', secondary: 'lagoon', emphasis: 'ocean', muted: 'slate',
        chart: ['#0284c7', '#0f766e', '#6366f1', '#f59e0b', '#10b981', '#ef4444'],
      },
      type: { scale: { display: 58, h1: 40, h2: 28, body: 22, caption: 15 }, lineHeight: { latin: 1.35, thaana: 1.65 } },
      motif: { radius: 14, shadow: 'soft', imageFrame: 'rounded', card: 'tint' },
    },
    {
      name: 'Coral Paper', background: '#fffbf5', text: '#1c1917', accent: '#c2410c', accent2: '#0f766e',
      source: 'builtin:coral-paper',
      colors: { sand: '#fffbf5', charcoal: '#1c1917', stone: '#f5efe6', coral: '#c2410c', sea: '#0f766e', warmgray: '#57534e' },
      roles: {
        surface: 'sand', onSurface: 'charcoal', surfaceAlt: 'stone',
        primary: 'coral', secondary: 'sea', emphasis: 'coral', muted: 'warmgray',
        chart: ['#c2410c', '#0f766e', '#d97706', '#2563eb', '#7c3aed', '#16a34a'],
      },
      type: { scale: { display: 56, h1: 40, h2: 28, body: 22, caption: 15 }, lineHeight: { latin: 1.38, thaana: 1.65 } },
      motif: { radius: 10, shadow: 'none', imageFrame: 'rounded', card: 'outline' },
    },
    {
      name: 'Midnight Lagoon', background: '#0b1220', text: '#f1f5f9', accent: '#2dd4bf', accent2: '#fbbf24',
      source: 'builtin:midnight-lagoon',
      colors: { night: '#0b1220', snow: '#f1f5f9', deep: '#162033', aqua: '#2dd4bf', gold: '#fbbf24', silver: '#94a3b8' },
      roles: {
        surface: 'night', onSurface: 'snow', surfaceAlt: 'deep',
        primary: 'aqua', secondary: 'gold', emphasis: 'gold', muted: 'silver',
        chart: ['#2dd4bf', '#fbbf24', '#60a5fa', '#c084fc', '#34d399', '#fb7185'],
      },
      type: { scale: { display: 58, h1: 42, h2: 28, body: 22, caption: 15 }, lineHeight: { latin: 1.35, thaana: 1.65 } },
      motif: { radius: 14, shadow: 'lifted', imageFrame: 'rounded', card: 'tint' },
    },
  ]
}

function fnv1a32(str: string): number {
  const bytes = new TextEncoder().encode(str)
  let h = 0x811c9dc5
  for (const b of bytes) {
    h ^= b
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h >>> 0
}

export function pickThemeForTitle(title: string, available?: Theme[]): Theme {
  const list = available?.length ? available : builtInCoreThemes()
  const candidates = list.filter(t => (t.name ?? '').toLowerCase() !== 'edzet')
  if (!candidates.length) return list[0]
  const h = fnv1a32(title.trim().toLowerCase())
  return candidates[h % candidates.length]
}

// ---- text ----

export interface Run { text: string; bold?: boolean; italic?: boolean }
export interface Paragraph { heading: number; list: '' | 'bullet' | 'number'; level: number; runs: Run[]; number?: number }

const RTL_LETTER = /[֐-׿؀-ۿݐ-ݿހ-޿ࢠ-ࣿיִ-﷿ﹰ-﻿]/u
const THAANA_RE = /[\u0780-\u07BF]/

export function hasThaana(text: string): boolean {
  return THAANA_RE.test(text)
}

export function paragraphPlain(p: Paragraph): string {
  return p.runs.map(r => r.text).join('')
}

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
