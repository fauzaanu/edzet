// Date and time functions (Tier 1b).
// Mirrors internal/spreadsheets/functions_datetime.go.
import type { Evaluator, Fn, FormulaRuntime, Node, Value } from './formula'

const CIVIL_EPOCH_1900 = -25569 // 1899-12-30
const CIVIL_EPOCH_1900_JAN1 = -25568 // 1899-12-31
const CIVIL_EPOCH_1904 = -24107 // 1904-01-01
const MAX_SERIAL_1900 = 2958465
const MAX_SERIAL_1904 = 2957003

function maxSerialForSystem(date1904: boolean): number {
  return date1904 ? MAX_SERIAL_1904 : MAX_SERIAL_1900
}

function floorDivInt(a: number, b: number): number {
  return Math.floor(a / b)
}

function floorModInt(a: number, b: number): number {
  return a - Math.floor(a / b) * b
}

export function daysFromCivil(y: number, m: number, d: number): number {
  if (m <= 2) y--
  const era = floorDivInt(y, 400)
  const yoe = y - era * 400
  const mp = m > 2 ? m - 3 : m + 9
  const doy = Math.floor((153 * mp + 2) / 5) + d - 1
  const doe = yoe * 365 + Math.floor(yoe / 4) - Math.floor(yoe / 100) + doy
  return era * 146097 + doe - 719468
}

export function civilFromDays(z: number): [number, number, number] {
  z += 719468
  const era = floorDivInt(z, 146097)
  const doe = z - era * 146097
  const yoe = Math.floor((doe - Math.floor(doe / 1460) + Math.floor(doe / 36524) - Math.floor(doe / 146096)) / 365)
  let y = yoe + era * 400
  const doy = doe - (365 * yoe + Math.floor(yoe / 4) - Math.floor(yoe / 100))
  const mp = Math.floor((5 * doy + 2) / 153)
  const d = doy - Math.floor((153 * mp + 2) / 5) + 1
  const m = mp < 10 ? mp + 3 : mp - 9
  if (m <= 2) y++
  return [y, m, d]
}

function isGregorianLeapYear(y: number): boolean {
  return (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0
}

function isExcelLeapYear(y: number, date1904: boolean): boolean {
  if (!date1904 && y === 1900) return true
  return isGregorianLeapYear(y)
}

function daysInExcelMonth(y: number, m: number, date1904: boolean): number {
  switch (m) {
    case 1: case 3: case 5: case 7: case 8: case 10: case 12: return 31
    case 4: case 6: case 9: case 11: return 30
    case 2: return isExcelLeapYear(y, date1904) ? 29 : 28
  }
  return 30
}

export function serialToYMD(serial: number, date1904: boolean): [number, number, number] | null {
  if (!Number.isFinite(serial) || serial < 0) return null
  const n = Math.floor(serial)
  if (n > maxSerialForSystem(date1904)) return null
  if (date1904) return civilFromDays(CIVIL_EPOCH_1904 + n)
  if (n === 0) return [1900, 1, 0]
  if (n === 60) return [1900, 2, 29]
  if (n < 60) return civilFromDays(CIVIL_EPOCH_1900_JAN1 + n)
  return civilFromDays(CIVIL_EPOCH_1900 + n)
}

function ymdToSerialRollover(y: number, m: number, d: number, date1904: boolean): number | null {
  const totalMonths = y * 12 + (m - 1)
  const adjY = floorDivInt(totalMonths, 12)
  const adjM = floorModInt(totalMonths, 12) + 1
  let firstOfMonth: number
  if (date1904) {
    firstOfMonth = daysFromCivil(adjY, adjM, 1) - CIVIL_EPOCH_1904
  } else if (adjY < 1900 || (adjY === 1900 && adjM <= 2)) {
    firstOfMonth = daysFromCivil(adjY, adjM, 1) - CIVIL_EPOCH_1900_JAN1
  } else {
    firstOfMonth = daysFromCivil(adjY, adjM, 1) - CIVIL_EPOCH_1900
  }
  const serial = firstOfMonth + (d - 1)
  if (serial < 0 || serial > maxSerialForSystem(date1904)) return null
  return serial
}

export function serialDow0(daySerial: number, date1904: boolean): number {
  return date1904 ? floorModInt(daySerial + 5, 7) : floorModInt(daySerial + 6, 7)
}

function serialISODow(daySerial: number, date1904: boolean): number {
  return (serialDow0(daySerial, date1904) + 6) % 7
}

export function serialToHMS(serial: number): [number, number, number] | null {
  if (!Number.isFinite(serial) || serial < 0) return null
  const frac = serial - Math.floor(serial)
  let totalSec = Math.floor(frac * 86400 + 0.5)
  totalSec = floorModInt(totalSec, 86400)
  return [Math.floor(totalSec / 3600), Math.floor((totalSec % 3600) / 60), totalSec % 60]
}

const MONTH_NAMES: Record<string, number> = {
  jan: 1, january: 1,
  feb: 2, february: 2,
  mar: 3, march: 3,
  apr: 4, april: 4,
  may: 5,
  jun: 6, june: 6,
  jul: 7, july: 7,
  aug: 8, august: 8,
  sep: 9, sept: 9, september: 9,
  oct: 10, october: 10,
  nov: 11, november: 11,
  dec: 12, december: 12,
}

function expandTwoDigitYear(y: number): number {
  return y >= 0 && y <= 29 ? 2000 + y : 1900 + y
}

function parseYearToken(tok: string): number | null {
  if (tok.length !== 2 && tok.length !== 4) return null
  for (let i = 0; i < tok.length; i++) {
    const c = tok.charCodeAt(i)
    if (c < 48 || c > 57) return null
  }
  const y = Number(tok)
  return tok.length === 2 ? expandTwoDigitYear(y) : y
}

export function parseIntDigits(tok: string, minLen: number, maxLen: number): number | null {
  if (tok.length < minLen || tok.length > maxLen) return null
  for (let i = 0; i < tok.length; i++) {
    const c = tok.charCodeAt(i)
    if (c < 48 || c > 57) return null
  }
  return Number(tok)
}

function strictDateSerial(y: number, m: number, d: number, date1904: boolean): number | null {
  if (date1904) {
    if (y < 1904 || m < 1 || m > 12 || d < 1 || d > daysInExcelMonth(y, m, true)) return null
    const s = daysFromCivil(y, m, d) - CIVIL_EPOCH_1904
    return s >= 0 && s <= MAX_SERIAL_1904 ? s : null
  }
  if (y === 1900 && m === 2 && d === 29) return 60
  if (y < 1900 || m < 1 || m > 12 || d < 1 || d > daysInExcelMonth(y, m, false)) return null
  let s = daysFromCivil(y, m, d) - CIVIL_EPOCH_1900
  if (s < 61) s -= 1
  return s >= 0 && s <= MAX_SERIAL_1900 ? s : null
}

export function parseDateOnly(raw: string, date1904: boolean): number | null {
  const s = raw.trim()
  if (!s) return null
  if (s.includes('/')) {
    const parts = s.split('/')
    if (parts.length !== 3) return null
    const p0 = parts[0].trim()
    const p1 = parts[1].trim()
    const p2 = parts[2].trim()
    if (p0.length === 4) {
      const y = parseYearToken(p0)
      const m = parseIntDigits(p1, 1, 2)
      const d = parseIntDigits(p2, 1, 2)
      return y !== null && m !== null && d !== null ? strictDateSerial(y, m, d, date1904) : null
    }
    const m = parseIntDigits(p0, 1, 2)
    const d = parseIntDigits(p1, 1, 2)
    const y = parseYearToken(p2)
    return y !== null && m !== null && d !== null ? strictDateSerial(y, m, d, date1904) : null
  }
  if (s.includes('-')) {
    const parts = s.split('-')
    if (parts.length !== 3) return null
    const p0 = parts[0].trim()
    const p1 = parts[1].trim()
    const p2 = parts[2].trim()
    if (p0.length === 4) {
      const y = parseYearToken(p0)
      const d = parseIntDigits(p2, 1, 2)
      if (y !== null && d !== null) {
        const mn = parseIntDigits(p1, 1, 2)
        if (mn !== null) return strictDateSerial(y, mn, d, date1904)
        const mm = MONTH_NAMES[p1.toLowerCase()]
        if (mm !== undefined) return strictDateSerial(y, mm, d, date1904)
      }
      return null
    }
    const m1 = MONTH_NAMES[p1.toLowerCase()]
    if (m1 !== undefined) {
      const d = parseIntDigits(p0, 1, 2)
      const y = parseYearToken(p2)
      if (d !== null && y !== null) return strictDateSerial(y, m1, d, date1904)
    }
    const m0 = MONTH_NAMES[p0.toLowerCase()]
    if (m0 !== undefined) {
      const d = parseIntDigits(p1, 1, 2)
      const y = parseYearToken(p2)
      if (d !== null && y !== null) return strictDateSerial(y, m0, d, date1904)
    }
    return null
  }
  const fields = s.replaceAll(',', ' ').trim().split(/\s+/).filter(Boolean)
  if (fields.length === 3) {
    const m0 = MONTH_NAMES[fields[0].toLowerCase()]
    if (m0 !== undefined) {
      const d = parseIntDigits(fields[1], 1, 2)
      const y = parseYearToken(fields[2])
      if (d !== null && y !== null) return strictDateSerial(y, m0, d, date1904)
    }
    const m1 = MONTH_NAMES[fields[1].toLowerCase()]
    if (m1 !== undefined) {
      const d = parseIntDigits(fields[0], 1, 2)
      const y = parseYearToken(fields[2])
      if (d !== null && y !== null) return strictDateSerial(y, m1, d, date1904)
    }
  }
  return null
}

function parseTimeOnly(raw: string): number | null {
  let s = raw.trim()
  if (!s) return null
  const upper = s.toUpperCase()
  let ampm = ''
  if (upper.endsWith('AM')) {
    ampm = 'AM'
    s = s.slice(0, -2).trim()
  } else if (upper.endsWith('PM')) {
    ampm = 'PM'
    s = s.slice(0, -2).trim()
  }
  if (!s) return null
  const parts = s.split(':')
  let h = 0
  let m = 0
  let sec = 0
  if (parts.length === 1) {
    if (!ampm) return null
    const hv = parseIntDigits(parts[0], 1, 2)
    if (hv === null) return null
    h = hv
  } else if (parts.length === 2 || parts.length === 3) {
    const hv = parseIntDigits(parts[0], 1, 2)
    const mv = parseIntDigits(parts[1], 1, 2)
    if (hv === null || mv === null || mv < 0 || mv >= 60) return null
    h = hv
    m = mv
    if (parts.length === 3) {
      const sp = parts[2]
      if (!sp) return null
      const dot = sp.indexOf('.')
      if (dot >= 0) {
        const ip = sp.slice(0, dot)
        const fp = sp.slice(dot + 1)
        if (parseIntDigits(ip, 1, 2) === null || !fp || !/^\d+$/.test(fp)) return null
      } else if (parseIntDigits(sp, 1, 2) === null) {
        return null
      }
      sec = Number(sp)
      if (!Number.isFinite(sec) || sec < 0 || sec >= 60) return null
    }
  } else {
    return null
  }
  if (ampm) {
    if (h < 1 || h > 12) return null
    if (ampm === 'AM') {
      if (h === 12) h = 0
    } else if (h !== 12) {
      h += 12
    }
  } else {
    if (h === 24 && m === 0 && sec === 0) return 0
    if (h < 0 || h > 23) return null
  }
  let frac = (h * 3600 + m * 60 + sec) / 86400
  frac -= Math.floor(frac)
  return frac
}

export function parseDateTimeParts(raw: string, date1904: boolean): { hasDate: boolean; dateSerial: number; hasTime: boolean; timeFrac: number } {
  const s = raw.trim()
  if (!s) return { hasDate: false, dateSerial: 0, hasTime: false, timeFrac: 0 }
  const dOnly = parseDateOnly(s, date1904)
  if (dOnly !== null) return { hasDate: true, dateSerial: dOnly, hasTime: false, timeFrac: 0 }
  const tOnly = parseTimeOnly(s)
  if (tOnly !== null) return { hasDate: false, dateSerial: 0, hasTime: true, timeFrac: tOnly }
  const tIdx = s.search(/[Tt]/)
  if (tIdx > 0 && tIdx < s.length - 1) {
    const ds = parseDateOnly(s.slice(0, tIdx), date1904)
    const tf = ds !== null ? parseTimeOnly(s.slice(tIdx + 1)) : null
    if (ds !== null && tf !== null) return { hasDate: true, dateSerial: ds, hasTime: true, timeFrac: tf }
  }
  const fields = s.split(/\s+/).filter(Boolean)
  if (fields.length >= 2) {
    if (fields.length >= 3) {
      const tf = parseTimeOnly(fields[fields.length - 2] + ' ' + fields[fields.length - 1])
      if (tf !== null) {
        const ds = parseDateOnly(fields.slice(0, -2).join(' '), date1904)
        if (ds !== null) return { hasDate: true, dateSerial: ds, hasTime: true, timeFrac: tf }
      }
    }
    const tf = parseTimeOnly(fields[fields.length - 1])
    if (tf !== null) {
      const ds = parseDateOnly(fields.slice(0, -1).join(' '), date1904)
      if (ds !== null) return { hasDate: true, dateSerial: ds, hasTime: true, timeFrac: tf }
    }
  }
  return { hasDate: false, dateSerial: 0, hasTime: false, timeFrac: 0 }
}

export function parseDateTimeText(raw: string, date1904: boolean): number | null {
  const p = parseDateTimeParts(raw, date1904)
  return p.hasDate || p.hasTime ? p.dateSerial + p.timeFrac : null
}

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'

export function buildDatetimeFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, num, error, scalar, fail, arity, numberArg, textArg, toNumber, numberResult } = rt

  function dateSerialArg(e: Evaluator, sheet: number, n: Node): number | Value {
    const v = e.scalarOf(sheet, n)
    if (v.kind === 'error') return v
    if (v.kind === 'text') {
      const ser = parseDateTimeText(v.text, e.date1904)
      if (ser !== null) return ser
    }
    return toNumber(v)
  }

  function isoWeekNumForSerial(daySerial: number, date1904: boolean): number | null {
    const ymd = serialToYMD(daySerial, date1904)
    if (!ymd) return null
    let dayNum: number
    if (!date1904 && daySerial === 0) dayNum = daysFromCivil(1899, 12, 31)
    else if (!date1904 && daySerial === 60) dayNum = daysFromCivil(1900, 2, 28)
    else dayNum = daysFromCivil(ymd[0], ymd[1], ymd[2])
    const isoDow = floorModInt(dayNum + 3, 7)
    const thuDay = dayNum + (3 - isoDow)
    const [thuY] = civilFromDays(thuDay)
    const jan1ThuY = daysFromCivil(thuY, 1, 1)
    return Math.floor((thuDay - jan1ThuY) / 7) + 1
  }

  function parseWeekendSpec(e: Evaluator, sheet: number, n: Node | undefined): boolean[] | Value {
    const wk = [false, false, false, false, false, false, false]
    if (isEmptyNode(n)) {
      wk[5] = wk[6] = true
      return wk
    }
    const v = e.scalarOf(sheet, n!)
    if (v.kind === 'error') return v
    if (v.kind === 'empty') {
      wk[5] = wk[6] = true
      return wk
    }
    if (v.kind === 'text') {
      if (v.text.length === 7 && /^[01]{7}$/.test(v.text)) {
        for (let i = 0; i < 7; i++) wk[i] = v.text[i] === '1'
        return wk
      }
      return error(ERR.value)
    }
    const codeF = toNumber(v)
    if (typeof codeF !== 'number') return codeF
    const code = Math.trunc(codeF)
    switch (code) {
      case 1: wk[5] = wk[6] = true; break
      case 2: wk[6] = wk[0] = true; break
      case 3: wk[0] = wk[1] = true; break
      case 4: wk[1] = wk[2] = true; break
      case 5: wk[2] = wk[3] = true; break
      case 6: wk[3] = wk[4] = true; break
      case 7: wk[4] = wk[5] = true; break
      case 11: wk[6] = true; break
      case 12: wk[0] = true; break
      case 13: wk[1] = true; break
      case 14: wk[2] = true; break
      case 15: wk[3] = true; break
      case 16: wk[4] = true; break
      case 17: wk[5] = true; break
      default: return error(ERR.num)
    }
    return wk
  }

  function parseHolidaySet(e: Evaluator, sheet: number, n: Node | undefined): Set<number> | Value {
    const holidays = new Set<number>()
    if (isEmptyNode(n)) return holidays
    const op = e.eval(sheet, n!)
    const addVal = (v: Value): Value | null => {
      if (v.kind === 'error') return v
      if (v.kind === 'empty') return null
      let ser: number | Value
      if (v.kind === 'text') {
        const parsed = parseDateTimeText(v.text, e.date1904)
        ser = parsed !== null ? parsed : toNumber(v)
      } else {
        ser = toNumber(v)
      }
      if (typeof ser !== 'number') return ser
      if (!Number.isFinite(ser) || ser < 0) return error(ERR.num)
      holidays.add(Math.floor(ser))
      return null
    }
    if (op.lambda) return error(ERR.value)
    if (op.array) {
      for (const v of op.array.cells) {
        const f = addVal(v)
        if (f) return f
      }
      return holidays
    }
    if (op.range) {
      let failure: Value | null = null
      e.each(op.ref, v => {
        const f = addVal(v)
        if (f) { failure = f; return false }
      })
      return failure ?? holidays
    }
    const f = addVal(op.value)
    return f ?? holidays
  }

  function countWorkdays(lo: number, hi: number, weekend: boolean[], holidays: Set<number>, date1904: boolean): number {
    let workPerWeek = 0
    for (let i = 0; i < 7; i++) if (!weekend[i]) workPerWeek++
    if (workPerWeek === 0) return 0
    const totalDays = hi - lo + 1
    let count = Math.floor(totalDays / 7) * workPerWeek
    const rem = totalDays % 7
    for (let i = 0; i < rem; i++) {
      if (!weekend[serialISODow(lo + i, date1904)]) count++
    }
    for (const h of holidays) {
      if (h >= lo && h <= hi && !weekend[serialISODow(h, date1904)]) count--
    }
    return count
  }

  function evalNetworkdays(e: Evaluator, sheet: number, startNode: Node, endNode: Node, weekend: boolean[], holidayNode?: Node) {
    const startF = dateSerialArg(e, sheet, startNode)
    if (typeof startF !== 'number') return scalar(startF)
    const endF = dateSerialArg(e, sheet, endNode)
    if (typeof endF !== 'number') return scalar(endF)
    if (!serialToYMD(startF, e.date1904) || !serialToYMD(endF, e.date1904)) return fail(ERR.num)
    const holidays = parseHolidaySet(e, sheet, holidayNode)
    if (!(holidays instanceof Set)) return scalar(holidays)
    const sInt = Math.floor(startF)
    const eInt = Math.floor(endF)
    const sign = sInt > eInt ? -1 : 1
    const lo = Math.min(sInt, eInt)
    const hi = Math.max(sInt, eInt)
    return scalar(num(sign * countWorkdays(lo, hi, weekend, holidays, e.date1904)))
  }

  function evalWorkday(e: Evaluator, sheet: number, startNode: Node, daysNode: Node, weekend: boolean[], holidayNode?: Node) {
    const startF = dateSerialArg(e, sheet, startNode)
    if (typeof startF !== 'number') return scalar(startF)
    const daysF = numberArg(e, sheet, daysNode)
    if (typeof daysF !== 'number') return scalar(daysF)
    if (!serialToYMD(startF, e.date1904)) return fail(ERR.num)
    const holidays = parseHolidaySet(e, sheet, holidayNode)
    if (!(holidays instanceof Set)) return scalar(holidays)
    let workPerWeek = 0
    for (let i = 0; i < 7; i++) if (!weekend[i]) workPerWeek++
    if (workPerWeek === 0) return fail(ERR.value)
    let cur = Math.floor(startF)
    const days = Math.trunc(daysF)
    if (days === 0) return scalar(num(cur))
    const maxSer = maxSerialForSystem(e.date1904)
    const isWorkday = (d: number) => !weekend[serialISODow(d, e.date1904)] && !holidays.has(d)
    if (days > 0) {
      if (days <= 10000) {
        let rem = days
        while (rem > 0) {
          cur++
          if (cur > maxSer) return fail(ERR.num)
          if (isWorkday(cur)) rem--
        }
        return scalar(num(cur))
      }
      if (cur >= maxSer || countWorkdays(cur + 1, maxSer, weekend, holidays, e.date1904) < days) return fail(ERR.num)
      let lo = cur + 1
      let hi = maxSer
      while (lo < hi) {
        const mid = lo + Math.floor((hi - lo) / 2)
        if (countWorkdays(cur + 1, mid, weekend, holidays, e.date1904) >= days) hi = mid
        else lo = mid + 1
      }
      return scalar(num(lo))
    }
    const need = -days
    if (need <= 10000) {
      let rem = need
      while (rem > 0) {
        cur--
        if (cur < 0) return fail(ERR.num)
        if (isWorkday(cur)) rem--
      }
      return scalar(num(cur))
    }
    if (cur <= 0 || countWorkdays(0, cur - 1, weekend, holidays, e.date1904) < need) return fail(ERR.num)
    let lo = 0
    let hi = cur - 1
    while (lo < hi) {
      const mid = lo + Math.floor((hi - lo + 1) / 2)
      if (countWorkdays(mid, cur - 1, weekend, holidays, e.date1904) >= need) lo = mid
      else hi = mid - 1
    }
    return scalar(num(lo))
  }

  return {
    DATE: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const yf = numberArg(e, sheet, args[0])
      if (typeof yf !== 'number') return scalar(yf)
      const mf = numberArg(e, sheet, args[1])
      if (typeof mf !== 'number') return scalar(mf)
      const df = numberArg(e, sheet, args[2])
      if (typeof df !== 'number') return scalar(df)
      let y = Math.trunc(yf)
      if (y < 0 || y >= 10000) return fail(ERR.num)
      if (y < 1900) y += 1900
      const serial = ymdToSerialRollover(y, Math.trunc(mf), Math.trunc(df), e.date1904)
      return serial === null ? fail(ERR.num) : scalar(num(serial))
    },

    DATEVALUE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      if (v.kind === 'error') return scalar(v)
      if (v.kind !== 'text') return fail(ERR.value)
      const parts = parseDateTimeParts(v.text, e.date1904)
      return parts.hasDate ? scalar(num(parts.dateSerial)) : fail(ERR.value)
    },

    TIME: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const hf = numberArg(e, sheet, args[0])
      if (typeof hf !== 'number') return scalar(hf)
      const mf = numberArg(e, sheet, args[1])
      if (typeof mf !== 'number') return scalar(mf)
      const sf = numberArg(e, sheet, args[2])
      if (typeof sf !== 'number') return scalar(sf)
      const totalSec = Math.trunc(hf) * 3600 + Math.trunc(mf) * 60 + Math.trunc(sf)
      if (!Number.isFinite(totalSec) || totalSec < 0) return fail(ERR.num)
      return scalar(numberResult((totalSec % 86400) / 86400))
    },

    TIMEVALUE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      if (v.kind === 'error') return scalar(v)
      if (v.kind !== 'text') return fail(ERR.value)
      const parts = parseDateTimeParts(v.text, e.date1904)
      return parts.hasTime ? scalar(numberResult(parts.timeFrac)) : fail(ERR.value)
    },

    TODAY: (e, _sheet, args) => {
      if (!arity(args, 0, 0)) return fail(ERR.value)
      const now = e.now()
      const serial = strictDateSerial(now.getFullYear(), now.getMonth() + 1, now.getDate(), e.date1904)
      return serial === null ? fail(ERR.num) : scalar(num(serial))
    },

    NOW: (e, _sheet, args) => {
      if (!arity(args, 0, 0)) return fail(ERR.value)
      const now = e.now()
      const serial = strictDateSerial(now.getFullYear(), now.getMonth() + 1, now.getDate(), e.date1904)
      if (serial === null) return fail(ERR.num)
      const frac = (now.getHours() * 3600 + now.getMinutes() * 60 + now.getSeconds() + now.getMilliseconds() / 1000) / 86400
      return scalar(numberResult(serial + frac))
    },

    YEAR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const ymd = serialToYMD(ser, e.date1904)
      return ymd ? scalar(num(ymd[0])) : fail(ERR.num)
    },

    MONTH: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const ymd = serialToYMD(ser, e.date1904)
      return ymd ? scalar(num(ymd[1])) : fail(ERR.num)
    },

    DAY: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const ymd = serialToYMD(ser, e.date1904)
      return ymd ? scalar(num(ymd[2])) : fail(ERR.num)
    },

    HOUR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const hms = serialToHMS(ser)
      return hms ? scalar(num(hms[0])) : fail(ERR.num)
    },

    MINUTE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const hms = serialToHMS(ser)
      return hms ? scalar(num(hms[1])) : fail(ERR.num)
    },

    SECOND: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const hms = serialToHMS(ser)
      return hms ? scalar(num(hms[2])) : fail(ERR.num)
    },

    WEEKDAY: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      if (!serialToYMD(ser, e.date1904)) return fail(ERR.num)
      let retType = 1
      if (args.length === 2 && !isEmptyNode(args[1])) {
        const rtVal = numberArg(e, sheet, args[1])
        if (typeof rtVal !== 'number') return scalar(rtVal)
        retType = Math.trunc(rtVal)
      }
      const dow0 = serialDow0(Math.floor(ser), e.date1904)
      switch (retType) {
        case 1: case 17: return scalar(num(dow0 + 1))
        case 2: case 11: return scalar(num(((dow0 + 6) % 7) + 1))
        case 3: return scalar(num((dow0 + 6) % 7))
        case 12: return scalar(num(((dow0 + 5) % 7) + 1))
        case 13: return scalar(num(((dow0 + 4) % 7) + 1))
        case 14: return scalar(num(((dow0 + 3) % 7) + 1))
        case 15: return scalar(num(((dow0 + 2) % 7) + 1))
        case 16: return scalar(num(((dow0 + 1) % 7) + 1))
        default: return fail(ERR.num)
      }
    },

    ISOWEEKNUM: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      if (!Number.isFinite(ser) || ser < 0) return fail(ERR.num)
      const w = isoWeekNumForSerial(Math.floor(ser), e.date1904)
      return w === null ? fail(ERR.num) : scalar(num(w))
    },

    WEEKNUM: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const ymd = serialToYMD(ser, e.date1904)
      if (!ymd) return fail(ERR.num)
      let retType = 1
      if (args.length === 2 && !isEmptyNode(args[1])) {
        const rtVal = numberArg(e, sheet, args[1])
        if (typeof rtVal !== 'number') return scalar(rtVal)
        retType = Math.trunc(rtVal)
      }
      const daySerial = Math.floor(ser)
      if (retType === 21) {
        const w = isoWeekNumForSerial(daySerial, e.date1904)
        return w === null ? fail(ERR.num) : scalar(num(w))
      }
      let weekStartDow0: number
      switch (retType) {
        case 1: case 17: weekStartDow0 = 0; break
        case 2: case 11: weekStartDow0 = 1; break
        case 12: weekStartDow0 = 2; break
        case 13: weekStartDow0 = 3; break
        case 14: weekStartDow0 = 4; break
        case 15: weekStartDow0 = 5; break
        case 16: weekStartDow0 = 6; break
        default: return fail(ERR.num)
      }
      if (!e.date1904 && daySerial === 0) return scalar(num(0))
      const jan1 = strictDateSerial(ymd[0], 1, 1, e.date1904)
      if (jan1 === null) return fail(ERR.num)
      const jan1Dow0 = serialDow0(jan1, e.date1904)
      const offset = (jan1Dow0 - weekStartDow0 + 7) % 7
      return scalar(num(Math.floor((daySerial - jan1 + offset) / 7) + 1))
    },

    EDATE: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const mf = numberArg(e, sheet, args[1])
      if (typeof mf !== 'number') return scalar(mf)
      const ymd = serialToYMD(ser, e.date1904)
      if (!ymd) return fail(ERR.num)
      const totalMonths = ymd[0] * 12 + (ymd[1] - 1) + Math.trunc(mf)
      const ty = floorDivInt(totalMonths, 12)
      const tm = floorModInt(totalMonths, 12) + 1
      const td = Math.min(ymd[2], daysInExcelMonth(ty, tm, e.date1904))
      const out = ymdToSerialRollover(ty, tm, td, e.date1904)
      return out === null ? fail(ERR.num) : scalar(num(out))
    },

    EOMONTH: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ser = dateSerialArg(e, sheet, args[0])
      if (typeof ser !== 'number') return scalar(ser)
      const mf = numberArg(e, sheet, args[1])
      if (typeof mf !== 'number') return scalar(mf)
      const ymd = serialToYMD(ser, e.date1904)
      if (!ymd) return fail(ERR.num)
      const totalMonths = ymd[0] * 12 + (ymd[1] - 1) + Math.trunc(mf)
      const ty = floorDivInt(totalMonths, 12)
      const tm = floorModInt(totalMonths, 12) + 1
      const td = daysInExcelMonth(ty, tm, e.date1904)
      const out = ymdToSerialRollover(ty, tm, td, e.date1904)
      return out === null ? fail(ERR.num) : scalar(num(out))
    },

    DATEDIF: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const startF = dateSerialArg(e, sheet, args[0])
      if (typeof startF !== 'number') return scalar(startF)
      const endF = dateSerialArg(e, sheet, args[1])
      if (typeof endF !== 'number') return scalar(endF)
      const unit = textArg(e, sheet, args[2])
      if (typeof unit !== 'string') return scalar(unit)
      const ymd1 = serialToYMD(startF, e.date1904)
      const ymd2 = serialToYMD(endF, e.date1904)
      if (!ymd1 || !ymd2) return fail(ERR.num)
      const sInt = Math.floor(startF)
      const eInt = Math.floor(endF)
      if (sInt > eInt) return fail(ERR.num)
      const [y1, m1, d1] = ymd1
      const [y2, m2, d2] = ymd2
      switch (unit.toUpperCase()) {
        case 'D': return scalar(num(eInt - sInt))
        case 'Y': {
          let years = y2 - y1
          if (m2 < m1 || (m2 === m1 && d2 < d1)) years--
          return scalar(num(years))
        }
        case 'M': {
          let months = (y2 - y1) * 12 + (m2 - m1)
          if (d2 < d1) months--
          return scalar(num(months))
        }
        case 'YM': {
          let months = m2 - m1
          if (d2 < d1) months--
          if (months < 0) months += 12
          return scalar(num(months))
        }
        case 'YD': {
          let annY = y2
          if (m2 < m1 || (m2 === m1 && d2 < d1)) annY--
          const ad = Math.min(d1, daysInExcelMonth(annY, m1, e.date1904))
          return scalar(num(daysFromCivil(y2, m2, d2) - daysFromCivil(annY, m1, ad)))
        }
        case 'MD': {
          if (d2 >= d1) return scalar(num(d2 - d1))
          let prevY = y2
          let prevM = m2 - 1
          if (prevM === 0) { prevM = 12; prevY-- }
          const prevDays = daysInExcelMonth(prevY, prevM, e.date1904)
          return scalar(num(prevDays - Math.min(d1, prevDays) + d2))
        }
        default: return fail(ERR.num)
      }
    },

    DAYS: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const endF = dateSerialArg(e, sheet, args[0])
      if (typeof endF !== 'number') return scalar(endF)
      const startF = dateSerialArg(e, sheet, args[1])
      if (typeof startF !== 'number') return scalar(startF)
      return scalar(num(Math.floor(endF) - Math.floor(startF)))
    },

    NETWORKDAYS: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      return evalNetworkdays(e, sheet, args[0], args[1], [false, false, false, false, false, true, true], args[2])
    },

    'NETWORKDAYS.INTL': (e, sheet, args) => {
      if (!arity(args, 2, 4)) return fail(ERR.value)
      const wk = args.length >= 3 ? parseWeekendSpec(e, sheet, args[2]) : [false, false, false, false, false, true, true]
      if (!Array.isArray(wk)) return scalar(wk)
      return evalNetworkdays(e, sheet, args[0], args[1], wk, args[3])
    },

    WORKDAY: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      return evalWorkday(e, sheet, args[0], args[1], [false, false, false, false, false, true, true], args[2])
    },

    'WORKDAY.INTL': (e, sheet, args) => {
      if (!arity(args, 2, 4)) return fail(ERR.value)
      const wk = args.length >= 3 ? parseWeekendSpec(e, sheet, args[2]) : [false, false, false, false, false, true, true]
      if (!Array.isArray(wk)) return scalar(wk)
      return evalWorkday(e, sheet, args[0], args[1], wk, args[3])
    },

    YEARFRAC: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const startF = dateSerialArg(e, sheet, args[0])
      if (typeof startF !== 'number') return scalar(startF)
      const endF = dateSerialArg(e, sheet, args[1])
      if (typeof endF !== 'number') return scalar(endF)
      let basis = 0
      if (args.length === 3 && !isEmptyNode(args[2])) {
        const bf = numberArg(e, sheet, args[2])
        if (typeof bf !== 'number') return scalar(bf)
        basis = Math.trunc(bf)
      }
      if (basis < 0 || basis > 4) return fail(ERR.num)
      if (!serialToYMD(startF, e.date1904) || !serialToYMD(endF, e.date1904)) return fail(ERR.num)
      let sInt = Math.floor(startF)
      let eInt = Math.floor(endF)
      if (sInt === eInt) return scalar(num(0))
      if (sInt > eInt) { const tmp = sInt; sInt = eInt; eInt = tmp }
      const [y1, m1, d1] = serialToYMD(sInt, e.date1904)!
      const [y2, m2, d2] = serialToYMD(eInt, e.date1904)!
      const isEndOfFeb = (y: number, m: number, d: number) => m === 2 && d === daysInExcelMonth(y, 2, e.date1904)
      let result = 0
      switch (basis) {
        case 0: {
          let dd1 = d1
          let dd2 = d2
          if (isEndOfFeb(y1, m1, d1) && isEndOfFeb(y2, m2, d2)) dd2 = 30
          if (dd1 === 31 || isEndOfFeb(y1, m1, d1)) dd1 = 30
          if (dd2 === 31 && dd1 >= 30) dd2 = 30
          result = ((y2 - y1) * 360 + (m2 - m1) * 30 + (dd2 - dd1)) / 360
          break
        }
        case 1: {
          const actualDays = eInt - sInt
          let yearDays: number
          if (y1 === y2) {
            yearDays = isExcelLeapYear(y1, e.date1904) ? 366 : 365
          } else if (y2 === y1 + 1 && (m2 < m1 || (m2 === m1 && d2 <= d1))) {
            const hasFeb29 = (isExcelLeapYear(y1, e.date1904) && (m1 < 2 || (m1 === 2 && d1 <= 29)))
              || (isExcelLeapYear(y2, e.date1904) && (m2 > 2 || (m2 === 2 && d2 === 29)))
            yearDays = hasFeb29 ? 366 : 365
          } else {
            let totalYearDays = 0
            for (let y = y1; y <= y2; y++) totalYearDays += isExcelLeapYear(y, e.date1904) ? 366 : 365
            yearDays = totalYearDays / (y2 - y1 + 1)
          }
          result = actualDays / yearDays
          break
        }
        case 2: result = (eInt - sInt) / 360; break
        case 3: result = (eInt - sInt) / 365; break
        case 4: {
          const dd1 = Math.min(d1, 30)
          const dd2 = Math.min(d2, 30)
          result = ((y2 - y1) * 360 + (m2 - m1) * 30 + (dd2 - dd1)) / 360
          break
        }
      }
      return scalar(numberResult(result))
    },
  }
}
