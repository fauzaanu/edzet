// Text and regex functions (Tier 1b).
// Mirrors internal/spreadsheets/functions_text.go.
import type { Evaluator, Fn, FormulaRuntime, Node, Value } from './formula'
import {
  parseDateOnly, parseDateTimeText, parseIntDigits, serialDow0, serialToHMS, serialToYMD,
} from './formulaDatetime'

const MAX_CELL_TEXT = 32767
const SHORT_MONTHS = ['', 'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const FULL_MONTHS = ['', 'January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
const SHORT_DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
const FULL_DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const NUMBER_PLAIN = /^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$/

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'
const pad2 = (n: number) => String(n).padStart(2, '0')
const pad4 = (n: number) => String(n).padStart(4, '0')
const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\/-]/g, '\\$&')

function splitFormatSections(fmtStr: string): string[] {
  const sections: string[] = []
  let cur = ''
  let inQuote = false
  for (let i = 0; i < fmtStr.length; i++) {
    const ch = fmtStr[i]
    if (ch === '\\' && !inQuote && i + 1 < fmtStr.length) {
      cur += ch + fmtStr[++i]
      continue
    }
    if (ch === '"') {
      inQuote = !inQuote
      cur += ch
      continue
    }
    if (ch === ';' && !inQuote) {
      sections.push(cur)
      cur = ''
      continue
    }
    cur += ch
  }
  sections.push(cur)
  return sections
}

function stripFormatBrackets(sec: string): string {
  let out = ''
  let inQuote = false
  for (let i = 0; i < sec.length; i++) {
    const ch = sec[i]
    if (ch === '\\' && !inQuote && i + 1 < sec.length) {
      out += ch + sec[++i]
      continue
    }
    if (ch === '"') {
      inQuote = !inQuote
      out += ch
      continue
    }
    if (ch === '[' && !inQuote) {
      const end = sec.indexOf(']', i + 1)
      if (end >= 0) {
        const inner = sec.slice(i + 1, end).toLowerCase()
        if (inner === 'h' || inner === 'hh' || inner === 'm' || inner === 'mm' || inner === 's' || inner === 'ss') {
          out += sec.slice(i, end + 1)
        }
        i = end
        continue
      }
    }
    out += ch
  }
  return out
}

interface FmtToken {
  kind: 'lit' | 'code' | 'elapsed'
  text: string
}

function tokenizeDateFormat(sec: string): { tokens: FmtToken[]; hasDateTime: boolean } {
  const tokens: FmtToken[] = []
  let hasDateTime = false
  let i = 0
  while (i < sec.length) {
    const ch = sec[i]
    if (ch === '"') {
      let j = i + 1
      while (j < sec.length && sec[j] !== '"') j++
      tokens.push({ kind: 'lit', text: sec.slice(i + 1, j) })
      i = j < sec.length ? j + 1 : j
      continue
    }
    if (ch === '\\' && i + 1 < sec.length) {
      tokens.push({ kind: 'lit', text: sec[i + 1] })
      i += 2
      continue
    }
    if (ch === '_' && i + 1 < sec.length) {
      tokens.push({ kind: 'lit', text: ' ' })
      i += 2
      continue
    }
    if (ch === '*' && i + 1 < sec.length) {
      i += 2
      continue
    }
    if (ch === '[') {
      const end = sec.indexOf(']', i + 1)
      if (end >= 0) {
        const inner = sec.slice(i + 1, end).toLowerCase()
        if (inner === 'h' || inner === 'hh' || inner === 'm' || inner === 'mm' || inner === 's' || inner === 'ss') {
          tokens.push({ kind: 'elapsed', text: inner })
          hasDateTime = true
          i = end + 1
          continue
        }
      }
    }
    const rest = sec.slice(i).toUpperCase()
    if (rest.startsWith('AM/PM')) {
      tokens.push({ kind: 'code', text: 'AM/PM' })
      hasDateTime = true
      i += 5
      continue
    }
    if (rest.startsWith('A/P')) {
      tokens.push({ kind: 'code', text: 'A/P' })
      hasDateTime = true
      i += 3
      continue
    }
    const low = ch.toLowerCase()
    if (low === 'y' || low === 'm' || low === 'd' || low === 'h' || low === 's') {
      let j = i + 1
      while (j < sec.length && sec[j].toLowerCase() === low) j++
      tokens.push({ kind: 'code', text: sec.slice(i, j).toLowerCase() })
      hasDateTime = true
      i = j
      continue
    }
    tokens.push({ kind: 'lit', text: ch })
    i++
  }
  return { tokens, hasDateTime }
}

function isNumericSection(sec: string): boolean {
  let inQuote = false
  for (let i = 0; i < sec.length; i++) {
    const ch = sec[i]
    if (ch === '\\' && !inQuote && i + 1 < sec.length) { i++; continue }
    if (ch === '"') { inQuote = !inQuote; continue }
    if (!inQuote && (ch === '0' || ch === '#' || ch === '?')) return true
  }
  return false
}

function formatTextSection(sec: string, str: string): string {
  let out = ''
  let inQuote = false
  for (let i = 0; i < sec.length; i++) {
    const ch = sec[i]
    if (ch === '\\' && !inQuote && i + 1 < sec.length) { out += sec[++i]; continue }
    if (ch === '"') { inQuote = !inQuote; continue }
    if (!inQuote && ch === '@') { out += str; continue }
    if (!inQuote && ch === '_' && i + 1 < sec.length) { out += ' '; i++; continue }
    if (!inQuote && ch === '*' && i + 1 < sec.length) { i++; continue }
    out += ch
  }
  return out
}

function formatDateTimeSection(serial: number, sec: string, date1904: boolean): string | null {
  const ymd = serialToYMD(serial, date1904)
  if (!ymd) return null
  const hms = serialToHMS(serial)
  if (!hms) return null
  const [y, mo, d] = ymd
  const [h, mi, s] = hms
  const { tokens } = tokenizeDateFormat(sec)
  const hasAMPM = tokens.some(t => t.kind === 'code' && (t.text === 'AM/PM' || t.text === 'A/P'))
  const dow0 = serialDow0(Math.floor(serial), date1904)
  const totalDays = Math.floor(serial)
  const totalHours = totalDays * 24 + h
  const totalMins = totalHours * 60 + mi
  const totalSecs = totalMins * 60 + s

  const isMinute = new Array<boolean>(tokens.length).fill(false)
  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i]
    if (tok.kind !== 'code' || (tok.text !== 'm' && tok.text !== 'mm')) continue
    for (let j = i - 1; j >= 0; j--) {
      if (tokens[j].kind === 'lit') continue
      if ((tokens[j].kind === 'code' || tokens[j].kind === 'elapsed') && tokens[j].text.startsWith('h')) isMinute[i] = true
      break
    }
    if (!isMinute[i]) {
      for (let j = i + 1; j < tokens.length; j++) {
        if (tokens[j].kind === 'lit') continue
        if ((tokens[j].kind === 'code' || tokens[j].kind === 'elapsed') && tokens[j].text.startsWith('s')) isMinute[i] = true
        break
      }
    }
  }

  let out = ''
  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i]
    if (tok.kind === 'lit') { out += tok.text; continue }
    if (tok.kind === 'elapsed') {
      switch (tok.text) {
        case 'h': out += String(totalHours); break
        case 'hh': out += pad2(totalHours); break
        case 'm': out += String(totalMins); break
        case 'mm': out += pad2(totalMins); break
        case 's': out += String(totalSecs); break
        case 'ss': out += pad2(totalSecs); break
      }
      continue
    }
    if (tok.text === 'AM/PM') { out += h < 12 ? 'AM' : 'PM'; continue }
    if (tok.text === 'A/P') { out += h < 12 ? 'A' : 'P'; continue }
    switch (tok.text[0]) {
      case 'y':
        out += tok.text.length <= 2 ? pad2(y % 100) : pad4(y)
        break
      case 'm':
        if (isMinute[i]) {
          out += tok.text.length === 1 ? String(mi) : pad2(mi)
        } else {
          switch (tok.text.length) {
            case 1: out += String(mo); break
            case 2: out += pad2(mo); break
            case 3: out += SHORT_MONTHS[mo]; break
            case 4: out += FULL_MONTHS[mo]; break
            default: out += FULL_MONTHS[mo][0]; break
          }
        }
        break
      case 'd':
        switch (tok.text.length) {
          case 1: out += String(d); break
          case 2: out += pad2(d); break
          case 3: out += SHORT_DAYS[dow0]; break
          default: out += FULL_DAYS[dow0]; break
        }
        break
      case 'h': {
        let hv = h
        if (hasAMPM) {
          hv = h % 12
          if (hv === 0) hv = 12
        }
        out += tok.text.length === 1 ? String(hv) : pad2(hv)
        break
      }
      case 's':
        out += tok.text.length === 1 ? String(s) : pad2(s)
        break
    }
  }
  return out
}

function insertCommas(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

function formatNumericSection(n: number, sec: string, addMinus: boolean): string {
  interface Part { isPlaceholder: boolean; ch: string; lit: string }
  const parts: Part[] = []
  let pctCount = 0
  for (let i = 0; i < sec.length; i++) {
    const ch = sec[i]
    if (ch === '"') {
      let j = i + 1
      while (j < sec.length && sec[j] !== '"') j++
      parts.push({ isPlaceholder: false, ch: '', lit: sec.slice(i + 1, j) })
      i = j < sec.length ? j : j - 1
      continue
    }
    if (ch === '\\' && i + 1 < sec.length) {
      parts.push({ isPlaceholder: false, ch: '', lit: sec[++i] })
      continue
    }
    if (ch === '_' && i + 1 < sec.length) {
      parts.push({ isPlaceholder: false, ch: '', lit: ' ' })
      i++
      continue
    }
    if (ch === '*' && i + 1 < sec.length) {
      i++
      continue
    }
    if (ch === '%') {
      pctCount++
      parts.push({ isPlaceholder: false, ch: '', lit: '%' })
      continue
    }
    if (ch === '0' || ch === '#' || ch === '?' || ch === '.' || ch === ',') {
      parts.push({ isPlaceholder: true, ch, lit: '' })
      continue
    }
    parts.push({ isPlaceholder: false, ch: '', lit: ch })
  }

  let firstIdx = -1
  let lastIdx = -1
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i]
    if (p.isPlaceholder && (p.ch === '0' || p.ch === '#' || p.ch === '?' || p.ch === '.')) {
      if (firstIdx < 0) firstIdx = i
      lastIdx = i
    }
  }
  if (firstIdx < 0) return parts.map(p => (p.isPlaceholder ? p.ch : p.lit)).join('')

  let scaleCommas = 0
  let endIdx = lastIdx
  while (endIdx + 1 < parts.length && parts[endIdx + 1].isPlaceholder && parts[endIdx + 1].ch === ',') {
    scaleCommas++
    endIdx++
  }

  let prefix = ''
  for (let i = 0; i < firstIdx; i++) prefix += parts[i].isPlaceholder ? parts[i].ch : parts[i].lit
  let suffix = ''
  for (let i = endIdx + 1; i < parts.length; i++) suffix += parts[i].isPlaceholder ? parts[i].ch : parts[i].lit

  let dotIdx = -1
  for (let i = firstIdx; i <= lastIdx; i++) {
    if (parts[i].isPlaceholder && parts[i].ch === '.') { dotIdx = i; break }
  }
  const intEnd = dotIdx >= 0 ? dotIdx - 1 : lastIdx
  let minInt = 0
  let hasGroup = false
  for (let i = firstIdx; i <= intEnd; i++) {
    if (!parts[i].isPlaceholder) continue
    if (parts[i].ch === '0') minInt++
    else if (parts[i].ch === ',') hasGroup = true
  }
  const fracSlots: string[] = []
  if (dotIdx >= 0) {
    for (let i = dotIdx + 1; i <= lastIdx; i++) {
      if (parts[i].isPlaceholder && (parts[i].ch === '0' || parts[i].ch === '#' || parts[i].ch === '?')) {
        fracSlots.push(parts[i].ch)
      }
    }
  }

  let scaled = Math.abs(n)
  for (let i = 0; i < pctCount; i++) scaled *= 100
  for (let i = 0; i < scaleCommas; i++) scaled /= 1000

  const decPlaces = Math.min(20, fracSlots.length)
  const fixed = scaled.toFixed(decPlaces)
  const nonZero = /[1-9]/.test(fixed)
  const dotPos = fixed.indexOf('.')
  let whole = dotPos >= 0 ? fixed.slice(0, dotPos) : fixed
  let frac = dotPos >= 0 ? fixed.slice(dotPos + 1) : ''

  if (whole === '0' && minInt === 0) whole = ''
  else if (whole.length < minInt) whole = whole.padStart(minInt, '0')
  if (hasGroup && whole.length > 3) whole = insertCommas(whole)

  if (decPlaces > 0) {
    let keep = frac.length
    while (keep > 0 && keep <= fracSlots.length && fracSlots[keep - 1] === '#' && frac[keep - 1] === '0') keep--
    frac = frac.slice(0, keep)
  }

  const signStr = addMinus && n < 0 && nonZero ? '-' : ''
  return signStr + prefix + whole + (frac ? '.' + frac : '') + suffix
}

function compileSearchWildcard(pattern: string): RegExp {
  let source = ''
  const chars = [...pattern]
  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i]
    if (ch === '~' && i + 1 < chars.length) source += escapeRegExp(chars[++i])
    else if (ch === '*') source += '.*'
    else if (ch === '?') source += '.'
    else source += escapeRegExp(ch)
  }
  return new RegExp(source, 'isu')
}

function compileSheetRegex(pattern: string, global: boolean): RegExp | null {
  let body = pattern
  let flags = global ? 'gu' : 'u'
  // Translate leading RE2 inline flags like (?i), (?m), (?s), (?im), (?is).
  const leadFlags = /^\(\?([ims]+)\)/.exec(body)
  if (leadFlags) {
    for (const f of leadFlags[1]) {
      if (!flags.includes(f)) flags += f
    }
    body = body.slice(leadFlags[0].length)
  }
  try {
    return new RegExp(body, flags)
  } catch {
    return null
  }
}

function expandRegexReplacement(repl: string, groups: string[]): string {
  let out = ''
  for (let i = 0; i < repl.length; i++) {
    const ch = repl[i]
    if (ch === '$' && i + 1 < repl.length) {
      const next = repl[i + 1]
      if (next === '$') { out += '$'; i++; continue }
      if (next === '&') { out += groups[0] ?? ''; i++; continue }
      if (next >= '0' && next <= '9') {
        const idx = next.charCodeAt(0) - 48
        out += groups[idx] ?? ''
        i++
        continue
      }
      if (next === '{') {
        const end = repl.indexOf('}', i + 2)
        if (end > i + 2) {
          const idx = parseIntDigits(repl.slice(i + 2, end), 1, 3)
          if (idx !== null) {
            out += groups[idx] ?? ''
            i = end
            continue
          }
        }
      }
    } else if (ch === '\\' && i + 1 < repl.length) {
      const next = repl[i + 1]
      if (next === '\\') { out += '\\'; i++; continue }
      if (next >= '0' && next <= '9') {
        const idx = next.charCodeAt(0) - 48
        out += groups[idx] ?? ''
        i++
        continue
      }
    }
    out += ch
  }
  return out
}

function computeSplit(s: string, delim: string, splitByEach: boolean, removeEmpty: boolean): string[] {
  let raw: string[]
  if (splitByEach) {
    const delimSet = new Set([...delim])
    raw = []
    let cur = ''
    for (const ch of s) {
      if (delimSet.has(ch)) {
        raw.push(cur)
        cur = ''
      } else {
        cur += ch
      }
    }
    raw.push(cur)
  } else {
    raw = s.split(delim)
  }
  return removeEmpty ? raw.filter(p => p !== '') : raw
}

function splitByDelim(s: string, delim: string, caseInsensitive: boolean): string[] {
  if (!delim) return [s]
  if (!caseInsensitive) return s.split(delim)
  const sChars = [...s]
  const dChars = [...delim.toLowerCase()]
  const dLen = dChars.length
  const out: string[] = []
  let start = 0
  for (let i = 0; i + dLen <= sChars.length;) {
    let matched = true
    for (let j = 0; j < dLen; j++) {
      if (sChars[i + j].toLowerCase() !== dChars[j]) { matched = false; break }
    }
    if (matched) {
      out.push(sChars.slice(start, i).join(''))
      i += dLen
      start = i
    } else {
      i++
    }
  }
  out.push(sChars.slice(start).join(''))
  return out
}

export function buildTextFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, num, text, bool, error, scalar, fail, arity, numberArg, textArg, toBool, refRows, refCols, round15, numberResult, valueText, numberText, parseNumber, checkArrayBounds, arrayOperand } = rt

  function parseValueText(raw: string, date1904: boolean): number | null {
    const s = raw.trim()
    if (!s) return null
    const plain = parseNumber(s)
    if (plain !== null) {
      if (date1904 && s.length === 10 && s[4] === '-' && s[7] === '-') {
        const ds = parseDateOnly(s, true)
        if (ds !== null) return ds
      }
      return plain
    }
    let work = s
    let neg = false
    if (work.startsWith('(') && work.endsWith(')') && work.length > 2) {
      neg = true
      work = work.slice(1, -1).trim()
    }
    if (!neg && work.startsWith('-')) {
      neg = true
      work = work.slice(1).trim()
    } else if (!neg && work.startsWith('+')) {
      work = work.slice(1).trim()
    }
    const stripCurrency = (str: string): string => {
      const upper = str.toUpperCase()
      for (const sym of ['MVR', 'USD', 'EUR', 'GBP', '$', '€', '£', '¥']) {
        if (upper.startsWith(sym)) return str.slice(sym.length).trim()
        if (upper.endsWith(sym)) return str.slice(0, str.length - sym.length).trim()
      }
      return str
    }
    const work2 = stripCurrency(work)
    if (work2 !== work) {
      work = work2
      if (!neg && work.startsWith('-')) {
        neg = true
        work = work.slice(1).trim()
      } else if (!neg && work.startsWith('+')) {
        work = work.slice(1).trim()
      }
    }
    if (work && ((work[0] >= '0' && work[0] <= '9') || work[0] === '.')) {
      const n = parseNumber(work)
      if (n !== null) return neg ? -n : n
    }
    return parseDateTimeText(s, date1904)
  }

  function formatExcelText(v: Value, fmtStr: string, date1904: boolean): string | null {
    if (fmtStr === '') return ''
    const sections = splitFormatSections(fmtStr)
    if (v.kind === 'bool') return valueText(v)
    if (v.kind === 'text') {
      if (sections.length >= 4) return formatTextSection(stripFormatBrackets(sections[3]), v.text)
      const sec0 = stripFormatBrackets(sections[0])
      if (sec0.includes('@') && !isNumericSection(sec0)) return formatTextSection(sec0, v.text)
      const parsed = parseValueText(v.text, date1904)
      if (parsed !== null) v = num(parsed)
      else return v.text
    }
    const n = v.kind === 'number' ? v.num : 0
    let secIdx = 0
    let addMinus = false
    if (sections.length === 1) {
      secIdx = 0
      addMinus = n < 0
    } else if (sections.length === 2) {
      if (n < 0) secIdx = 1
    } else {
      if (n < 0) secIdx = 1
      else if (n === 0) secIdx = 2
    }
    const sec = stripFormatBrackets(sections[secIdx])
    if (sec.trim().toUpperCase() === 'GENERAL') return numberText(addMinus ? n : Math.abs(n))
    if (sec.includes('@') && !isNumericSection(sec)) return formatTextSection(sec, numberText(n))
    if (isNumericSection(sec)) return formatNumericSection(n, sec, addMinus)
    if (tokenizeDateFormat(sec).hasDateTime) return formatDateTimeSection(n, sec, date1904)
    return formatTextSection(sec, '')
  }

  function evalTextBeforeAfter(e: Evaluator, sheet: number, args: Node[], before: boolean) {
    if (!arity(args, 2, 6)) return fail(ERR.value)
    const s = textArg(e, sheet, args[0])
    if (typeof s !== 'string') return scalar(s)
    const delim = textArg(e, sheet, args[1])
    if (typeof delim !== 'string') return scalar(delim)
    let instanceNum = 1
    if (args.length >= 3 && !isEmptyNode(args[2])) {
      const inf = numberArg(e, sheet, args[2])
      if (typeof inf !== 'number') return scalar(inf)
      instanceNum = Math.trunc(inf)
    }
    if (instanceNum === 0) return fail(ERR.value)
    let matchMode = 0
    if (args.length >= 4 && !isEmptyNode(args[3])) {
      const mf = numberArg(e, sheet, args[3])
      if (typeof mf !== 'number') return scalar(mf)
      matchMode = Math.trunc(mf)
      if (matchMode !== 0 && matchMode !== 1) return fail(ERR.value)
    }
    let matchEnd = 0
    if (args.length >= 5 && !isEmptyNode(args[4])) {
      const ef = numberArg(e, sheet, args[4])
      if (typeof ef !== 'number') return scalar(ef)
      matchEnd = Math.trunc(ef)
      if (matchEnd !== 0 && matchEnd !== 1) return fail(ERR.value)
    }
    const notFound = () => args.length === 6 && !isEmptyNode(args[5]) ? scalar(e.scalarOf(sheet, args[5])) : fail(ERR.na)

    if (delim === '') {
      if (before) return scalar(text(instanceNum > 0 ? '' : s))
      return scalar(text(instanceNum > 0 ? s : ''))
    }

    const sChars = [...s]
    const dChars = [...(matchMode === 1 ? delim.toLowerCase() : delim)]
    const dLen = dChars.length
    const matchAt = (idx: number) => {
      if (idx < 0 || idx + dLen > sChars.length) return false
      for (let j = 0; j < dLen; j++) {
        const ch = matchMode === 1 ? sChars[idx + j].toLowerCase() : sChars[idx + j]
        if (ch !== dChars[j]) return false
      }
      return true
    }

    const matches: { start: number; end: number }[] = []
    if (instanceNum > 0) {
      for (let i = 0; i + dLen <= sChars.length;) {
        if (matchAt(i)) { matches.push({ start: i, end: i + dLen }); i += dLen }
        else i++
      }
      if (instanceNum <= matches.length) {
        const m = matches[instanceNum - 1]
        return scalar(text((before ? sChars.slice(0, m.start) : sChars.slice(m.end)).join('')))
      }
      if (matchEnd === 1 && instanceNum === matches.length + 1) {
        return scalar(text(before ? s : ''))
      }
      return notFound()
    }

    const k = -instanceNum
    for (let i = sChars.length - dLen; i >= 0;) {
      if (matchAt(i)) { matches.push({ start: i, end: i + dLen }); i -= dLen }
      else i--
    }
    if (k <= matches.length) {
      const m = matches[k - 1]
      return scalar(text((before ? sChars.slice(0, m.start) : sChars.slice(m.end)).join('')))
    }
    if (matchEnd === 1 && k === matches.length + 1) {
      return scalar(text(before ? '' : s))
    }
    return notFound()
  }

  return {
    TEXT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      if (v.kind === 'error') return scalar(v)
      const fmtStr = textArg(e, sheet, args[1])
      if (typeof fmtStr !== 'string') return scalar(fmtStr)
      const out = formatExcelText(v, fmtStr, e.date1904)
      if (out === null || [...out].length > MAX_CELL_TEXT) return fail(ERR.value)
      return scalar(text(out))
    },

    VALUE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      if (v.kind === 'error' || v.kind === 'number') return scalar(v)
      if (v.kind === 'empty') return scalar(num(0))
      if (v.kind !== 'text') return fail(ERR.value)
      const n = parseValueText(v.text, e.date1904)
      return n === null ? fail(ERR.value) : scalar(numberResult(n))
    },

    TEXTJOIN: (e, sheet, args) => {
      if (!arity(args, 3, -1)) return fail(ERR.value)
      const delim = textArg(e, sheet, args[0])
      if (typeof delim !== 'string') return scalar(delim)
      const ignoreVal = e.scalarOf(sheet, args[1])
      if (ignoreVal.kind === 'error') return scalar(ignoreVal)
      const ignoreEmpty = toBool(ignoreVal)
      if (typeof ignoreEmpty !== 'boolean') return scalar(ignoreEmpty)
      const delimLen = [...delim].length
      let out = ''
      let totalRunes = 0
      let first = true
      const appendItem = (s: string): boolean => {
        if (ignoreEmpty && s === '') return true
        const addLen = [...s].length + (first ? 0 : delimLen)
        if (totalRunes + addLen > MAX_CELL_TEXT) return false
        if (!first) out += delim
        out += s
        totalRunes += addLen
        first = false
        return true
      }
      for (let i = 2; i < args.length; i++) {
        const op = e.eval(sheet, args[i])
        if (op.lambda) return fail(ERR.value)
        if (op.array) {
          for (const v of op.array.cells) {
            if (v.kind === 'error') return scalar(v)
            if (!appendItem(valueText(v))) return fail(ERR.value)
          }
          continue
        }
        if (op.range) {
          if (ignoreEmpty) {
            let errVal: Value | null = null
            let overflow = false
            e.each(op.ref, v => {
              if (v.kind === 'error') { errVal = v; return false }
              if (!appendItem(valueText(v))) { overflow = true; return false }
            })
            if (errVal) return scalar(errVal)
            if (overflow) return fail(ERR.value)
          } else {
            const rows = refRows(op.ref)
            const cols = refCols(op.ref)
            if (rows * cols > MAX_CELL_TEXT + 1 && delimLen > 0) return fail(ERR.value)
            for (let r = 0; r < rows; r++) {
              for (let c = 0; c < cols; c++) {
                const v = e.at(op.ref, r, c)
                if (v.kind === 'error') return scalar(v)
                if (!appendItem(valueText(v))) return fail(ERR.value)
              }
            }
          }
          continue
        }
        if (op.value.kind === 'error') return op
        if (!appendItem(valueText(op.value))) return fail(ERR.value)
      }
      return scalar(text(out))
    },

    LOWER: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      return typeof s === 'string' ? scalar(text(s.toLowerCase())) : scalar(s)
    },

    UPPER: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      return typeof s === 'string' ? scalar(text(s.toUpperCase())) : scalar(s)
    },

    PROPER: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      let out = ''
      let inWord = false
      for (const ch of s) {
        if (/\p{L}/u.test(ch)) {
          out += inWord ? ch.toLowerCase() : ch.toUpperCase()
          inWord = true
        } else {
          out += ch
          inWord = false
        }
      }
      return scalar(text(out))
    },

    FIND: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const needle = textArg(e, sheet, args[0])
      if (typeof needle !== 'string') return scalar(needle)
      const haystack = textArg(e, sheet, args[1])
      if (typeof haystack !== 'string') return scalar(haystack)
      let startNum = 1
      if (args.length === 3 && !isEmptyNode(args[2])) {
        const sf = numberArg(e, sheet, args[2])
        if (typeof sf !== 'number') return scalar(sf)
        startNum = Math.floor(sf)
      }
      const hChars = [...haystack]
      const nChars = [...needle]
      if (startNum < 1 || startNum > hChars.length + 1) return fail(ERR.value)
      if (nChars.length === 0) return scalar(num(startNum))
      for (let i = startNum - 1; i + nChars.length <= hChars.length; i++) {
        let matched = true
        for (let j = 0; j < nChars.length; j++) {
          if (hChars[i + j] !== nChars[j]) { matched = false; break }
        }
        if (matched) return scalar(num(i + 1))
      }
      return fail(ERR.value)
    },

    SEARCH: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const needle = textArg(e, sheet, args[0])
      if (typeof needle !== 'string') return scalar(needle)
      const haystack = textArg(e, sheet, args[1])
      if (typeof haystack !== 'string') return scalar(haystack)
      let startNum = 1
      if (args.length === 3 && !isEmptyNode(args[2])) {
        const sf = numberArg(e, sheet, args[2])
        if (typeof sf !== 'number') return scalar(sf)
        startNum = Math.floor(sf)
      }
      const hChars = [...haystack]
      if (startNum < 1 || startNum > hChars.length + 1) return fail(ERR.value)
      if (needle === '') return scalar(num(startNum))
      const sub = hChars.slice(startNum - 1).join('')
      const re = compileSearchWildcard(needle)
      const m = re.exec(sub)
      if (!m) return fail(ERR.value)
      const offset = [...sub.slice(0, m.index)].length
      return scalar(num(startNum + offset))
    },

    SUBSTITUTE: (e, sheet, args) => {
      if (!arity(args, 3, 4)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const oldText = textArg(e, sheet, args[1])
      if (typeof oldText !== 'string') return scalar(oldText)
      const newText = textArg(e, sheet, args[2])
      if (typeof newText !== 'string') return scalar(newText)
      if (args.length === 4 && !isEmptyNode(args[3])) {
        const instF = numberArg(e, sheet, args[3])
        if (typeof instF !== 'number') return scalar(instF)
        const inst = Math.trunc(instF)
        if (inst < 1) return fail(ERR.value)
        if (oldText === '') return scalar(text(s))
        let pos = 0
        let count = 0
        for (;;) {
          const idx = s.indexOf(oldText, pos)
          if (idx < 0) return scalar(text(s))
          count++
          if (count === inst) {
            const res = s.slice(0, idx) + newText + s.slice(idx + oldText.length)
            return [...res].length > MAX_CELL_TEXT ? fail(ERR.value) : scalar(text(res))
          }
          pos = idx + oldText.length
        }
      }
      if (oldText === '') return scalar(text(s))
      const parts = s.split(oldText)
      if (parts.length === 1) return scalar(text(s))
      const finalLen = [...s].length + (parts.length - 1) * ([...newText].length - [...oldText].length)
      if (finalLen > MAX_CELL_TEXT) return fail(ERR.value)
      return scalar(text(parts.join(newText)))
    },

    REPLACE: (e, sheet, args) => {
      if (!arity(args, 4, 4)) return fail(ERR.value)
      const oldText = textArg(e, sheet, args[0])
      if (typeof oldText !== 'string') return scalar(oldText)
      const startF = numberArg(e, sheet, args[1])
      if (typeof startF !== 'number') return scalar(startF)
      const numF = numberArg(e, sheet, args[2])
      if (typeof numF !== 'number') return scalar(numF)
      const newText = textArg(e, sheet, args[3])
      if (typeof newText !== 'string') return scalar(newText)
      const startNum = Math.floor(startF)
      const numChars = Math.floor(numF)
      if (startNum < 1 || numChars < 0) return fail(ERR.value)
      const chars = [...oldText]
      const newChars = [...newText]
      const from = Math.min(startNum - 1, chars.length)
      const to = Math.min(from + numChars, chars.length)
      if (from + newChars.length + (chars.length - to) > MAX_CELL_TEXT) return fail(ERR.value)
      return scalar(text(chars.slice(0, from).join('') + newText + chars.slice(to).join('')))
    },

    REPT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const nF = numberArg(e, sheet, args[1])
      if (typeof nF !== 'number') return scalar(nF)
      if (!Number.isFinite(nF) || nF < 0) return fail(ERR.value)
      const count = Math.floor(nF)
      if (count === 0 || s === '') return scalar(text(''))
      if ([...s].length * count > MAX_CELL_TEXT) return fail(ERR.value)
      return scalar(text(s.repeat(count)))
    },

    SPLIT: (e, sheet, args) => {
      if (!arity(args, 2, 4)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const delim = textArg(e, sheet, args[1])
      if (typeof delim !== 'string') return scalar(delim)
      if (delim === '') return fail(ERR.value)
      let splitByEach = true
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const v = e.scalarOf(sheet, args[2])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        splitByEach = b
      }
      let removeEmpty = true
      if (args.length === 4 && !isEmptyNode(args[3])) {
        const v = e.scalarOf(sheet, args[3])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        removeEmpty = b
      }
      const parts = computeSplit(s, delim, splitByEach, removeEmpty)
      if (parts.length === 0) return scalar(text(''))
      const boundErr = checkArrayBounds(1, parts.length)
      if (boundErr) return scalar(boundErr)
      return arrayOperand(1, parts.length, parts.map(p => text(p)))
    },

    TEXTSPLIT: (e, sheet, args) => {
      if (!arity(args, 2, 6)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      let colDelim = ''
      if (!isEmptyNode(args[1])) {
        const cd = textArg(e, sheet, args[1])
        if (typeof cd !== 'string') return scalar(cd)
        colDelim = cd
      }
      let rowDelim = ''
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const rd = textArg(e, sheet, args[2])
        if (typeof rd !== 'string') return scalar(rd)
        rowDelim = rd
      }
      if (!colDelim && !rowDelim) return fail(ERR.value)
      let ignoreEmpty = false
      if (args.length >= 4 && !isEmptyNode(args[3])) {
        const v = e.scalarOf(sheet, args[3])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        ignoreEmpty = b
      }
      let matchMode = 0
      if (args.length >= 5 && !isEmptyNode(args[4])) {
        const mf = numberArg(e, sheet, args[4])
        if (typeof mf !== 'number') return scalar(mf)
        matchMode = Math.trunc(mf)
        if (matchMode !== 0 && matchMode !== 1) return fail(ERR.value)
      }
      let padWith: Value = error(ERR.na)
      if (args.length === 6 && !isEmptyNode(args[5])) padWith = e.scalarOf(sheet, args[5])
      const caseInsensitive = matchMode === 1
      const rawRows = rowDelim ? splitByDelim(s, rowDelim, caseInsensitive) : [s]
      const matrix: Value[][] = []
      let maxCols = 0
      for (const rr of rawRows) {
        if (ignoreEmpty && rr === '' && rowDelim) continue
        const cols = colDelim ? splitByDelim(rr, colDelim, caseInsensitive) : [rr]
        const rowVals: Value[] = []
        for (const c of cols) {
          if (ignoreEmpty && c === '') continue
          rowVals.push(text(c))
        }
        if (ignoreEmpty && rowVals.length === 0) continue
        if (rowVals.length > maxCols) maxCols = rowVals.length
        matrix.push(rowVals)
      }
      for (const row of matrix) {
        while (row.length < maxCols) row.push(padWith)
      }
      if (matrix.length === 0 || matrix[0].length === 0) return fail(ERR.calc)
      const rows = matrix.length
      const cols = matrix[0].length
      const boundErr = checkArrayBounds(rows, cols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(rows * cols)
      for (let r = 0; r < rows; r++) {
        for (let c = 0; c < cols; c++) cells[r * cols + c] = matrix[r][c]
      }
      return arrayOperand(rows, cols, cells)
    },

    TEXTBEFORE: (e, sheet, args) => evalTextBeforeAfter(e, sheet, args, true),
    TEXTAFTER: (e, sheet, args) => evalTextBeforeAfter(e, sheet, args, false),

    EXACT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const a = textArg(e, sheet, args[0])
      if (typeof a !== 'string') return scalar(a)
      const b = textArg(e, sheet, args[1])
      if (typeof b !== 'string') return scalar(b)
      return scalar(bool(a === b))
    },

    CLEAN: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      let out = ''
      for (const ch of s) {
        if (ch.codePointAt(0)! >= 32) out += ch
      }
      return scalar(text(out))
    },

    CHAR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const nf = numberArg(e, sheet, args[0])
      if (typeof nf !== 'number') return scalar(nf)
      const n = Math.floor(nf)
      if (n < 1 || n > 255) return fail(ERR.value)
      return scalar(text(String.fromCharCode(n)))
    },

    CODE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      if (s === '') return fail(ERR.value)
      return scalar(num(s.codePointAt(0)!))
    },

    UNICODE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      if (s === '') return fail(ERR.value)
      return scalar(num(s.codePointAt(0)!))
    },

    UNICHAR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const nf = numberArg(e, sheet, args[0])
      if (typeof nf !== 'number') return scalar(nf)
      if (!Number.isFinite(nf)) return fail(ERR.value)
      const n = Math.floor(nf)
      if (n < 1 || n > 0x10ffff || (n >= 0xd800 && n <= 0xdfff)) return fail(ERR.value)
      return scalar(text(String.fromCodePoint(n)))
    },

    NUMBERVALUE: (e, sheet, args) => {
      if (!arity(args, 1, 3)) return fail(ERR.value)
      const raw = textArg(e, sheet, args[0])
      if (typeof raw !== 'string') return scalar(raw)
      let decSep = '.'
      if (args.length >= 2 && !isEmptyNode(args[1])) {
        const ds = textArg(e, sheet, args[1])
        if (typeof ds !== 'string') return scalar(ds)
        if (ds === '') return fail(ERR.value)
        decSep = [...ds][0]
      }
      let hasGrp = false
      let grpSep = ''
      if (args.length === 3 && !isEmptyNode(args[2])) {
        const gs = textArg(e, sheet, args[2])
        if (typeof gs !== 'string') return scalar(gs)
        if (gs === '') return fail(ERR.value)
        grpSep = [...gs][0]
        if (grpSep === decSep) return fail(ERR.value)
        hasGrp = true
      } else if (decSep !== ',') {
        grpSep = ','
        hasGrp = true
      }

      let s = raw.replace(/\s+/gu, '')
      if (s === '') return scalar(num(0))
      let pctCount = 0
      while (s.endsWith('%')) {
        pctCount++
        s = s.slice(0, -1)
      }
      if (s === '') return fail(ERR.value)

      const decIdx = s.indexOf(decSep)
      if (decIdx >= 0 && s.indexOf(decSep, decIdx + decSep.length) >= 0) return fail(ERR.value)
      let intPart = decIdx >= 0 ? s.slice(0, decIdx) : s
      const fracPart = decIdx >= 0 ? s.slice(decIdx + decSep.length) : ''
      const hasDec = decIdx >= 0

      if (hasGrp) {
        if (hasDec && fracPart.includes(grpSep)) return fail(ERR.value)
        intPart = intPart.replaceAll(grpSep, '')
      }
      const normalized = hasDec ? intPart + '.' + fracPart : intPart
      if (!NUMBER_PLAIN.test(normalized)) return fail(ERR.value)
      let n = Number(normalized)
      if (!Number.isFinite(n)) return fail(ERR.value)
      if (pctCount > 0) n = round15(n / Math.pow(100, pctCount))
      return scalar(numberResult(n))
    },

    REGEXMATCH: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const pat = textArg(e, sheet, args[1])
      if (typeof pat !== 'string') return scalar(pat)
      const re = compileSheetRegex(pat, false)
      if (!re) return fail(ERR.value)
      return scalar(bool(re.test(s)))
    },

    REGEXEXTRACT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const pat = textArg(e, sheet, args[1])
      if (typeof pat !== 'string') return scalar(pat)
      const re = compileSheetRegex(pat, false)
      if (!re) return fail(ERR.value)
      const m = re.exec(s)
      if (!m) return fail(ERR.na)
      if (m.length > 1) return scalar(text(m[1] ?? ''))
      return scalar(text(m[0]))
    },

    REGEXREPLACE: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const s = textArg(e, sheet, args[0])
      if (typeof s !== 'string') return scalar(s)
      const pat = textArg(e, sheet, args[1])
      if (typeof pat !== 'string') return scalar(pat)
      const repl = textArg(e, sheet, args[2])
      if (typeof repl !== 'string') return scalar(repl)
      const re = compileSheetRegex(pat, true)
      if (!re) return fail(ERR.value)
      const res = s.replace(re, (...matchArgs: unknown[]) => {
        // matchArgs: [fullMatch, ...captureGroups, offset, wholeString, optionalGroupsObj]
        const full = String(matchArgs[0] ?? '')
        let end = matchArgs.length - 2
        if (typeof matchArgs[matchArgs.length - 1] === 'object' && matchArgs[matchArgs.length - 1] !== null) end--
        const groups = [full]
        for (let i = 1; i < end; i++) groups.push(matchArgs[i] === undefined ? '' : String(matchArgs[i]))
        return expandRegexReplacement(repl, groups)
      })
      return [...res].length > MAX_CELL_TEXT ? fail(ERR.value) : scalar(text(res))
    },
  }
}
