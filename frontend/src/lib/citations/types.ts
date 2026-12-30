export type StyleID =
  | 'apa7'
  | 'mla9'
  | 'chicago17-author-date'
  | 'chicago17-notes'
  | 'harvard'
  | 'ieee'
  | 'vancouver'

export type ReferenceType =
  | 'article-journal'
  | 'book'
  | 'chapter'
  | 'paper-conference'
  | 'webpage'
  | 'thesis'
  | 'report'
  | 'article-newspaper'
  | 'dataset'
  | 'misc'

export const DEFAULT_HEADING_DV = 'މަޞްދަރުތައް'

export interface StyleMeta {
  id: StyleID
  label: string
  shortLabel: string
  category: 'author-date' | 'author-page' | 'notes' | 'numeric'
  isNumeric: boolean
  isNote: boolean
  defaultHeading: string
  defaultHeadingDv: string
}

const ALL_STYLES: readonly StyleMeta[] = [
  {
    id: 'apa7',
    label: 'APA 7th Edition',
    shortLabel: 'APA 7',
    category: 'author-date',
    isNumeric: false,
    isNote: false,
    defaultHeading: 'References',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'mla9',
    label: 'MLA 9th Edition',
    shortLabel: 'MLA 9',
    category: 'author-page',
    isNumeric: false,
    isNote: false,
    defaultHeading: 'Works Cited',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'chicago17-author-date',
    label: 'Chicago 17th (Author-Date)',
    shortLabel: 'Chicago Author-Date',
    category: 'author-date',
    isNumeric: false,
    isNote: false,
    defaultHeading: 'References',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'chicago17-notes',
    label: 'Chicago 17th (Notes & Bibliography)',
    shortLabel: 'Chicago Notes',
    category: 'notes',
    isNumeric: false,
    isNote: true,
    defaultHeading: 'Bibliography',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'harvard',
    label: 'Harvard',
    shortLabel: 'Harvard',
    category: 'author-date',
    isNumeric: false,
    isNote: false,
    defaultHeading: 'Reference List',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'ieee',
    label: 'IEEE',
    shortLabel: 'IEEE',
    category: 'numeric',
    isNumeric: true,
    isNote: false,
    defaultHeading: 'References',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
  {
    id: 'vancouver',
    label: 'Vancouver',
    shortLabel: 'Vancouver',
    category: 'numeric',
    isNumeric: true,
    isNote: false,
    defaultHeading: 'References',
    defaultHeadingDv: DEFAULT_HEADING_DV,
  },
]

export function allStyles(): StyleMeta[] {
  return ALL_STYLES.map((s) => ({ ...s }))
}

export function validStyle(id: string): id is StyleID {
  return ALL_STYLES.some((s) => s.id === id)
}

export function normalizeStyle(id?: string): StyleID {
  if (id && validStyle(id)) return id
  return 'apa7'
}

export function styleInfo(id?: string): StyleMeta {
  const norm = normalizeStyle(id)
  return ALL_STYLES.find((s) => s.id === norm) ?? ALL_STYLES[0]
}

export function defaultHeading(style: StyleID, locale?: string): string {
  const info = styleInfo(style)
  if (locale && locale.toLowerCase() === 'dv') {
    return info.defaultHeadingDv
  }
  return info.defaultHeading
}

export interface Name {
  family?: string
  given?: string
  literal?: string
  'non-dropping-particle'?: string
  suffix?: string
}

export interface DateField {
  'date-parts'?: number[][]
  raw?: string
  season?: string
}

export interface Provenance {
  trailDocId?: string
  trailNodeId?: string
  assetPath?: string
  verifiedAt?: string
  quoteExcerpt?: string
}

export interface Reference {
  id: string
  type: ReferenceType | string
  title: string
  'short-title'?: string
  author?: Name[]
  editor?: Name[]
  issued?: DateField
  accessed?: DateField
  'container-title'?: string
  publisher?: string
  'publisher-place'?: string
  volume?: string
  issue?: string
  page?: string
  DOI?: string
  URL?: string
  ISBN?: string
  ISSN?: string
  edition?: string
  language?: string
  abstract?: string
  note?: string
  edzet?: Provenance
}

export interface Library {
  version: number
  items: Reference[]
}

export interface CiteItem {
  key: string
  prefix?: string
  suffix?: string
  locator?: string
  label?: string
  suppressAuthor?: boolean
  narrative?: boolean
}

export interface CiteGroup {
  raw: string
  start: number
  end: number
  items: CiteItem[]
}

export interface FormatOptions {
  style?: StyleID
  locale?: string
}

export interface RenderedCite {
  index: number
  text: string
  html: string
  dir: 'ltr' | 'rtl'
  isNote?: boolean
  noteNumber?: number
  missingKeys?: string[]
}

export interface RenderedBibEntry {
  id: string
  number?: number
  text: string
  html: string
  dir: 'ltr' | 'rtl'
  sortKey: string
}

export interface FormatResult {
  style: StyleID
  heading: string
  dir: 'ltr' | 'rtl'
  citations: RenderedCite[]
  bibliography: RenderedBibEntry[]
  missingKeys?: string[]
}

export function dateYear(d?: DateField): number {
  if (!d) return 0
  const dp = d['date-parts']
  if (dp && dp.length > 0 && dp[0].length > 0 && dp[0][0] > 0) {
    return dp[0][0]
  }
  if (d.raw) {
    const m = /(?:^|\D)(\d{4})(?:\D|$)/.exec(d.raw)
    if (m) {
      const y = Number(m[1])
      if (y >= 1000 && y <= 9999) return y
    }
  }
  return 0
}

export function dateMonth(d?: DateField): number {
  const dp = d?.['date-parts']
  if (!dp || dp.length === 0 || dp[0].length < 2) return 0
  const m = dp[0][1]
  return m >= 1 && m <= 12 ? m : 0
}

export function dateDay(d?: DateField): number {
  const dp = d?.['date-parts']
  if (!dp || dp.length === 0 || dp[0].length < 3) return 0
  const day = dp[0][2]
  return day >= 1 && day <= 31 ? day : 0
}

export function dateYearString(d?: DateField): string {
  const y = dateYear(d)
  return y > 0 ? String(y) : ''
}

export function containsThaana(s?: string): boolean {
  if (!s) return false
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i)
    if (c >= 0x0780 && c <= 0x07bf) return true
  }
  return false
}

export function isThaanaRef(ref: Reference): boolean {
  const lang = (ref.language ?? '').trim().toLowerCase()
  if (lang === 'dv' || lang.startsWith('dv-') || lang === 'div' || lang === 'dhivehi') {
    return true
  }
  if (containsThaana(ref.title) || containsThaana(ref['container-title'])) {
    return true
  }
  for (const a of ref.author ?? []) {
    if (containsThaana(a.family) || containsThaana(a.given) || containsThaana(a.literal)) {
      return true
    }
  }
  return false
}

export function refDir(ref: Reference): 'ltr' | 'rtl' {
  return isThaanaRef(ref) ? 'rtl' : 'ltr'
}

const CITEKEY_STOP_WORDS = new Set([
  'a', 'an', 'the', 'of', 'on', 'in', 'for', 'to', 'and', 'or', 'by', 'with',
  'from', 'at', 'as', 'is', 'are', 'into',
])

const LATIN_FOLD: Record<string, string> = {
  á: 'a', à: 'a', â: 'a', ä: 'a', ã: 'a', å: 'a', ā: 'a', ă: 'a', ą: 'a',
  æ: 'ae',
  ç: 'c', ć: 'c', č: 'c', ĉ: 'c',
  ď: 'd', đ: 'd', ð: 'd',
  é: 'e', è: 'e', ê: 'e', ë: 'e', ē: 'e', ĕ: 'e', ė: 'e', ę: 'e', ě: 'e',
  ğ: 'g', ĝ: 'g',
  ĥ: 'h', ħ: 'h',
  í: 'i', ì: 'i', î: 'i', ï: 'i', ĩ: 'i', ī: 'i', į: 'i', ı: 'i',
  ĵ: 'j',
  ķ: 'k',
  ĺ: 'l', ļ: 'l', ľ: 'l', ł: 'l',
  ñ: 'n', ń: 'n', ņ: 'n', ň: 'n',
  ó: 'o', ò: 'o', ô: 'o', ö: 'o', õ: 'o', ø: 'o', ō: 'o', ő: 'o',
  œ: 'oe',
  ŕ: 'r', ř: 'r',
  ś: 's', ŝ: 's', ş: 's', š: 's', ß: 'ss',
  ţ: 't', ť: 't', þ: 'th',
  ú: 'u', ù: 'u', û: 'u', ü: 'u', ũ: 'u', ū: 'u', ů: 'u', ű: 'u', ų: 'u',
  ŵ: 'w',
  ý: 'y', ÿ: 'y', ŷ: 'y',
  ź: 'z', ż: 'z', ž: 'z',
}

const THAANA_TRANSLIT: Record<number, string> = {
  0x0780: 'h',
  0x0781: 'sh',
  0x0782: 'n',
  0x0783: 'r',
  0x0784: 'b',
  0x0785: 'lh',
  0x0786: 'k',
  0x0787: 'a',
  0x0788: 'v',
  0x0789: 'm',
  0x078a: 'f',
  0x078b: 'dh',
  0x078c: 'th',
  0x078d: 'l',
  0x078e: 'g',
  0x078f: 'gn',
  0x0790: 's',
  0x0791: 'd',
  0x0792: 'z',
  0x0793: 't',
  0x0794: 'y',
  0x0795: 'p',
  0x0796: 'j',
  0x0797: 'ch',
  0x0798: 'tt',
  0x0799: 'hh',
  0x079a: 'kh',
  0x079b: 'th',
  0x079c: 'z',
  0x079d: 'sh',
  0x079e: 's',
  0x079f: 'd',
  0x07a0: 't',
  0x07a1: 'z',
  0x07a2: 'a',
  0x07a3: 'gh',
  0x07a4: 'q',
  0x07a5: 'w',
  0x07a6: 'a',
  0x07a7: 'aa',
  0x07a8: 'i',
  0x07a9: 'ee',
  0x07aa: 'u',
  0x07ab: 'oo',
  0x07ac: 'e',
  0x07ad: 'ey',
  0x07ae: 'o',
  0x07af: 'oa',
  0x07b0: '',
  0x07b1: 'n',
}

function toASCIIIdent(s: string): string {
  let out = ''
  for (const ch of s.toLowerCase()) {
    const code = ch.charCodeAt(0)
    if ((code >= 97 && code <= 122) || (code >= 48 && code <= 57)) {
      out += ch
      continue
    }
    if (ch in LATIN_FOLD) {
      out += LATIN_FOLD[ch]
      continue
    }
    if (code in THAANA_TRANSLIT) {
      out += THAANA_TRANSLIT[code]
    }
  }
  return out
}

function splitWordsForKey(s: string): string[] {
  const words: string[] = []
  let cur = ''
  for (const ch of s) {
    const code = ch.charCodeAt(0)
    if (/[\p{L}\p{N}]/u.test(ch) || (code >= 0x0780 && code <= 0x07bf)) {
      cur += ch
    } else if (cur) {
      words.push(cur)
      cur = ''
    }
  }
  if (cur) words.push(cur)
  return words
}

export function generateCiteKey(ref: Reference, existing?: Set<string> | Record<string, boolean>): string {
  const has = (k: string): boolean => {
    if (!existing) return false
    return existing instanceof Set ? existing.has(k) : Boolean(existing[k])
  }

  let authorPart = ''
  const primary = ref.author?.[0] ?? ref.editor?.[0]
  if (primary) {
    const raw = primary.family || primary.literal || primary.given || ''
    const words = splitWordsForKey(raw)
    authorPart = words.length > 0 ? toASCIIIdent(words[0]) : toASCIIIdent(raw)
  }
  if (!authorPart) authorPart = 'anon'
  if (authorPart.length > 16) authorPart = authorPart.slice(0, 16)

  const yearPart = dateYearString(ref.issued) || 'nd'

  let titlePart = ''
  for (const w of splitWordsForKey(ref.title ?? '')) {
    const ident = toASCIIIdent(w)
    if (!ident || CITEKEY_STOP_WORDS.has(ident)) continue
    titlePart = ident
    break
  }
  if (titlePart.length > 14) titlePart = titlePart.slice(0, 14)

  const base = authorPart + yearPart + titlePart || 'ref'
  if (!has(base)) return base

  for (let code = 97; code <= 122; code++) {
    const cand = base + String.fromCharCode(code)
    if (!has(cand)) return cand
  }
  for (let n = 2; ; n++) {
    const cand = `${base}${n}`
    if (!has(cand)) return cand
  }
}
