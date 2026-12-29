import {
  extractMergeFields,
  formatMergeToken,
  isStrongRTL,
  parse,
  parseLayoutJSON,
  validMergeFieldName,
  type MergeFieldInfo,
  type Props,
} from '../docmodel'

export interface SuggestedMergeFieldOptions {
  field: string
  format?: string
  dir?: 'ltr' | 'rtl'
  sample?: string
}

export interface MergeFieldTokenOptions {
  format?: string
  dir?: 'ltr' | 'rtl'
  default?: string
  sample?: string
}

export interface MergeTrigger {
  active: boolean
  from: number
  query: string
}

const MAX_SUGGESTED_FIELD_RUNES = 60
const MAX_SAMPLE_RUNES = 60
const MAX_FILENAME_RUNES = 120
const MAX_FILENAME_BYTES = 240

const ISO_DATE_RE =
  /^(\d{4})-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])(?:[T ]\d{2}:\d{2}(?::\d{2})?(?:Z|[+-]\d{2}:?\d{2})?)?$/

const CURRENCY_CODES =
  'MVR|USD|EUR|GBP|SGD|INR|AED|SAR|AUD|CAD|CHF|JPY|CNY|MYR|THB|LKR|QAR|KWD|OMR|BHD'
const CURRENCY_PREFIX_RE = new RegExp(
  `^(${CURRENCY_CODES})\\s*[+-]?(?:\\d{1,3}(?:,\\d{3})+|\\d+)(?:\\.\\d+)?$`,
  'i',
)
const CURRENCY_SUFFIX_RE = new RegExp(
  `^[+-]?(?:\\d{1,3}(?:,\\d{3})+|\\d+)(?:\\.\\d+)?\\s*(${CURRENCY_CODES})$`,
  'i',
)
const CURRENCY_SYMBOL_RE = /^[+-]?\s*(\$|€|£)\s*(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?$/
const CURRENCY_SYMBOL_MAP: Record<string, string> = { $: 'USD', '€': 'EUR', '£': 'GBP' }

const PERCENT_RE = /^[+-]?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?%$/
const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const URL_RE = /^(?:https?:\/\/|www\.)\S+$/i
const NUMERIC_OR_PHONE_RE = /^[+#(]?\d[\d\s.,:/()-]*$/
const CODE_TOKEN_RE = /^[A-Za-z0-9][A-Za-z0-9\-_./:#]*$/
const IDENT_CHAR_RE = /^[\p{L}\p{M}\p{N}]$/u
const COMBINING_MARK_RE = /^\p{M}$/u
const MEANINGFUL_FILENAME_CHAR_RE = /[\p{L}\p{N}\p{M}\p{S}]/u
const FORMAT_FILENAME_CHAR_RE = /\p{Cf}/gu
const FORBIDDEN_FILENAME_CHAR_RE = /[\p{Cc}/\\:*?"<>|]/gu
const FILENAME_PLACEHOLDER_RE = /\{\{([^{}]+)\}\}/g

const WINDOWS_RESERVED_NAMES = new Set([
  'CON',
  'PRN',
  'AUX',
  'NUL',
  'COM1',
  'COM2',
  'COM3',
  'COM4',
  'COM5',
  'COM6',
  'COM7',
  'COM8',
  'COM9',
  'LPT1',
  'LPT2',
  'LPT3',
  'LPT4',
  'LPT5',
  'LPT6',
  'LPT7',
  'LPT8',
  'LPT9',
])

function detectCurrencyCode(trimmed: string): string | null {
  let m = CURRENCY_PREFIX_RE.exec(trimmed)
  if (m) return m[1]!.toUpperCase()
  m = CURRENCY_SUFFIX_RE.exec(trimmed)
  if (m) return m[1]!.toUpperCase()
  m = CURRENCY_SYMBOL_RE.exec(trimmed)
  if (m) return CURRENCY_SYMBOL_MAP[m[1]!] ?? null
  return null
}

function containsStrongRTL(text: string): boolean {
  for (const ch of text) {
    if (isStrongRTL(ch.codePointAt(0)!)) return true
  }
  return false
}

function isLTRToken(trimmed: string): boolean {
  if (!trimmed || containsStrongRTL(trimmed)) return false
  if (EMAIL_RE.test(trimmed) || URL_RE.test(trimmed)) return true
  if (NUMERIC_OR_PHONE_RE.test(trimmed)) return true
  if (CODE_TOKEN_RE.test(trimmed) && (/\d/.test(trimmed) || /[_/:#]/.test(trimmed))) return true
  return false
}

function truncateRunesPreservingMarks(s: string, maxRunes: number): string {
  const clusters: string[] = []
  for (const ch of s) {
    if (COMBINING_MARK_RE.test(ch) && clusters.length > 0) {
      clusters[clusters.length - 1] += ch
    } else {
      clusters.push(ch)
    }
  }
  let out = ''
  let runes = 0
  for (const cluster of clusters) {
    const len = Array.from(cluster).length
    if (runes + len > maxRunes) break
    out += cluster
    runes += len
  }
  return out
}

function slugifyFieldName(raw: string): string {
  let out = ''
  let prevUnderscore = false
  for (const ch of raw) {
    if (IDENT_CHAR_RE.test(ch)) {
      out += ch.toLowerCase()
      prevUnderscore = false
    } else if (!prevUnderscore && out.length > 0) {
      out += '_'
      prevUnderscore = true
    }
  }
  out = out.replace(/^_+|_+$/g, '')
  if (Array.from(out).length > MAX_SUGGESTED_FIELD_RUNES) {
    out = truncateRunesPreservingMarks(out, MAX_SUGGESTED_FIELD_RUNES).replace(/_+$/g, '')
  }
  return out
}

/**
 * Turns a selected phrase into a clean merge field name valid per
 * `validMergeFieldName`. Preserves Thaana script (including fili marks),
 * converts Latin phrases into snake_case, recognizes common value kinds
 * (currency, ISO date, email), and falls back to `"field"`.
 */
export function suggestFieldName(selectedText: string): string {
  const trimmed = selectedText.trim()
  if (!trimmed) return 'field'
  if (detectCurrencyCode(trimmed)) return 'amount'
  if (ISO_DATE_RE.test(trimmed)) return 'date'
  if (EMAIL_RE.test(trimmed)) return 'email'

  const slug = slugifyFieldName(trimmed)
  if (slug && validMergeFieldName(slug)) return slug
  return 'field'
}

/**
 * Suggests a merge field name plus smart defaults (`format`, `dir`, `sample`)
 * for a selected piece of text inside a document with direction `docDir`.
 */
export function suggestFieldOptions(
  selectedText: string,
  docDir?: string,
): SuggestedMergeFieldOptions {
  const trimmed = selectedText.trim()
  const isRTL = (docDir ?? '').trim().toLowerCase() === 'rtl'
  const field = suggestFieldName(trimmed)

  let format: string | undefined
  let dir: 'ltr' | 'rtl' | undefined

  const currency = detectCurrencyCode(trimmed)
  if (ISO_DATE_RE.test(trimmed)) {
    format = isRTL ? 'date:dv' : 'date:long'
  } else if (currency) {
    format = `currency:${currency}`
    if (isRTL) dir = 'ltr'
  } else if (PERCENT_RE.test(trimmed)) {
    format = 'percent'
    if (isRTL) dir = 'ltr'
  } else if (isRTL && isLTRToken(trimmed)) {
    dir = 'ltr'
  }

  let sample: string | undefined
  if (trimmed) {
    const singleLine = trimmed.replace(/[\r\n]+/g, ' ').trim()
    if (singleLine && Array.from(singleLine).length <= MAX_SAMPLE_RUNES) {
      sample = singleLine
    }
  }

  return {
    field,
    ...(format ? { format } : {}),
    ...(dir ? { dir } : {}),
    ...(sample ? { sample } : {}),
  }
}

/**
 * Replaces `source.slice(start, end)` with a canonical `{{...}}` merge token
 * and returns the updated text, the caret position right after `}}`, and the
 * inserted token string.
 */
export function replaceSelectionWithMergeField(
  source: string,
  start: number,
  end: number,
  name: string,
  opts?: MergeFieldTokenOptions,
): { text: string; caret: number; token: string } {
  const from = Math.max(0, Math.min(start, end, source.length))
  const to = Math.max(0, Math.min(Math.max(start, end), source.length))
  const trimmedName = name.trim()
  const safeName = validMergeFieldName(trimmedName) ? trimmedName : suggestFieldName(trimmedName)

  const attrs: Props = {}
  if (opts?.format) attrs.format = opts.format
  if (opts?.dir === 'ltr' || opts?.dir === 'rtl') attrs.dir = opts.dir
  if (opts?.default) attrs.default = opts.default
  if (opts?.sample) attrs.sample = opts.sample

  const token = formatMergeToken(safeName, Object.keys(attrs).length > 0 ? attrs : undefined)
  const text = source.slice(0, from) + token + source.slice(to)
  return { text, caret: from + token.length, token }
}

/**
 * Detects whether the caret is inside an unclosed `{{...` merge token on the
 * current line (ignoring escaped `\{{`, newlines, `|`, and closed `}}`).
 */
export function detectMergeTrigger(source: string, caret: number): MergeTrigger | null {
  if (caret < 2 || caret > source.length) return null

  let lineStart = caret
  while (lineStart > 0 && source[lineStart - 1] !== '\n' && source[lineStart - 1] !== '\r') {
    lineStart--
  }

  for (let i = caret - 1; i >= lineStart; i--) {
    const ch = source[i]!
    if (ch === '}' || ch === '|') return null
    if (ch === '{') {
      if (i > lineStart && source[i - 1] === '{') {
        const open = i - 1
        let backslashes = 0
        for (let k = open - 1; k >= lineStart && source[k] === '\\'; k--) {
          backslashes++
        }
        if (backslashes % 2 === 1) return null
        return {
          active: true,
          from: open,
          query: source.slice(open + 2, caret).trimStart(),
        }
      }
      return null
    }
  }
  return null
}

/**
 * Replaces the triggered `{{...` span (`from`..`caret`, plus an immediately
 * following `}}` if already present) with `{{fieldName}}` and returns the
 * updated text and caret right after `}}`.
 */
export function applyMergeCompletion(
  source: string,
  from: number,
  caret: number,
  fieldName: string,
): { text: string; caret: number } {
  const start = Math.max(0, Math.min(from, source.length))
  const end = Math.max(start, Math.min(caret, source.length))
  const consumeEnd = source.startsWith('}}', end) ? end + 2 : end
  const trimmedName = fieldName.trim()
  const safeName = validMergeFieldName(trimmedName) ? trimmedName : suggestFieldName(trimmedName)
  const token = formatMergeToken(safeName)
  const text = source.slice(0, start) + token + source.slice(consumeEnd)
  return { text, caret: start + token.length }
}

const mergeConfigListeners = new Set<(documentId: string) => void>()

/** Notifies open editors that a document's saved Mail Merge config changed. */
export function notifyMergeConfigChanged(documentId: string): void {
  if (!documentId) return
  for (const listener of mergeConfigListeners) listener(documentId)
}

/** Subscribes to Mail Merge config updates for cache invalidation. */
export function onMergeConfigChanged(listener: (documentId: string) => void): () => void {
  mergeConfigListeners.add(listener)
  return () => { mergeConfigListeners.delete(listener) }
}

const DRAFT_MERGE_CACHE_MAX = 4
const draftMergeCache = new Map<string, MergeFieldInfo[]>()

/**
 * Parses a draft body and optional layout JSON and extracts all unique merge
 * fields in document order (body blocks, tables, lists, callouts, footnotes,
 * headers, footers, and watermark).
 */
export function extractDraftMergeFields(
  body: string,
  layoutJSON?: string | null,
  direction?: string,
): MergeFieldInfo[] {
  const key = `${direction ?? ''}\u0000${layoutJSON ?? ''}\u0000${body}`
  const hit = draftMergeCache.get(key)
  if (hit) {
    draftMergeCache.delete(key)
    draftMergeCache.set(key, hit)
    return hit
  }
  const { layout } = parseLayoutJSON(layoutJSON)
  const doc = parse(body, layout, { dialect: 2, ...(direction ? { direction } : {}) })
  const fields = extractMergeFields(doc)
  draftMergeCache.set(key, fields)
  if (draftMergeCache.size > DRAFT_MERGE_CACHE_MAX) {
    const oldest = draftMergeCache.keys().next().value
    if (oldest !== undefined) draftMergeCache.delete(oldest)
  }
  return fields
}

function normalizeIdentifier(s: string): string {
  let out = ''
  for (const ch of s) {
    if (IDENT_CHAR_RE.test(ch)) out += ch.toLowerCase()
  }
  return out
}

function lookupFilenameValue(
  key: string,
  values: Record<string, string>,
  sortedKeys: string[],
): string {
  if (sortedKeys.length === 0) return ''
  if (Object.prototype.hasOwnProperty.call(values, key)) return values[key] ?? ''
  const trimmed = key.trim()
  if (!trimmed) return ''
  if (Object.prototype.hasOwnProperty.call(values, trimmed)) return values[trimmed] ?? ''
  const lower = trimmed.toLowerCase()
  for (const k of sortedKeys) {
    if (k.trim().toLowerCase() === lower) return values[k] ?? ''
  }
  const norm = normalizeIdentifier(trimmed)
  if (norm) {
    for (const k of sortedKeys) {
      if (normalizeIdentifier(k) === norm) return values[k] ?? ''
    }
  }
  return ''
}

function utf8ByteLength(codePoint: number): number {
  if (codePoint <= 0x7f) return 1
  if (codePoint <= 0x7ff) return 2
  if (codePoint <= 0xffff) return 3
  return 4
}

function truncateFilenameBase(s: string, maxRunes: number, maxBytes: number): string {
  if (maxRunes <= 0 || maxBytes <= 0 || !s) return ''
  let out = ''
  let runes = 0
  let bytes = 0
  for (const ch of s) {
    const bl = utf8ByteLength(ch.codePointAt(0)!)
    if (runes + 1 > maxRunes || bytes + bl > maxBytes) break
    out += ch
    runes++
    bytes += bl
  }
  return out.replace(/[. ]+$/, '')
}

function isWindowsReserved(base: string): boolean {
  const dot = base.indexOf('.')
  const stem = (dot >= 0 ? base.slice(0, dot) : base).replace(/[. ]+$/, '').toUpperCase()
  return WINDOWS_RESERVED_NAMES.has(stem)
}

function sanitizeFilenameBase(raw: string): string {
  if (!raw) return ''
  let s = raw.replace(FORMAT_FILENAME_CHAR_RE, '').replace(FORBIDDEN_FILENAME_CHAR_RE, '_')
  while (s.includes('..')) {
    s = s.replaceAll('..', '_')
  }
  s = s.replace(/_+/g, '_').replace(/ +/g, ' ')
  s = s.replace(/^[. _]+|[. _]+$/g, '')
  if (!s) return ''
  if (!MEANINGFUL_FILENAME_CHAR_RE.test(s)) return ''

  s = truncateFilenameBase(s, MAX_FILENAME_RUNES, MAX_FILENAME_BYTES)
  s = s.replace(/[. ]+$/, '')
  if (!s) return ''

  if (isWindowsReserved(s)) {
    s = truncateFilenameBase('_' + s, MAX_FILENAME_RUNES, MAX_FILENAME_BYTES)
  }
  return s
}

function normalizeExtension(ext: string): string {
  let cleaned = ext.trim()
  if (!cleaned) return ''
  cleaned = cleaned.replace(/^\.+/, '')
  cleaned = cleaned.replace(/[\p{Cc}\p{Cf}\s/\\:*?"<>|]/gu, '')
  cleaned = cleaned.replace(/^\.+|\.+$/g, '')
  if (!cleaned) return ''
  return '.' + cleaned
}

/**
 * Pure client-side preview matching Go's `mailmerge.RenderFilename`
 * sanitization rules (placeholder substitution with case-insensitive &
 * normalized fallback, path-traversal stripping, Windows reserved-name
 * neutralization, rune/byte truncation, and fallback numbering).
 */
export function previewFilenamePattern(
  pattern: string,
  values: Record<string, string>,
  fallbackBase: string,
  index: number,
  ext: string,
): string {
  const normExt = normalizeExtension(ext)
  const sortedKeys = Object.keys(values).sort()

  let rendered = ''
  if (pattern.trim() !== '') {
    rendered = pattern.replace(FILENAME_PLACEHOLDER_RE, (_match, key: string) =>
      lookupFilenameValue(key, values, sortedKeys),
    )
  }

  if (
    normExt &&
    rendered.length >= normExt.length &&
    rendered.slice(rendered.length - normExt.length).toLowerCase() === normExt.toLowerCase()
  ) {
    rendered = rendered.slice(0, rendered.length - normExt.length)
  }

  let base = sanitizeFilenameBase(rendered)
  if (!base) {
    const fb = sanitizeFilenameBase(fallbackBase) || 'document'
    const idx = Number.isFinite(index) && index > 0 ? Math.floor(index) : 0
    const suffix = '-' + String(idx + 1).padStart(3, '0')
    base =
      truncateFilenameBase(
        fb,
        MAX_FILENAME_RUNES - suffix.length,
        MAX_FILENAME_BYTES - suffix.length,
      ) + suffix
  }

  return base + normExt
}
