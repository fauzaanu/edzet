import { schema, type PropSpec } from './schema'
import { canonicalValue, runeLength, safeFontFamily, validName, valueText } from './values'
import { Warn, type AttrItem, type Props, type PropValue, type Warning } from './types'

const nameRune = /^[\p{L}\p{Nd}_-]$/u

function isKeyChar(c: string, first: boolean): boolean {
  if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) return true
  return !first && ((c >= '0' && c <= '9') || c === '-' || c === '_')
}

/** Index just past the "}" closing the attribute list at s[i] == "{", or -1. */
export function attrListEnd(s: string, i: number): number {
  if (i >= s.length || s[i] !== '{') return -1
  let quoted = false
  for (let j = i + 1; j < s.length; j++) {
    const c = s[j]
    if (c === '\n') return -1
    if (quoted && c === '\\') {
      j++
      continue
    }
    if (c === '"') quoted = !quoted
    else if (!quoted && c === '{') return -1
    else if (!quoted && c === '}') return j + 1
  }
  return -1
}

/**
 * Parses a complete attribute list such as `{#intro .Lead align=center}`. A
 * bare word without "=" is not an item, so `{page}` is never an attribute list.
 */
export function parseAttrList(s: string): AttrItem[] | null {
  if (s.length < 2 || s[0] !== '{' || s[s.length - 1] !== '}') return null
  const body = s.slice(1, -1)
  const items: AttrItem[] = []
  let i = 0
  for (;;) {
    while (i < body.length && (body[i] === ' ' || body[i] === '\t')) i++
    if (i >= body.length) break
    const start = i
    const c = body[i]!
    if (c === '#' || c === '.') {
      let j = i + 1
      while (j < body.length) {
        const cp = body.codePointAt(j)!
        const ch = String.fromCodePoint(cp)
        if (!nameRune.test(ch)) break
        j += ch.length
      }
      const name = body.slice(i + 1, j)
      if (name === '' || runeLength(name) > 64) return null
      items.push({ key: c === '#' ? 'id' : 'style', value: name, quoted: false })
      i = j
    } else {
      if (!isKeyChar(c, true)) return null
      let j = i + 1
      while (j < body.length && isKeyChar(body[j]!, false)) j++
      if (j >= body.length || body[j] !== '=' || j - i > 32) return null
      const key = body.slice(i, j)
      j++
      if (j < body.length && body[j] === '"') {
        let value = ''
        let k = j + 1
        let closed = false
        while (k < body.length) {
          const ch = body[k]!
          if (ch === '\\' && k + 1 < body.length) {
            value += body[k + 1]
            k += 2
            continue
          }
          if (ch === '"') {
            closed = true
            k++
            break
          }
          value += ch
          k++
        }
        if (!closed) return null
        items.push({ key, value, quoted: true })
        i = k
      } else {
        let k = j
        while (k < body.length && body[k] !== ' ' && body[k] !== '\t' && body[k] !== '"' && body[k] !== '{' && body[k] !== '}') k++
        if (k === j) return null
        items.push({ key, value: body.slice(j, k), quoted: false })
        i = k
      }
    }
    if (i === start) return null
    if (i < body.length && body[i] !== ' ' && body[i] !== '\t') return null
  }
  return items.length ? items : null
}

export function formatAttrList(items: AttrItem[]): string {
  const parts = items.map((item) => {
    if (item.key === 'id' && validName(item.value)) return '#' + item.value
    if (item.key === 'style' && validName(item.value)) return '.' + item.value
    return item.key + '=' + formatAttrValue(item.value, item.quoted)
  })
  return '{' + parts.join(' ') + '}'
}

function formatAttrValue(value: string, quoted: boolean): string {
  const bare = value !== '' && !/[ \t"{}\\]/.test(value)
  if (bare && !quoted) return value
  return '"' + value.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"'
}

export function findSpec(context: string, name: string): PropSpec | null {
  const s = schema()
  const groups = s.contexts[context] ?? []
  for (const spec of s.properties) {
    if (spec.name !== name) continue
    if (spec.groups.some((g) => groups.includes(g))) return spec
  }
  return null
}

function goQuote(s: string): string {
  return JSON.stringify(s)
}

export function sortStrings(keys: string[]): string[] {
  return keys.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
}

/** Collects warnings; strict callers reject any of them. */
export class Validation {
  warnings: Warning[] = []
  line = 0

  constructor(line = 0) {
    this.line = line
  }

  add(code: string, message: string) {
    const w: Warning = { code, message }
    if (this.line) w.line = this.line
    this.warnings.push(w)
  }

  /** Checks attribute items for a context; returns the id, style and canonical properties. */
  validateItems(items: AttrItem[], context: string): { id: string; style: string; props: Props } {
    const props: Props = {}
    let id = ''
    let style = ''
    const limit = schema().limits.attrsPerList
    if (items.length > limit) {
      this.add(Warn.TooManyAttributes, `attribute list has ${items.length} items; only the first ${limit} are used`)
      items = items.slice(0, limit)
    }
    for (const item of items) {
      const spec = findSpec(context, item.key)
      if (!spec) {
        this.add(Warn.UnknownAttribute, `unknown attribute ${goQuote(item.key)} here`)
        continue
      }
      const { value, problem } = canonicalValue(spec, item.value)
      if (problem) {
        this.add(Warn.BadValue, problem.message)
        if (!problem.clamped) continue
      }
      if (item.key === 'id') id = value as string
      else if (item.key === 'style') style = value as string
      else props[item.key] = value as PropValue
    }
    return { id, style, props }
  }

  /** Checks a map of values (YAML or JSON) for a context. */
  validateProps(values: Record<string, unknown>, context: string, path: string): Props {
    const props: Props = {}
    for (const key of sortStrings(Object.keys(values))) {
      const raw = values[key]
      if (raw === null || raw === undefined) continue
      if (key === 'font' && isPlainObject(raw)) {
        for (const [yamlKey, prop] of [['dhivehi', 'dvFont'], ['english', 'enFont']] as const) {
          const f = raw[yamlKey]
          if (f !== undefined && f !== null) {
            const text = valueText(f) ?? ''
            const family = safeFontFamily(text)
            if (family !== null) props[prop] = family
            else this.add(Warn.BadValue, `invalid font ${goQuote(text)} at ${path}.font.${yamlKey}`)
          }
        }
        for (const k of Object.keys(raw)) {
          if (k !== 'dhivehi' && k !== 'english') this.add(Warn.UnknownLayoutKey, `unknown key ${path}.font.${k}`)
        }
        continue
      }
      let name = key
      if (key === 'dhivehiSize') name = 'dvSize'
      else if (key === 'dhivehiLineHeight') name = 'dvLineHeight'
      else if (key === 'dhivehiFont') name = 'dvFont'
      else if (key === 'englishFont') name = 'enFont'
      const spec = findSpec(context, name)
      if (!spec || name === 'id' || name === 'style') {
        this.add(Warn.UnknownLayoutKey, `unknown key ${path}.${key}`)
        continue
      }
      if (isPlainObject(raw) || Array.isArray(raw)) {
        this.add(Warn.BadValue, `invalid value for ${path}.${key}`)
        continue
      }
      const { value, problem } = canonicalValue(spec, raw)
      if (problem) {
        this.add(Warn.BadValue, path + ': ' + problem.message)
        if (!problem.clamped) continue
      }
      props[name] = value as PropValue
    }
    return props
  }
}

export function isPlainObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/** Source text of a tool-provided attribute value, and whether it should be quoted. */
export function itemValue(v: unknown): { text: string; quoted: boolean } | null {
  if (typeof v === 'string') return { text: v, quoted: true }
  if (typeof v === 'boolean') return { text: String(v), quoted: false }
  if (typeof v === 'number') {
    const t = valueText(v)
    return t === null ? null : { text: t, quoted: false }
  }
  return null
}
