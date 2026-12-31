// Display formatting: number formats, conditional formatting and data
// validation. Number formats change only how a value shows; the stored input
// stays as typed. Digits always show as Western digits, also on RTL sheets.
import type { Conditional, Sheet, Style, Validation } from '../../../bindings/edzet/internal/spreadsheets/models'
import { EMPTY, compareValues, numberText, parseInput, parseNumber, serialDate, valueText, type Value } from './formula'
import { parseRange, rangeContains, type Cell, type Range } from './refs'

export type NumberFormat = 'general' | 'number' | 'percent' | 'currency' | 'date'

export const NUMBER_FORMATS: { value: NumberFormat; label: string }[] = [
  { value: 'general', label: 'General' },
  { value: 'number', label: 'Number' },
  { value: 'percent', label: 'Percent' },
  { value: 'currency', label: 'Currency' },
  { value: 'date', label: 'Date' },
]

export const CURRENCIES = ['MVR', 'USD']

function grouped(n: number, decimals: number): string {
  const fixed = Math.abs(n).toFixed(decimals)
  const [whole, fraction] = fixed.split('.')
  const digits = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  const sign = n < 0 && Number(fixed) !== 0 ? '-' : ''
  return sign + digits + (fraction ? '.' + fraction : '')
}

/** The currency symbol a style shows: "MVR " (the default), "$" for USD, or a custom symbol. */
export function currencySymbol(currency: string | undefined): string {
  const symbol = (currency ?? '').trim()
  switch (symbol.toUpperCase()) {
    case '': case 'MVR': return 'MVR '
    case 'USD': return '$'
  }
  return symbol + ' '
}

/** Formats a value with a cell style's number format. Matches NumberFormatCode in XLSX export. */
export function formatValue(value: Value, style?: Style | null): string {
  if (value.kind !== 'number' || !style?.format || style.format === 'general') return valueText(value)
  const decimals = Math.max(0, Math.min(10, style.decimals ?? 2))
  const n = value.num
  switch (style.format) {
    case 'number': return grouped(n, decimals)
    case 'percent': return grouped(n * 100, decimals).replaceAll(',', '') + '%'
    case 'currency': {
      const text = grouped(Math.abs(n), decimals)
      return (n < 0 && text.replace(/[0.,]/g, '') ? '-' : '') + currencySymbol(style.currency) + text
    }
    case 'date': return Number.isFinite(n) && n >= 1 && n < 2958466 ? serialDate(n) : numberText(n)
  }
  return valueText(value)
}

/** The default alignment: numbers to the end, text to the start, booleans and errors centred. */
export function defaultAlign(value: Value): 'start' | 'end' | 'center' {
  if (value.kind === 'number') return 'end'
  if (value.kind === 'bool' || value.kind === 'error') return 'center'
  return 'start'
}

// ---------------------------------------------------- conditional formatting

export type ConditionOp = 'gt' | 'lt' | 'between' | 'eq' | 'contains'

export const CONDITION_OPS: { value: ConditionOp; label: string }[] = [
  { value: 'gt', label: 'Greater than' },
  { value: 'lt', label: 'Less than' },
  { value: 'between', label: 'Between' },
  { value: 'eq', label: 'Equal to' },
  { value: 'contains', label: 'Text contains' },
]

/** Reports whether a value matches a conditional formatting rule. */
export function conditionMatches(rule: Pick<Conditional, 'op' | 'value' | 'value2'>, value: Value): boolean {
  if (value.kind === 'empty' || value.kind === 'error') return false
  if (rule.op === 'contains') {
    return !!rule.value && valueText(value).toLowerCase().includes(rule.value.toLowerCase())
  }
  const a = parseInput(rule.value)
  switch (rule.op) {
    case 'gt': return comparable(value, a) && compareValues(value, a) > 0
    case 'lt': return comparable(value, a) && compareValues(value, a) < 0
    case 'eq': return comparable(value, a) && compareValues(value, a) === 0
    case 'between': {
      const b = parseInput(rule.value2 ?? '')
      if (!comparable(value, a) || !comparable(value, b)) return false
      const [low, high] = compareValues(a, b) <= 0 ? [a, b] : [b, a]
      return compareValues(value, low) >= 0 && compareValues(value, high) <= 0
    }
  }
  return false
}

const comparable = (a: Value, b: Value) => b.kind !== 'empty' && b.kind !== 'error' && (a.kind === 'number') === (b.kind === 'number')

export interface CompiledConditional {
  range: Range
  op: string
  a: Value
  b?: Value
  low?: Value
  high?: Value
  lowerContains?: string
  style: Style
}

const compiledRuleCache = new WeakMap<Conditional[], CompiledConditional[]>()

/** Pre-parses conditional formatting rules once per rule list. */
export function compileConditionals(rules: Conditional[] | null | undefined): CompiledConditional[] {
  if (!rules?.length) return []
  const cached = compiledRuleCache.get(rules)
  if (cached) return cached
  const compiled: CompiledConditional[] = []
  for (const rule of rules) {
    const range = parseRange(rule.range)
    if (!range) continue
    const style = stripEmpty(rule.style)
    if (rule.op === 'contains') {
      compiled.push({ range, op: rule.op, a: EMPTY, lowerContains: rule.value ? rule.value.toLowerCase() : '', style })
      continue
    }
    const a = parseInput(rule.value)
    if (rule.op === 'between') {
      const b = parseInput(rule.value2 ?? '')
      const [low, high] = compareValues(a, b) <= 0 ? [a, b] : [b, a]
      compiled.push({ range, op: rule.op, a, b, low, high, style })
    } else {
      compiled.push({ range, op: rule.op, a, style })
    }
  }
  compiledRuleCache.set(rules, compiled)
  return compiled
}

export function compiledConditionMatches(rule: CompiledConditional, value: Value): boolean {
  if (value.kind === 'empty' || value.kind === 'error') return false
  if (rule.op === 'contains') {
    return !!rule.lowerContains && valueText(value).toLowerCase().includes(rule.lowerContains)
  }
  switch (rule.op) {
    case 'gt': return comparable(value, rule.a) && compareValues(value, rule.a) > 0
    case 'lt': return comparable(value, rule.a) && compareValues(value, rule.a) < 0
    case 'eq': return comparable(value, rule.a) && compareValues(value, rule.a) === 0
    case 'between': {
      if (!rule.b || !rule.low || !rule.high || !comparable(value, rule.a) || !comparable(value, rule.b)) return false
      return compareValues(value, rule.low) >= 0 && compareValues(value, rule.high) <= 0
    }
  }
  return false
}

/** The style of a cell with the first matching conditional rule laid over it. */
export function effectiveStyle(
  sheet: Sheet,
  cell: Cell,
  ref: string,
  value: Value,
  compiled?: CompiledConditional[],
): Style | undefined {
  const base = sheet.styles?.[ref]
  const rules = compiled ?? compileConditionals(sheet.conditional)
  for (let i = 0; i < rules.length; i++) {
    const rule = rules[i]
    if (!rangeContains(rule.range, cell)) continue
    if (compiledConditionMatches(rule, value)) return base ? { ...base, ...rule.style } : rule.style
  }
  return base
}

function stripEmpty(style: Style): Style {
  return Object.fromEntries(Object.entries(style ?? {}).filter(([key, v]) =>
    v !== undefined && v !== null && v !== '' && (v !== false || key === 'wrap')
  )) as Style
}

// ---------------------------------------------------------- data validation

export type ValidationType = 'list' | 'number' | 'date'

/** The validation rule that covers a cell, if any. */
export function validationFor(sheet: Sheet, cell: Cell): Validation | undefined {
  return (sheet.validation ?? []).find(rule => {
    const range = parseRange(rule.range)
    return !!range && rangeContains(range, cell)
  })
}

/** Checks raw input against a rule. Returns a message, or null when it is allowed. Empty input clears. */
export function validateInput(rule: Validation | undefined, raw: string): string | null {
  if (!rule || raw === '' || raw.startsWith('=')) return null
  switch (rule.type) {
    case 'list': {
      const values = rule.values ?? []
      return values.some(v => v === raw || v.toLowerCase() === raw.toLowerCase()) ? null : 'Choose one of: ' + values.join(', ')
    }
    case 'number': case 'date': {
      const n = parseNumber(raw)
      const label = rule.type === 'date' ? 'a date (YYYY-MM-DD)' : 'a number'
      if (n === null || (rule.type === 'date' && !/^\d{4}-\d{2}-\d{2}$/.test(raw.trim()))) return 'Enter ' + label
      const min = rule.min ? parseNumber(rule.min) : null
      const max = rule.max ? parseNumber(rule.max) : null
      if (min !== null && n < min) return `Enter ${label} of at least ${rule.min}`
      if (max !== null && n > max) return `Enter ${label} of at most ${rule.max}`
      return null
    }
  }
  return null
}

// --------------------------------------------------------------------- css

const BORDER_WIDTH: Record<string, string> = { thin: '1px solid', medium: '2px solid', dashed: '1px dashed' }

export function wrapsText(style?: Style): boolean {
  return style?.wrap !== false
}

/** Inline CSS for a cell style. In an RTL sheet, left and right borders swap with the layout. */
export function styleCss(style: Style | undefined, rtl: boolean): string {
  if (!style) return ''
  const css: string[] = []
  if (style.bold) css.push('font-weight:700')
  if (style.italic) css.push('font-style:italic')
  if (style.underline) css.push('text-decoration:underline')
  if (style.color && safeColor(style.color)) css.push('color:' + style.color)
  if (style.fill && safeColor(style.fill)) css.push('background:' + style.fill)
  const border = style.border
  if (border) {
    const side = (name: 'top' | 'right' | 'bottom' | 'left', value?: string) => {
      if (value && BORDER_WIDTH[value]) css.push(`border-${name}:${BORDER_WIDTH[value]} var(--sheet-border-strong)`)
    }
    side('top', border.top)
    side('bottom', border.bottom)
    side(rtl ? 'right' : 'left', border.left)
    side(rtl ? 'left' : 'right', border.right)
  }
  return css.join(';')
}

/** Accepts hex and simple named colours only, so style text cannot inject CSS. */
export function safeColor(color: string): boolean {
  return /^#[0-9a-fA-F]{3,8}$/.test(color) || /^[a-zA-Z]{3,20}$/.test(color)
}

/** Text alignment as a logical CSS value; "left" and "right" follow the sheet direction. */
export function alignCss(style: Style | undefined, value: Value): string {
  const align = style?.align
  if (align === 'center') return 'center'
  if (align === 'left') return 'left'
  if (align === 'right') return 'right'
  const fallback = defaultAlign(value)
  return fallback === 'end' ? 'end' : fallback === 'center' ? 'center' : 'start'
}

export type BorderPreset = 'all' | 'outer' | 'none'
export type BorderLine = 'thin' | 'medium' | 'dashed'

/** The border a cell gets from a preset applied to a selection rectangle. */
export function presetBorder(preset: BorderPreset, line: BorderLine, cell: Cell, range: { start: Cell; end: Cell }): Style['border'] {
  if (preset === 'none') return undefined
  if (preset === 'all') return { top: line, right: line, bottom: line, left: line }
  const border: NonNullable<Style['border']> = {}
  if (cell.row === range.start.row) border.top = line
  if (cell.row === range.end.row) border.bottom = line
  if (cell.col === range.start.col) border.left = line
  if (cell.col === range.end.col) border.right = line
  return Object.keys(border).length ? border : undefined
}
