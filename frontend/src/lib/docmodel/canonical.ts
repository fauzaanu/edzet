import type { Document } from './parse'

/** Block fields that are source positions, not part of the canonical AST. */
const offsetKeys = new Set(['start', 'end', 'contentStart', 'contentEnd', 'attrKind', 'attrStart', 'attrEnd', 'rawAttrs'])

function isBlock(v: Record<string, unknown>): boolean {
  return 'kind' in v && 'lines' in v
}

function prune(v: unknown): unknown {
  if (v === null || v === undefined || v === '' || v === false || v === 0) return undefined
  if (Array.isArray(v)) {
    const out = v.map((item) => prune(item) ?? {})
    return out.length ? out : undefined
  }
  if (typeof v === 'object') {
    const obj = v as Record<string, unknown>
    const block = isBlock(obj)
    const out: Record<string, unknown> = {}
    for (const key of Object.keys(obj)) {
      if (block && offsetKeys.has(key)) continue
      const p = prune(obj[key])
      if (p !== undefined) out[key] = p
    }
    return Object.keys(out).length ? out : undefined
  }
  return v
}

/** Go encoding/json string escaping (SetEscapeHTML(false)). */
function goString(s: string): string {
  let out = '"'
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i)
    const ch = s[i]!
    if (ch === '"') out += '\\"'
    else if (ch === '\\') out += '\\\\'
    else if (ch === '\n') out += '\\n'
    else if (ch === '\r') out += '\\r'
    else if (ch === '\t') out += '\\t'
    else if (c < 0x20 || c === 0x2028 || c === 0x2029) out += '\\u' + c.toString(16).padStart(4, '0')
    else if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length && s.charCodeAt(i + 1) >= 0xdc00 && s.charCodeAt(i + 1) <= 0xdfff) {
      out += ch + s[i + 1]
      i++
    } else if (c >= 0xd800 && c <= 0xdfff) out += '�'
    else out += ch
  }
  return out + '"'
}

function encode(v: unknown, indent: string): string {
  if (Array.isArray(v)) {
    if (!v.length) return '[]'
    const inner = indent + '  '
    return '[\n' + v.map((item) => inner + encode(item, inner)).join(',\n') + '\n' + indent + ']'
  }
  if (v && typeof v === 'object') {
    const keys = Object.keys(v).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
    if (!keys.length) return '{}'
    const inner = indent + '  '
    return '{\n' + keys.map((k) => inner + goString(k) + ': ' + encode((v as Record<string, unknown>)[k], inner)).join(',\n') + '\n' + indent + '}'
  }
  if (typeof v === 'string') return goString(v)
  return JSON.stringify(v)
}

/**
 * Canonical JSON: sorted keys, two-space indentation, empty values (null, "",
 * false, 0, [] and {}) omitted, block source offsets dropped. Go's
 * CanonicalJSON produces the same text for the same document.
 */
export function canonicalJSON(v: unknown): string {
  return encode(prune(v) ?? {}, '') + '\n'
}

/** The canonical AST of a document (what Go and TypeScript must agree on). */
export function canonicalAST(d: Document): string {
  return canonicalJSON({ dialect: d.dialect, direction: d.direction, blocks: d.blocks, footnotes: d.footnotes, anchors: d.anchors })
}
