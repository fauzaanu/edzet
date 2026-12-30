import type { CiteGroup, CiteItem } from './types'

const LOCATOR_ALIASES: ReadonlyArray<readonly [string, string]> = [
  ['paragraphs', 'para.'],
  ['paragraph', 'para.'],
  ['sections', 'sec.'],
  ['section', 'sec.'],
  ['chapters', 'ch.'],
  ['chapter', 'ch.'],
  ['figures', 'fig.'],
  ['figure', 'fig.'],
  ['volumes', 'vol.'],
  ['volume', 'vol.'],
  ['numbers', 'no.'],
  ['number', 'no.'],
  ['pages', 'pp.'],
  ['page', 'p.'],
  ['lines', 'll.'],
  ['line', 'l.'],
  ['para.', 'para.'],
  ['chap.', 'ch.'],
  ['sec.', 'sec.'],
  ['fig.', 'fig.'],
  ['vol.', 'vol.'],
  ['pp.', 'pp.'],
  ['ch.', 'ch.'],
  ['no.', 'no.'],
  ['ll.', 'll.'],
  ['p.', 'p.'],
  ['l.', 'l.'],
]

export function parseCitations(text: string): CiteGroup[] {
  const groups: CiteGroup[] = []
  const n = text.length
  let i = 0

  while (i < n) {
    if (text[i] === '`') {
      const endTick = findInlineCodeEnd(text, i)
      if (endTick > i) {
        i = endTick
        continue
      }
    }
    if (text[i] !== '[') {
      i++
      continue
    }
    if (i > 0 && text[i - 1] === '\\') {
      i++
      continue
    }
    const closeIdx = findBracketClose(text, i)
    if (closeIdx < 0) {
      i++
      continue
    }
    if (closeIdx + 1 < n && (text[closeIdx + 1] === '(' || text[closeIdx + 1] === '[')) {
      i = closeIdx + 1
      continue
    }

    const inner = text.slice(i + 1, closeIdx)
    const items = parseBracketInner(inner)
    if (items && items.length > 0) {
      groups.push({
        raw: text.slice(i, closeIdx + 1),
        start: i,
        end: closeIdx + 1,
        items,
      })
      i = closeIdx + 1
      continue
    }
    i++
  }

  return groups
}

function findInlineCodeEnd(text: string, start: number): number {
  const n = text.length
  let tickCount = 0
  let j = start
  while (j < n && text[j] === '`') {
    tickCount++
    j++
  }
  while (j < n) {
    if (text[j] === '\n' && tickCount < 3) {
      return -1
    }
    if (text[j] === '`') {
      let run = 0
      while (j < n && text[j] === '`') {
        run++
        j++
      }
      if (run === tickCount) return j
      continue
    }
    j++
  }
  return -1
}

function findBracketClose(text: string, openIdx: number): number {
  const n = text.length
  for (let j = openIdx + 1; j < n; j++) {
    const c = text[j]
    if (c === '\\' && j + 1 < n) {
      j++
      continue
    }
    if (c === '[') return -1
    if (c === '\n' && j + 1 < n && text[j + 1] === '\n') return -1
    if (c === ']') return j
  }
  return -1
}

function parseBracketInner(inner: string): CiteItem[] | null {
  const trimmed = inner.trim()
  if (!trimmed || trimmed.startsWith('^') || !trimmed.includes('@')) {
    return null
  }
  const parts = inner.split(';')
  const items: CiteItem[] = []
  for (const part of parts) {
    const item = parseCiteSegment(part)
    if (!item) return null
    items.push(item)
  }
  return items
}

function parseCiteSegment(seg: string): CiteItem | null {
  const s = seg.trim()
  if (!s) return null

  let markerPos = -1
  let suppress = false
  let narrative = false
  let atPos = -1

  for (let i = 0; i < s.length; i++) {
    if (s[i] !== '@') continue
    if (i === 0) {
      markerPos = 0
      atPos = 0
      break
    }
    const prev = s[i - 1]
    if (prev === '-' || prev === '+') {
      if (i - 1 === 0 || isASCIIWhitespace(s[i - 2])) {
        markerPos = i - 1
        atPos = i
        suppress = prev === '-'
        narrative = prev === '+'
        break
      }
      continue
    }
    if (isASCIIWhitespace(prev)) {
      markerPos = i
      atPos = i
      break
    }
  }

  if (atPos < 0) return null

  const prefix = s.slice(0, markerPos).trim()

  const keyStart = atPos + 1
  if (keyStart >= s.length || !isCiteKeyStart(s[keyStart])) return null
  let keyEnd = keyStart + 1
  while (keyEnd < s.length && isCiteKeyChar(s[keyEnd])) {
    keyEnd++
  }
  while (keyEnd > keyStart && (s[keyEnd - 1] === '.' || s[keyEnd - 1] === ':' || s[keyEnd - 1] === '-')) {
    keyEnd--
  }
  const key = s.slice(keyStart, keyEnd)
  if (!key) return null
  if (keyEnd < s.length && s[keyEnd] === '@') return null

  const rest = s.slice(keyEnd).trim()
  const { label, locator, suffix } = parseLocatorAndSuffix(rest)

  const item: CiteItem = { key }
  if (prefix) item.prefix = prefix
  if (suffix) item.suffix = suffix
  if (locator) item.locator = locator
  if (label) item.label = label
  if (suppress) item.suppressAuthor = true
  if (narrative) item.narrative = true
  return item
}

function parseLocatorAndSuffix(rawRest: string): { label: string; locator: string; suffix: string } {
  let rest = rawRest
  if (!rest) return { label: '', locator: '', suffix: '' }

  let hadComma = false
  if (rest.startsWith(',')) {
    hadComma = true
    rest = rest.slice(1).trim()
  }
  if (!rest) return { label: '', locator: '', suffix: '' }

  const lowerRest = rest.toLowerCase()
  for (const [alias, label] of LOCATOR_ALIASES) {
    if (!lowerRest.startsWith(alias)) continue
    let after = rest.slice(alias.length)
    if (!after) continue
    if (isASCIIWhitespace(after[0])) {
      after = after.trim()
    } else if (alias.endsWith('.') && isASCIIDigitChar(after[0])) {
      // allow "p.42"
    } else {
      continue
    }
    const [loc, suf] = splitLocatorValue(after)
    if (loc) return { label, locator: loc, suffix: suf }
  }

  if (hadComma) {
    const [loc, suf] = splitBareNumericLocator(rest)
    if (loc) return { label: '', locator: loc, suffix: suf }
  }

  return { label: '', locator: '', suffix: rest }
}

function splitLocatorValue(s: string): [string, string] {
  if (!s) return ['', '']
  const commaIdx = s.indexOf(',')
  if (commaIdx >= 0) {
    const cand = s.slice(0, commaIdx).trim()
    if (isLocatorValue(cand)) {
      return [cand, s.slice(commaIdx + 1).trim()]
    }
  }
  if (isLocatorValue(s)) return [s, '']
  const spIdx = s.search(/[ \t]/)
  if (spIdx > 0) {
    const cand = s.slice(0, spIdx).trim()
    if (isLocatorValue(cand)) {
      return [cand, s.slice(spIdx + 1).trim()]
    }
  }
  return ['', s]
}

function splitBareNumericLocator(s: string): [string, string] {
  const commaIdx = s.indexOf(',')
  if (commaIdx >= 0) {
    const cand = s.slice(0, commaIdx).trim()
    if (isBareNumericLocator(cand)) {
      return [cand, s.slice(commaIdx + 1).trim()]
    }
  }
  if (isBareNumericLocator(s)) return [s, '']
  return ['', s]
}

function isBareNumericLocator(s: string): boolean {
  if (!s) return false
  let hasDigit = false
  for (const ch of s) {
    if (ch >= '0' && ch <= '9') {
      hasDigit = true
    } else if (ch === '-' || ch === '–' || ch === '.') {
      continue
    } else {
      return false
    }
  }
  return hasDigit
}

function isLocatorValue(s: string): boolean {
  if (!s) return false
  let hasAlphaNum = false
  let hasDigitOrRoman = false
  for (const ch of s) {
    if (ch >= '0' && ch <= '9') {
      hasAlphaNum = true
      hasDigitOrRoman = true
    } else if ((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')) {
      hasAlphaNum = true
      if ('ivxlcdmIVXLCDM'.includes(ch)) {
        hasDigitOrRoman = true
      }
    } else if (ch === '-' || ch === '–' || ch === '.' || ch === ':') {
      continue
    } else {
      return false
    }
  }
  return hasAlphaNum && hasDigitOrRoman
}

function isCiteKeyStart(ch: string): boolean {
  return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch === '_'
}

function isCiteKeyChar(ch: string): boolean {
  return isCiteKeyStart(ch) || ch === '.' || ch === ':' || ch === '-'
}

function isASCIIWhitespace(ch: string): boolean {
  return ch === ' ' || ch === '\t' || ch === '\n' || ch === '\r'
}

function isASCIIDigitChar(ch: string): boolean {
  return ch >= '0' && ch <= '9'
}
