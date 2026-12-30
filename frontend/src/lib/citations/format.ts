import {
  containsThaana,
  dateDay,
  dateMonth,
  dateYear,
  dateYearString,
  defaultHeading,
  isThaanaRef,
  normalizeStyle,
  refDir,
  styleInfo,
  type CiteGroup,
  type CiteItem,
  type DateField,
  type FormatOptions,
  type FormatResult,
  type Library,
  type Name,
  type Reference,
  type RenderedBibEntry,
  type RenderedCite,
  type StyleID,
} from './types'

type Span =
  | { kind: 'plain'; text: string }
  | { kind: 'italic'; text: string }
  | { kind: 'link'; text: string; href: string }

class RichBuf {
  spans: Span[] = []

  plain(s: string): void {
    if (s) this.spans.push({ kind: 'plain', text: s })
  }

  italic(s: string): void {
    if (s) this.spans.push({ kind: 'italic', text: s })
  }

  link(text: string, href: string): void {
    if (!text) return
    if (!href) {
      this.plain(text)
      return
    }
    this.spans.push({ kind: 'link', text, href })
  }

  text(): string {
    return this.spans.map((s) => s.text).join('')
  }

  html(): string {
    let out = ''
    for (const s of this.spans) {
      if (s.kind === 'plain') {
        out += escapeHTML(s.text)
      } else if (s.kind === 'italic') {
        out += `<em>${escapeHTML(s.text)}</em>`
      } else {
        out += `<a href="${escapeHTML(s.href)}">${escapeHTML(s.text)}</a>`
      }
    }
    return out
  }
}

function escapeHTML(s: string): string {
  let out = ''
  for (let i = 0; i < s.length; i++) {
    const ch = s[i]
    if (ch === '&') out += '&amp;'
    else if (ch === '<') out += '&lt;'
    else if (ch === '>') out += '&gt;'
    else if (ch === '"') out += '&quot;'
    else out += ch
  }
  return out
}

interface FormatContext {
  style: StyleID
  docLocale: string
  refMap: Map<string, Reference>
  citeOrder: string[]
  citeNum: Map<string, number>
  disambig: Map<string, string>
  seenInNote: Set<string>
}

export function formatDocument(lib: Library, groups: CiteGroup[], opts: FormatOptions = {}): FormatResult {
  const style = normalizeStyle(opts.style)
  const info = styleInfo(style)
  const refMap = new Map<string, Reference>()
  for (const item of lib.items ?? []) {
    if (item.id) refMap.set(item.id, item)
  }

  const citeOrder: string[] = []
  const citeNum = new Map<string, number>()
  const missingSet = new Set<string>()

  for (const g of groups) {
    for (const item of g.items) {
      if (refMap.has(item.key)) {
        if (!citeNum.has(item.key)) {
          citeOrder.push(item.key)
          citeNum.set(item.key, citeOrder.length)
        }
      } else if (item.key) {
        missingSet.add(item.key)
      }
    }
  }

  const docLocale = resolveDocLocale(opts.locale ?? '', citeOrder, refMap)
  const docDir: 'ltr' | 'rtl' = docLocale === 'dv' ? 'rtl' : 'ltr'
  const disambig = computeYearDisambiguation(style, citeOrder, refMap)

  const ctx: FormatContext = {
    style,
    docLocale,
    refMap,
    citeOrder,
    citeNum,
    disambig,
    seenInNote: new Set<string>(),
  }

  const citations: RenderedCite[] = groups.map((g, i) => {
    const rc = formatGroup(ctx, i, g)
    if (info.isNote) {
      rc.isNote = true
      rc.noteNumber = i + 1
    }
    return rc
  })

  const bibliography = buildBibliography(ctx)

  const result: FormatResult = {
    style,
    heading: defaultHeading(style, docLocale),
    dir: docDir,
    citations,
    bibliography,
  }
  if (missingSet.size > 0) {
    result.missingKeys = Array.from(missingSet).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
  }
  return result
}

export function renderBibliographyHTML(res: FormatResult): string {
  if (!res.bibliography.length) return ''
  let out = `<section class="ez-bibliography" dir="${escapeHTML(res.dir)}"><h2>${escapeHTML(res.heading)}</h2><div class="ez-bib-list ez-bib-hanging">`
  for (const entry of res.bibliography) {
    out += `<p class="ez-bib-entry" data-cite-id="${escapeHTML(entry.id)}" dir="${escapeHTML(entry.dir)}">${entry.html}</p>`
  }
  out += '</div></section>'
  return out
}

function resolveDocLocale(optLocale: string, citeOrder: string[], refMap: Map<string, Reference>): string {
  const loc = optLocale.trim().toLowerCase()
  if (loc === 'dv' || loc === 'div' || loc === 'dhivehi') return 'dv'
  if (loc === 'en') return 'en'
  if (citeOrder.length === 0) return 'en'
  let thaanaCount = 0
  for (const k of citeOrder) {
    const ref = refMap.get(k)
    if (ref && isThaanaRef(ref)) thaanaCount++
  }
  return thaanaCount > 0 && thaanaCount * 2 >= citeOrder.length ? 'dv' : 'en'
}

function computeYearDisambiguation(
  style: StyleID,
  citeOrder: string[],
  refMap: Map<string, Reference>,
): Map<string, string> {
  const out = new Map<string, string>()
  if (style !== 'apa7' && style !== 'chicago17-author-date' && style !== 'harvard') {
    return out
  }
  const buckets = new Map<string, Array<{ id: string; sortKey: string }>>()
  for (const id of citeOrder) {
    const ref = refMap.get(id)
    if (!ref) continue
    const year = dateYearString(ref.issued)
    if (!year) continue
    const key = `${disambigAuthorKey(style, ref)}|${year}`
    const arr = buckets.get(key) ?? []
    arr.push({ id, sortKey: `${normalizeSortTitle(ref.title)}|${id}` })
    buckets.set(key, arr)
  }
  for (const entries of buckets.values()) {
    if (entries.length < 2) continue
    entries.sort((a, b) => (a.sortKey < b.sortKey ? -1 : a.sortKey > b.sortKey ? 1 : 0))
    entries.forEach((e, idx) => {
      out.set(e.id, idx < 26 ? String.fromCharCode(97 + idx) : String(idx + 1))
    })
  }
  return out
}

function disambigAuthorKey(style: StyleID, ref: Reference): string {
  if (style === 'apa7') return formatInTextAuthors(ref, ' & ', 3).toLowerCase()
  if (style === 'chicago17-author-date') return formatInTextAuthors(ref, ' and ', 4).toLowerCase()
  return formatInTextAuthors(ref, ' and ', 3).toLowerCase()
}

function formatGroup(ctx: FormatContext, idx: number, g: CiteGroup): RenderedCite {
  const missing: string[] = []
  for (const item of g.items) {
    if (!ctx.refMap.has(item.key)) missing.push(item.key)
  }

  const buf = new RichBuf()
  switch (ctx.style) {
    case 'apa7':
      formatAPA7Group(ctx, g, buf)
      break
    case 'mla9':
      formatMLA9Group(ctx, g, buf)
      break
    case 'chicago17-author-date':
      formatChicagoAuthorGroup(ctx, g, buf)
      break
    case 'chicago17-notes':
      formatChicagoNotesGroup(ctx, g, buf)
      break
    case 'harvard':
      formatHarvardGroup(ctx, g, buf)
      break
    case 'ieee':
      formatIEEEGroup(ctx, g, buf)
      break
    case 'vancouver':
      formatVancouverGroup(ctx, g, buf)
      break
  }

  const plainText = buf.text()
  const innerHTML = buf.html()
  const dir: 'ltr' | 'rtl' = containsThaana(plainText) ? 'rtl' : 'ltr'
  const isNote = styleInfo(ctx.style).isNote
  const finalHTML = isNote ? innerHTML : `<bdi dir="${dir}">${innerHTML}</bdi>`

  const out: RenderedCite = {
    index: idx,
    text: plainText,
    html: finalHTML,
    dir,
  }
  if (missing.length > 0) out.missingKeys = missing
  return out
}

function buildBibliography(ctx: FormatContext): RenderedBibEntry[] {
  const info = styleInfo(ctx.style)
  const entries: RenderedBibEntry[] = []

  for (const id of ctx.citeOrder) {
    const ref = ctx.refMap.get(id)
    if (!ref) continue
    const num = ctx.citeNum.get(id) ?? 0
    const buf = new RichBuf()
    switch (ctx.style) {
      case 'apa7':
        formatAPA7Bib(ctx, ref, buf)
        break
      case 'mla9':
        formatMLA9Bib(ref, buf)
        break
      case 'chicago17-author-date':
        formatChicagoAuthorBib(ctx, ref, buf)
        break
      case 'chicago17-notes':
        formatChicagoNotesBib(ref, buf)
        break
      case 'harvard':
        formatHarvardBib(ctx, ref, buf)
        break
      case 'ieee':
        formatIEEEBib(ref, num, buf)
        break
      case 'vancouver':
        formatVancouverBib(ref, num, buf)
        break
    }

    const entry: RenderedBibEntry = {
      id,
      text: buf.text(),
      html: buf.html(),
      dir: refDir(ref),
      sortKey: bibSortKey(ref, ctx.disambig.get(id) ?? ''),
    }
    if (info.isNumeric) entry.number = num
    entries.push(entry)
  }

  if (!info.isNumeric) {
    entries.sort((a, b) => (a.sortKey < b.sortKey ? -1 : a.sortKey > b.sortKey ? 1 : 0))
  }
  return entries
}

// --- Shared helpers ---

function displayFamily(n: Name): string {
  if (n.literal) return n.literal.trim()
  const ndp = (n['non-dropping-particle'] ?? '').trim()
  const fam = (n.family ?? '').trim()
  if (ndp && fam) return `${ndp} ${fam}`
  if (fam) return fam
  return (n.given ?? '').trim()
}

function displayFullName(n: Name): string {
  if (n.literal) return n.literal.trim()
  const fam = displayFamily(n)
  const given = (n.given ?? '').trim()
  if (!given) return fam
  if (!fam) return given
  let res = `${given} ${fam}`
  if (n.suffix?.trim()) res += `, ${n.suffix.trim()}`
  return res
}

function displayInvertedName(n: Name): string {
  if (n.literal) return n.literal.trim()
  if (containsThaana(n.family) || containsThaana(n.given)) {
    return displayFullName(n)
  }
  const fam = displayFamily(n)
  const given = (n.given ?? '').trim()
  if (!given) return fam
  if (!fam) return given
  let res = `${fam}, ${given}`
  if (n.suffix?.trim()) res += `, ${n.suffix.trim()}`
  return res
}

function formatInitials(rawGiven: string | undefined, dotted: boolean, spaced: boolean): string {
  const given = (rawGiven ?? '').trim()
  if (!given) return ''
  if (containsThaana(given)) return given
  const parts = given.split(/\s+/).filter(Boolean)
  const initials: string[] = []
  for (const part of parts) {
    const sub = part.split('-')
    const subOut: string[] = []
    for (const rawS of sub) {
      const s = rawS.replace(/^\.+|\.+$/g, '')
      if (!s) continue
      const first = Array.from(s)[0].toUpperCase()
      subOut.push(dotted ? `${first}.` : first)
    }
    if (subOut.length > 0) {
      initials.push(dotted ? subOut.join('-') : subOut.join(''))
    }
  }
  return spaced ? initials.join(' ') : initials.join('')
}

function primaryAuthors(ref: Reference): Name[] {
  if (ref.author && ref.author.length > 0) return ref.author
  if (ref.editor && ref.editor.length > 0) return ref.editor
  return []
}

function formatInTextAuthors(ref: Reference, twoConnector: string, etAlThreshold: number): string {
  const authors = primaryAuthors(ref)
  if (authors.length === 0) return shortTitleText(ref)

  if (isThaanaRef(ref)) {
    if (authors.length === 1) return displayFamily(authors[0])
    if (authors.length === 2) return `${displayFamily(authors[0])} އަދި ${displayFamily(authors[1])}`
    if (authors.length >= etAlThreshold) return `${displayFamily(authors[0])} އަދި އެހެން ބޭފުޅުން`
    const parts = authors.map((a) => displayFamily(a))
    return `${parts.slice(0, -1).join('، ')} އަދި ${parts[parts.length - 1]}`
  }

  if (authors.length === 1) return displayFamily(authors[0])
  if (authors.length === 2) return `${displayFamily(authors[0])}${twoConnector}${displayFamily(authors[1])}`
  if (authors.length >= etAlThreshold) return `${displayFamily(authors[0])} et al.`
  return `${displayFamily(authors[0])}, ${displayFamily(authors[1])},${twoConnector}${displayFamily(authors[2])}`
}

function shortTitleText(ref: Reference): string {
  if (ref['short-title']?.trim()) return ref['short-title'].trim()
  let t = (ref.title ?? '').trim()
  const idx = t.indexOf(':')
  if (idx > 0) t = t.slice(0, idx).trim()
  const words = t.split(/\s+/).filter(Boolean)
  return words.length > 4 ? words.slice(0, 4).join(' ') : t
}

function yearWithDisambig(ctx: FormatContext, ref: Reference, allowND: boolean): string {
  const y = dateYearString(ref.issued)
  if (!y) {
    if (!allowND) return ''
    return isThaanaRef(ref) ? 'ތާރީޚެއް ނެތް' : 'n.d.'
  }
  return y + (ctx.disambig.get(ref.id) ?? '')
}

export function sentenceCase(rawTitle: string): string {
  const title = rawTitle.trim()
  if (!title || containsThaana(title)) return title
  const words = title.split(/\s+/).filter(Boolean)
  if (words.length === 0) return ''
  let capNext = true
  for (let i = 0; i < words.length; i++) {
    words[i] = sentenceCaseWord(words[i], capNext)
    const trimmed = words[i].replace(/["'”’)\]]+$/g, '')
    capNext =
      trimmed.endsWith(':') ||
      trimmed.endsWith('?') ||
      trimmed.endsWith('!') ||
      trimmed.endsWith('—')
  }
  return words.join(' ')
}

function sentenceCaseWord(w: string, capitalizeFirst: boolean): string {
  if (w.includes('-') && !w.startsWith('-') && !w.endsWith('-')) {
    return w
      .split('-')
      .map((p, i) => sentenceCaseAtom(p, capitalizeFirst && i === 0))
      .join('-')
  }
  return sentenceCaseAtom(w, capitalizeFirst)
}

function sentenceCaseAtom(w: string, capitalizeFirst: boolean): string {
  const chars = Array.from(w)
  let firstLetter = -1
  let upperCount = 0
  let letterCount = 0
  let hasInternalUpper = false

  for (let idx = 0; idx < chars.length; idx++) {
    const ch = chars[idx]
    if (/\p{L}/u.test(ch)) {
      const isUp = /\p{Lu}/u.test(ch)
      if (firstLetter < 0) firstLetter = idx
      else if (isUp) hasInternalUpper = true
      letterCount++
      if (isUp) upperCount++
    }
  }
  if (firstLetter < 0) return w
  if ((letterCount >= 2 && upperCount === letterCount) || (letterCount === 1 && chars[firstLetter] === 'I')) {
    return w
  }
  if (hasInternalUpper) {
    if (capitalizeFirst && /\p{Ll}/u.test(chars[firstLetter])) {
      chars[firstLetter] = chars[firstLetter].toUpperCase()
      return chars.join('')
    }
    return w
  }
  if (capitalizeFirst) {
    return chars
      .map((ch, idx) => (idx === firstLetter ? ch.toUpperCase() : ch.toLowerCase()))
      .join('')
  }
  return w.toLowerCase()
}

export function cleanDOI(doi?: string): string {
  let s = (doi ?? '').trim()
  const lower = s.toLowerCase()
  for (const p of ['https://doi.org/', 'http://doi.org/', 'https://dx.doi.org/', 'http://dx.doi.org/', 'doi:']) {
    if (lower.startsWith(p)) {
      s = s.slice(p.length).trim()
      break
    }
  }
  return s
}

export function formatDOI(doi?: string): string {
  const clean = cleanDOI(doi)
  return clean ? `https://doi.org/${clean}` : ''
}

function formatPages(page: string | undefined, enDash: boolean): string {
  let s = (page ?? '').trim()
  if (!s) return ''
  s = s.replaceAll('--', '-')
  return enDash ? s.replaceAll('-', '–') : s.replaceAll('–', '-')
}

function formatLocator(label: string | undefined, locator: string | undefined, style: StyleID): string {
  let loc = (locator ?? '').trim()
  if (!loc) return ''
  loc = formatPages(loc, style !== 'vancouver')
  let lbl = (label ?? '').trim()

  if (style === 'mla9' || style === 'chicago17-author-date' || style === 'chicago17-notes') {
    if (!lbl || lbl === 'p.' || lbl === 'pp.') return loc
    return `${lbl} ${loc}`
  }
  if (style === 'vancouver') {
    if (!lbl || lbl === 'p.' || lbl === 'pp.') return `p. ${loc}`
    return `${lbl} ${loc}`
  }
  if (!lbl) {
    lbl = /[-–,]/.test(loc) ? 'pp.' : 'p.'
  }
  return `${lbl} ${loc}`
}

function missingPlaceholder(key: string): string {
  return `[?${key}]`
}

function normalizeSortTitle(title: string): string {
  let t = (title ?? '').trim().toLowerCase()
  for (const art of ['the ', 'a ', 'an ']) {
    if (t.startsWith(art)) {
      t = t.slice(art.length).trim()
      break
    }
  }
  return t
}

function bibSortKey(ref: Reference, disambig: string): string {
  const authors = primaryAuthors(ref)
  const authorKey =
    authors.length > 0
      ? authors.map((a) => `${displayFamily(a)} ${a.given ?? ''}`.toLowerCase()).join('; ')
      : normalizeSortTitle(ref.title)
  const year = dateYearString(ref.issued) || '9999'
  return `${authorKey}|${year}${disambig}|${normalizeSortTitle(ref.title)}|${ref.id}`
}

const MONTH_NAMES = [
  '', 'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
]

function formatLongDate(d?: DateField): string {
  if (!d) return ''
  const y = dateYear(d)
  const m = dateMonth(d)
  const day = dateDay(d)
  if (y > 0 && m > 0 && day > 0) return `${day} ${MONTH_NAMES[m]} ${y}`
  if (y > 0 && m > 0) return `${MONTH_NAMES[m]} ${y}`
  if (y > 0) return String(y)
  return (d.raw ?? '').trim()
}

function ensureTrailingPeriod(s: string): string {
  const t = s.trim()
  if (!t) return ''
  if (t.endsWith('.') || t.endsWith('?') || t.endsWith('!')) return t
  return `${t}.`
}

function commaForRef(ref: Reference): string {
  return isThaanaRef(ref) ? '، ' : ', '
}

function formatPlacePublisher(place?: string, publisher?: string): string {
  const p = (place ?? '').trim()
  const pub = (publisher ?? '').trim()
  if (p && pub) return `${p}: ${pub}`
  return pub || p
}

function uniqueSortedNums(nums: number[]): number[] {
  const sorted = [...nums].sort((a, b) => a - b)
  const out: number[] = []
  for (const n of sorted) {
    if (out.length === 0 || out[out.length - 1] !== n) out.push(n)
  }
  return out
}

// --- APA 7th ---

function formatAPA7Group(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    formatAPA7Narrative(ctx, g.items[0], buf)
    return
  }
  const parts: string[] = []
  for (const item of g.items) {
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      parts.push(missingPlaceholder(item.key))
      continue
    }
    if (item.narrative) {
      const nb = new RichBuf()
      formatAPA7Narrative(ctx, item, nb)
      parts.push(nb.text())
      continue
    }
    const sep = commaForRef(ref)
    const year = yearWithDisambig(ctx, ref, true)
    let seg = ''
    if (item.prefix) seg += `${item.prefix} `
    if (item.suppressAuthor) {
      seg += year
    } else {
      seg += `${formatInTextAuthors(ref, ' & ', 3)}${sep}${year}`
    }
    const loc = formatLocator(item.label, item.locator, 'apa7')
    if (loc) seg += `${sep}${loc}`
    if (item.suffix) seg += `${sep}${item.suffix}`
    parts.push(seg)
  }
  buf.plain(`(${parts.join('; ')})`)
}

function formatAPA7Narrative(ctx: FormatContext, item: CiteItem, buf: RichBuf): void {
  const ref = ctx.refMap.get(item.key)
  if (!ref) {
    buf.plain(missingPlaceholder(item.key))
    return
  }
  const sep = commaForRef(ref)
  const author = formatInTextAuthors(ref, ' and ', 3)
  const year = yearWithDisambig(ctx, ref, true)
  let paren = ''
  if (item.prefix) paren += `${item.prefix} `
  paren += year
  const loc = formatLocator(item.label, item.locator, 'apa7')
  if (loc) paren += `${sep}${loc}`
  if (item.suffix) paren += `${sep}${item.suffix}`
  buf.plain(`${author} (${paren})`)
}

function formatAPA7AuthorName(n: Name, thaana: boolean): string {
  if (n.literal) return n.literal.trim()
  if (thaana || containsThaana(n.family) || containsThaana(n.given)) return displayFullName(n)
  const fam = displayFamily(n)
  const init = formatInitials(n.given, true, true)
  if (!init) return fam
  let res = `${fam}, ${init}`
  if (n.suffix?.trim()) res += `, ${n.suffix.trim()}`
  return res
}

function formatAPA7EditorName(n: Name, thaana: boolean): string {
  if (n.literal) return n.literal.trim()
  if (thaana || containsThaana(n.family) || containsThaana(n.given)) return displayFullName(n)
  const fam = displayFamily(n)
  const init = formatInitials(n.given, true, true)
  return init ? `${init} ${fam}` : fam
}

function formatAPA7AuthorsList(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  const formatted = authors.map((a) => formatAPA7AuthorName(a, thaana))
  if (thaana) {
    if (formatted.length === 1) return formatted[0]
    if (formatted.length === 2) return `${formatted[0]} އަދި ${formatted[1]}`
    return `${formatted.slice(0, -1).join('، ')} އަދި ${formatted[formatted.length - 1]}`
  }
  if (formatted.length === 1) return formatted[0]
  if (formatted.length <= 20) return `${formatted.slice(0, -1).join(', ')}, & ${formatted[formatted.length - 1]}`
  return `${formatted.slice(0, 19).join(', ')}, ... ${formatted[formatted.length - 1]}`
}

function formatAPA7EditorsList(editors: Name[], thaana: boolean): string {
  if (editors.length === 0) return ''
  const formatted = editors.map((e) => formatAPA7EditorName(e, thaana))
  if (thaana) {
    if (formatted.length === 1) return formatted[0]
    return `${formatted.slice(0, -1).join('، ')} އަދި ${formatted[formatted.length - 1]}`
  }
  if (formatted.length === 1) return `${formatted[0]} (Ed.)`
  return `${formatted.slice(0, -1).join(', ')} & ${formatted[formatted.length - 1]} (Eds.)`
}

function formatAPA7Bib(ctx: FormatContext, ref: Reference, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = yearWithDisambig(ctx, ref, true)
  const title = sentenceCase(ref.title)

  let authors = ref.author ?? []
  let isEditorAsAuthor = false
  if (authors.length === 0 && (ref.editor?.length ?? 0) > 0) {
    authors = ref.editor ?? []
    isEditorAsAuthor = true
  }

  if (authors.length > 0) {
    let aStr = formatAPA7AuthorsList(authors, thaana)
    if (isEditorAsAuthor && !thaana) {
      aStr += authors.length === 1 ? ' (Ed.).' : ' (Eds.).'
    } else if (!thaana) {
      aStr = ensureTrailingPeriod(aStr)
    }
    buf.plain(aStr)
    buf.plain(` (${year}). `)
  } else {
    if (ref.type === 'book' || ref.type === 'report' || ref.type === 'thesis' || ref.type === 'webpage') {
      buf.italic(title)
      buf.plain(`. (${year}). `)
    } else {
      buf.plain(`${ensureTrailingPeriod(title)} (${year}). `)
    }
  }

  const hasAuthorPos = authors.length > 0
  const container = ref['container-title'] ?? ''

  switch (ref.type) {
    case 'article-journal':
    case 'article-newspaper':
      if (hasAuthorPos) buf.plain(`${ensureTrailingPeriod(title)} `)
      if (container) {
        buf.italic(container)
        if (ref.volume) {
          buf.plain(', ')
          buf.italic(ref.volume)
          if (ref.issue) buf.plain(`(${ref.issue})`)
        }
        if (ref.page) buf.plain(`, ${formatPages(ref.page, true)}`)
        buf.plain('.')
      }
      break
    case 'book':
      if (hasAuthorPos) {
        buf.italic(title)
        if (ref.edition) buf.plain(` (${ref.edition} ed.)`)
        buf.plain('.')
      }
      if (ref.publisher) buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      break
    case 'chapter':
      if (hasAuthorPos) buf.plain(`${ensureTrailingPeriod(title)} `)
      buf.plain('In ')
      if ((ref.editor?.length ?? 0) > 0) {
        buf.plain(`${formatAPA7EditorsList(ref.editor ?? [], thaana)}, `)
      }
      if (container) buf.italic(sentenceCase(container))
      if (ref.page) buf.plain(` (pp. ${formatPages(ref.page, true)})`)
      buf.plain('.')
      if (ref.publisher) buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      break
    case 'paper-conference':
      if (hasAuthorPos) buf.plain(`${ensureTrailingPeriod(title)} `)
      if (container) {
        buf.plain('In ')
        buf.italic(container)
        if (ref.page) buf.plain(` (pp. ${formatPages(ref.page, true)})`)
        buf.plain('.')
      }
      if (ref.publisher) buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      break
    case 'webpage':
      if (hasAuthorPos) {
        buf.italic(title)
        buf.plain('.')
      }
      if (container) buf.plain(` ${ensureTrailingPeriod(container)}`)
      else if (ref.publisher) buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      break
    case 'thesis':
      if (hasAuthorPos) {
        buf.italic(title)
        buf.plain(' [Doctoral dissertation')
        if (ref.publisher) buf.plain(`, ${ref.publisher}`)
        buf.plain('].')
      }
      break
    case 'report':
    case 'dataset':
      if (hasAuthorPos) {
        buf.italic(title)
        buf.plain('.')
      }
      if (ref.publisher) buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      break
    default:
      if (hasAuthorPos) buf.plain(ensureTrailingPeriod(title))
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        buf.plain('.')
      } else if (ref.publisher) {
        buf.plain(` ${ensureTrailingPeriod(ref.publisher)}`)
      }
  }

  const doiURL = formatDOI(ref.DOI)
  if (doiURL) {
    buf.plain(' ')
    buf.link(doiURL, doiURL)
  } else if (ref.URL) {
    buf.plain(' ')
    buf.link(ref.URL, ref.URL)
  }
}

// --- MLA 9th ---

function formatMLA9Group(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    formatMLA9Narrative(ctx, g.items[0], buf)
    return
  }
  const parts: string[] = []
  for (const item of g.items) {
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      parts.push(missingPlaceholder(item.key))
      continue
    }
    if (item.narrative) {
      const nb = new RichBuf()
      formatMLA9Narrative(ctx, item, nb)
      parts.push(nb.text())
      continue
    }
    const loc = formatLocator(item.label, item.locator, 'mla9')
    const isNonPageLabel = Boolean(item.locator && item.label && item.label !== 'p.' && item.label !== 'pp.')
    let seg = ''
    if (item.prefix) seg += `${item.prefix} `
    if (item.suppressAuthor) {
      seg += loc || shortTitleText(ref)
    } else {
      seg += formatInTextAuthors(ref, ' and ', 3)
      if (loc) {
        seg += isNonPageLabel ? commaForRef(ref) : ' '
        seg += loc
      }
    }
    if (item.suffix) seg += `${commaForRef(ref)}${item.suffix}`
    parts.push(seg)
  }
  buf.plain(`(${parts.join('; ')})`)
}

function formatMLA9Narrative(ctx: FormatContext, item: CiteItem, buf: RichBuf): void {
  const ref = ctx.refMap.get(item.key)
  if (!ref) {
    buf.plain(missingPlaceholder(item.key))
    return
  }
  const author = formatInTextAuthors(ref, ' and ', 3)
  const loc = formatLocator(item.label, item.locator, 'mla9')
  if (!loc && !item.suffix && !item.prefix) {
    buf.plain(author)
    return
  }
  let paren = ''
  if (item.prefix) {
    paren += item.prefix
    if (loc) paren += ' '
  }
  paren += loc
  if (item.suffix) {
    if (paren) paren += commaForRef(ref)
    paren += item.suffix
  }
  buf.plain(`${author} (${paren})`)
}

function formatMLA9Authors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  if (thaana) {
    if (authors.length === 1) return displayFullName(authors[0])
    if (authors.length === 2) return `${displayFullName(authors[0])} އަދި ${displayFullName(authors[1])}`
    return `${displayFullName(authors[0])} އަދި އެހެން ބޭފުޅުން`
  }
  if (authors.length === 1) return displayInvertedName(authors[0])
  if (authors.length === 2) return `${displayInvertedName(authors[0])}, and ${displayFullName(authors[1])}`
  return `${displayInvertedName(authors[0])}, et al.`
}

function formatMLA9Bib(ref: Reference, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = dateYearString(ref.issued)
  const container = ref['container-title'] ?? ''

  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${ensureTrailingPeriod(formatMLA9Authors(ref.author ?? [], thaana))} `)
  }

  switch (ref.type) {
    case 'book': {
      buf.italic(ref.title)
      buf.plain('.')
      const pubParts: string[] = []
      if (ref.edition) pubParts.push(`${ref.edition} ed.`)
      if (ref.publisher) pubParts.push(ref.publisher)
      if (year) pubParts.push(year)
      if (pubParts.length > 0) buf.plain(` ${pubParts.join(', ')}.`)
      break
    }
    case 'article-journal':
    case 'article-newspaper':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        const meta: string[] = []
        if (ref.volume) meta.push(`vol. ${ref.volume}`)
        if (ref.issue) meta.push(`no. ${ref.issue}`)
        if (year) meta.push(year)
        if (ref.page) {
          const pPrefix = /[-–,]/.test(ref.page) ? 'pp. ' : 'p. '
          meta.push(pPrefix + formatPages(ref.page, true))
        }
        if (meta.length > 0) buf.plain(`, ${meta.join(', ')}`)
        buf.plain('.')
      } else if (year) {
        buf.plain(` ${year}.`)
      }
      break
    case 'chapter':
    case 'paper-conference':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        const meta: string[] = []
        if ((ref.editor?.length ?? 0) > 0) {
          meta.push(`edited by ${(ref.editor ?? []).map((e) => displayFullName(e)).join(' and ')}`)
        }
        if (ref.publisher) meta.push(ref.publisher)
        if (year) meta.push(year)
        if (ref.page) meta.push(`pp. ${formatPages(ref.page, true)}`)
        if (meta.length > 0) buf.plain(`, ${meta.join(', ')}`)
        buf.plain('.')
      }
      break
    case 'webpage':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        if (year) buf.plain(`, ${year}`)
        if (ref.URL) {
          buf.plain(', ')
          buf.link(ref.URL, ref.URL)
        }
        buf.plain('.')
        return
      }
      if (year) buf.plain(` ${year}.`)
      break
    default: {
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      const meta: string[] = []
      if (ref.publisher) meta.push(ref.publisher)
      if (year) meta.push(year)
      if (meta.length > 0) buf.plain(` ${meta.join(', ')}.`)
    }
  }

  const doiURL = formatDOI(ref.DOI)
  if (doiURL) {
    buf.plain(' ')
    buf.link(doiURL, doiURL)
    buf.plain('.')
  } else if (ref.URL) {
    buf.plain(' ')
    buf.link(ref.URL, ref.URL)
    buf.plain('.')
  }
}

// --- Chicago 17th Author-Date & Notes-Bibliography ---

function formatChicagoAuthorGroup(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    formatChicagoAuthorNarrative(ctx, g.items[0], buf)
    return
  }
  const parts: string[] = []
  for (const item of g.items) {
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      parts.push(missingPlaceholder(item.key))
      continue
    }
    if (item.narrative) {
      const nb = new RichBuf()
      formatChicagoAuthorNarrative(ctx, item, nb)
      parts.push(nb.text())
      continue
    }
    const year = yearWithDisambig(ctx, ref, true)
    const loc = formatLocator(item.label, item.locator, 'chicago17-author-date')
    const sep = commaForRef(ref)
    let seg = ''
    if (item.prefix) seg += `${item.prefix} `
    if (item.suppressAuthor) {
      seg += year
    } else {
      seg += `${formatInTextAuthors(ref, ' and ', 4)} ${year}`
    }
    if (loc) seg += `${sep}${loc}`
    if (item.suffix) seg += `${sep}${item.suffix}`
    parts.push(seg)
  }
  buf.plain(`(${parts.join('; ')})`)
}

function formatChicagoAuthorNarrative(ctx: FormatContext, item: CiteItem, buf: RichBuf): void {
  const ref = ctx.refMap.get(item.key)
  if (!ref) {
    buf.plain(missingPlaceholder(item.key))
    return
  }
  const author = formatInTextAuthors(ref, ' and ', 4)
  const year = yearWithDisambig(ctx, ref, true)
  const loc = formatLocator(item.label, item.locator, 'chicago17-author-date')
  const sep = commaForRef(ref)
  let paren = ''
  if (item.prefix) paren += `${item.prefix} `
  paren += year
  if (loc) paren += `${sep}${loc}`
  if (item.suffix) paren += `${sep}${item.suffix}`
  buf.plain(`${author} (${paren})`)
}

function formatChicagoBibAuthors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  if (thaana) {
    const names = authors.map((a) => displayFullName(a))
    if (names.length === 1) return names[0]
    return `${names.slice(0, -1).join('، ')} އަދި ${names[names.length - 1]}`
  }
  if (authors.length === 1) return displayInvertedName(authors[0])
  if (authors.length === 2) return `${displayInvertedName(authors[0])}, and ${displayFullName(authors[1])}`
  const parts = [displayInvertedName(authors[0]), ...authors.slice(1).map((a) => displayFullName(a))]
  return `${parts.slice(0, -1).join(', ')}, and ${parts[parts.length - 1]}`
}

function formatChicagoNoteAuthors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  if (thaana) {
    if (authors.length === 1) return displayFullName(authors[0])
    if (authors.length === 2) return `${displayFullName(authors[0])} އަދި ${displayFullName(authors[1])}`
    if (authors.length >= 4) return `${displayFullName(authors[0])} އަދި އެހެން ބޭފުޅުން`
    return `${displayFullName(authors[0])}، ${displayFullName(authors[1])} އަދި ${displayFullName(authors[2])}`
  }
  if (authors.length === 1) return displayFullName(authors[0])
  if (authors.length === 2) return `${displayFullName(authors[0])} and ${displayFullName(authors[1])}`
  if (authors.length === 3) {
    return `${displayFullName(authors[0])}, ${displayFullName(authors[1])}, and ${displayFullName(authors[2])}`
  }
  return `${displayFullName(authors[0])} et al.`
}

function formatChicagoAuthorBib(ctx: FormatContext, ref: Reference, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = yearWithDisambig(ctx, ref, true)
  const container = ref['container-title'] ?? ''

  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${ensureTrailingPeriod(formatChicagoBibAuthors(ref.author ?? [], thaana))} `)
  }
  buf.plain(`${year}. `)

  switch (ref.type) {
    case 'book': {
      buf.italic(ref.title)
      buf.plain('.')
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${ensureTrailingPeriod(pub)}`)
      break
    }
    case 'article-journal':
    case 'article-newspaper':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        if (ref.volume) {
          buf.plain(` ${ref.volume}`)
          if (ref.issue) buf.plain(` (${ref.issue})`)
        }
        if (ref.page) buf.plain(`: ${formatPages(ref.page, true)}`)
        buf.plain('.')
      }
      break
    case 'chapter': {
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' In ')
        buf.italic(container)
        if ((ref.editor?.length ?? 0) > 0) {
          buf.plain(`, edited by ${formatChicagoNoteAuthors(ref.editor ?? [], thaana)}`)
        }
        if (ref.page) buf.plain(`, ${formatPages(ref.page, true)}`)
        buf.plain('.')
      }
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${ensureTrailingPeriod(pub)}`)
      break
    }
    case 'webpage':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) buf.plain(` ${ensureTrailingPeriod(container)}`)
      break
    default: {
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${ensureTrailingPeriod(pub)}`)
    }
  }

  const doiURL = formatDOI(ref.DOI)
  if (doiURL) {
    buf.plain(' ')
    buf.link(doiURL, doiURL)
    buf.plain('.')
  } else if (ref.URL) {
    buf.plain(' ')
    buf.link(ref.URL, ref.URL)
    buf.plain('.')
  }
}

function formatChicagoNotesGroup(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  g.items.forEach((item, i) => {
    if (i > 0) buf.plain('; ')
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      buf.plain(missingPlaceholder(item.key))
      return
    }
    if (item.prefix) buf.plain(`${item.prefix} `)
    if (ctx.seenInNote.has(item.key)) {
      formatChicagoShortNote(ref, item, buf)
    } else {
      ctx.seenInNote.add(item.key)
      formatChicagoFullNote(ref, item, buf)
    }
    if (item.suffix) buf.plain(`, ${item.suffix}`)
  })
  const txt = buf.text()
  if (txt && !txt.endsWith('.') && !txt.endsWith('?') && !txt.endsWith('!')) {
    buf.plain('.')
  }
}

function formatChicagoFullNote(ref: Reference, item: CiteItem, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = dateYearString(ref.issued)
  const loc = formatLocator(item.label, item.locator, 'chicago17-notes')
  const container = ref['container-title'] ?? ''

  if ((ref.author?.length ?? 0) > 0 && !item.suppressAuthor) {
    buf.plain(`${formatChicagoNoteAuthors(ref.author ?? [], thaana)}, `)
  }

  switch (ref.type) {
    case 'book': {
      buf.italic(ref.title)
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      const parenParts: string[] = []
      if (pub) parenParts.push(pub)
      if (year) parenParts.push(year)
      if (parenParts.length > 0) buf.plain(` (${parenParts.join(', ')})`)
      if (loc) buf.plain(`, ${loc}`)
      break
    }
    case 'article-journal':
    case 'article-newspaper': {
      buf.plain(`"${ref.title},"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        if (ref.volume) {
          buf.plain(` ${ref.volume}`)
          if (ref.issue) buf.plain(`, no. ${ref.issue}`)
        }
        if (year) buf.plain(` (${year})`)
      }
      if (loc) buf.plain(`: ${loc}`)
      else if (ref.page) buf.plain(`: ${formatPages(ref.page, true)}`)
      const doiURL = formatDOI(ref.DOI)
      if (doiURL) {
        buf.plain(', ')
        buf.link(doiURL, doiURL)
      }
      break
    }
    case 'chapter': {
      buf.plain(`"${ref.title}," in `)
      buf.italic(container)
      if ((ref.editor?.length ?? 0) > 0) {
        buf.plain(`, ed. ${formatChicagoNoteAuthors(ref.editor ?? [], thaana)}`)
      }
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      const parenParts: string[] = []
      if (pub) parenParts.push(pub)
      if (year) parenParts.push(year)
      if (parenParts.length > 0) buf.plain(` (${parenParts.join(', ')})`)
      if (loc) buf.plain(`, ${loc}`)
      else if (ref.page) buf.plain(`, ${formatPages(ref.page, true)}`)
      break
    }
    case 'webpage':
      buf.plain(`"${ref.title},"`)
      if (container) buf.plain(` ${container}`)
      if (year) buf.plain(`, ${year}`)
      if (ref.URL) {
        buf.plain(', ')
        buf.link(ref.URL, ref.URL)
      }
      break
    default:
      buf.italic(ref.title)
      if (year) buf.plain(` (${year})`)
      if (loc) buf.plain(`, ${loc}`)
  }
}

function formatChicagoShortNote(ref: Reference, item: CiteItem, buf: RichBuf): void {
  const loc = formatLocator(item.label, item.locator, 'chicago17-notes')
  const shortT = shortTitleText(ref)

  if ((ref.author?.length ?? 0) > 0 && !item.suppressAuthor) {
    buf.plain(`${formatInTextAuthors(ref, ' and ', 4)}, `)
  }
  if (ref.type === 'book' || ref.type === 'report' || ref.type === 'thesis') {
    buf.italic(shortT)
    if (loc) buf.plain(`, ${loc}`)
  } else if (loc) {
    buf.plain(`"${shortT}," ${loc}`)
  } else {
    buf.plain(`"${shortT}."`)
  }
}

function formatChicagoNotesBib(ref: Reference, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = dateYearString(ref.issued)
  const container = ref['container-title'] ?? ''

  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${ensureTrailingPeriod(formatChicagoBibAuthors(ref.author ?? [], thaana))} `)
  }

  switch (ref.type) {
    case 'book': {
      buf.italic(ref.title)
      buf.plain('.')
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      const parts: string[] = []
      if (pub) parts.push(pub)
      if (year) parts.push(year)
      if (parts.length > 0) buf.plain(` ${parts.join(', ')}.`)
      break
    }
    case 'article-journal':
    case 'article-newspaper':
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
        if (ref.volume) {
          buf.plain(` ${ref.volume}`)
          if (ref.issue) buf.plain(`, no. ${ref.issue}`)
        }
        if (year) buf.plain(` (${year})`)
        if (ref.page) buf.plain(`: ${formatPages(ref.page, true)}`)
        buf.plain('.')
      }
      break
    case 'chapter': {
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      if (container) {
        buf.plain(' In ')
        buf.italic(container)
        if ((ref.editor?.length ?? 0) > 0) {
          buf.plain(`, edited by ${formatChicagoNoteAuthors(ref.editor ?? [], thaana)}`)
        }
        if (ref.page) buf.plain(`, ${formatPages(ref.page, true)}`)
        buf.plain('.')
      }
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      const parts: string[] = []
      if (pub) parts.push(pub)
      if (year) parts.push(year)
      if (parts.length > 0) buf.plain(` ${parts.join(', ')}.`)
      break
    }
    case 'webpage': {
      buf.plain(`"${ensureTrailingPeriod(ref.title)}"`)
      const parts: string[] = []
      if (container) parts.push(container)
      if (year) parts.push(year)
      if (parts.length > 0) buf.plain(` ${parts.join(', ')}.`)
      break
    }
    default:
      buf.italic(ref.title)
      buf.plain('.')
      if (year) buf.plain(` ${year}.`)
  }

  const doiURL = formatDOI(ref.DOI)
  if (doiURL) {
    buf.plain(' ')
    buf.link(doiURL, doiURL)
    buf.plain('.')
  } else if (ref.URL) {
    buf.plain(' ')
    buf.link(ref.URL, ref.URL)
    buf.plain('.')
  }
}

// --- Harvard ---

function formatHarvardGroup(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    formatHarvardNarrative(ctx, g.items[0], buf)
    return
  }
  const parts: string[] = []
  for (const item of g.items) {
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      parts.push(missingPlaceholder(item.key))
      continue
    }
    if (item.narrative) {
      const nb = new RichBuf()
      formatHarvardNarrative(ctx, item, nb)
      parts.push(nb.text())
      continue
    }
    const sep = commaForRef(ref)
    const year = yearWithDisambig(ctx, ref, true)
    let seg = ''
    if (item.prefix) seg += `${item.prefix} `
    if (item.suppressAuthor) {
      seg += year
    } else {
      seg += `${formatInTextAuthors(ref, ' and ', 3)}${sep}${year}`
    }
    const loc = formatLocator(item.label, item.locator, 'harvard')
    if (loc) seg += `${sep}${loc}`
    if (item.suffix) seg += `${sep}${item.suffix}`
    parts.push(seg)
  }
  buf.plain(`(${parts.join('; ')})`)
}

function formatHarvardNarrative(ctx: FormatContext, item: CiteItem, buf: RichBuf): void {
  const ref = ctx.refMap.get(item.key)
  if (!ref) {
    buf.plain(missingPlaceholder(item.key))
    return
  }
  const sep = commaForRef(ref)
  const author = formatInTextAuthors(ref, ' and ', 3)
  const year = yearWithDisambig(ctx, ref, true)
  let paren = ''
  if (item.prefix) paren += `${item.prefix} `
  paren += year
  const loc = formatLocator(item.label, item.locator, 'harvard')
  if (loc) paren += `${sep}${loc}`
  if (item.suffix) paren += `${sep}${item.suffix}`
  buf.plain(`${author} (${paren})`)
}

function formatHarvardAuthorName(n: Name, thaana: boolean): string {
  if (n.literal) return n.literal.trim()
  if (thaana || containsThaana(n.family) || containsThaana(n.given)) return displayFullName(n)
  const fam = displayFamily(n)
  const init = formatInitials(n.given, true, false)
  return init ? `${fam}, ${init}` : fam
}

function formatHarvardAuthors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  const formatted = authors.map((a) => formatHarvardAuthorName(a, thaana))
  if (thaana) {
    if (formatted.length === 1) return formatted[0]
    return `${formatted.slice(0, -1).join('، ')} އަދި ${formatted[formatted.length - 1]}`
  }
  if (formatted.length === 1) return formatted[0]
  return `${formatted.slice(0, -1).join(', ')} and ${formatted[formatted.length - 1]}`
}

function formatHarvardBib(ctx: FormatContext, ref: Reference, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = yearWithDisambig(ctx, ref, true)
  const container = ref['container-title'] ?? ''

  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${formatHarvardAuthors(ref.author ?? [], thaana)} (${year}) `)
  } else {
    buf.plain(`(${year}) `)
  }

  switch (ref.type) {
    case 'article-journal':
    case 'article-newspaper':
      buf.plain(`'${ref.title}'`)
      if (container) {
        buf.plain(', ')
        buf.italic(container)
        if (ref.volume) {
          buf.plain(`, ${ref.volume}`)
          if (ref.issue) buf.plain(`(${ref.issue})`)
        }
        if (ref.page) {
          const pPrefix = /[-–,]/.test(ref.page) ? 'pp. ' : 'p. '
          buf.plain(`, ${pPrefix}${formatPages(ref.page, true)}`)
        }
      }
      buf.plain('.')
      break
    case 'book': {
      buf.italic(ref.title)
      if (ref.edition) buf.plain(`. ${ref.edition} edn`)
      buf.plain('.')
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${ensureTrailingPeriod(pub)}`)
      break
    }
    case 'chapter': {
      buf.plain(`'${ref.title}', in `)
      if ((ref.editor?.length ?? 0) > 0) {
        const edLabel = (ref.editor?.length ?? 0) > 1 ? '(eds)' : '(ed.)'
        buf.plain(`${formatHarvardAuthors(ref.editor ?? [], thaana)} ${edLabel} `)
      }
      buf.italic(container)
      buf.plain('.')
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${pub}`)
      if (ref.page) buf.plain(`, pp. ${formatPages(ref.page, true)}`)
      buf.plain('.')
      break
    }
    case 'webpage':
      buf.italic(ref.title)
      buf.plain('.')
      break
    default: {
      buf.plain(`'${ref.title}'.`)
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) buf.plain(` ${ensureTrailingPeriod(pub)}`)
    }
  }

  const acc = formatLongDate(ref.accessed)
  const doiURL = formatDOI(ref.DOI)
  if (ref.URL) {
    buf.plain(' Available at: ')
    buf.link(ref.URL, ref.URL)
    if (acc) buf.plain(` (Accessed: ${acc})`)
    buf.plain('.')
  } else if (doiURL) {
    buf.plain(' Available at: ')
    buf.link(doiURL, doiURL)
    if (acc) buf.plain(` (Accessed: ${acc})`)
    buf.plain('.')
  }
}

// --- IEEE ---

function formatIEEEGroup(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    const item = g.items[0]
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      buf.plain(missingPlaceholder(item.key))
      return
    }
    const num = ctx.citeNum.get(item.key) ?? 0
    buf.plain(`${formatInTextAuthors(ref, ' and ', 3)} ${formatSingleIEEEBracket(num, item)}`)
    return
  }

  let allPlain = g.items.length > 0
  const nums: number[] = []
  for (const item of g.items) {
    const num = ctx.citeNum.get(item.key)
    if (num === undefined || item.prefix || item.suffix || item.locator || item.narrative) {
      allPlain = false
      break
    }
    nums.push(num)
  }

  if (allPlain) {
    buf.plain(compressIEEENumbers(nums))
    return
  }

  const parts = g.items.map((item) => {
    const num = ctx.citeNum.get(item.key)
    if (num === undefined) return missingPlaceholder(item.key)
    return formatSingleIEEEBracket(num, item)
  })
  buf.plain(parts.join(', '))
}

function formatSingleIEEEBracket(num: number, item: CiteItem): string {
  let seg = ''
  if (item.prefix) seg += `${item.prefix} `
  seg += String(num)
  const loc = formatLocator(item.label, item.locator, 'ieee')
  if (loc) seg += `, ${loc}`
  if (item.suffix) seg += `, ${item.suffix}`
  return `[${seg}]`
}

function compressIEEENumbers(nums: number[]): string {
  const sorted = uniqueSortedNums(nums)
  const parts: string[] = []
  let i = 0
  while (i < sorted.length) {
    const start = sorted[i]
    let end = start
    while (i + 1 < sorted.length && sorted[i + 1] === end + 1) {
      i++
      end = sorted[i]
    }
    if (end - start >= 2) {
      parts.push(`[${start}]–[${end}]`)
    } else if (end - start === 1) {
      parts.push(`[${start}]`, `[${end}]`)
    } else {
      parts.push(`[${start}]`)
    }
    i++
  }
  return parts.join(', ')
}

function formatIEEEAuthorName(n: Name, thaana: boolean): string {
  if (n.literal) return n.literal.trim()
  if (thaana || containsThaana(n.family) || containsThaana(n.given)) return displayFullName(n)
  const fam = displayFamily(n)
  const init = formatInitials(n.given, true, true)
  return init ? `${init} ${fam}` : fam
}

function formatIEEEAuthors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  if (thaana) {
    if (authors.length === 1) return displayFullName(authors[0])
    if (authors.length > 6) return `${displayFullName(authors[0])} އަދި އެހެން ބޭފުޅުން`
    const names = authors.map((a) => displayFullName(a))
    return `${names.slice(0, -1).join('، ')} އަދި ${names[names.length - 1]}`
  }
  if (authors.length > 6) return `${formatIEEEAuthorName(authors[0], false)} et al.`
  const formatted = authors.map((a) => formatIEEEAuthorName(a, false))
  if (formatted.length === 1) return formatted[0]
  if (formatted.length === 2) return `${formatted[0]} and ${formatted[1]}`
  return `${formatted.slice(0, -1).join(', ')}, and ${formatted[formatted.length - 1]}`
}

function formatIEEEBib(ref: Reference, num: number, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = dateYearString(ref.issued)
  const container = ref['container-title'] ?? ''

  buf.plain(`[${num}] `)
  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${formatIEEEAuthors(ref.author ?? [], thaana)}, `)
  }

  switch (ref.type) {
    case 'article-journal':
    case 'article-newspaper':
      buf.plain(`"${ref.title},"`)
      if (container) {
        buf.plain(' ')
        buf.italic(container)
      }
      if (ref.volume) buf.plain(`, vol. ${ref.volume}`)
      if (ref.issue) buf.plain(`, no. ${ref.issue}`)
      if (ref.page) {
        const pPrefix = /[-–,]/.test(ref.page) ? 'pp. ' : 'p. '
        buf.plain(`, ${pPrefix}${formatPages(ref.page, true)}`)
      }
      if (year) buf.plain(`, ${year}`)
      buf.plain('.')
      break
    case 'book': {
      buf.italic(ref.title)
      buf.plain('.')
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub) {
        buf.plain(` ${pub}`)
        if (year) buf.plain(`, ${year}`)
        buf.plain('.')
      } else if (year) {
        buf.plain(` ${year}.`)
      }
      break
    }
    case 'paper-conference':
    case 'chapter':
      buf.plain(`"${ref.title},"`)
      if (container) {
        buf.plain(' in ')
        buf.italic(container)
      }
      if (year) buf.plain(`, ${year}`)
      if (ref.page) buf.plain(`, pp. ${formatPages(ref.page, true)}`)
      buf.plain('.')
      break
    case 'webpage':
      buf.plain(`"${ref.title},"`)
      if (container) buf.plain(` ${container}`)
      if (year) buf.plain(`, ${year}`)
      buf.plain('.')
      if (ref.URL) {
        buf.plain(' [Online]. Available: ')
        buf.link(ref.URL, ref.URL)
        return
      }
      break
    default:
      buf.plain(`"${ref.title},"`)
      if (year) buf.plain(` ${year}`)
      buf.plain('.')
  }

  const clean = cleanDOI(ref.DOI)
  if (clean) {
    buf.plain(' doi: ')
    buf.link(clean, formatDOI(clean))
    buf.plain('.')
  } else if (ref.URL) {
    buf.plain(' [Online]. Available: ')
    buf.link(ref.URL, ref.URL)
  }
}

// --- Vancouver ---

function formatVancouverGroup(ctx: FormatContext, g: CiteGroup, buf: RichBuf): void {
  if (g.items.length === 1 && g.items[0].narrative) {
    const item = g.items[0]
    const ref = ctx.refMap.get(item.key)
    if (!ref) {
      buf.plain(missingPlaceholder(item.key))
      return
    }
    const num = ctx.citeNum.get(item.key) ?? 0
    buf.plain(`${formatInTextAuthors(ref, ' and ', 3)} ${formatSingleVancouverParen(num, item)}`)
    return
  }

  let allPlain = g.items.length > 0
  const nums: number[] = []
  for (const item of g.items) {
    const num = ctx.citeNum.get(item.key)
    if (num === undefined || item.prefix || item.suffix || item.locator || item.narrative) {
      allPlain = false
      break
    }
    nums.push(num)
  }

  if (allPlain) {
    buf.plain(compressVancouverNumbers(nums))
    return
  }

  const parts = g.items.map((item) => {
    const num = ctx.citeNum.get(item.key)
    if (num === undefined) return missingPlaceholder(item.key)
    let seg = ''
    if (item.prefix) seg += `${item.prefix} `
    seg += String(num)
    const loc = formatLocator(item.label, item.locator, 'vancouver')
    if (loc) seg += `, ${loc}`
    if (item.suffix) seg += `, ${item.suffix}`
    return seg
  })
  buf.plain(`(${parts.join('; ')})`)
}

function formatSingleVancouverParen(num: number, item: CiteItem): string {
  let seg = ''
  if (item.prefix) seg += `${item.prefix} `
  seg += String(num)
  const loc = formatLocator(item.label, item.locator, 'vancouver')
  if (loc) seg += `, ${loc}`
  if (item.suffix) seg += `, ${item.suffix}`
  return `(${seg})`
}

function compressVancouverNumbers(nums: number[]): string {
  const sorted = uniqueSortedNums(nums)
  const parts: string[] = []
  let i = 0
  while (i < sorted.length) {
    const start = sorted[i]
    let end = start
    while (i + 1 < sorted.length && sorted[i + 1] === end + 1) {
      i++
      end = sorted[i]
    }
    if (end - start >= 2) {
      parts.push(`${start}–${end}`)
    } else if (end - start === 1) {
      parts.push(String(start), String(end))
    } else {
      parts.push(String(start))
    }
    i++
  }
  return `(${parts.join(', ')})`
}

function formatVancouverAuthorName(n: Name, thaana: boolean): string {
  if (n.literal) return n.literal.trim()
  if (thaana || containsThaana(n.family) || containsThaana(n.given)) return displayFullName(n)
  const fam = displayFamily(n)
  const init = formatInitials(n.given, false, false)
  return init ? `${fam} ${init}` : fam
}

function formatVancouverAuthors(authors: Name[], thaana: boolean): string {
  if (authors.length === 0) return ''
  const truncated = authors.length > 6
  const slice = truncated ? authors.slice(0, 6) : authors
  let res = slice.map((a) => formatVancouverAuthorName(a, thaana)).join(', ')
  if (truncated) {
    res += thaana ? '، އަދި އެހެން ބޭފުޅުން' : ', et al.'
  }
  return res
}

function formatVancouverBib(ref: Reference, num: number, buf: RichBuf): void {
  const thaana = isThaanaRef(ref)
  const year = dateYearString(ref.issued)
  const title = sentenceCase(ref.title)
  const container = ref['container-title'] ?? ''

  buf.plain(`${num}. `)
  if ((ref.author?.length ?? 0) > 0) {
    buf.plain(`${ensureTrailingPeriod(formatVancouverAuthors(ref.author ?? [], thaana))} `)
  }

  switch (ref.type) {
    case 'article-journal':
    case 'article-newspaper': {
      buf.plain(`${ensureTrailingPeriod(title)} `)
      if (container) buf.plain(`${ensureTrailingPeriod(container)} `)
      let detail = ''
      if (year) detail += year
      if (ref.volume) {
        if (detail) detail += ';'
        detail += ref.volume
        if (ref.issue) detail += `(${ref.issue})`
      }
      if (ref.page) detail += `:${formatPages(ref.page, false)}`
      if (detail) buf.plain(`${detail}.`)
      break
    }
    case 'book': {
      buf.plain(ensureTrailingPeriod(title))
      const pub = formatPlacePublisher(ref['publisher-place'], ref.publisher)
      if (pub || year) {
        buf.plain(' ')
        if (pub) {
          buf.plain(pub)
          if (year) buf.plain(`; ${year}`)
        } else {
          buf.plain(year)
        }
        buf.plain('.')
      }
      break
    }
    case 'webpage': {
      buf.plain(`${title} [Internet].`)
      if (container) {
        buf.plain(` ${container}`)
        if (year) buf.plain(`; ${year}`)
        buf.plain('.')
      } else if (year) {
        buf.plain(` ${year}.`)
      }
      const acc = formatLongDate(ref.accessed)
      if (acc) buf.plain(` [cited ${acc}].`)
      if (ref.URL) {
        buf.plain(' Available from: ')
        buf.link(ref.URL, ref.URL)
        return
      }
      break
    }
    default:
      buf.plain(ensureTrailingPeriod(title))
      if (year) buf.plain(` ${year}.`)
  }

  const clean = cleanDOI(ref.DOI)
  if (clean) {
    buf.plain(' doi:')
    buf.link(clean, formatDOI(clean))
  } else if (ref.URL) {
    buf.plain(' Available from: ')
    buf.link(ref.URL, ref.URL)
  }
}
