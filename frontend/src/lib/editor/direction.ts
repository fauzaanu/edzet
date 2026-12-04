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

export function isStrongRTLChar(char: string): boolean {
  const code = char.codePointAt(0)
  if (code === undefined) return false
  return (
    (code >= 0x0780 && code <= 0x07bf) || // Thaana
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

export function isStrongLTRChar(char: string): boolean {
  return letterPattern.test(char) && !isStrongRTLChar(char)
}

export function stripNonProse(text: string): string {
  return text
    .replace(/\r\n?/g, '\n')
    .replace(fencedCodePattern, '')
    .replace(inlineCodePattern, '')
    .replace(markdownDestinationPattern, ']')
    .replace(bareUrlPattern, '')
    .replace(htmlTagPattern, '')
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
  for (const line of visible.split('\n')) {
    const cleaned = stripMarkdownLinePrefix(line)
    for (const char of cleaned) {
      if (isStrongRTLChar(char)) return 'rtl'
      if (isStrongLTRChar(char)) return 'ltr'
    }
  }
  return null
}

function countScripts(text: string): { rtl: number; ltr: number } {
  let rtl = 0
  let ltr = 0
  for (const char of stripNonProse(text)) {
    if (isStrongRTLChar(char)) rtl++
    else if (isStrongLTRChar(char)) ltr++
  }
  return { rtl, ltr }
}

/**
 * Detects the dominant writing direction of a document from its prose body,
 * falling back to its title when the body has no strong directional letters.
 */
export function detectDocumentDirection(body: string, title = ''): ResolvedDirection {
  const bodyCounts = countScripts(body)
  if (bodyCounts.rtl > 0 || bodyCounts.ltr > 0) {
    return bodyCounts.rtl >= bodyCounts.ltr ? 'rtl' : 'ltr'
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
