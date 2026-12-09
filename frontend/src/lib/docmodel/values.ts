import { builtin, schema, type PropSpec } from './schema'
import type { PropValue } from './types'

/**
 * A validated length. Absolute lengths are integer twips (1pt = 20 twips) so
 * Go and TypeScript compare exactly; em and percent keep thousandths.
 */
export interface Length {
  unit: 'tw' | 'em' | '%'
  v: number
}

const lengthPattern = /^(-?)(\d{1,4})(?:\.(\d{1,3}))?(pt|mm|cm|in|em|%)$/
const numberPattern = /^(-?)(\d{1,4})(?:\.(\d{1,3}))?$/
const intPattern = /^-?\d{1,7}$/
const colorPattern = /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/
const fontPattern = /^[\p{L}\p{M}\p{N} ._+()-]{1,120}$/u
export const namePattern = /^[\p{L}\p{N}_-]{1,64}$/u
const langPattern = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$/
const frPattern = /^(\d{1,3})(?:\.(\d{1,3}))?fr$/
const canonLenPattern = /^(-?\d+)tw$|^(-?\d+(?:\.\d{1,3})?)(em|%)$/

/** Go unicode.IsSpace: JavaScript \s without U+FEFF, plus U+0085. */
const goSpace = '\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000'
const trimPattern = new RegExp(`^[${goSpace}]+|[${goSpace}]+$`, 'g')
const fieldsPattern = new RegExp(`[${goSpace}]+`)

/** Go strings.TrimSpace. */
export function trimSpace(s: string): string {
  return s.replace(trimPattern, '')
}

/** Go strings.Fields. */
export function fields(s: string): string[] {
  const t = trimSpace(s)
  return t === '' ? [] : t.split(fieldsPattern)
}

export function runeLength(s: string): number {
  let n = 0
  for (const _ of s) n++
  return n
}

export function milli(sign: string, whole: string, frac: string): number {
  const n = parseInt(whole, 10) || 0
  const f = frac ? parseInt((frac + '00').slice(0, 3), 10) : 0
  const v = n * 1000 + f
  return sign === '-' ? -v : v
}

export function roundDiv(a: number, b: number): number {
  if (a < 0) return -roundDiv(-a, b)
  return Math.floor((2 * a + b) / (2 * b))
}

/** Go-compatible integer division (truncates toward zero). */
function quo(a: number, b: number): number {
  return Math.trunc(a / b)
}

export function formatMilli(v: number): string {
  let sign = ''
  if (v < 0) {
    sign = '-'
    v = -v
  }
  let s = String(quo(v, 1000))
  const frac = v % 1000
  if (frac !== 0) s += '.' + String(frac).padStart(3, '0').replace(/0+$/, '')
  return sign + s
}

export function formatTwipsPt(t: number): string {
  let sign = ''
  if (t < 0) {
    sign = '-'
    t = -t
  }
  let s = String(quo(t, 20))
  const rem = t % 20
  if (rem !== 0) s += '.' + String(rem * 5).padStart(2, '0').replace(/0+$/, '')
  return sign + s
}

export function lengthString(l: Length): string {
  return l.unit === 'tw' ? `${l.v}tw` : formatMilli(l.v) + l.unit
}

export function lengthCSS(l: Length): string {
  return l.unit === 'tw' ? formatTwipsPt(l.v) + 'pt' : formatMilli(l.v) + l.unit
}

export function parseLengthText(s: string): Length | null {
  const m = lengthPattern.exec(trimSpace(s))
  if (!m) return null
  const v = milli(m[1] ?? '', m[2] ?? '', m[3] ?? '')
  switch (m[4]) {
    case 'pt':
      return { unit: 'tw', v: roundDiv(v, 50) }
    case 'mm':
      return { unit: 'tw', v: roundDiv(v * 72, 1270) }
    case 'cm':
      return { unit: 'tw', v: roundDiv(v * 72, 127) }
    case 'in':
      return { unit: 'tw', v: roundDiv(v * 36, 25) }
    case 'em':
      return { unit: 'em', v }
  }
  return { unit: '%', v }
}

export const parseLength = parseLengthText

/** Reads a canonical length value ("240tw", "60%", "0.05em"). */
export function canonicalLength(v: unknown): Length | null {
  if (typeof v !== 'string') return null
  const m = canonLenPattern.exec(v)
  if (!m) return null
  if (m[1]) return { unit: 'tw', v: parseInt(m[1], 10) }
  let num = m[2] ?? ''
  let sign = ''
  if (num.startsWith('-')) {
    sign = '-'
    num = num.slice(1)
  }
  const [whole, frac = ''] = num.split('.')
  return { unit: m[3] as 'em' | '%', v: milli(sign, whole ?? '', frac) }
}

function unitAllowed(l: Length, units?: string[]): boolean {
  const list = units && units.length ? units : ['abs']
  return list.some((u) => (u === 'abs' && l.unit === 'tw') || u === l.unit)
}

export function parseColor(s: string): string | null {
  s = trimSpace(s)
  if (colorPattern.test(s)) {
    s = s.toLowerCase()
    if (s.length === 4) s = '#' + s[1]!.repeat(2) + s[2]!.repeat(2) + s[3]!.repeat(2)
    return s
  }
  const hex = builtin().colors[s.toLowerCase()]
  return hex ?? null
}

const borderStyles = new Set(['solid', 'dashed', 'dotted', 'double'])

export interface Border {
  none?: boolean
  width: number
  style: string
  color: string
}

export function borderString(b: Border): string {
  return b.none ? 'none' : `${b.width}tw ${b.style} ${b.color}`
}

export function borderCSS(b: Border): string {
  return b.none ? 'none' : `${formatTwipsPt(b.width)}pt ${b.style} ${b.color}`
}

function parseBorderText(s: string): Border | null {
  const f = fields(s)
  if (f.length === 1 && f[0]!.toLowerCase() === 'none') return { none: true, width: 0, style: '', color: '' }
  if (f.length !== 3) return null
  const width = parseLengthText(f[0]!) ?? canonicalLength(f[0]!)
  if (!width || width.unit !== 'tw' || width.v < 0 || width.v > 400) return null
  const style = f[1]!.toLowerCase()
  if (!borderStyles.has(style)) return null
  const color = parseColor(f[2]!)
  if (!color) return null
  return { width: width.v, style, color }
}

export function parseBorder(v: unknown): Border | null {
  return typeof v === 'string' ? parseBorderText(v) : null
}

export interface TabStop {
  pos: number
  align: string
  leader: string
}

const tabAligns = new Set(['start', 'center', 'end', 'decimal'])
const tabLeaders = new Set(['none', 'dot', 'dash', 'underline', 'heavy'])

function parseTabsText(s: string): TabStop[] | null {
  const stops: TabStop[] = []
  for (let part of s.split(',')) {
    part = trimSpace(part)
    if (part === '') return null
    const f = part.split(':')
    if (f.length < 1 || f.length > 3) return null
    const pos = parseLengthText(f[0]!) ?? canonicalLength(f[0]!)
    if (!pos || pos.unit !== 'tw' || pos.v < 0 || pos.v > 56693) return null
    const stop: TabStop = { pos: pos.v, align: 'start', leader: 'none' }
    if (f.length > 1) {
      stop.align = f[1]!.toLowerCase()
      if (!tabAligns.has(stop.align)) return null
    }
    if (f.length > 2) {
      stop.leader = f[2]!.toLowerCase()
      if (!tabLeaders.has(stop.leader)) return null
    }
    stops.push(stop)
  }
  if (stops.length === 0 || stops.length > 32) return null
  return stops.map((s, i) => ({ s, i })).sort((a, b) => a.s.pos - b.s.pos || a.i - b.i).map((x) => x.s)
}

export function parseTabs(v: unknown): TabStop[] | null {
  return typeof v === 'string' ? parseTabsText(v) : null
}

function formatTabs(stops: TabStop[]): string {
  return stops.map((s) => `${s.pos}tw:${s.align}:${s.leader}`).join(',')
}

/** Validates a font family name: the one sanitizer for names that reach CSS. */
export function safeFontFamily(s: string): string | null {
  s = trimSpace(s)
  return fontPattern.test(s) ? s : null
}

export function validName(s: string): boolean {
  return namePattern.test(s)
}

export function valueText(v: unknown): string | null {
  switch (typeof v) {
    case 'string':
      return v
    case 'boolean':
      return v ? 'true' : 'false'
    case 'number':
      if (!Number.isFinite(v)) return null
      return String(v)
  }
  return null
}

export function parseBool(v: unknown): boolean | null {
  if (typeof v === 'boolean') return v
  if (typeof v === 'string') {
    const t = trimSpace(v).toLowerCase()
    if (t === 'true') return true
    if (t === 'false') return false
  }
  return null
}

function roundHalfAway(x: number): number {
  return x < 0 ? -Math.round(-x) : Math.round(x)
}

function numberMilli(v: unknown): number | null {
  const text = valueText(v)
  if (text === null) return null
  if (typeof v === 'number') {
    if (Math.abs(v) >= 10000) return null
    return roundHalfAway(v * 1000)
  }
  const m = numberPattern.exec(trimSpace(text))
  if (!m) return null
  return milli(m[1] ?? '', m[2] ?? '', m[3] ?? '')
}

function listItems(s: string, max: number): string[] | null {
  const parts = s.split(',')
  if (parts.length === 0 || parts.length > max) return null
  const out: string[] = []
  for (let part of parts) {
    part = trimSpace(part)
    if (part === '' || runeLength(part) > 16) return null
    out.push(part)
  }
  return out
}

export interface ValueProblem {
  clamped: boolean
  message: string
}

export type CanonicalResult = { value: PropValue | null; problem: ValueProblem | null }

function goQuote(s: string): string {
  return JSON.stringify(s)
}

/** Validates v for spec and returns its canonical form. */
export function canonicalValue(spec: PropSpec, v: unknown): CanonicalResult {
  const bad = (): CanonicalResult => ({ value: null, problem: { clamped: false, message: `invalid value ${goQuote(valueText(v) ?? '')} for ${spec.name}` } })
  const ok = (value: PropValue): CanonicalResult => ({ value, problem: null })
  const clamp = (value: PropValue, message: string): CanonicalResult => ({ value, problem: { clamped: true, message } })
  const text = valueText(v)
  if (text === null) return bad()
  const limits = schema().limits
  switch (spec.type) {
    case 'bool': {
      const b = parseBool(v)
      return b === null ? bad() : ok(b)
    }
    case 'enum': {
      const b = parseBool(v)
      if (b !== null && spec.trueValue) return ok(b ? spec.trueValue : false)
      const t = trimSpace(text).toLowerCase()
      for (const value of spec.values ?? []) if (value.toLowerCase() === t) return ok(value)
      return bad()
    }
    case 'length': {
      const l = parseLengthText(text) ?? canonicalLength(text)
      if (!l || !unitAllowed(l, spec.units)) return bad()
      if (l.unit === 'tw') {
        if (spec.minLen && l.v < spec.minLen.v) return clamp(lengthString({ unit: 'tw', v: spec.minLen.v }), `${spec.name} ${text} is below the minimum ${lengthCSS(spec.minLen)}`)
        if (spec.maxLen && l.v > spec.maxLen.v) return clamp(lengthString({ unit: 'tw', v: spec.maxLen.v }), `${spec.name} ${text} is above the maximum`)
      } else if (l.unit === '%' && (l.v < 0 || l.v > 1000000)) {
        return bad()
      }
      return ok(lengthString(l))
    }
    case 'int': {
      let t = trimSpace(text)
      if (typeof v === 'number') {
        if (!Number.isInteger(v)) return bad()
        t = String(v)
      }
      if (!intPattern.test(t)) return bad()
      const n = parseInt(t, 10)
      if (spec.minNum !== undefined && n < spec.minNum) return clamp(Math.trunc(spec.minNum), `${spec.name} ${n} is below the minimum ${Math.trunc(spec.minNum)}`)
      if (spec.maxNum !== undefined && n > spec.maxNum) return clamp(Math.trunc(spec.maxNum), `${spec.name} ${n} is above the maximum ${Math.trunc(spec.maxNum)}`)
      return ok(n)
    }
    case 'number': {
      const m = numberMilli(v)
      if (m === null) return bad()
      if (spec.minNum !== undefined && m < spec.minNum * 1000) return clamp(spec.minNum, `${spec.name} ${text} is below the minimum`)
      if (spec.maxNum !== undefined && m > spec.maxNum * 1000) return clamp(spec.maxNum, `${spec.name} ${text} is above the maximum`)
      return ok(m / 1000)
    }
    case 'color': {
      const c = parseColor(text)
      return c === null ? bad() : ok(c)
    }
    case 'border': {
      const b = parseBorderText(text)
      return b === null ? bad() : ok(borderString(b))
    }
    case 'tabs': {
      const stops = parseTabsText(text)
      return stops === null ? bad() : ok(formatTabs(stops))
    }
    case 'font': {
      const f = safeFontFamily(text)
      return f === null ? bad() : ok(f)
    }
    case 'id':
    case 'name': {
      const t = trimSpace(text)
      return namePattern.test(t) ? ok(t) : bad()
    }
    case 'lang': {
      const t = trimSpace(text)
      return langPattern.test(t) ? ok(t) : bad()
    }
    case 'string':
    case 'revision':
      if (runeLength(text) > limits.stringLength || /[\n\r\x00]/.test(text)) return bad()
      return ok(text)
    case 'csv': {
      const items = listItems(text, limits.listLevels)
      return items === null ? bad() : ok(items.join(','))
    }
    case 'listFormats': {
      const items = listItems(text, limits.listLevels)
      if (items === null) return bad()
      const formats = builtin().listFormats
      for (let i = 0; i < items.length; i++) {
        const item = items[i]!.toLowerCase()
        if (!formats.includes(item)) return bad()
        items[i] = item
      }
      return ok(items.join(','))
    }
    case 'lengthList': {
      const parts = text.split(',')
      if (parts.length > limits.tableColumns) return bad()
      const out: string[] = []
      for (const part of parts) {
        const l = parseLengthText(trimSpace(part)) ?? canonicalLength(trimSpace(part))
        if (!l || !unitAllowed(l, spec.units) || l.v < 0) return bad()
        out.push(lengthString(l))
      }
      return ok(out.join(','))
    }
    case 'tracks': {
      const parts = fields(text)
      if (parts.length === 0 || parts.length > 12) return bad()
      const out: string[] = []
      for (const part of parts) {
        if (part === 'auto') {
          out.push(part)
          continue
        }
        const m = frPattern.exec(part)
        if (m) {
          out.push(formatMilli(milli('', m[1] ?? '', m[2] ?? '')) + 'fr')
          continue
        }
        const l = parseLengthText(part) ?? canonicalLength(part)
        if (!l || l.unit === 'em' || l.v < 0) return bad()
        out.push(lengthString(l))
      }
      return ok(out.join(' '))
    }
    case 'margin': {
      const parts = fields(text)
      if (parts.length < 1 || parts.length > 4) return bad()
      let ls: Length[] = []
      for (const part of parts) {
        const l = parseLengthText(part) ?? canonicalLength(part)
        if (!l || l.unit !== 'tw' || l.v < 0 || l.v > 5669) return bad()
        ls.push(l)
      }
      if (ls.length === 1) ls = [ls[0]!, ls[0]!, ls[0]!, ls[0]!]
      else if (ls.length === 2) ls = [ls[0]!, ls[1]!, ls[0]!, ls[1]!]
      else if (ls.length === 3) ls = [ls[0]!, ls[1]!, ls[2]!, ls[1]!]
      return ok(ls.map(lengthString).join(' '))
    }
    case 'stripe': {
      const b = parseBool(v)
      if (b !== null) return ok(b)
      const c = parseColor(text)
      return c === null ? bad() : ok(c)
    }
  }
  return bad()
}
