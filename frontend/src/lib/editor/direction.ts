export type DocumentDirection = 'auto' | 'rtl' | 'ltr'
export type ResolvedDirection = 'rtl' | 'ltr'

const letterPattern = /\p{L}/u
const fencedCodePattern = /^ {0,3}(`{3,}|~{3,})[^\n]*(?:\n[\s\S]*?)?(?:\n {0,3}\1[ \t]*$|$)/gm
const inlineCodePattern = /`+[^`\n]*`+/g
const markdownDestinationPattern = /\]\((?:<[^>\n]*>|[^()\s]*)\)/g
const bareUrlPattern = /\b(?:https?|mailto):[^\s)>\]]+/gi
const htmlTagPattern = /<\/?[a-zA-Z][^>\n]*>/g
const linePrefixPattern = /^[ \t]*(?:(?:>[ \t]?)+|#{1,6}(?:[ \t]+|$)|[-+*][ \t]+\[[ xX]\][ \t]+|[-+*][ \t]+|\d{1,9}[.)][ \t]+)/
const thematicBreakPattern = /^[ \t]*(?:[-*_][ \t]*){3,}$/

export function normalizeDocumentDirection(value: string | null | undefined): DocumentDirection {
  const normalized = (value ?? '').trim().toLowerCase()
  if (normalized === 'rtl' || normalized === 'ltr') return normalized
  return 'auto'
}

export function isStrongRTLCode(code: number): boolean {
  if (code < 0x05d0) return false
  if (code >= 0x0780 && code <= 0x07bf) return true // Thaana
  return (
    (code >= 0x0620 && code <= 0x064a) || // Arabic letters
    (code >= 0x066e && code <= 0x06d3) || // Arabic extended letters
    code === 0x06d5 ||
    (code >= 0x06ee && code <= 0x06ef) ||
    (code >= 0x06fa && code <= 0x06fc) ||
    code === 0x06ff ||
    (code >= 0x0750 && code <= 0x077f) || // Arabic Supplement
    (code >= 0x08a0 && code <= 0x08ff) || // Arabic Extended-A / B
    (code >= 0xfb50 && code <= 0xfdff) || // Arabic Presentation Forms-A
    (code >= 0xfe70 && code <= 0xfeff) || // Arabic Presentation Forms-B
    (code >= 0x05d0 && code <= 0x05ea) || // Hebrew
    (code >= 0x05ef && code <= 0x05f2) ||
    (code >= 0xfb1d && code <= 0xfb4f) ||
    (code >= 0x0710 && code <= 0x072f) || // Syriac
    (code >= 0x074d && code <= 0x074f) ||
    (code >= 0x07ca && code <= 0x07ea) // N'Ko
  )
}

export function isStrongRTLChar(char: string): boolean {
  const code = char.codePointAt(0)
  return code !== undefined && isStrongRTLCode(code)
}

export function isStrongLTRCode(code: number): boolean {
  if (code < 0x80) {
    return (code >= 0x41 && code <= 0x5a) || (code >= 0x61 && code <= 0x7a)
  }
  if (isStrongRTLCode(code)) return false
  // Fast path for Latin-1 Supplement letters (excluding × 0xd7 and ÷ 0xf7).
  if (code >= 0x00c0 && code <= 0x00ff) return code !== 0x00d7 && code !== 0x00f7
  return letterPattern.test(String.fromCodePoint(code))
}

export function isStrongLTRChar(char: string): boolean {
  const code = char.codePointAt(0)
  return code !== undefined && isStrongLTRCode(code)
}

export function stripNonProse(text: string): string {
  let s = text
  if (s.includes('\r')) s = s.replace(/\r\n?/g, '\n')
  if (s.includes('```') || s.includes('~~~')) s = s.replace(fencedCodePattern, '')
  if (s.includes('`')) s = s.replace(inlineCodePattern, '')
  if (s.includes('](')) s = s.replace(markdownDestinationPattern, ']')
  if (s.includes(':')) s = s.replace(bareUrlPattern, '')
  if (s.includes('<')) s = s.replace(htmlTagPattern, '')
  return s
}

export function stripMarkdownLinePrefix(line: string): string {
  let current = line
  if (thematicBreakPattern.test(current)) return ''
  for (;;) {
    const next = current.replace(linePrefixPattern, '')
    if (next === current) return next
    current = next
    if (thematicBreakPattern.test(current)) return ''
  }
}

/**
 * Detects the natural direction of a Markdown block or paragraph by skipping
 * code, URLs, Markdown markers, digits, quotes, underscores, and punctuation.
 */
export function detectBlockDirection(text: string): ResolvedDirection | null {
  const visible = stripNonProse(text)
  let lineStart = 0
  const len = visible.length
  while (lineStart <= len) {
    const nl = visible.indexOf('\n', lineStart)
    const lineEnd = nl < 0 ? len : nl
    const line = visible.slice(lineStart, lineEnd)
    const cleaned = stripMarkdownLinePrefix(line)
    for (let i = 0; i < cleaned.length; i++) {
      let cp = cleaned.charCodeAt(i)
      if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < cleaned.length) {
        const lo = cleaned.charCodeAt(i + 1)
        if (lo >= 0xdc00 && lo <= 0xdfff) {
          cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
          i++
        }
      }
      if (cp < 0x80) {
        if ((cp >= 0x41 && cp <= 0x5a) || (cp >= 0x61 && cp <= 0x7a)) return 'ltr'
        continue
      }
      if (isStrongRTLCode(cp)) return 'rtl'
      if (isStrongLTRCode(cp)) return 'ltr'
    }
    if (nl < 0) break
    lineStart = nl + 1
  }
  return null
}

/** Counts strong RTL and LTR letters in Markdown prose (ignoring code, URLs, tags). */
export function countScripts(text: string, maxChars = Infinity): { rtl: number; ltr: number } {
  if (!text) return { rtl: 0, ltr: 0 }
  const visible = stripNonProse(text)
  const len = Math.min(visible.length, maxChars)
  let rtl = 0
  let ltr = 0
  for (let i = 0; i < len; i++) {
    let cp = visible.charCodeAt(i)
    if (cp < 0x80) {
      if ((cp >= 0x41 && cp <= 0x5a) || (cp >= 0x61 && cp <= 0x7a)) ltr++
      continue
    }
    if (cp >= 0x0780 && cp <= 0x07bf) {
      rtl++
      continue
    }
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < visible.length) {
      const lo = visible.charCodeAt(i + 1)
      if (lo >= 0xdc00 && lo <= 0xdfff) {
        cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
        i++
      }
    }
    if (isStrongRTLCode(cp)) rtl++
    else if (isStrongLTRCode(cp)) ltr++
  }
  return { rtl, ltr }
}

const AUTO_DIRECTION_SAMPLE_LIMIT = 16384

/**
 * Detects the dominant writing direction of a document from its prose body,
 * falling back to its title when the body has no strong directional letters.
 */
export function detectDocumentDirection(body: string, title = ''): ResolvedDirection {
  const bodyCounts = countScripts(body, AUTO_DIRECTION_SAMPLE_LIMIT)
  if (bodyCounts.rtl > 0 || bodyCounts.ltr > 0) {
    return bodyCounts.rtl >= bodyCounts.ltr ? 'rtl' : 'ltr'
  }
  if (body.length > AUTO_DIRECTION_SAMPLE_LIMIT) {
    const rest = countScripts(body.slice(AUTO_DIRECTION_SAMPLE_LIMIT))
    if (rest.rtl > 0 || rest.ltr > 0) {
      return rest.rtl >= rest.ltr ? 'rtl' : 'ltr'
    }
  }
  const titleCounts = countScripts(title)
  if (titleCounts.rtl > 0 || titleCounts.ltr > 0) {
    return titleCounts.rtl >= titleCounts.ltr ? 'rtl' : 'ltr'
  }
  return 'ltr'
}

export function resolveDocumentDirection(
  explicit: string | null | undefined,
  body: string,
  title = '',
): ResolvedDirection {
  const normalized = normalizeDocumentDirection(explicit)
  if (normalized === 'rtl' || normalized === 'ltr') return normalized
  return detectDocumentDirection(body, title)
}
