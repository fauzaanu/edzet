import { findSpec, isPlainObject, sortStrings, Validation } from './attrs'
import { builtin, type ProfileID, type StyleProfile } from './schema'
import { canonicalLength, canonicalValue, parseBool, parseBorder, parseColor, parseLengthText, runeLength, safeFontFamily, trimSpace, validName, valueText, borderString } from './values'
import { safeImagePath } from './safety'
import { styleCycleWarnings, type ResolveBase } from './resolve'
import { Warn, type Block, type Inline, type Props, type Warning } from './types'

export const LayoutKey = 'edzet_layout'

export interface Margins {
  top: number
  bottom: number
  start: number
  end: number
  header: number
  footer: number
  gutter?: number
}

export interface Page {
  set?: boolean
  size: string
  orientation: string
  width: number
  height: number
  margins: Margins
  mirrorMargins?: boolean
  verticalAlign?: string
  columns: { count: number; gap: number; rule?: boolean }
  border?: { line: string; offset?: number; pages?: string }
  background?: string
}

export interface Style {
  type?: string
  basedOn?: string
  next?: string
  props?: Props
}

export interface Slot {
  text?: string
  blocks?: string
  inlines?: Inline[]
  children?: Block[]
}

export interface Band {
  none?: boolean
  start?: Slot
  center?: Slot
  end?: Slot
  rule?: boolean
  style?: string
}

export interface Watermark {
  text?: string
  image?: string
  color?: string
  opacity?: number
  angle?: number
  size?: string
  width?: string
}

export interface Numbering {
  headings: { enabled?: boolean; levels?: string[]; format?: string }
  pages: { start?: number; format?: string }
  captions?: Record<string, string>
}

export interface Notes {
  footnoteFormat: string
  endnoteFormat: string
  restart: string
}

export interface Note {
  author?: string
  date?: string
  text?: string
}

export interface CitationConfig {
  style?: string
  locale?: string
  autoBibliography?: boolean
  bibliographyTitle?: string
}

/** Typed view of edzet_layout. Unknown keys stay in the stored JSON. */
export interface Layout {
  profile?: ProfileID | StyleProfile
  automaticProfile?: boolean
  dialect: number
  page: Page
  defaults?: Props
  styles?: Record<string, Style>
  headers?: Record<string, Band>
  footers?: Record<string, Band>
  watermark?: Watermark
  numbering: Numbering
  notes: Notes
  comments?: Record<string, Note>
  citations?: CitationConfig
}

const numberFormats = new Set(['decimal', 'lower-roman', 'upper-roman', 'arabic-indic', 'thaana', 'lower-alpha', 'upper-alpha'])

type Raw = Record<string, unknown>

function goQuote(s: string): string {
  return JSON.stringify(s)
}

export function defaultLayout(): Layout {
  return parseLayout(null).layout
}

/** Reads stored layout JSON text leniently. */
export function parseLayoutJSON(raw: string | null | undefined): { layout: Layout; warnings: Warning[] } {
  const t = (raw ?? '').trim()
  if (t === '' || t === 'null') return parseLayout(null)
  let value: unknown
  try {
    value = JSON.parse(t)
  } catch {
    return { layout: parseLayout(null).layout, warnings: [{ code: Warn.BadValue, message: 'edzet_layout is not valid JSON' }] }
  }
  return parseLayout(value)
}

/** Body dialect of a layout value (1 when absent). */
export function dialectOf(raw: unknown): number {
  let value = raw
  if (typeof raw === 'string') {
    try {
      value = JSON.parse(raw)
    } catch {
      return 1
    }
  }
  return isPlainObject(value) && value.dialect === 2 ? 2 : 1
}

/** Reads an edzet_layout value leniently: invalid values are ignored and reported. */
export function parseLayout(raw: unknown): { layout: Layout; warnings: Warning[] } {
  const v = new Validation()
  const layout: Layout = { dialect: 1, page: undefined as unknown as Page, numbering: { headings: {}, pages: {} }, notes: undefined as unknown as Notes }
  let root: Raw | null = isPlainObject(raw) ? raw : null
  if (raw !== null && raw !== undefined && root === null) v.add(Warn.BadValue, 'edzet_layout must be a mapping')
  if (root === null) root = {}
  const known = new Set(['dialect', 'profile', 'page', 'defaults', 'styles', 'headers', 'footers', 'watermark', 'numbering', 'notes', 'comments', 'citations'])
  for (const key of sortStrings(Object.keys(root))) if (!known.has(key)) v.add(Warn.UnknownLayoutKey, 'unknown key edzet_layout.' + key)
  const d = root.dialect
  if (d !== undefined && d !== null) {
    if (d === 1 || d === 2) layout.dialect = d
    else v.add(Warn.BadValue, 'dialect must be 1 or 2')
  }
  layout.page = parsePage(v, root.page)
  const defaults = parseDefaults(v, root.defaults)
  if (defaults) layout.defaults = defaults
  const styles = parseStyles(v, root.styles)
  if (styles) layout.styles = styles
  const headers = parseBands(v, root.headers, 'headers')
  if (headers) layout.headers = headers
  const footers = parseBands(v, root.footers, 'footers')
  if (footers) layout.footers = footers
  const watermark = parseWatermark(v, root.watermark)
  if (watermark) layout.watermark = watermark
  layout.numbering = parseNumbering(v, root.numbering)
  layout.notes = parseNotes(v, root.notes)
  const comments = parseComments(v, root.comments)
  if (comments) layout.comments = comments
  const citations = parseCitationsConfig(v, root.citations)
  if (citations) layout.citations = citations
  return { layout: applyProfile(layout, root.profile, v), warnings: v.warnings }
}

/** Delay an inferred profile until the resolver has the user’s writing preferences. */
export function withAutomaticProfile(layout: Layout, id: ProfileID): Layout {
  return layout.profile ? layout : { ...layout, profile: id, automaticProfile: true }
}

/** Overlay document formatting without writing inferred values into the raw file. */
export function applyProfile(layout: Layout, raw: unknown, v = new Validation(), settings?: ResolveBase): Layout {
  if (raw == null) return layout
  let profile: StyleProfile
  if (raw === 'english' || raw === 'dhivehi') {
    profile = builtin().profiles[raw]
  } else if (isPlainObject(raw) && typeof raw.id === 'string' && validName(raw.id)
    && isPlainObject(raw.defaults) && isPlainObject(raw.styles)
    && typeof raw.name === 'string' && raw.name.trim() && runeLength(raw.name) <= 128) {
    unknownKeys(v, raw, 'profile', 'id', 'name', 'defaults', 'styles')
    profile = { id: raw.id, name: raw.name, defaults: raw.defaults, styles: raw.styles as StyleProfile['styles'] }
  } else {
    v.add(Warn.BadValue, 'profile must be english, dhivehi or a snapshot with id, name, defaults and styles')
    return layout
  }
  const defaults = parseDefaults(v, profile.defaults)
  const styles = parseStyles(v, profile.styles) ?? {}
  if (settings && defaults) {
    // Leave customized app preferences to the ordinary cascade, below
    // explicit document formatting but above an automatic profile.
    if (safeFontFamily(settings.englishFont ?? '')) delete defaults.enFont
    if (safeFontFamily(settings.dhivehiFont ?? '')) {
      delete defaults.dvFont
      for (const style of Object.values(styles)) if (style.props) delete style.props.dvFont
    }
    const lh = settings.lineHeight ?? 0
    if (lh >= 0.5 && lh <= 5 && lh !== 1.85) delete defaults.lineHeight
  }
  // Profile Normal contributes to the base, beneath explicit document defaults.
  const base = overlay(defaults, styles.Normal?.props)
  if (styles.Normal) delete styles.Normal.props
  for (const [name, style] of Object.entries(layout.styles ?? {})) {
    const old = styles[name]
    styles[name] = old ? { ...old, ...style, props: overlay(old.props, style.props) } : style
  }
  return { ...layout, profile: typeof raw === 'string' ? raw as ProfileID : profile,
    defaults: overlay(base, layout.defaults), styles }
}

function overlay(base?: Props | null, overrides?: Props): Props {
  const result = { ...base }
  if (overrides?.font) {
    delete result.dvFont
    delete result.enFont
  }
  return Object.assign(result, overrides)
}

function asMap(v: Validation, raw: unknown, path: string): Raw | null {
  if (raw === null || raw === undefined) return null
  if (!isPlainObject(raw)) {
    v.add(Warn.BadValue, path + ' must be a mapping')
    return null
  }
  return raw
}

function lengthField(v: Validation, m: Raw, key: string, path: string, min: number, max: number): number | null {
  const raw = m[key]
  if (raw === undefined || raw === null) return null
  const text = valueText(raw) ?? ''
  const l = parseLengthText(text) ?? canonicalLength(text)
  if (!l || l.unit !== 'tw') {
    v.add(Warn.BadValue, `invalid length ${goQuote(text)} at ${path}.${key}`)
    return null
  }
  if (l.v < min || l.v > max) {
    v.add(Warn.BadValue, `${path}.${key} is out of range`)
    return l.v < min ? min : max
  }
  return l.v
}

function stringField(v: Validation, m: Raw, key: string, path: string, ...allowed: string[]): string | null {
  const raw = m[key]
  if (raw === undefined || raw === null) return null
  if (typeof raw !== 'string') {
    v.add(Warn.BadValue, `${path}.${key} must be text`)
    return null
  }
  if (allowed.length === 0) return raw
  for (const a of allowed) if (a.toLowerCase() === raw.toLowerCase()) return a
  v.add(Warn.BadValue, `invalid value ${goQuote(raw)} at ${path}.${key}`)
  return null
}

function boolField(v: Validation, m: Raw, key: string, path: string): boolean | null {
  const raw = m[key]
  if (raw === undefined || raw === null) return null
  const b = parseBool(raw)
  if (b === null) v.add(Warn.BadValue, `${path}.${key} must be true or false`)
  return b
}

function intField(v: Validation, m: Raw, key: string, path: string, min: number, max: number): number | null {
  const raw = m[key]
  if (raw === undefined || raw === null) return null
  let f: number | null = typeof raw === 'number' ? raw : null
  if (f === null && typeof raw === 'string' && /^[+-]?\d+$/.test(trimSpace(raw))) f = parseInt(trimSpace(raw), 10)
  if (f === null || !Number.isInteger(f)) {
    v.add(Warn.BadValue, `${path}.${key} must be a whole number`)
    return null
  }
  if (f < min || f > max) {
    v.add(Warn.BadValue, `${path}.${key} is out of range`)
    return f < min ? min : max
  }
  return f
}

function unknownKeys(v: Validation, m: Raw, path: string, ...known: string[]) {
  for (const k of sortStrings(Object.keys(m))) if (!known.includes(k)) v.add(Warn.UnknownLayoutKey, 'unknown key ' + path + '.' + k)
}

const maxPageTwips = 56693

function twips(text: string | undefined): number {
  return parseLengthText(text ?? '')?.v ?? 0
}

function parsePage(v: Validation, raw: unknown): Page {
  const b = builtin()
  const page: Page = {
    size: b.page.size,
    orientation: b.page.orientation,
    width: 0,
    height: 0,
    margins: {
      top: twips(b.page.margins.top),
      bottom: twips(b.page.margins.bottom),
      start: twips(b.page.margins.start),
      end: twips(b.page.margins.end),
      header: twips(b.page.margins.header),
      footer: twips(b.page.margins.footer),
    },
    columns: { count: 1, gap: twips(b.page.columnGap) },
  }
  const m = asMap(v, raw, 'page')
  let width = 0
  let height = 0
  if (m) {
    page.set = true
    unknownKeys(v, m, 'page', 'size', 'width', 'height', 'orientation', 'margins', 'mirrorMargins', 'verticalAlign', 'columns', 'border', 'background')
    const sizes = sortStrings(['custom', ...Object.keys(b.pageSizes)])
    const size = stringField(v, m, 'size', 'page', ...sizes)
    if (size !== null) page.size = size
    const orientation = stringField(v, m, 'orientation', 'page', 'portrait', 'landscape')
    if (orientation !== null) page.orientation = orientation
    width = lengthField(v, m, 'width', 'page', 1440, maxPageTwips) ?? 0
    height = lengthField(v, m, 'height', 'page', 1440, maxPageTwips) ?? 0
    const mm = asMap(v, m.margins, 'page.margins')
    if (mm) {
      unknownKeys(v, mm, 'page.margins', 'top', 'bottom', 'start', 'end', 'header', 'footer', 'gutter')
      for (const key of ['top', 'bottom', 'start', 'end', 'header', 'footer', 'gutter'] as const) {
        const n = lengthField(v, mm, key, 'page.margins', 0, 5669)
        if (n !== null) page.margins[key] = n
      }
    }
    const mirror = boolField(v, m, 'mirrorMargins', 'page')
    if (mirror !== null) page.mirrorMargins = mirror
    const valign = stringField(v, m, 'verticalAlign', 'page', 'top', 'center', 'bottom')
    if (valign !== null) page.verticalAlign = valign
    const cm = asMap(v, m.columns, 'page.columns')
    if (cm) {
      unknownKeys(v, cm, 'page.columns', 'count', 'gap', 'rule')
      const count = intField(v, cm, 'count', 'page.columns', 1, 4)
      if (count !== null) page.columns.count = count
      const gap = lengthField(v, cm, 'gap', 'page.columns', 0, 5669)
      if (gap !== null) page.columns.gap = gap
      const rule = boolField(v, cm, 'rule', 'page.columns')
      if (rule !== null) page.columns.rule = rule
    }
    const bm = asMap(v, m.border, 'page.border')
    if (bm) {
      unknownKeys(v, bm, 'page.border', 'line', 'offset', 'pages')
      const border: { line: string; offset?: number; pages?: string } = { line: '' }
      const line = stringField(v, bm, 'line', 'page.border')
      if (line !== null) {
        const parsed = parseBorder(line)
        if (parsed) border.line = borderString(parsed)
        else v.add(Warn.BadValue, 'invalid page.border.line')
      }
      const offset = lengthField(v, bm, 'offset', 'page.border', 0, 2835)
      if (offset !== null) border.offset = offset
      const pages = stringField(v, bm, 'pages', 'page.border', 'all', 'first', 'notFirst')
      if (pages !== null) border.pages = pages
      if (border.line !== '') page.border = border
    }
    const bg = stringField(v, m, 'background', 'page')
    if (bg !== null) {
      const c = parseColor(bg)
      if (c) page.background = c
      else v.add(Warn.BadValue, 'invalid page.background')
    }
  }
  const named = b.pageSizes[page.size]
  if (named) {
    width = twips(named.width)
    height = twips(named.height)
  } else if (width === 0 || height === 0) {
    if (page.size === 'custom') v.add(Warn.BadValue, 'page.size custom needs width and height')
    page.size = b.page.size
    width = twips(b.pageSizes[page.size]?.width)
    height = twips(b.pageSizes[page.size]?.height)
  }
  if ((page.orientation === 'landscape' && width < height) || (page.orientation === 'portrait' && width > height)) {
    ;[width, height] = [height, width]
  }
  page.width = width
  page.height = height
  return page
}

function parseDefaults(v: Validation, raw: unknown): Props | null {
  const m = asMap(v, raw, 'defaults')
  if (!m) return null
  const props = v.validateProps(m, 'defaults', 'defaults')
  return Object.keys(props).length ? props : null
}

export function parseStyles(v: Validation, raw: unknown): Record<string, Style> | null {
  const m = asMap(v, raw, 'styles')
  if (!m) return null
  const styles: Record<string, Style> = {}
  for (const name of sortStrings(Object.keys(m))) {
    if (!validName(name)) {
      v.add(Warn.BadValue, `invalid style name ${goQuote(name)}`)
      continue
    }
    const sm = asMap(v, m[name], 'styles.' + name)
    if (!sm) continue
    const style: Style = {}
    const rest: Raw = {}
    for (const [k, val] of Object.entries(sm)) if (k !== 'type' && k !== 'basedOn' && k !== 'next') rest[k] = val
    const type = stringField(v, sm, 'type', 'styles.' + name, 'paragraph', 'character', 'table')
    if (type !== null && type !== 'paragraph') style.type = type
    for (const key of ['basedOn', 'next'] as const) {
      const s = stringField(v, sm, key, 'styles.' + name)
      if (s !== null) {
        if (validName(s)) style[key] = s
        else v.add(Warn.BadValue, `invalid style name ${goQuote(s)} at styles.${name}.${key}`)
      }
    }
    const props = v.validateProps(rest, 'style', 'styles.' + name)
    if (Object.keys(props).length) style.props = props
    styles[name] = style
  }
  return Object.keys(styles).length ? styles : null
}

function parseSlot(v: Validation, raw: unknown, path: string): Slot | undefined {
  if (raw === null || raw === undefined) return undefined
  if (typeof raw === 'string') {
    if (raw === '') return undefined
    if (/[\n\r]/.test(raw)) {
      v.add(Warn.BadValue, path + ' must be one line; use {blocks: ...} for several')
      return undefined
    }
    return { text: raw }
  }
  if (isPlainObject(raw)) {
    unknownKeys(v, raw, path, 'blocks')
    const s = stringField(v, raw, 'blocks', path)
    return s ? { blocks: s } : undefined
  }
  v.add(Warn.BadValue, path + ' must be text')
  return undefined
}

function parseBands(v: Validation, raw: unknown, path: string): Record<string, Band> | null {
  const m = asMap(v, raw, path)
  if (!m) return null
  const bands: Record<string, Band> = {}
  for (const name of sortStrings(Object.keys(m))) {
    if (!validName(name)) {
      v.add(Warn.BadValue, `invalid ${path} name ${goQuote(name)}`)
      continue
    }
    const p = path + '.' + name
    const value = m[name]
    if (typeof value === 'string') {
      if (value === 'none') bands[name] = { none: true }
      else v.add(Warn.BadValue, p + ' must be a mapping or none')
      continue
    }
    const bm = asMap(v, value, p)
    if (!bm) continue
    unknownKeys(v, bm, p, 'start', 'center', 'end', 'rule', 'style')
    const band: Band = {}
    const start = parseSlot(v, bm.start, p + '.start')
    const center = parseSlot(v, bm.center, p + '.center')
    const end = parseSlot(v, bm.end, p + '.end')
    if (start) band.start = start
    if (center) band.center = center
    if (end) band.end = end
    const rule = boolField(v, bm, 'rule', p)
    if (rule !== null) band.rule = rule
    const style = stringField(v, bm, 'style', p)
    if (style !== null) {
      if (validName(style)) band.style = style
      else v.add(Warn.BadValue, p + '.style is not a valid style name')
    }
    bands[name] = band
  }
  return Object.keys(bands).length ? bands : null
}

function parseWatermark(v: Validation, raw: unknown): Watermark | null {
  const m = asMap(v, raw, 'watermark')
  if (!m) return null
  unknownKeys(v, m, 'watermark', 'text', 'image', 'color', 'opacity', 'angle', 'size', 'width')
  const w: Watermark = {}
  const text = stringField(v, m, 'text', 'watermark')
  if (text !== null) {
    if (runeLength(text) > 200 || /[\n\r]/.test(text)) v.add(Warn.BadValue, 'watermark.text is too long')
    else w.text = text
  }
  const image = stringField(v, m, 'image', 'watermark')
  if (image !== null) {
    if (safeImagePath(image)) w.image = image
    else v.add(Warn.UnsafeImage, 'watermark.image must be a vault assets path')
  }
  const color = stringField(v, m, 'color', 'watermark')
  if (color !== null) {
    const c = parseColor(color)
    if (c) w.color = c
    else v.add(Warn.BadValue, 'invalid watermark.color')
  }
  if (m.opacity !== undefined && m.opacity !== null) {
    const spec = { name: 'opacity', groups: [], type: 'number', minNum: 0, maxNum: 1 }
    const { value, problem } = canonicalValue(spec, m.opacity)
    if (!problem && typeof value === 'number') w.opacity = value
    else v.add(Warn.BadValue, 'watermark.opacity must be between 0 and 1')
  }
  const angle = intField(v, m, 'angle', 'watermark', -90, 90)
  if (angle !== null) w.angle = angle
  if (m.size !== undefined && m.size !== null) {
    const { value, problem } = canonicalValue(findSpec('span', 'size')!, m.size)
    if (!problem || problem.clamped) w.size = typeof value === 'string' ? value : ''
    else v.add(Warn.BadValue, 'invalid watermark.size')
  }
  if (m.width !== undefined && m.width !== null) {
    const { value, problem } = canonicalValue(findSpec('image', 'width')!, m.width)
    if (!problem || problem.clamped) w.width = typeof value === 'string' ? value : ''
    else v.add(Warn.BadValue, 'invalid watermark.width')
  }
  if (!w.size) delete w.size
  if (!w.width) delete w.width
  if (!w.text && !w.image) return null
  return w
}

function parseNumbering(v: Validation, raw: unknown): Numbering {
  const n: Numbering = { headings: {}, pages: {} }
  const m = asMap(v, raw, 'numbering')
  if (!m) return n
  unknownKeys(v, m, 'numbering', 'headings', 'pages', 'captions')
  const hm = asMap(v, m.headings, 'numbering.headings')
  if (hm) {
    unknownKeys(v, hm, 'numbering.headings', 'enabled', 'levels', 'format')
    const enabled = boolField(v, hm, 'enabled', 'numbering.headings')
    if (enabled !== null) n.headings.enabled = enabled
    const levels = hm.levels
    if (levels !== undefined && levels !== null) {
      if (!Array.isArray(levels) || levels.length > 9) {
        v.add(Warn.BadValue, 'numbering.headings.levels must be a list of up to 9 patterns')
      } else {
        n.headings.levels = levels.map((item) => {
          if (typeof item !== 'string' || runeLength(item) > 40 || /[\n\r]/.test(item)) {
            v.add(Warn.BadValue, 'invalid heading number pattern')
            return ''
          }
          return item
        })
      }
    }
    const format = stringField(v, hm, 'format', 'numbering.headings')
    if (format !== null) {
      if (numberFormats.has(format)) n.headings.format = format
      else v.add(Warn.BadValue, 'invalid numbering.headings.format')
    }
    if (n.headings.enabled && !n.headings.levels?.length) n.headings.levels = ['%1.', '%1.%2', '%1.%2.%3']
  }
  const pm = asMap(v, m.pages, 'numbering.pages')
  if (pm) {
    unknownKeys(v, pm, 'numbering.pages', 'start', 'format')
    const start = intField(v, pm, 'start', 'numbering.pages', 0, 10000)
    if (start !== null) n.pages.start = start
    const format = stringField(v, pm, 'format', 'numbering.pages')
    if (format !== null) {
      if (numberFormats.has(format)) n.pages.format = format
      else v.add(Warn.BadValue, 'invalid numbering.pages.format')
    }
  }
  const cm = asMap(v, m.captions, 'numbering.captions')
  if (cm) {
    unknownKeys(v, cm, 'numbering.captions', 'figure', 'table', 'equation')
    for (const kind of ['figure', 'table', 'equation']) {
      const s = stringField(v, cm, kind, 'numbering.captions')
      if (s !== null) {
        if (runeLength(s) <= 60 && !/[\n\r]/.test(s)) (n.captions ??= {})[kind] = s
        else v.add(Warn.BadValue, 'invalid caption pattern')
      }
    }
  }
  return n
}

function parseNotes(v: Validation, raw: unknown): Notes {
  const n: Notes = { footnoteFormat: 'decimal', endnoteFormat: 'lower-roman', restart: 'never' }
  const m = asMap(v, raw, 'notes')
  if (!m) return n
  unknownKeys(v, m, 'notes', 'footnoteFormat', 'endnoteFormat', 'restart')
  for (const key of ['footnoteFormat', 'endnoteFormat'] as const) {
    const s = stringField(v, m, key, 'notes')
    if (s !== null) {
      if (numberFormats.has(s)) n[key] = s
      else v.add(Warn.BadValue, 'invalid notes.' + key)
    }
  }
  const restart = stringField(v, m, 'restart', 'notes', 'never', 'page', 'section')
  if (restart !== null) n.restart = restart
  return n
}

function parseComments(v: Validation, raw: unknown): Record<string, Note> | null {
  const m = asMap(v, raw, 'comments')
  if (!m) return null
  const out: Record<string, Note> = {}
  for (const id of sortStrings(Object.keys(m))) {
    if (!validName(id)) {
      v.add(Warn.BadValue, `invalid comment id ${goQuote(id)}`)
      continue
    }
    const cm = asMap(v, m[id], 'comments.' + id)
    if (!cm) continue
    unknownKeys(v, cm, 'comments.' + id, 'author', 'date', 'text')
    const note: Note = {}
    for (const key of ['author', 'date', 'text'] as const) {
      const s = stringField(v, cm, key, 'comments.' + id)
      if (s) note[key] = s
    }
    out[id] = note
  }
  return Object.keys(out).length ? out : null
}

function parseCitationsConfig(v: Validation, raw: unknown): CitationConfig | null {
  const m = asMap(v, raw, 'citations')
  if (!m) return null
  unknownKeys(v, m, 'citations', 'style', 'locale', 'autoBibliography', 'bibliographyTitle')
  const cfg: CitationConfig = {}
  const style = stringField(v, m, 'style', 'citations', 'apa7', 'mla9', 'chicago17-author-date', 'chicago17-notes', 'harvard', 'ieee', 'vancouver')
  if (style !== null) cfg.style = style
  const locale = stringField(v, m, 'locale', 'citations', 'en', 'dv', 'auto')
  if (locale !== null) cfg.locale = locale
  const autoBib = boolField(v, m, 'autoBibliography', 'citations')
  if (autoBib !== null) cfg.autoBibliography = autoBib
  const bibTitle = stringField(v, m, 'bibliographyTitle', 'citations')
  if (bibTitle !== null) {
    if (runeLength(bibTitle) > 200 || /[\n\r]/.test(bibTitle)) v.add(Warn.BadValue, 'citations.bibliographyTitle is too long')
    else cfg.bibliographyTitle = bibTitle
  }
  return cfg
}

function stripNulls(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(stripNulls)
  if (isPlainObject(v)) {
    const out: Raw = {}
    for (const [k, val] of Object.entries(v)) if (val !== null && val !== undefined) out[k] = stripNulls(val)
    return out
  }
  return v
}

/** Strictly checks an edzet_layout value; writes are rejected when it returns any problem. */
export function validateLayout(raw: unknown): Warning[] {
  const stripped = stripNulls(raw)
  const { warnings } = parseLayout(stripped)
  return [...warnings, ...styleCycleWarnings(parseLayout(stripped).layout)]
}

/** RFC 7386 JSON merge patch. */
export function mergePatch(target: unknown, patch: unknown): unknown {
  if (!isPlainObject(patch)) return patch
  const out: Raw = isPlainObject(target) ? { ...target } : {}
  for (const [k, v] of Object.entries(patch)) {
    if (v === null) delete out[k]
    // A named profile is an entire snapshot. Replacing it clears old custom styles.
    else if (k === 'profile' && isPlainObject(v) && Object.hasOwn(v, 'id')) out[k] = mergePatch({}, v)
    else out[k] = mergePatch(out[k], v)
  }
  return out
}

export class LayoutProblems extends Error {
  problems: Warning[]
  constructor(problems: Warning[]) {
    super(problems.map((w) => (w.line ? `line ${w.line}: ${w.message}` : w.message)).join('; '))
    this.problems = problems
  }
}

/**
 * Applies a merge patch to a stored layout value after strict validation.
 * Keys the patch does not touch, including unknown ones, are kept. Returns
 * null when the merged layout is empty.
 */
export function patchLayout(current: unknown, patch: unknown): Record<string, unknown> | null {
  if (!isPlainObject(patch)) throw new Error('layout patch must be a JSON object')
  const problems = validateLayout(patch)
  if (problems.length) throw new LayoutProblems(problems)
  const merged = mergePatch(isPlainObject(current) ? current : {}, patch) as Raw
  const cycles = styleCycleWarnings(parseLayout(stripNulls(merged)).layout)
  if (cycles.length) throw new LayoutProblems(cycles)
  return Object.keys(merged).length ? merged : null
}
