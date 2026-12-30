import { cleanDOI } from './format'
import {
  dateDay,
  dateMonth,
  dateYear,
  dateYearString,
  generateCiteKey,
  type DateField,
  type Name,
  type Reference,
} from './types'

const BIB_MONTH_MAP: Record<string, number> = {
  jan: 1, january: 1, '1': 1, '01': 1,
  feb: 2, february: 2, '2': 2, '02': 2,
  mar: 3, march: 3, '3': 3, '03': 3,
  apr: 4, april: 4, '4': 4, '04': 4,
  may: 5, '5': 5, '05': 5,
  jun: 6, june: 6, '6': 6, '06': 6,
  jul: 7, july: 7, '7': 7, '07': 7,
  aug: 8, august: 8, '8': 8, '08': 8,
  sep: 9, sept: 9, september: 9, '9': 9, '09': 9,
  oct: 10, october: 10, '10': 10,
  nov: 11, november: 11, '11': 11,
  dec: 12, december: 12, '12': 12,
}

const MONTH_ABBR = ['', 'jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']

const BIB_TYPE_TO_CSL: Record<string, string> = {
  article: 'article-journal',
  book: 'book',
  booklet: 'book',
  incollection: 'chapter',
  inbook: 'chapter',
  inproceedings: 'paper-conference',
  conference: 'paper-conference',
  proceedings: 'paper-conference',
  phdthesis: 'thesis',
  mastersthesis: 'thesis',
  thesis: 'thesis',
  techreport: 'report',
  report: 'report',
  online: 'webpage',
  electronic: 'webpage',
  www: 'webpage',
  webpage: 'webpage',
  dataset: 'dataset',
  misc: 'misc',
  unpublished: 'misc',
}

const CSL_TYPE_TO_BIB: Record<string, string> = {
  'article-journal': 'article',
  'article-newspaper': 'article',
  book: 'book',
  chapter: 'incollection',
  'paper-conference': 'inproceedings',
  thesis: 'phdthesis',
  report: 'techreport',
  webpage: 'online',
  dataset: 'misc',
  misc: 'misc',
}

const LATEX_ACCENT_TABLE: Record<string, Record<string, string>> = {
  '"': { a: 'ä', e: 'ë', i: 'ï', o: 'ö', u: 'ü', y: 'ÿ', A: 'Ä', E: 'Ë', I: 'Ï', O: 'Ö', U: 'Ü' },
  "'": { a: 'á', e: 'é', i: 'í', o: 'ó', u: 'ú', y: 'ý', c: 'ć', n: 'ń', s: 'ś', z: 'ź', A: 'Á', E: 'É', I: 'Í', O: 'Ó', U: 'Ú', C: 'Ć', N: 'Ń' },
  '`': { a: 'à', e: 'è', i: 'ì', o: 'ò', u: 'ù', A: 'À', E: 'È', I: 'Ì', O: 'Ò', U: 'Ù' },
  '^': { a: 'â', e: 'ê', i: 'î', o: 'ô', u: 'û', A: 'Â', E: 'Ê', I: 'Î', O: 'Ô', U: 'Û' },
  '~': { a: 'ã', n: 'ñ', o: 'õ', A: 'Ã', N: 'Ñ', O: 'Õ' },
  '=': { a: 'ā', e: 'ē', i: 'ī', o: 'ō', u: 'ū', A: 'Ā', E: 'Ē', I: 'Ī', O: 'Ō', U: 'Ū' },
  c: { c: 'ç', C: 'Ç', s: 'ş', S: 'Ş' },
  v: { c: 'č', C: 'Č', s: 'š', S: 'Š', z: 'ž', Z: 'Ž', r: 'ř', R: 'Ř' },
  u: { a: 'ă', g: 'ğ', G: 'Ğ' },
}

const NAME_PARTICLES = new Set([
  'van', 'von', 'de', 'del', 'della', 'der', 'den', 'la', 'le', 'di',
  'du', 'da', 'dos', 'das', 'bin', 'binti',
])

export function decodeLaTeX(input: string): string {
  if (!input) return ''
  let s = decodeLaTeXAccents(input)
  const replacements: ReadonlyArray<readonly [string, string]> = [
    ['\\&', '&'],
    ['\\%', '%'],
    ['\\$', '$'],
    ['\\_', '_'],
    ['\\#', '#'],
    ['\\textendash', '–'],
    ['\\textemdash', '—'],
    ['---', '—'],
    ['--', '–'],
    ['~', ' '],
    ['\\aa', 'å'],
    ['\\AA', 'Å'],
    ['\\ae', 'æ'],
    ['\\AE', 'Æ'],
    ['\\oe', 'œ'],
    ['\\OE', 'Œ'],
    ['\\ss', 'ß'],
    ['\\o', 'ø'],
    ['\\O', 'Ø'],
    ['\\l', 'ł'],
    ['\\L', 'Ł'],
  ]
  for (const [from, to] of replacements) {
    s = s.replaceAll(from, to)
  }
  let out = ''
  for (let i = 0; i < s.length; i++) {
    if (s[i] === '\\' && i + 1 < s.length && (s[i + 1] === '{' || s[i + 1] === '}')) {
      out += s[i + 1]
      i++
      continue
    }
    if (s[i] === '{' || s[i] === '}') continue
    out += s[i]
  }
  return out
}

function decodeLaTeXAccents(s: string): string {
  let out = ''
  const n = s.length
  for (let i = 0; i < n; i++) {
    if (s[i] === '{' && i + 2 < n && s[i + 1] === '\\') {
      const m = matchAccentAt(s, i + 1)
      if (m && i + 1 + m.consumed < n && s[i + 1 + m.consumed] === '}') {
        out += m.rep
        i = i + 1 + m.consumed
        continue
      }
    }
    if (s[i] === '\\') {
      const m = matchAccentAt(s, i)
      if (m) {
        out += m.rep
        i += m.consumed - 1
        continue
      }
    }
    out += s[i]
  }
  return out
}

function matchAccentAt(s: string, slashIdx: number): { rep: string; consumed: number } | null {
  const n = s.length
  if (slashIdx + 2 >= n) return null
  const cmd = s[slashIdx + 1]
  const table = LATEX_ACCENT_TABLE[cmd]
  if (!table) return null
  let j = slashIdx + 2
  const isLetterCmd = (cmd >= 'a' && cmd <= 'z') || (cmd >= 'A' && cmd <= 'Z')
  if (j < n && s[j] === '{') {
    if (j + 2 < n && s[j + 2] === '}' && table[s[j + 1]]) {
      return { rep: table[s[j + 1]], consumed: j + 3 - slashIdx }
    }
    if (j + 3 < n && s[j + 1] === '\\' && s[j + 2] === 'i' && s[j + 3] === '}' && table.i) {
      return { rep: table.i, consumed: j + 4 - slashIdx }
    }
    return null
  }
  if (isLetterCmd) {
    if (j < n && s[j] === ' ') j++
    else return null
  }
  if (j < n && table[s[j]]) {
    return { rep: table[s[j]], consumed: j + 1 - slashIdx }
  }
  return null
}

function cleanBibValue(s?: string): string {
  if (!s) return ''
  return decodeLaTeX(s).replace(/\s+/g, ' ').trim()
}

export function parseBibTeX(input: string): Reference[] {
  const refs: Reference[] = []
  const macros = new Map<string, string>()
  const existing = new Set<string>()
  const p = { s: input, pos: 0 }

  const skipToAt = (): void => {
    while (p.pos < p.s.length && p.s[p.pos] !== '@') p.pos++
  }
  const skipWS = (): void => {
    while (p.pos < p.s.length && /\s/.test(p.s[p.pos])) p.pos++
  }
  const readIdent = (): string => {
    const start = p.pos
    while (p.pos < p.s.length && /[A-Za-z0-9_-]/.test(p.s[p.pos])) p.pos++
    return p.s.slice(start, p.pos)
  }
  const skipBalanced = (open: string, close: string): void => {
    let depth = 1
    while (p.pos < p.s.length && depth > 0) {
      const b = p.s[p.pos]
      if (b === '\\' && p.pos + 1 < p.s.length) {
        p.pos += 2
        continue
      }
      if (b === open) depth++
      else if (b === close) depth--
      p.pos++
    }
  }
  const readBraced = (): string => {
    p.pos++
    const start = p.pos
    let depth = 1
    while (p.pos < p.s.length && depth > 0) {
      const b = p.s[p.pos]
      if (b === '\\' && p.pos + 1 < p.s.length) {
        p.pos += 2
        continue
      }
      if (b === '{') depth++
      else if (b === '}') {
        depth--
        if (depth === 0) {
          const val = p.s.slice(start, p.pos)
          p.pos++
          return val
        }
      }
      p.pos++
    }
    return p.s.slice(start, p.pos)
  }
  const readQuoted = (): string => {
    p.pos++
    const start = p.pos
    let depth = 0
    while (p.pos < p.s.length) {
      const b = p.s[p.pos]
      if (b === '\\' && p.pos + 1 < p.s.length) {
        p.pos += 2
        continue
      }
      if (b === '{') depth++
      else if (b === '}' && depth > 0) depth--
      else if (b === '"' && depth === 0) {
        const val = p.s.slice(start, p.pos)
        p.pos++
        return val
      }
      p.pos++
    }
    return p.s.slice(start, p.pos)
  }
  const readBareToken = (): string => {
    const start = p.pos
    while (p.pos < p.s.length && !/[,})#\s]/.test(p.s[p.pos])) p.pos++
    return p.s.slice(start, p.pos)
  }
  const readValue = (): string => {
    const parts: string[] = []
    while (true) {
      skipWS()
      if (p.pos >= p.s.length) break
      const b = p.s[p.pos]
      if (b === '{') parts.push(readBraced())
      else if (b === '"') parts.push(readQuoted())
      else {
        const tok = readBareToken()
        parts.push(macros.get(tok.toLowerCase()) ?? tok)
      }
      skipWS()
      if (p.pos < p.s.length && p.s[p.pos] === '#') {
        p.pos++
        continue
      }
      break
    }
    return parts.join('')
  }

  while (p.pos < p.s.length) {
    skipToAt()
    if (p.pos >= p.s.length) break
    p.pos++
    const entryType = readIdent().toLowerCase()
    skipWS()
    if (!entryType || p.pos >= p.s.length) continue
    const open = p.s[p.pos]
    const close = open === '{' ? '}' : open === '(' ? ')' : ''
    if (!close) continue
    p.pos++

    if (entryType === 'comment' || entryType === 'preamble') {
      skipBalanced(open, close)
      continue
    }
    if (entryType === 'string') {
      skipWS()
      const k = readIdent().toLowerCase()
      skipWS()
      if (p.pos < p.s.length && p.s[p.pos] === '=') {
        p.pos++
        const v = readValue()
        if (k) macros.set(k, v)
      }
      skipBalanced(open, close)
      continue
    }

    skipWS()
    const keyStart = p.pos
    while (p.pos < p.s.length && p.s[p.pos] !== ',' && p.s[p.pos] !== close) p.pos++
    const citeKey = p.s.slice(keyStart, p.pos).trim()
    if (p.pos < p.s.length && p.s[p.pos] === ',') p.pos++

    const fields: Record<string, string> = {}
    while (p.pos < p.s.length) {
      skipWS()
      if (p.pos >= p.s.length) break
      if (p.s[p.pos] === close) {
        p.pos++
        break
      }
      if (p.s[p.pos] === ',') {
        p.pos++
        continue
      }
      const name = readIdent().toLowerCase()
      skipWS()
      if (!name || p.pos >= p.s.length || p.s[p.pos] !== '=') {
        if (p.pos < p.s.length && p.s[p.pos] !== close) p.pos++
        continue
      }
      p.pos++
      fields[name] = readValue()
      skipWS()
      if (p.pos < p.s.length && p.s[p.pos] === ',') p.pos++
    }

    const ref = bibFieldsToReference(entryType, citeKey, fields, existing)
    existing.add(ref.id)
    refs.push(ref)
  }

  return refs
}

function bibFieldsToReference(
  entryType: string,
  citeKey: string,
  f: Record<string, string>,
  existing: Set<string>,
): Reference {
  const ref: Reference = {
    id: citeKey,
    type: BIB_TYPE_TO_CSL[entryType] ?? 'misc',
    title: cleanBibValue(f.title),
  }
  const setIf = (k: keyof Reference, val: string): void => {
    if (val) (ref as unknown as Record<string, unknown>)[k] = val
  }
  setIf('short-title', cleanBibValue(f.shorttitle))
  setIf('container-title', cleanBibValue(f.journal || f.journaltitle || f.booktitle))
  setIf('publisher', cleanBibValue(f.publisher || f.institution || f.school || f.organization))
  setIf('publisher-place', cleanBibValue(f.address || f.location))
  setIf('volume', cleanBibValue(f.volume))
  setIf('issue', cleanBibValue(f.number || f.issue))
  setIf('page', cleanBibValue(f.pages).replaceAll('--', '-').replaceAll('–', '-'))
  setIf('DOI', cleanDOI(cleanBibValue(f.doi)))
  setIf('URL', cleanBibValue(f.url))
  setIf('ISBN', cleanBibValue(f.isbn))
  setIf('ISSN', cleanBibValue(f.issn))
  setIf('edition', cleanBibValue(f.edition))
  setIf('language', cleanBibValue(f.language))
  setIf('abstract', cleanBibValue(f.abstract))
  setIf('note', cleanBibValue(f.note))

  if (f.author?.trim()) ref.author = parseBibNames(f.author.trim())
  if (f.editor?.trim()) ref.editor = parseBibNames(f.editor.trim())

  const yearStr = cleanBibValue(f.year)
  if (!yearStr && f.date) {
    ref.issued = parseDateString(cleanBibValue(f.date))
  } else if (yearStr) {
    const m = /(\d{4})/.exec(yearStr)
    if (m) {
      const parts = [Number(m[1])]
      const month = BIB_MONTH_MAP[cleanBibValue(f.month).toLowerCase()]
      if (month) parts.push(month)
      ref.issued = { 'date-parts': [parts] }
    } else {
      ref.issued = { raw: yearStr }
    }
  }

  if (f.urldate) ref.accessed = parseDateString(cleanBibValue(f.urldate))
  if (!ref.id) ref.id = generateCiteKey(ref, existing)
  return ref
}

function parseDateString(s: string): DateField | undefined {
  const trimmed = s.trim()
  if (!trimmed) return undefined
  const parts = trimmed.replaceAll('/', '-').split('-')
  const nums: number[] = []
  for (let i = 0; i < Math.min(3, parts.length); i++) {
    const n = Number(parts[i].trim())
    if (!Number.isInteger(n) || n <= 0) break
    nums.push(n)
  }
  if (nums.length > 0 && nums[0] >= 1000 && nums[0] <= 9999) {
    return { 'date-parts': [nums] }
  }
  return { raw: trimmed }
}

function splitBibAuthors(raw: string): string[] {
  const out: string[] = []
  let depth = 0
  let start = 0
  for (let i = 0; i < raw.length; i++) {
    if (raw[i] === '{') depth++
    else if (raw[i] === '}' && depth > 0) depth--
    else if (depth === 0 && i + 5 <= raw.length) {
      if (
        /\s/.test(raw[i]) &&
        raw.slice(i + 1, i + 4).toLowerCase() === 'and' &&
        /\s/.test(raw[i + 4])
      ) {
        const seg = raw.slice(start, i).trim()
        if (seg) out.push(seg)
        start = i + 5
        i += 4
      }
    }
  }
  const tail = raw.slice(start).trim()
  if (tail) out.push(tail)
  return out
}

function isFullyBraced(s: string): boolean {
  if (s.length < 2 || !s.startsWith('{') || !s.endsWith('}')) return false
  let depth = 0
  for (let i = 0; i < s.length; i++) {
    if (s[i] === '{') depth++
    else if (s[i] === '}') {
      depth--
      if (depth === 0 && i < s.length - 1) return false
    }
  }
  return depth === 0
}

function parseBibNames(raw: string): Name[] {
  return splitBibAuthors(raw)
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => {
      if (isFullyBraced(part)) return { literal: cleanBibValue(part) }
      return parseSingleName(cleanBibValue(part))
    })
}

function parseSingleName(raw: string): Name {
  const s = raw.trim()
  if (!s) return {}
  if (s.includes(',')) {
    const segs = s.split(',').map((x) => x.trim())
    const [particle, fam] = splitParticle(segs[0])
    const out: Name = { family: fam }
    if (particle) out['non-dropping-particle'] = particle
    if (segs.length === 2) {
      if (segs[1]) out.given = segs[1]
    } else if (segs.length >= 3) {
      if (segs[1]) out.suffix = segs[1]
      if (segs[2]) out.given = segs[2]
    }
    return out
  }
  const words = s.split(/\s+/).filter(Boolean)
  if (words.length === 1) return { family: words[0] }
  const famIdx = words.length - 1
  let partStart = famIdx
  while (partStart > 1 && isParticleToken(words[partStart - 1])) {
    partStart--
  }
  const out: Name = {
    given: words.slice(0, partStart).join(' '),
    family: words[famIdx],
  }
  if (partStart < famIdx) {
    out['non-dropping-particle'] = words.slice(partStart, famIdx).join(' ')
  }
  return out
}

function splitParticle(familyPart: string): [string, string] {
  const words = familyPart.split(/\s+/).filter(Boolean)
  if (words.length <= 1) return ['', familyPart]
  let idx = 0
  while (idx < words.length - 1 && isParticleToken(words[idx])) idx++
  if (idx === 0) return ['', familyPart]
  return [words.slice(0, idx).join(' '), words.slice(idx).join(' ')]
}

function isParticleToken(w: string): boolean {
  return Boolean(w && /^[a-z]/.test(w) && NAME_PARTICLES.has(w))
}

export function formatBibTeX(refs: Reference[]): string {
  return refs
    .map((ref) => {
      const bibType = CSL_TYPE_TO_BIB[ref.type] ?? 'misc'
      const key = ref.id || generateCiteKey(ref)
      const lines = [`@${bibType}{${key},`]
      const add = (name: string, val?: string): void => {
        const v = (val ?? '').trim()
        if (!v) return
        lines.push(`  ${name} = {${escapeBibValue(v)}},`)
      }
      if ((ref.author?.length ?? 0) > 0) add('author', formatBibNames(ref.author ?? []))
      if ((ref.editor?.length ?? 0) > 0) add('editor', formatBibNames(ref.editor ?? []))
      add('title', ref.title)
      add('shorttitle', ref['short-title'])
      if (ref['container-title']) {
        add(ref.type === 'chapter' || ref.type === 'paper-conference' ? 'booktitle' : 'journal', ref['container-title'])
      }
      add('year', dateYearString(ref.issued))
      const m = dateMonth(ref.issued)
      if (m > 0) add('month', MONTH_ABBR[m])
      add('volume', ref.volume)
      add('number', ref.issue)
      if (ref.page) add('pages', ref.page.replaceAll('–', '-').replaceAll('--', '-').replaceAll('-', '--'))
      add('publisher', ref.publisher)
      add('address', ref['publisher-place'])
      add('edition', ref.edition)
      add('doi', cleanDOI(ref.DOI))
      add('url', ref.URL)
      add('isbn', ref.ISBN)
      add('issn', ref.ISSN)
      add('language', ref.language)
      add('abstract', ref.abstract)
      add('note', ref.note)
      lines.push('}')
      return lines.join('\n')
    })
    .join('\n\n')
}

function formatBibNames(names: Name[]): string {
  return names
    .map((n) => {
      if (n.literal) return `{${n.literal}}`
      const fam = n['non-dropping-particle'] && n.family ? `${n['non-dropping-particle']} ${n.family}` : n.family ?? ''
      if (n.given && fam) {
        return n.suffix ? `${fam}, ${n.suffix}, ${n.given}` : `${fam}, ${n.given}`
      }
      return fam || n.given || ''
    })
    .filter(Boolean)
    .join(' and ')
}

function escapeBibValue(s: string): string {
  return s
    .replaceAll('&', '\\&')
    .replaceAll('%', '\\%')
    .replaceAll('$', '\\$')
    .replaceAll('#', '\\#')
    .replaceAll('_', '\\_')
}

// --- RIS ---

const RIS_TYPE_TO_CSL: Record<string, string> = {
  JOUR: 'article-journal',
  EJOUR: 'article-journal',
  JFULL: 'article-journal',
  BOOK: 'book',
  EBOOK: 'book',
  CHAP: 'chapter',
  ECHAP: 'chapter',
  CONF: 'paper-conference',
  CPAPER: 'paper-conference',
  ELEC: 'webpage',
  WEB: 'webpage',
  THES: 'thesis',
  RPRT: 'report',
  NEWS: 'article-newspaper',
  DATA: 'dataset',
  GEN: 'misc',
}

const CSL_TYPE_TO_RIS: Record<string, string> = {
  'article-journal': 'JOUR',
  book: 'BOOK',
  chapter: 'CHAP',
  'paper-conference': 'CONF',
  webpage: 'ELEC',
  thesis: 'THES',
  report: 'RPRT',
  'article-newspaper': 'NEWS',
  dataset: 'DATA',
  misc: 'GEN',
}

export function parseRIS(input: string): Reference[] {
  const refs: Reference[] = []
  const existing = new Set<string>()
  const lines = input.replaceAll('\r\n', '\n').split('\n')

  let cur: Record<string, string[]> | null = null
  let lastTag = ''

  const flush = (): void => {
    if (!cur) return
    const ref = risFieldsToReference(cur, existing)
    if (ref.title || (ref.author?.length ?? 0) > 0 || ref.DOI || ref.URL) {
      existing.add(ref.id)
      refs.push(ref)
    }
    cur = null
    lastTag = ''
  }

  for (const rawLine of lines) {
    const line = rawLine.replace(/\r$/, '')
    const m = /^([A-Z0-9]{2})  -(?: (.*))?$/.exec(line)
    if (m) {
      const tag = m[1]
      const val = (m[2] ?? '').trim()
      if (tag === 'TY') {
        flush()
        cur = {}
      }
      if (tag === 'ER') {
        flush()
        continue
      }
      if (!cur) cur = {}
      cur[tag] = cur[tag] ?? []
      cur[tag].push(val)
      lastTag = tag
    } else if (cur && lastTag && line.trim()) {
      const arr = cur[lastTag]
      if (arr && arr.length > 0) {
        arr[arr.length - 1] = `${arr[arr.length - 1]} ${line.trim()}`.trim()
      }
    }
  }
  flush()
  return refs
}

function risFieldsToReference(f: Record<string, string[]>, existing: Set<string>): Reference {
  const first = (...tags: string[]): string => {
    for (const t of tags) {
      const v = f[t]?.[0]?.trim()
      if (v) return v
    }
    return ''
  }
  const all = (...tags: string[]): string[] => {
    const out: string[] = []
    for (const t of tags) {
      for (const v of f[t] ?? []) {
        if (v.trim()) out.push(v.trim())
      }
    }
    return out
  }

  const ref: Reference = {
    id: first('ID'),
    type: RIS_TYPE_TO_CSL[first('TY').toUpperCase()] ?? 'misc',
    title: first('TI', 'T1'),
  }
  const setIf = (k: keyof Reference, val: string): void => {
    if (val) (ref as unknown as Record<string, unknown>)[k] = val
  }
  setIf('short-title', first('ST'))
  setIf('container-title', first('JO', 'JF', 'T2', 'JA'))
  setIf('publisher', first('PB'))
  setIf('publisher-place', first('CY'))
  setIf('volume', first('VL'))
  setIf('issue', first('IS'))
  setIf('DOI', cleanDOI(first('DO')))
  setIf('URL', first('UR', 'L1'))
  setIf('edition', first('ET'))
  setIf('language', first('LA'))
  setIf('abstract', first('AB', 'N2'))
  setIf('note', first('N1'))

  const sp = first('SP')
  const ep = first('EP')
  if (sp && ep) ref.page = `${sp}-${ep}`
  else if (sp) ref.page = sp

  const sn = first('SN')
  if (sn) {
    if (sn.replaceAll('-', '').length === 8) ref.ISSN = sn
    else ref.ISBN = sn
  }

  const authors = all('AU', 'A1').map((a) => parseSingleName(a))
  if (authors.length > 0) ref.author = authors
  const editors = all('ED', 'A2').map((e) => parseSingleName(e))
  if (editors.length > 0) ref.editor = editors

  const py = first('PY', 'Y1', 'DA')
  if (py) ref.issued = parseDateString(py)
  const y2 = first('Y2')
  if (y2) ref.accessed = parseDateString(y2)

  if (!ref.id) ref.id = generateCiteKey(ref, existing)
  return ref
}

export function formatRIS(refs: Reference[]): string {
  return refs
    .map((ref) => {
      const lines: string[] = []
      const add = (tag: string, val?: string): void => {
        const v = (val ?? '').trim()
        if (v) lines.push(`${tag}  - ${v}`)
      }
      add('TY', CSL_TYPE_TO_RIS[ref.type] ?? 'GEN')
      add('ID', ref.id)
      for (const a of ref.author ?? []) add('AU', formatRISName(a))
      for (const e of ref.editor ?? []) add('ED', formatRISName(e))
      add('TI', ref.title)
      add('ST', ref['short-title'])
      add(ref.type === 'article-journal' || ref.type === 'article-newspaper' ? 'JO' : 'T2', ref['container-title'])
      if (ref.issued) add('PY', formatRISDate(ref.issued))
      if (ref.accessed) add('Y2', formatRISDate(ref.accessed))
      add('VL', ref.volume)
      add('IS', ref.issue)
      if (ref.page) {
        const p = ref.page.replaceAll('–', '-').replaceAll('--', '-')
        const idx = p.indexOf('-')
        if (idx > 0) {
          add('SP', p.slice(0, idx).trim())
          add('EP', p.slice(idx + 1).trim())
        } else {
          add('SP', p)
        }
      }
      add('PB', ref.publisher)
      add('CY', ref['publisher-place'])
      add('ET', ref.edition)
      add('DO', cleanDOI(ref.DOI))
      add('UR', ref.URL)
      add('SN', ref.ISSN || ref.ISBN)
      add('LA', ref.language)
      add('AB', ref.abstract)
      add('N1', ref.note)
      lines.push('ER  - ')
      return lines.join('\n')
    })
    .join('\n\n')
}

function formatRISName(n: Name): string {
  if (n.literal) return n.literal
  const fam = n['non-dropping-particle'] && n.family ? `${n['non-dropping-particle']} ${n.family}` : n.family ?? ''
  if (n.given && fam) return `${fam}, ${n.given}`
  return fam || n.given || ''
}

function formatRISDate(d: DateField): string {
  const y = dateYear(d)
  const m = dateMonth(d)
  const day = dateDay(d)
  if (y > 0 && m > 0 && day > 0) {
    return `${String(y).padStart(4, '0')}/${String(m).padStart(2, '0')}/${String(day).padStart(2, '0')}`
  }
  if (y > 0 && m > 0) return `${String(y).padStart(4, '0')}/${String(m).padStart(2, '0')}`
  if (y > 0) return String(y).padStart(4, '0')
  return (d.raw ?? '').trim()
}
