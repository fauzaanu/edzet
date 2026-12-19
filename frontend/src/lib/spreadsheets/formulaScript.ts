// Script formula functions (4): GO, PYTHON, PY, R.
// Mirrors internal/spreadsheets/functions_script.go.
import { cellRef } from './refs'
import {
  isErrorValue,
  isFormula,
  normalizeFunctionName,
  parseFormula,
  tokenize,
  type Evaluator,
  type Fn,
  type FormulaRuntime,
  type Operand,
  type Value,
} from './formula'

export type ScriptLanguage = 'go' | 'python' | 'r'

export interface WorkbookScriptDetection {
  hasScripts: boolean
  languages: ScriptLanguage[]
}

const SCRIPT_LANG_ORDER: readonly ScriptLanguage[] = ['go', 'python', 'r']

function scriptLanguageOf(fnName: string): ScriptLanguage | null {
  const upper = normalizeFunctionName(fnName)
  if (upper === 'GO') return 'go'
  if (upper === 'PYTHON' || upper === 'PY') return 'python'
  if (upper === 'R') return 'r'
  return null
}

/**
 * Inspects a single cell input and returns which script languages (=GO,
 * =PYTHON/=PY, =R) it invokes. Ignores string literals and plain text.
 */
export function detectFormulaScripts(raw: string): ScriptLanguage[] {
  if (!raw || !isFormula(raw)) return []
  const found = new Set<ScriptLanguage>()
  const body = raw.slice(1)
  try {
    const tokens = tokenize(body)
    for (let i = 0; i < tokens.length - 1; i++) {
      if (tokens[i].kind === 'ident' && tokens[i + 1].kind === 'lparen') {
        const lang = scriptLanguageOf(tokens[i].text)
        if (lang) found.add(lang)
      }
    }
  } catch {
    // Fallback for in-progress formulas with an unterminated string/sheet quote.
    const stripped = body.replace(/"(?:""|[^"])*"/g, '""').replace(/'(?:''|[^'])*'/g, "''")
    const re = /(?:^|[^A-Za-z0-9_.$])((?:_xlfn\.(?:_?xlws\.)?)?(?:go|python|py|r))\s*\(/gi
    let m: RegExpExecArray | null
    while ((m = re.exec(stripped)) !== null) {
      const lang = scriptLanguageOf(m[1])
      if (lang) found.add(lang)
    }
  }
  return SCRIPT_LANG_ORDER.filter(lang => found.has(lang))
}

/**
 * Scans every sheet in a workbook and reports whether any cell contains a
 * script formula (=GO, =PYTHON, =PY, =R) and which languages are used.
 */
export function detectWorkbookScripts(
  workbook: { sheets?: ({ cells?: Record<string, string | undefined> | null } | null)[] | null } | null | undefined,
): WorkbookScriptDetection {
  const found = new Set<ScriptLanguage>()
  for (const sheet of workbook?.sheets ?? []) {
    if (!sheet?.cells) continue
    for (const raw of Object.values(sheet.cells)) {
      if (!raw || raw[0] !== '=') continue
      for (const lang of detectFormulaScripts(raw)) found.add(lang)
      if (found.size === SCRIPT_LANG_ORDER.length) break
    }
    if (found.size === SCRIPT_LANG_ORDER.length) break
  }
  const languages = SCRIPT_LANG_ORDER.filter(lang => found.has(lang))
  return { hasScripts: languages.length > 0, languages }
}

export interface ScriptValue {
  kind: string
  num?: number
  text?: string
  bool?: boolean
}

export interface ScriptResult {
  fingerprint?: string
  lang?: string
  value?: ScriptValue | null
  matrix?: (ScriptValue[] | null)[] | null
  error?: string
  stdout?: string
  runtimeMs?: number
}

export interface ScriptArg {
  scalar?: ScriptValue
  matrix?: ScriptValue[][]
  is1D?: boolean
}

export interface ScriptRequest {
  lang: string
  code: string
  sheet: string
  cell: string
  args: ScriptArg[]
  xlSnapshots: Record<string, ScriptArg>
  fingerprint: string
}

export type ScriptRunner = (req: ScriptRequest) => ScriptResult

// Pure synchronous SHA-256 over UTF-8 bytes so Go and TS fingerprints match byte-for-byte.
const SHA256_K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
])

const textEncoder = new TextEncoder()

function rotr(x: number, n: number): number {
  return (x >>> n) | (x << (32 - n))
}

export function sha256Hex(input: string): string {
  const bytes = textEncoder.encode(input)
  const bitLen = bytes.length * 8
  const padLen = ((bytes.length + 9 + 63) >> 6) << 6
  const buf = new Uint8Array(padLen)
  buf.set(bytes)
  buf[bytes.length] = 0x80
  const view = new DataView(buf.buffer)
  view.setUint32(padLen - 8, Math.floor(bitLen / 0x100000000), false)
  view.setUint32(padLen - 4, bitLen >>> 0, false)

  let h0 = 0x6a09e667
  let h1 = 0xbb67ae85
  let h2 = 0x3c6ef372
  let h3 = 0xa54ff53a
  let h4 = 0x510e527f
  let h5 = 0x9b05688c
  let h6 = 0x1f83d9ab
  let h7 = 0x5be0cd19
  const w = new Uint32Array(64)

  for (let offset = 0; offset < padLen; offset += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getUint32(offset + i * 4, false)
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3)
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10)
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0
    }
    let a = h0, b = h1, c = h2, d = h3, e = h4, f = h5, g = h6, h = h7
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)
      const ch = (e & f) ^ (~e & g)
      const temp1 = (h + S1 + ch + SHA256_K[i] + w[i]) >>> 0
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const temp2 = (S0 + maj) >>> 0
      h = g
      g = f
      f = e
      e = (d + temp1) >>> 0
      d = c
      c = b
      b = a
      a = (temp1 + temp2) >>> 0
    }
    h0 = (h0 + a) >>> 0
    h1 = (h1 + b) >>> 0
    h2 = (h2 + c) >>> 0
    h3 = (h3 + d) >>> 0
    h4 = (h4 + e) >>> 0
    h5 = (h5 + f) >>> 0
    h6 = (h6 + g) >>> 0
    h7 = (h7 + h) >>> 0
  }
  return [h0, h1, h2, h3, h4, h5, h6, h7].map(n => n.toString(16).padStart(8, '0')).join('')
}

const XL_REF_RE = /\bxl\s*\(\s*(?:"([^"]+)"|'([^']+)')\s*\)/g

export function extractXLRefs(code: string): string[] {
  const seen = new Set<string>()
  const refs: string[] = []
  XL_REF_RE.lastIndex = 0
  let m: RegExpExecArray | null
  while ((m = XL_REF_RE.exec(code)) !== null) {
    const ref = (m[1] || m[2] || '').trim()
    if (ref && !seen.has(ref)) {
      seen.add(ref)
      refs.push(ref)
    }
  }
  refs.sort()
  return refs
}

function canonicalString(s: string): string {
  let out = '"'
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (c === '\\') out += '\\\\'
    else if (c === '"') out += '\\"'
    else if (c === '\n') out += '\\n'
    else if (c === '\r') out += '\\r'
    else if (c === '\t') out += '\\t'
    else out += c
  }
  return out + '"'
}

export function buildScriptFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const {
    ERR, EMPTY, num, text, bool, error, scalar, fail, arity,
    round15, numberText, refRows, refCols, checkArrayBounds, arrayOperand,
  } = rt

  function toScriptValue(v: Value): ScriptValue {
    switch (v.kind) {
      case 'number': return { kind: 'number', num: round15(v.num) }
      case 'text': return { kind: 'text', text: v.text }
      case 'bool': return { kind: 'bool', bool: v.bool }
      case 'error': return { kind: 'error', text: v.text }
      default: return { kind: 'empty' }
    }
  }

  function fromScriptValue(sv: ScriptValue | null | undefined): Value {
    if (!sv) return EMPTY
    switch (sv.kind) {
      case 'number': {
        const n = sv.num ?? 0
        return Number.isFinite(n) ? num(round15(n)) : error(ERR.num)
      }
      case 'text': return text(sv.text ?? '')
      case 'bool': return bool(!!sv.bool)
      case 'error': {
        const t = sv.text ?? ''
        return isErrorValue(t) ? error(t.toUpperCase()) : error(ERR.parse)
      }
      default: return EMPTY
    }
  }

  function canonicalScriptValue(sv: ScriptValue): string {
    switch (sv.kind) {
      case 'number': return 'N:' + numberText(sv.num ?? 0)
      case 'text': return 'T:' + canonicalString(sv.text ?? '')
      case 'bool': return sv.bool ? 'B:1' : 'B:0'
      case 'error': return 'X:' + canonicalString((sv.text ?? '').toUpperCase())
      default: return 'E'
    }
  }

  function canonicalScriptArg(arg: ScriptArg): string {
    if (arg.scalar) return `S(${canonicalScriptValue(arg.scalar)})`
    const matrix = arg.matrix ?? []
    const rows = matrix.length
    const cols = rows > 0 ? matrix[0].length : 0
    const flat: string[] = []
    for (const row of matrix) {
      for (const cell of row) flat.push(canonicalScriptValue(cell))
    }
    return `M(${rows}x${cols}${arg.is1D ? ',1d' : ''}:[${flat.join(',')}])`
  }

  function computeFingerprint(
    lang: string,
    code: string,
    args: ScriptArg[],
    xlSnapshots: Record<string, ScriptArg>,
  ): string {
    const argsStr = args.map(canonicalScriptArg).join(',')
    const xlKeys = Object.keys(xlSnapshots).sort()
    const xlStr = xlKeys.map(k => `${canonicalString(k)}:${canonicalScriptArg(xlSnapshots[k])}`).join(',')
    const payload = `v1|lang=${lang}|code=${canonicalString(code)}|args=[${argsStr}]|xl={${xlStr}}`
    return 'v1:' + sha256Hex(payload)
  }

  function operandToScriptArg(e: Evaluator, op: Operand): ScriptArg | Value {
    if (op.lambda) return error(ERR.value)
    if (op.array) {
      if (op.array.rows === 1 && op.array.cols === 1) {
        return { scalar: toScriptValue(op.array.cells[0]) }
      }
      const matrix: ScriptValue[][] = new Array(op.array.rows)
      for (let r = 0; r < op.array.rows; r++) {
        const line: ScriptValue[] = new Array(op.array.cols)
        for (let c = 0; c < op.array.cols; c++) {
          line[c] = toScriptValue(op.array.cells[r * op.array.cols + c])
        }
        matrix[r] = line
      }
      return { matrix, is1D: op.array.rows === 1 || op.array.cols === 1 }
    }
    if (op.range) {
      if (!op.ref.empty && refRows(op.ref) === 1 && refCols(op.ref) === 1) {
        return { scalar: toScriptValue(e.at(op.ref, 0, 0)) }
      }
      const arr = e.rangeToArray(op.ref)
      if ('kind' in arr) return arr
      const matrix: ScriptValue[][] = new Array(arr.rows)
      for (let r = 0; r < arr.rows; r++) {
        const line: ScriptValue[] = new Array(arr.cols)
        for (let c = 0; c < arr.cols; c++) {
          line[c] = toScriptValue(arr.cells[r * arr.cols + c])
        }
        matrix[r] = line
      }
      return { matrix, is1D: arr.rows === 1 || arr.cols === 1 }
    }
    return { scalar: toScriptValue(op.value) }
  }

  function resolveXLRef(e: Evaluator, sheet: number, ref: string): ScriptArg | null {
    const trimmed = ref.trim()
    if (!trimmed) return null
    try {
      const parsed = parseFormula(trimmed)
      if (parsed.type !== 'ref' && parsed.type !== 'range' && parsed.type !== 'spillRef') return null
      const op = e.eval(sheet, parsed)
      const arg = operandToScriptArg(e, op)
      return 'kind' in arg ? null : arg
    } catch {
      return null
    }
  }

  function scriptResultToOperand(res: ScriptResult): Operand {
    if (res.error) {
      return isErrorValue(res.error) ? fail(res.error.toUpperCase()) : fail(ERR.parse)
    }
    if (res.matrix && res.matrix.length > 0) {
      const rows = res.matrix.length
      let cols = 0
      for (const row of res.matrix) {
        if (row && row.length > cols) cols = row.length
      }
      if (rows === 0 || cols === 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(rows, cols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(rows * cols)
      for (let r = 0; r < rows; r++) {
        const row = res.matrix[r] ?? []
        for (let c = 0; c < cols; c++) {
          cells[r * cols + c] = c < row.length ? fromScriptValue(row[c]) : EMPTY
        }
      }
      return arrayOperand(rows, cols, cells)
    }
    if (res.value) return scalar(fromScriptValue(res.value))
    return scalar(EMPTY)
  }

  function makeScriptFn(lang: string): Fn {
    return (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const codeVal = e.scalarOf(sheet, args[0])
      if (codeVal.kind === 'error') return scalar(codeVal)
      if (codeVal.kind !== 'text') return fail(ERR.value)
      const code = codeVal.text
      if (!code.trim()) return fail(ERR.value)

      const evalArgs: ScriptArg[] = []
      for (let i = 1; i < args.length; i++) {
        const op = e.eval(sheet, args[i])
        const arg = operandToScriptArg(e, op)
        if ('kind' in arg) return scalar(arg)
        evalArgs.push(arg)
      }

      const xlSnapshots: Record<string, ScriptArg> = {}
      for (const ref of extractXLRefs(code)) {
        const snap = resolveXLRef(e, sheet, ref)
        if (snap) xlSnapshots[ref] = snap
      }

      const fp = computeFingerprint(lang, code, evalArgs, xlSnapshots)
      const sheetName = e.sheetName(sheet)
      const curCell = e.hasEvalCell() ? cellRef(e.evalCell()) : ''
      const cellCacheKey = curCell ? (sheetName ? `${sheetName}!${curCell}` : curCell) : ''

      const cache = e.getScriptCache()
      const runner = e.getScriptRunner()

      if (runner) {
        if (cache) {
          const hit = cache[fp]
          if (hit && (!hit.fingerprint || hit.fingerprint === fp)) {
            return scriptResultToOperand(hit)
          }
        }
        const res = runner({
          lang,
          code,
          sheet: sheetName,
          cell: curCell,
          args: evalArgs,
          xlSnapshots,
          fingerprint: fp,
        })
        res.fingerprint = fp
        if (!res.lang) res.lang = lang
        if (cache) cache[fp] = res
        return scriptResultToOperand(res)
      }

      if (cache) {
        const byFp = cache[fp]
        if (byFp && (!byFp.fingerprint || byFp.fingerprint === fp)) {
          return scriptResultToOperand(byFp)
        }
        if (cellCacheKey) {
          const byCell = cache[cellCacheKey]
          if (byCell && (!byCell.fingerprint || byCell.fingerprint === fp)) {
            return scriptResultToOperand(byCell)
          }
        }
        if (curCell && sheet === 0) {
          const byLocal = cache[curCell]
          if (byLocal && (!byLocal.fingerprint || byLocal.fingerprint === fp)) {
            return scriptResultToOperand(byLocal)
          }
        }
      }

      return fail(ERR.blocked)
    }
  }

  return {
    GO: makeScriptFn('go'),
    PYTHON: makeScriptFn('python'),
    PY: makeScriptFn('python'),
    R: makeScriptFn('r'),
  }
}
