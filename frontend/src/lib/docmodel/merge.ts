import type { Band, Slot } from './layout'
import type { Document } from './parse'
import { noteIDs } from './resolve'
import { formatDate } from './safety'
import { schema } from './schema'
import { Warn, type Block, type Inline, type Props, type Warning } from './types'
import { runeLength, trimSpace } from './values'

/** Describes a dynamic merge field token ({{name | ...}}) discovered in a document. */
export interface MergeFieldInfo {
  name: string
  format?: string
  dir?: string
  default?: string
  sample?: string
  count: number
  locations: string[]
}

const maxMergeNameRunes = 100
const mergeCurrencyPat = /^currency:([A-Za-z]{1,6})$/
const mergeNumberPat = /^number(?::([0-6]))?$/
const mergePercentPat = /^percent(?::([0-6]))?$/
const mergeDecimalPat = /^[+-]?(?:(?:\d+(?:,\d{3})*|\d+)(?:\.\d*)?|\.\d+)$/

function isASCIIPunct(c: string | undefined): boolean {
  if (c === undefined || c.length !== 1) return false
  return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

function escapeMergeQuote(s: string): string {
  return s.replace(/\\/g, '\\\\').replace(/"/g, '\\"')
}

function nonEmptyProps(p: Props): Props | undefined {
  return Object.keys(p).length > 0 ? p : undefined
}

/** Reports whether name is a valid trimmed merge field name (1..100 Unicode runes, no {, }, |, \n, \r). */
export function validMergeFieldName(name: string): boolean {
  if (!name || trimSpace(name) !== name) return false
  if (/[{}|\n\r]/.test(name)) return false
  const n = runeLength(name)
  return n >= 1 && n <= maxMergeNameRunes
}

/**
 * Returns the index just past the "}}" closing a merge token starting at s[i..i+2] === "{{",
 * or -1 if unclosed or structurally invalid.
 */
export function mergeTokenEnd(s: string, i: number): number {
  if (i + 3 >= s.length || s[i] !== '{' || s[i + 1] !== '{') return -1
  let quoted = false
  let j = i + 2
  while (j < s.length) {
    const c = s[j]!
    if (c === '\n' || c === '\r') return -1
    if (quoted) {
      if (c === '\\') {
        if (j + 1 >= s.length || s[j + 1] === '\n' || s[j + 1] === '\r') return -1
        j += 2
        continue
      }
      if (c === '"') quoted = false
      j++
      continue
    }
    if (c === '"') {
      quoted = true
      j++
    } else if (c === '{') {
      return -1
    } else if (c === '}') {
      if (j + 1 < s.length && s[j + 1] === '}') return j + 2
      return -1
    } else {
      j++
    }
  }
  return -1
}

function splitMergeParts(inner: string): string[] {
  const parts: string[] = []
  let start = 0
  let quoted = false
  let i = 0
  while (i < inner.length) {
    const c = inner[i]!
    if (quoted) {
      if (c === '\\' && i + 1 < inner.length) {
        i += 2
        continue
      }
      if (c === '"') quoted = false
      i++
      continue
    }
    if (c === '"') {
      quoted = true
      i++
      continue
    }
    if (c === '|') {
      parts.push(inner.slice(start, i))
      start = i + 1
    }
    i++
  }
  parts.push(inner.slice(start))
  return parts
}

function parseMergeQuoted(s: string): string | null {
  if (s.length < 2 || s[0] !== '"' || s[s.length - 1] !== '"') return null
  let out = ''
  let i = 1
  while (i < s.length - 1) {
    const c = s[i]!
    if (c === '\\') {
      if (i + 1 >= s.length - 1) return null
      const next = s[i + 1]!
      if (next === '"' || next === '\\') out += next
      else out += '\\' + next
      i += 2
      continue
    }
    if (c === '"') return null
    out += c
    i++
  }
  return out
}

function parseMergeTextValue(raw: string): string | null {
  if (!raw) return null
  if (raw[0] === '"') {
    const val = parseMergeQuoted(raw)
    if (val === null || /[\n\r]/.test(val)) return null
    if (runeLength(val) > schema().limits.stringLength) return null
    return val
  }
  if (/[ \t"\\\n\r]/.test(raw)) return null
  if (runeLength(raw) > schema().limits.stringLength) return null
  return raw
}

export function parseMergeFormat(raw: string): string | null {
  const s = trimSpace(raw)
  if (!s) return null
  const lower = s.toLowerCase()
  if (lower === 'date:iso' || lower === 'date:long' || lower === 'date:dv') return lower
  let m = mergeCurrencyPat.exec(lower)
  if (m) return 'currency:' + m[1]!.toUpperCase()
  m = mergeNumberPat.exec(lower)
  if (m) return m[1] !== undefined ? 'number:' + m[1] : 'number'
  m = mergePercentPat.exec(lower)
  if (m) return m[1] !== undefined ? 'percent:' + m[1] : 'percent'
  return null
}

function indexUnquotedChar(s: string, target: string): number {
  let quoted = false
  let i = 0
  while (i < s.length) {
    const c = s[i]!
    if (quoted) {
      if (c === '\\' && i + 1 < s.length) {
        i += 2
        continue
      }
      if (c === '"') quoted = false
      i++
      continue
    }
    if (c === '"') {
      quoted = true
      i++
      continue
    }
    if (c === target) return i
    i++
  }
  return -1
}

/** Parses a {{name}} or {{name | mod1 | ...}} token starting at s[i]. */
export function parseMergeToken(s: string, i: number, line: number): { node: Inline; end: number; warnings: Warning[] } | null {
  const end = mergeTokenEnd(s, i)
  if (end < 0) return null
  const inner = s.slice(i + 2, end - 2)
  const parts = splitMergeParts(inner)
  const name = trimSpace(parts[0]!)
  if (!validMergeFieldName(name)) return null
  const props: Props = {}
  const warnings: Warning[] = []
  const warn = (message: string) => warnings.push({ code: Warn.BadValue, ...(line ? { line } : {}), message })

  for (const rawMod of parts.slice(1)) {
    const mod = trimSpace(rawMod)
    if (!mod) {
      warn(`empty merge modifier in {{${name}}}`)
      continue
    }
    const eq = indexUnquotedChar(mod, '=')
    if (eq < 0) {
      const canon = parseMergeFormat(mod)
      if (canon !== null) props.format = canon
      else warn(`unknown merge modifier "${mod}" in {{${name}}}`)
      continue
    }
    const key = trimSpace(mod.slice(0, eq)).toLowerCase()
    let val = trimSpace(mod.slice(eq + 1))
    switch (key) {
      case 'format': {
        if (val.startsWith('"')) {
          const uq = parseMergeQuoted(val)
          if (uq === null) {
            warn(`invalid merge format "${val}" in {{${name}}}`)
            continue
          }
          val = uq
        }
        const canon = parseMergeFormat(val)
        if (canon !== null) props.format = canon
        else warn(`invalid merge format "${val}" in {{${name}}}`)
        break
      }
      case 'dir': {
        if (val.startsWith('"')) {
          const uq = parseMergeQuoted(val)
          if (uq === null) {
            warn(`invalid merge direction "${val}" in {{${name}}}`)
            continue
          }
          val = uq
        }
        const d = trimSpace(val).toLowerCase()
        if (d === 'ltr' || d === 'rtl') props.dir = d
        else warn(`invalid merge direction "${val}" in {{${name}}}`)
        break
      }
      case 'default':
      case 'sample': {
        const parsed = parseMergeTextValue(val)
        if (parsed === null) {
          warn(`invalid merge ${key} value in {{${name}}}`)
          continue
        }
        if (parsed !== '') props[key] = parsed
        else delete props[key]
        break
      }
      default:
        warn(`unknown merge modifier "${key}" in {{${name}}}`)
    }
  }
  const attrs = nonEmptyProps(props)
  const node: Inline = { kind: 'field', field: 'merge', arg: name, ...(attrs ? { attrs } : {}) }
  return { node, end, warnings }
}

/** Serializes a merge field name and its canonical attributes into canonical {{name}} or {{name | ...}} syntax. */
export function formatMergeToken(name: string, attrs?: Props): string {
  const clean = trimSpace(name)
  const parts: string[] = [clean]
  if (attrs) {
    if (typeof attrs.format === 'string' && attrs.format !== '') {
      const canon = parseMergeFormat(attrs.format)
      if (canon !== null) parts.push(canon)
    }
    if (attrs.dir === 'ltr' || attrs.dir === 'rtl') {
      parts.push('dir=' + attrs.dir)
    }
    if (typeof attrs.default === 'string' && attrs.default !== '') {
      parts.push(`default="${escapeMergeQuote(attrs.default)}"`)
    }
    if (typeof attrs.sample === 'string' && attrs.sample !== '') {
      parts.push(`sample="${escapeMergeQuote(attrs.sample)}"`)
    }
  }
  return '{{' + parts.join(' | ') + '}}'
}

/**
 * Formats a raw merge value according to a canonical format modifier
 * (date:iso, date:long, date:dv, currency:<CODE>, number[:N], percent[:N]).
 * Non-matching inputs are returned unchanged.
 */
export function formatMergeValue(raw: string, format?: string): string {
  if (!raw || !format) return raw
  const canon = parseMergeFormat(format)
  if (!canon) return raw
  const trimmed = trimSpace(raw)
  if (canon.startsWith('date:')) {
    let iso = trimmed
    if (iso.length > 10 && (iso[10] === 'T' || iso[10] === ' ')) iso = iso.slice(0, 10)
    const formatted = formatDate(iso, canon.slice(5))
    return formatted || raw
  }
  if (canon.startsWith('currency:')) {
    const code = canon.slice(9)
    const res = formatDecimalParts(trimmed, 2, true)
    if (!res) return raw
    const prefix = code === 'USD' ? '$' : code + ' '
    return (res.neg ? '-' : '') + prefix + res.text
  }
  if (canon === 'number') {
    const res = formatDecimalParts(trimmed, -1, true)
    if (!res) return raw
    return (res.neg ? '-' : '') + res.text
  }
  if (canon.startsWith('number:')) {
    const prec = parseInt(canon.slice(7), 10)
    const res = formatDecimalParts(trimmed, prec, true)
    if (!res) return raw
    return (res.neg ? '-' : '') + res.text
  }
  if (canon === 'percent') {
    const numStr = trimSpace(trimmed.endsWith('%') ? trimmed.slice(0, -1) : trimmed)
    const res = formatDecimalParts(numStr, -1, false)
    if (!res) return raw
    return (res.neg ? '-' : '') + res.text + '%'
  }
  if (canon.startsWith('percent:')) {
    const prec = parseInt(canon.slice(8), 10)
    const numStr = trimSpace(trimmed.endsWith('%') ? trimmed.slice(0, -1) : trimmed)
    const res = formatDecimalParts(numStr, prec, false)
    if (!res) return raw
    return (res.neg ? '-' : '') + res.text + '%'
  }
  return raw
}

function formatDecimalParts(s: string, prec: number, group: boolean): { text: string; neg: boolean } | null {
  if (!mergeDecimalPat.test(s)) return null
  let neg = false
  if (s[0] === '-') {
    neg = true
    s = s.slice(1)
  } else if (s[0] === '+') {
    s = s.slice(1)
  }
  s = s.replace(/,/g, '')
  const dot = s.indexOf('.')
  let intPart = dot >= 0 ? s.slice(0, dot) : s
  let fracPart = dot >= 0 ? s.slice(dot + 1) : ''
  intPart = intPart.replace(/^0+/, '') || '0'

  if (prec >= 0) {
    if (fracPart.length < prec) {
      fracPart += '0'.repeat(prec - fracPart.length)
    } else if (fracPart.length > prec) {
      const roundUp = fracPart.charCodeAt(prec) >= 53 // '5'
      fracPart = fracPart.slice(0, prec)
      if (roundUp) {
        const digits = (intPart + fracPart).split('').map((ch) => ch.charCodeAt(0) - 48)
        let carry = 1
        for (let i = digits.length - 1; i >= 0 && carry > 0; i--) {
          const d = digits[i]! + carry
          if (d >= 10) {
            digits[i] = 0
          } else {
            digits[i] = d
            carry = 0
          }
        }
        let combined = digits.join('')
        if (carry > 0) combined = '1' + combined
        if (prec === 0) {
          intPart = combined
          fracPart = ''
        } else {
          intPart = combined.slice(0, combined.length - prec)
          fracPart = combined.slice(combined.length - prec)
        }
      }
    }
  }
  if (/^0+$/.test(intPart) && /^0*$/.test(fracPart)) neg = false
  const grouped = group ? groupDigits(intPart) : intPart
  return { text: fracPart ? grouped + '.' + fracPart : grouped, neg }
}

function groupDigits(intPart: string): string {
  const n = intPart.length
  if (n <= 3) return intPart
  const rem = n % 3 || 3
  let out = intPart.slice(0, rem)
  for (let i = rem; i < n; i += 3) out += ',' + intPart.slice(i, i + 3)
  return out
}

/** Resolves a single merge inline node against values. */
export function resolveMergeNode(n: Inline, values: Record<string, string>): { value: string; resolved: boolean } {
  const name = n.arg ?? ''
  const raw = Object.prototype.hasOwnProperty.call(values, name) ? values[name] : undefined
  if (raw !== undefined && raw !== '') {
    const format = typeof n.attrs?.format === 'string' ? n.attrs.format : ''
    return { value: formatMergeValue(raw, format), resolved: true }
  }
  if (typeof n.attrs?.default === 'string' && n.attrs.default !== '') {
    return { value: n.attrs.default, resolved: true }
  }
  return { value: '', resolved: false }
}

/**
 * Scans a parsed document (body blocks including tables, lists, callouts,
 * captions, and footnotes, plus layout headers, footers, and watermark text)
 * and returns unique merge fields in first-seen document order.
 */
export function extractMergeFields(doc: Document | null | undefined): MergeFieldInfo[] {
  if (!doc) return []
  const order: string[] = []
  const byName = new Map<string, MergeFieldInfo>()
  const locSeen = new Map<string, Set<string>>()

  const record = (n: Inline | undefined, location: string) => {
    if (!n || n.kind !== 'field' || n.field !== 'merge' || !n.arg) return
    const name = n.arg
    let info = byName.get(name)
    if (!info) {
      info = { name, count: 0, locations: [] }
      byName.set(name, info)
      locSeen.set(name, new Set())
      order.push(name)
    }
    info.count++
    if (location) {
      const seen = locSeen.get(name)!
      if (!seen.has(location)) {
        seen.add(location)
        info.locations.push(location)
      }
    }
    const attrs = n.attrs
    if (!info.format && typeof attrs?.format === 'string' && attrs.format) info.format = attrs.format
    if (!info.dir && typeof attrs?.dir === 'string' && attrs.dir) info.dir = attrs.dir
    if (!info.default && typeof attrs?.default === 'string' && attrs.default) info.default = attrs.default
    if (!info.sample && typeof attrs?.sample === 'string' && attrs.sample) info.sample = attrs.sample
  }

  const walkInlines = (nodes: Inline[] | undefined, location: string) => {
    for (const n of nodes ?? []) {
      record(n, location)
      walkInlines(n.children, location)
    }
  }

  const walkBlocks = (blocks: Block[] | undefined, location: string) => {
    for (const b of blocks ?? []) {
      let loc = location
      if (loc === 'body') {
        if (b.kind === 'table') loc = 'table'
        else if (b.kind === 'list') loc = 'list'
        else if (b.kind === 'callout') loc = 'callout'
      }
      if (b.image?.caption?.length) walkInlines(b.image.caption, loc)
      if (b.table?.caption?.length) walkInlines(b.table.caption, loc)
      if (b.inlines?.length) walkInlines(b.inlines, loc)
      walkBlocks(b.children, loc)
    }
  }

  walkBlocks(doc.blocks, 'body')

  for (const id of noteIDs(doc)) {
    const note = doc.footnotes?.[id]
    if (note) walkBlocks(note.blocks, 'footnote:' + id)
  }

  const scanRawText = (text: string, location: string) => {
    let i = 0
    while (i < text.length) {
      if (text[i] === '\\' && i + 1 < text.length && isASCIIPunct(text[i + 1])) {
        i += 2
        continue
      }
      if (text[i] === '{' && text[i + 1] === '{') {
        const parsed = parseMergeToken(text, i, 0)
        if (parsed) {
          record(parsed.node, location)
          i = parsed.end
          continue
        }
      }
      i++
    }
  }

  const groups: [string, Record<string, Band> | undefined][] = [
    ['header', doc.layout.headers],
    ['footer', doc.layout.footers],
  ]
  for (const [kind, bands] of groups) {
    if (!bands) continue
    for (const variant of Object.keys(bands).sort()) {
      const band = bands[variant]
      if (!band || band.none) continue
      const loc = kind + ':' + variant
      for (const slot of [band.start, band.center, band.end] as (Slot | undefined)[]) {
        if (!slot) continue
        if (slot.children?.length) walkBlocks(slot.children, loc)
        else if (slot.inlines?.length) walkInlines(slot.inlines, loc)
        else if (slot.text) scanRawText(slot.text, loc)
      }
    }
  }

  if (doc.layout.watermark?.text) {
    scanRawText(doc.layout.watermark.text, 'watermark')
  }

  return order.map((name) => byName.get(name)!)
}

/** Resolves {{...}} merge tokens inside plain text (such as a watermark string). Escaped \{{ remains literal {{. */
export function resolveMergeText(text: string, values?: Record<string, string>): { text: string; warnings: Warning[] } {
  if (!text.includes('{{')) return { text, warnings: [] }
  let out = ''
  const warnings: Warning[] = []
  let i = 0
  while (i < text.length) {
    if (text[i] === '\\') {
      let j = i
      while (j < text.length && text[j] === '\\') j++
      if (j + 1 < text.length && text[j] === '{' && text[j + 1] === '{') {
        const slashes = j - i
        out += '\\'.repeat(Math.floor(slashes / 2))
        if (slashes % 2 === 1) {
          out += '{{'
          i = j + 2
        } else {
          i = j
        }
        continue
      }
    }
    if (text[i] === '{' && text[i + 1] === '{') {
      const parsed = parseMergeToken(text, i, 0)
      if (parsed) {
        if (!values) {
          out += '{{' + (parsed.node.arg ?? '') + '}}'
        } else {
          const res = resolveMergeNode(parsed.node, values)
          if (!res.resolved) warnings.push({ code: Warn.UnresolvedMerge, message: 'unresolved merge field ' + (parsed.node.arg ?? '') })
          out += res.value
        }
        i = parsed.end
        continue
      }
    }
    out += text[i]
    i++
  }
  return { text: out, warnings }
}

/**
 * Returns a cloned Document with every merge field replaced by its resolved
 * value across blocks, footnotes, headers, footers, and watermark text.
 * Does not mutate the input document.
 */
export function applyMergeValues(doc: Document, values?: Record<string, string>): Document {
  const cloned: Document = {
    ...doc,
    blocks: cloneAndMergeBlocks(doc.blocks, values),
    layout: {
      ...doc.layout,
      ...(doc.layout.headers ? { headers: cloneAndMergeBands(doc.layout.headers, values) } : {}),
      ...(doc.layout.footers ? { footers: cloneAndMergeBands(doc.layout.footers, values) } : {}),
      ...(doc.layout.watermark
        ? {
            watermark: {
              ...doc.layout.watermark,
              ...(values && doc.layout.watermark.text ? { text: resolveMergeText(doc.layout.watermark.text, values).text } : {}),
            },
          }
        : {}),
    },
  }
  if (doc.footnotes) {
    cloned.footnotes = {}
    for (const [id, note] of Object.entries(doc.footnotes)) {
      cloned.footnotes[id] = {
        ...note,
        ...(note.blocks ? { blocks: cloneAndMergeBlocks(note.blocks, values) } : {}),
      }
    }
  }
  return cloned
}

function cloneAndMergeBands(bands: Record<string, Band>, values?: Record<string, string>): Record<string, Band> {
  const out: Record<string, Band> = {}
  for (const [k, band] of Object.entries(bands)) {
    out[k] = {
      ...band,
      ...(band.start ? { start: cloneAndMergeSlot(band.start, values) } : {}),
      ...(band.center ? { center: cloneAndMergeSlot(band.center, values) } : {}),
      ...(band.end ? { end: cloneAndMergeSlot(band.end, values) } : {}),
    }
  }
  return out
}

function cloneAndMergeSlot(slot: Slot, values?: Record<string, string>): Slot {
  return {
    ...slot,
    ...(slot.inlines ? { inlines: cloneAndMergeInlines(slot.inlines, values) } : {}),
    ...(slot.children ? { children: cloneAndMergeBlocks(slot.children, values) } : {}),
    ...(values && slot.text ? { text: resolveMergeText(slot.text, values).text } : {}),
  }
}

function cloneAndMergeBlocks(blocks: Block[], values?: Record<string, string>): Block[] {
  return blocks.map((b) => ({
    ...b,
    ...(b.inlines ? { inlines: cloneAndMergeInlines(b.inlines, values) } : {}),
    ...(b.children ? { children: cloneAndMergeBlocks(b.children, values) } : {}),
    ...(b.table ? { table: { ...b.table, ...(b.table.caption ? { caption: cloneAndMergeInlines(b.table.caption, values) } : {}) } } : {}),
    ...(b.image ? { image: { ...b.image, ...(b.image.caption ? { caption: cloneAndMergeInlines(b.image.caption, values) } : {}) } } : {}),
  }))
}

function cloneAndMergeInlines(nodes: Inline[], values?: Record<string, string>): Inline[] {
  const out: Inline[] = []
  for (const n of nodes) {
    if (values && n.kind === 'field' && n.field === 'merge') {
      const { value } = resolveMergeNode(n, values)
      if (!value) continue
      const parts = splitLinesToInlines(value)
      const dir = n.attrs?.dir
      if (dir === 'ltr' || dir === 'rtl') {
        out.push({ kind: 'span', attrs: { dir }, children: parts })
      } else {
        out.push(...parts)
      }
      continue
    }
    out.push({
      ...n,
      ...(n.children ? { children: cloneAndMergeInlines(n.children, values) } : {}),
    })
  }
  return mergeAdjacentText(out)
}

function splitLinesToInlines(val: string): Inline[] {
  const lines = val.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n')
  const out: Inline[] = []
  for (let i = 0; i < lines.length; i++) {
    if (i > 0) out.push({ kind: 'break' })
    if (lines[i] !== '') out.push({ kind: 'text', text: lines[i] })
  }
  return out
}

function mergeAdjacentText(nodes: Inline[]): Inline[] {
  const out: Inline[] = []
  for (const node of nodes) {
    const last = out[out.length - 1]
    if (node.kind === 'text' && last && last.kind === 'text') {
      out[out.length - 1] = { kind: 'text', text: (last.text ?? '') + (node.text ?? '') }
      continue
    }
    if (node.kind === 'text' && !node.text) continue
    out.push(node)
  }
  return out
}
