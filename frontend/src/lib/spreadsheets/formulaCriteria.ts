// Conditional aggregation, SUMPRODUCT, COUNTBLANK and SUBTOTAL functions.
// Mirrors internal/spreadsheets/functions_criteria.go.
import type { Criteria, Evaluator, Fn, FormulaRuntime, Node, Operand, RangeRef, Value } from './formula'
import type { Cell } from './refs'

type CondAggKind = 'avg' | 'min' | 'max'

function clipRange(r: RangeRef, rows: number, cols: number): RangeRef {
  return {
    sheet: r.sheet,
    empty: false,
    r: {
      start: r.r.start,
      end: { row: r.r.start.row + rows - 1, col: r.r.start.col + cols - 1 },
    },
  }
}

export function buildCriteriaFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, EMPTY, num, error, scalar, fail, isValue, arity, numberArg, parseCriteria, matches, refRows, refCols, round15, numberResult, tokenize, normalizeFunctionName } = rt

  function conditionalAggregate(e: Evaluator, target: RangeRef, tests: RangeRef[], conditions: Criteria[], kind: CondAggKind): Value {
    let rows = refRows(target)
    let cols = refCols(target)
    for (const test of tests) {
      rows = Math.min(rows, refRows(test))
      cols = Math.min(cols, refCols(test))
    }
    if (rows <= 0 || cols <= 0) return kind === 'avg' ? error(ERR.div0) : num(0)

    let driver = clipRange(target, rows, cols)
    let driverIdx = -1
    let bestCount = e.rangeEstimate(driver)
    for (let i = 0; i < tests.length; i++) {
      if (matches(conditions[i], EMPTY)) continue
      const cand = clipRange(tests[i], rows, cols)
      const est = e.rangeEstimate(cand)
      if (est < bestCount) {
        bestCount = est
        driver = cand
        driverIdx = i
      }
    }
    if (bestCount === 0) return kind === 'avg' ? error(ERR.div0) : num(0)

    let total = 0
    let count = 0
    let best = 0
    let failure: Value | null = null
    e.eachCell(driver, (cell: Cell, dv: Value) => {
      const row = cell.row - driver.r.start.row
      const col = cell.col - driver.r.start.col
      for (let i = 0; i < tests.length; i++) {
        const tv = i === driverIdx ? dv : e.at(tests[i], row, col)
        if (!matches(conditions[i], tv)) return true
      }
      const v = driverIdx < 0 ? dv : e.at(target, row, col)
      if (v.kind === 'error') { failure = v; return false }
      if (v.kind === 'number') {
        if (kind === 'avg') total += v.num
        else if (kind === 'min') { if (count === 0 || v.num < best) best = v.num }
        else { if (count === 0 || v.num > best) best = v.num }
        count++
      }
      return true
    })
    if (failure) return failure
    if (count === 0) return kind === 'avg' ? error(ERR.div0) : num(0)
    return kind === 'avg' ? numberResult(round15(total / count)) : num(best)
  }

  function conditionalAggIfs(kind: CondAggKind): Fn {
    return (e, sheet, args) => {
      if (args.length < 3 || args.length % 2 === 0) return fail(ERR.value)
      const target = e.rangeArg(sheet, args[0])
      if (isValue(target)) return scalar(target)
      const tests: RangeRef[] = []
      const conditions: Criteria[] = []
      for (let i = 1; i < args.length; i += 2) {
        const test = e.rangeArg(sheet, args[i])
        if (isValue(test)) return scalar(test)
        if (refRows(test) !== refRows(target) || refCols(test) !== refCols(target)) return fail(ERR.value)
        const cond = e.scalarOf(sheet, args[i + 1])
        if (cond.kind === 'error') return scalar(cond)
        tests.push(e.sparseRows(test))
        conditions.push(parseCriteria(cond))
      }
      return scalar(conditionalAggregate(e, e.sparseRows(target), tests, conditions, kind))
    }
  }

  function rawHasSubtotal(raw: string): boolean {
    if (raw.length <= 1 || raw[0] !== '=') return false
    if (!raw.toUpperCase().includes('SUBTOTAL')) return false
    let tokens
    try { tokens = tokenize(raw.slice(1)) } catch { return false }
    for (let i = 0; i < tokens.length - 1; i++) {
      if (tokens[i].kind === 'ident' && tokens[i + 1].kind === 'lparen' && normalizeFunctionName(tokens[i].text) === 'SUBTOTAL') {
        return true
      }
    }
    return false
  }

  function eachSubtotalCell(e: Evaluator, rng: RangeRef, ignoreHidden: boolean, fn: (v: Value) => boolean | void) {
    e.eachPopulatedCell(rng, (cell, raw) => {
      if (ignoreHidden && e.isRowHidden(rng.sheet, cell.row)) return true
      if (rawHasSubtotal(raw)) return true
      return fn(e.value(rng.sheet, cell))
    })
  }

  return {
    COUNTIFS: (e, sheet, args) => {
      if (args.length < 2 || args.length % 2 !== 0) return fail(ERR.value)
      const tests: RangeRef[] = []
      const conditions: Criteria[] = []
      let rows = 0
      let cols = 0
      for (let i = 0; i < args.length; i += 2) {
        const test = e.rangeArg(sheet, args[i])
        if (isValue(test)) return scalar(test)
        if (i === 0) {
          rows = refRows(test)
          cols = refCols(test)
        } else if (refRows(test) !== rows || refCols(test) !== cols) {
          return fail(ERR.value)
        }
        const condVal = e.scalarOf(sheet, args[i + 1])
        if (condVal.kind === 'error') return scalar(condVal)
        tests.push(test)
        conditions.push(parseCriteria(condVal))
      }
      if (rows <= 0 || cols <= 0) return scalar(num(0))

      let driverIdx = -1
      let bestCount = Number.POSITIVE_INFINITY
      let driver: RangeRef | null = null
      for (let i = 0; i < tests.length; i++) {
        if (matches(conditions[i], EMPTY)) continue
        const cand = clipRange(tests[i], rows, cols)
        const est = e.rangeEstimate(cand)
        if (est < bestCount) {
          bestCount = est
          driver = cand
          driverIdx = i
        }
      }

      if (driver && driverIdx >= 0) {
        if (bestCount === 0) return scalar(num(0))
        let count = 0
        e.eachCell(driver, (cell, dv) => {
          const row = cell.row - driver!.r.start.row
          const col = cell.col - driver!.r.start.col
          for (let i = 0; i < tests.length; i++) {
            const tv = i === driverIdx ? dv : e.at(tests[i], row, col)
            if (!matches(conditions[i], tv)) return true
          }
          count++
          return true
        })
        return scalar(num(count))
      }

      let total = rows * cols
      const seen = new Set<string>()
      for (const test of tests) {
        const clipped = clipRange(test, rows, cols)
        e.eachCell(clipped, cell => {
          const r = cell.row - clipped.r.start.row
          const c = cell.col - clipped.r.start.col
          const k = `${r}:${c}`
          if (seen.has(k)) return true
          seen.add(k)
          for (let i = 0; i < tests.length; i++) {
            if (!matches(conditions[i], e.at(tests[i], r, c))) {
              total--
              break
            }
          }
          return true
        })
      }
      return scalar(num(total))
    },

    AVERAGEIF: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      let test = e.rangeArg(sheet, args[0])
      if (isValue(test)) return scalar(test)
      const condition = e.scalarOf(sheet, args[1])
      if (condition.kind === 'error') return scalar(condition)
      let target: RangeRef = test
      if (args.length === 3) {
        const given = e.rangeArg(sheet, args[2])
        if (isValue(given)) return scalar(given)
        target = {
          sheet: given.sheet,
          empty: test.empty,
          r: {
            start: given.r.start,
            end: { row: given.r.start.row + refRows(test) - 1, col: given.r.start.col + refCols(test) - 1 },
          },
        }
      }
      test = e.sparseRows(test)
      target = e.sparseRows(target)
      return scalar(conditionalAggregate(e, target, [test], [parseCriteria(condition)], 'avg'))
    },

    AVERAGEIFS: conditionalAggIfs('avg'),
    MINIFS: conditionalAggIfs('min'),
    MAXIFS: conditionalAggIfs('max'),

    COUNTBLANK: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const rng = e.rangeArg(sheet, args[0])
      if (isValue(rng)) return scalar(rng)
      let count = refRows(rng) * refCols(rng)
      e.each(rng, v => {
        if (v.kind !== 'empty' && !(v.kind === 'text' && v.text === '')) count--
      })
      return scalar(num(count))
    },

    SUMPRODUCT: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const ops: Operand[] = []
      let rows = 0
      let cols = 0
      for (let i = 0; i < args.length; i++) {
        const op = e.eval(sheet, args[i])
        if (op.lambda) return fail(ERR.value)
        ops.push(op)
        const r = op.range ? refRows(op.ref) : op.array ? op.array.rows : 1
        const c = op.range ? refCols(op.ref) : op.array ? op.array.cols : 1
        if (i === 0) { rows = r; cols = c }
        else if (r !== rows || c !== cols) return fail(ERR.value)
      }
      if (rows <= 0 || cols <= 0) return scalar(num(0))

      const atOp = (op: Operand, r: number, c: number): Value => {
        if (op.range) return e.at(op.ref, r, c)
        if (op.array) return op.array.cells[r * op.array.cols + c]
        return op.lambda ? error(ERR.value) : op.value
      }

      if (rows * cols <= 4096) {
        let total = 0
        for (let r = 0; r < rows; r++) {
          for (let c = 0; c < cols; c++) {
            let prod = 1
            let zero = false
            for (let i = 0; i < ops.length; i++) {
              const v = atOp(ops[i], r, c)
              if (v.kind === 'error') return scalar(v)
              if (v.kind === 'number') prod *= v.num
              else zero = true
            }
            if (!zero) total += prod
          }
        }
        return scalar(numberResult(round15(total)))
      }

      let firstErr: Value | null = null
      let errRow = Number.POSITIVE_INFINITY
      let errCol = Number.POSITIVE_INFINITY
      let errArg = Number.POSITIVE_INFINITY
      let driverIdx = -1
      let bestEst = Number.POSITIVE_INFINITY
      for (let i = 0; i < ops.length; i++) {
        const op = ops[i]
        if (!op.range) {
          if (op.array) {
            for (let idx = 0; idx < op.array.cells.length; idx++) {
              const v = op.array.cells[idx]
              if (v.kind !== 'error') continue
              const r = Math.floor(idx / op.array.cols)
              const c = idx % op.array.cols
              if (r < errRow || (r === errRow && (c < errCol || (c === errCol && i < errArg)))) {
                firstErr = v
                errRow = r; errCol = c; errArg = i
              }
            }
          } else if (!op.lambda && op.value.kind === 'error' && (0 < errRow || (0 === errRow && (0 < errCol || (0 === errCol && i < errArg))))) {
            firstErr = op.value
            errRow = 0; errCol = 0; errArg = i
          }
          continue
        }
        const est = e.rangeEstimate(op.ref)
        if (est < bestEst) { bestEst = est; driverIdx = i }
        e.eachCell(op.ref, (cell, v) => {
          if (v.kind !== 'error') return true
          const r = cell.row - op.ref.r.start.row
          const c = cell.col - op.ref.r.start.col
          if (r < errRow || (r === errRow && (c < errCol || (c === errCol && i < errArg)))) {
            firstErr = v
            errRow = r; errCol = c; errArg = i
          }
          return true
        })
      }
      if (firstErr) return scalar(firstErr)
      if (driverIdx < 0 || bestEst === 0) return scalar(num(0))

      const driverOp = ops[driverIdx]
      if (!driverOp.range) return scalar(num(0))
      const driver = driverOp.ref
      let total = 0
      e.eachCell(driver, (cell, dv) => {
        if (dv.kind !== 'number') return true
        const r = cell.row - driver.r.start.row
        const c = cell.col - driver.r.start.col
        let prod = dv.num
        for (let i = 0; i < ops.length; i++) {
          if (i === driverIdx) continue
          const v = atOp(ops[i], r, c)
          if (v.kind !== 'number') return true
          prod *= v.num
        }
        total += prod
        return true
      })
      return scalar(numberResult(round15(total)))
    },

    SUBTOTAL: (e, sheet, args) => {
      if (!arity(args, 2, -1)) return fail(ERR.value)
      const codeF = numberArg(e, sheet, args[0])
      if (typeof codeF !== 'number') return scalar(codeF)
      const code = Math.trunc(codeF)
      let ignoreHidden = false
      let op = code
      if (code >= 101 && code <= 111) {
        ignoreHidden = true
        op = code - 100
      } else if (code < 1 || code > 11) {
        return fail(ERR.value)
      }

      const refs: RangeRef[] = []
      for (let i = 1; i < args.length; i++) {
        const rng = e.rangeArg(sheet, args[i])
        if (isValue(rng)) return scalar(rng)
        refs.push(rng)
      }

      if (op === 2 || op === 3) {
        let count = 0
        for (const rng of refs) {
          eachSubtotalCell(e, rng, ignoreHidden, v => {
            if (op === 2) { if (v.kind === 'number') count++ }
            else if (v.kind !== 'empty') count++
          })
        }
        return scalar(num(count))
      }

      const nums: number[] = []
      let cellErr: Value | null = null
      for (const rng of refs) {
        eachSubtotalCell(e, rng, ignoreHidden, v => {
          if (v.kind === 'error') { cellErr = v; return false }
          if (v.kind === 'number') nums.push(v.num)
          return true
        })
        if (cellErr) return scalar(cellErr)
      }

      const n = nums.length
      switch (op) {
        case 1: {
          if (n === 0) return fail(ERR.div0)
          let sum = 0
          for (const x of nums) sum += x
          return scalar(numberResult(round15(sum / n)))
        }
        case 4: {
          if (n === 0) return scalar(num(0))
          let best = nums[0]
          for (let i = 1; i < n; i++) if (nums[i] > best) best = nums[i]
          return scalar(num(best))
        }
        case 5: {
          if (n === 0) return scalar(num(0))
          let best = nums[0]
          for (let i = 1; i < n; i++) if (nums[i] < best) best = nums[i]
          return scalar(num(best))
        }
        case 6: {
          if (n === 0) return scalar(num(0))
          let prod = 1
          for (const x of nums) prod *= x
          return scalar(numberResult(round15(prod)))
        }
        case 9: {
          let sum = 0
          for (const x of nums) sum += x
          return scalar(numberResult(round15(sum)))
        }
        case 7:
        case 8:
        case 10:
        case 11: {
          const isSample = op === 7 || op === 10
          if ((isSample && n < 2) || (!isSample && n < 1)) return fail(ERR.div0)
          let sum = 0
          for (const x of nums) sum += x
          const mean = sum / n
          let ss = 0
          for (const x of nums) {
            const d = x - mean
            ss += d * d
          }
          const variance = ss / (isSample ? n - 1 : n)
          return scalar(numberResult(round15(op === 7 || op === 8 ? Math.sqrt(variance) : variance)))
        }
      }
      return fail(ERR.value)
    },
  }
}
