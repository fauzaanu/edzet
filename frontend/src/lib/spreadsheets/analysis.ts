import type { AnalysisSpec, Sheet } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { AnalysisResult } from '../../../bindings/edzet/internal/app/models'
import { columnIndex, columnName, parseRange, rangeCols, rangeRef, rangeRows, type Range } from './refs'

export type { AnalysisResult, AnalysisSpec }
export const maxRecipes = 64
export const methods = { summary: 'Summary', correlation: 'Correlation', regression: 'Linear regression', pivot: 'Pivot table' }
export const measures = { sum: 'Sum', count: 'Count', mean: 'Mean', min: 'Minimum', max: 'Maximum' }
const metrics: Record<string, string> = {
  intercept: 'Intercept', interceptSE: 'Intercept standard error', interceptT: 'Intercept t', interceptP: 'Intercept p',
  interceptLogP: 'Intercept ln(p)', interceptLower95: 'Intercept lower 95%', interceptUpper95: 'Intercept upper 95%',
  slope: 'Slope', slopeSE: 'Slope standard error', slopeT: 'Slope t', slopeP: 'Slope p', slopeLogP: 'Slope ln(p)',
  slopeLower95: 'Slope lower 95%', slopeUpper95: 'Slope upper 95%', residualDF: 'Residual degrees of freedom',
  residualSE: 'Residual standard error', rSquared: 'R²', adjustedRSquared: 'Adjusted R²', fStatistic: 'F statistic', fP: 'F test p',
  ...measures, varianceSample: 'Sample variance', variancePopulation: 'Population variance',
  median: 'Median', mad: 'Scaled MAD', iqr: 'IQR', percentile: 'Percentile', missing: 'Missing',
  frequency: 'Total frequency', zeroWeight: 'Zero weight', covariance: 'Sample covariance',
  pearson: 'Pearson r', spearman: 'Spearman ρ', kendall: 'Kendall τ-b',
}

export function metricLabel(metric: string) {
  return Object.hasOwn(metrics, metric) ? metrics[metric] : metric
}

const statuses: Record<string, string> = {
  rankDeficient: 'Constant X', insufficientDF: 'No residual degrees of freedom', constantOutcome: 'Constant Y',
  perfectFit: 'Perfect fit', leverageOne: 'Unit leverage',
}

export function statusLabel(status: string) {
  return Object.hasOwn(statuses, status) ? statuses[status] : status.replaceAll('_', ' ')
}

export function supported(spec: AnalysisSpec) {
  return spec.schema === 1 && (!spec.engine || spec.engine === 'edzet-stats/1') && Object.hasOwn(methods, spec.method)
}

export function newRecipe(range: Range): AnalysisSpec {
  return { schema: 1, id: crypto.randomUUID(), method: 'summary', range: rangeRef(range), headers: 'auto',
    values: [columnName(range.end.col)], groups: [], quantile: 0.5 }
}

/** Keep method-specific controls when switching back, but never send them to a different analysis. */
export function analysisSpec(draft: AnalysisSpec): AnalysisSpec {
  const { schema, id, method, headers, groups, values, extra } = draft
  const range = parseRange(draft.range)
  const spec: AnalysisSpec = { schema, id, method, headers: headers || 'auto', groups, values, extra,
    range: range ? rangeRef(range) : draft.range }
  if (method === 'summary') {
    spec.weight = draft.weight || undefined
    spec.quantile = draft.quantile ?? 0.5
  } else if (method === 'pivot') {
    const fields = [...(groups ?? []), ...(draft.columns ?? [])]
    spec.dateBins = Object.fromEntries(Object.entries(draft.dateBins ?? {}).filter(([field, bin]) => fields.includes(field) && bin))
    spec.columns = draft.columns
    spec.measures = draft.measures ?? ['sum']
    spec.totals = draft.totals
    spec.showAs = draft.showAs || 'value'
    spec.top = draft.top || undefined
    spec.sort = draft.sort || 'source'
    spec.calculations = draft.calculations
  }
  return spec
}

export function analysisProblem(spec: AnalysisSpec) {
  const range = parseRange(spec.range)
  if (!range) return 'Enter one range on this sheet, such as A1:D20.'
  if (rangeRows(range) * rangeCols(range) > 100_000) return 'Choose a range with at most 100,000 cells.'
  if (spec.headers === 'first' && rangeRows(range) === 1) return 'Include data below the header.'
  if (spec.method === 'regression' && (spec.values?.length !== 2 || !spec.values.every(Boolean))) return 'Choose exactly one predictor X and one outcome Y.'
  if (!spec.values?.length) return 'Choose a value field.'
  if (spec.method === 'correlation' && spec.values.length < 2) return 'Choose at least two value fields.'
  const fields = [...spec.values, ...(spec.groups ?? []), ...(spec.columns ?? []), ...(spec.weight ? [spec.weight] : [])]
  if (new Set(fields).size !== fields.length) return 'Assign each field to only one role.'
  for (const calc of spec.calculations ?? []) fields.push(calc.left, calc.right)
  for (const field of fields) {
    const col = columnIndex(field)
    if (col < range.start.col || col > range.end.col) return 'Choose a field in this range instead of ' + field + '.'
  }
  if (spec.method === 'summary' && !((spec.quantile ?? 0) > 0 && (spec.quantile ?? 0) <= 1)) return 'Enter a quantile above 0 and at most 1.'
  if (spec.method === 'pivot') {
    if (!spec.groups?.length && (spec.top || spec.sort !== 'source' || spec.showAs === 'running')) return 'Choose a row field for sorting, top groups or running totals.'
    if (!spec.measures?.length) return 'Choose at least one measure.'
    if (spec.showAs !== 'value' && spec.measures.some(m => m !== 'sum' && m !== 'count')) return 'Use sum or count for percentages and running totals.'
    if (spec.top != null && (!Number.isSafeInteger(spec.top) || spec.top < 1 || spec.top > 1023)) return 'Choose 1–1,023 top groups.'
    if (spec.calculations?.some(c => !c.name.trim())) return 'Name each calculated field.'
  }
  return ''
}

/** Called inside one controller transaction. Never recreate a missing edit or overwrite a newer recipe. */
export function changeAnalysis(sheet: Sheet, initial?: AnalysisSpec, next?: AnalysisSpec) {
  if ((!initial && !next) || (initial && !supported(initial)) || (next && !supported(next))) return false
  const recipes = sheet.analyses ?? []
  if (!initial && recipes.length >= maxRecipes) return false
  const index = recipes.findIndex(r => r.id === (initial ?? next)!.id)
  if (initial ? index < 0 || JSON.stringify(recipes[index]) !== JSON.stringify(initial) : index >= 0) return false
  if (next && initial && next.id !== initial.id) return false
  if (!next) recipes.splice(index, 1)
  else if (initial) recipes[index] = structuredClone(next)
  else recipes.push(structuredClone(next))
  sheet.analyses = recipes
  return true
}

/** Match the engine's omitted defaults across requests and saved workbook round trips. */
export function recipeKey(spec: AnalysisSpec) {
  const normalized = analysisSpec(spec)
  const { groups, columns, dateBins, calculations, totals, extra: _extra, ...rest } = normalized
  return JSON.stringify({ ...rest, groups: groups ?? [], columns: columns ?? [], totals: !!totals,
    dateBins: Object.entries(dateBins ?? {}).sort(), calculations: calculations?.map(c => [c.name, c.left, c.op, c.right]) ?? [] })
}

export type AnalysisPage = { offset: number; resultIndex?: number; sourceOffset?: number }
export const analysisLimit = 20
export function validatePage(result: AnalysisResult, expected: AnalysisPage & {
  id: string; sheet: string; version: number; key: string; hash?: string
}) {
  const { spec, profile, sourceCount = 0 } = result
  if (result.id !== expected.id || result.sheet !== expected.sheet || result.version !== expected.version ||
    !supported(spec) || recipeKey(spec) !== expected.key || !result.previewHash || !profile.fingerprint ||
    spec.sourceVersion !== result.version || spec.sourceHash !== profile.fingerprint ||
    (expected.hash && expected.hash !== result.previewHash)) {
    throw new Error('The analysis or source changed. Preview again.')
  }
  if (result.offset !== expected.offset || result.total < result.offset ||
    result.results?.length !== Math.min(analysisLimit, result.total - result.offset)) {
    throw new Error('The result page is incomplete. Preview again.')
  }
  if (expected.resultIndex !== undefined) {
    const row = result.results[expected.resultIndex - result.offset]
    const sources = result.sourceRows ?? []
    if (!row || row.count !== sourceCount || sources.length !== Math.min(200, sourceCount - (expected.sourceOffset ?? 0)) ||
      sources.some(r => !Number.isSafeInteger(r) || r < profile.firstRow || r >= profile.firstRow + profile.rows)) {
      throw new Error('The source rows do not match this result. Preview again.')
    }
    if (spec.method === 'regression') {
      const diagnostics = result.diagnostics ?? []
      if (diagnostics.length !== sources.length || diagnostics.some((d, i) => d.row !== sources[i])) {
        throw new Error('The diagnostics do not match the source rows. Preview again.')
      }
    }
  }
}

export function numericFields(spec: AnalysisSpec) {
  return Array.from(new Set([...(spec.values ?? []), ...(spec.weight ? [spec.weight] : []),
    ...(spec.calculations ?? []).flatMap(c => [c.left, c.right])]))
}

export function groupLabel(values: string[] | null | undefined, fields: string[] | null | undefined) {
  if (!values?.length) return 'Grand total'
  const path = values.map(v => v === 'empty:' ? '(Blank)' : v).join(' / ')
  return values.length < (fields?.length ?? 0) && values.at(-1) !== '(Other)' ? path + ' · Subtotal' : path
}
