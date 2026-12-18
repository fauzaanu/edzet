import type { AnalysisResult, AnalysisVisualRequest } from '../../../bindings/edzet/internal/app/models'
import type { AnalysisVisual } from '../../../bindings/edzet/internal/spreadsheets/models'

type Column = (number | null)[]

export type VisualGroup = {
  key: string
  label: string
  group: string[]
  index: number
}

export type VisualPanelState = {
  groupKey: string
  index: number
  data?: AnalysisVisual
  loading: boolean
  loaded: number
  total: number
  error: string
}

export type VisualPageFetcher = (
  request: AnalysisVisualRequest,
) => Promise<AnalysisResult> & { cancel?: () => unknown }

export type LoadVisualOptions = {
  expectedGroup?: string[] | null
  isCancelled?: () => boolean
  onOperation?: (operation: { cancel?: () => unknown } | undefined) => void
  onProgress?: (loaded: number, total: number) => void
}

export function visualGroupKey(group?: string[] | null): string {
  return group?.length ? JSON.stringify(group) : ''
}

export function visualGroupLabel(group?: string[] | null, fields?: string[] | null): string {
  if (!group?.length) return 'All rows'
  const path = group.map(v => v === 'empty:' ? '(Blank)' : v).join(' / ')
  return group.length < (fields?.length ?? 0) && group.at(-1) !== '(Other)' ? path + ' · Subtotal' : path
}

/** Extract distinct groups visible on the current result page with representative absolute indices. */
export function visualGroups(result: AnalysisResult): VisualGroup[] {
  const { spec, total, offset, results } = result
  if (spec.method !== 'summary' && spec.method !== 'correlation') return []
  if (!Number.isSafeInteger(total) || total <= 0) return []
  if (!spec.groups?.length) {
    return [{ key: '', label: 'All rows', group: [], index: 0 }]
  }
  const seen = new Set<string>()
  const groups: VisualGroup[] = []
  for (let i = 0; i < (results?.length ?? 0); i++) {
    const group = results![i].group ?? []
    const key = visualGroupKey(group)
    if (seen.has(key)) continue
    seen.add(key)
    groups.push({
      key,
      label: visualGroupLabel(group, spec.groups),
      group: [...group],
      index: offset + i,
    })
  }
  return groups
}

/** Compute the results page offset and absolute resultIndex for drilling into a correlation pair. */
export function visualDrillPage(index: number, limit = 20): { offset: number; resultIndex: number } {
  if (!Number.isSafeInteger(index) || index < 0) {
    throw new Error('Selected pair index is invalid.')
  }
  if (!Number.isSafeInteger(limit) || limit < 1) {
    throw new Error('Analysis page limit is invalid.')
  }
  return { offset: Math.floor(index / limit) * limit, resultIndex: index }
}

function isVisualNumber(value: unknown): value is number | null {
  return value === null || (typeof value === 'number' && Number.isFinite(value))
}

function equalStrings(a: readonly string[] | null | undefined, b: readonly string[] | null | undefined): boolean {
  const left = a ?? []
  const right = b ?? []
  return left.length === right.length && left.every((value, i) => value === right[i])
}

/**
 * Validate and merge one sequential ReadAnalysisVisual page pinned strictly to
 * base.id, base.sheet, base.version, base.previewHash, and expected offset.
 */
export function mergeVisualPage(
  base: AnalysisResult,
  page: AnalysisResult,
  merged?: AnalysisVisual,
  expectedGroup?: string[] | null,
): AnalysisVisual {
  const expectedOffset = merged ? (merged.sourceRows?.length ?? 0) : 0
  if (!base.previewHash || page.previewHash !== base.previewHash || page.version !== base.version ||
    page.id !== base.id || page.sheet !== base.sheet) {
    throw new Error('The analysis or source changed. Preview again.')
  }
  const visual = page.visual
  if (!visual || visual.offset !== expectedOffset) {
    throw new Error('The chart page is out of order. Preview again.')
  }
  const { profile, spec } = base
  if (!Number.isSafeInteger(visual.total) || visual.total < 1 || visual.total > profile.rows) {
    throw new Error('The chart total does not match this analysis.')
  }
  if (merged && visual.total !== merged.total) {
    throw new Error('The chart total changed between pages. Preview again.')
  }
  const actualGroup = visual.group ?? []
  const expectedGroupLen = spec.groups?.length ?? 0
  if (!Array.isArray(actualGroup) || actualGroup.length !== expectedGroupLen ||
    actualGroup.some(item => typeof item !== 'string')) {
    throw new Error('The chart group does not match this analysis.')
  }
  if (expectedGroup != null && visualGroupKey(actualGroup) !== visualGroupKey(expectedGroup)) {
    throw new Error('The chart page belongs to a different group.')
  }
  if (merged && visualGroupKey(actualGroup) !== visualGroupKey(merged.group)) {
    throw new Error('The chart group changed between pages. Preview again.')
  }
  const expectedFields = merged?.fields ?? spec.values ?? []
  if (!Array.isArray(visual.fields) || !visual.fields.length || !equalStrings(visual.fields, expectedFields)) {
    throw new Error('The chart fields do not match this analysis.')
  }
  const sourceRows = visual.sourceRows
  if (!Array.isArray(sourceRows) || sourceRows.length === 0) {
    throw new Error('The chart page returned no source rows.')
  }
  if (expectedOffset + sourceRows.length > visual.total) {
    throw new Error('The chart page exceeded the expected row count.')
  }
  const firstRow = profile.firstRow
  const lastRowExclusive = firstRow + profile.rows
  let prevRow = merged?.sourceRows?.at(-1) ?? -Infinity
  for (const row of sourceRows) {
    if (!Number.isSafeInteger(row) || row < firstRow || row >= lastRowExclusive || row <= prevRow) {
      throw new Error('The chart source rows are out of range or out of order.')
    }
    prevRow = row
  }
  if (!Array.isArray(visual.values) || visual.values.length !== visual.fields.length) {
    throw new Error('The chart values do not match the fields.')
  }
  const pageVectors: Column[] = []
  for (const vector of visual.values) {
    if (!Array.isArray(vector) || vector.length !== sourceRows.length || !vector.every(isVisualNumber)) {
      throw new Error('The chart column vectors do not match the source rows.')
    }
    pageVectors.push(vector)
  }
  const expectsWeights = Boolean(spec.weight) || (merged?.weights != null)
  let nextWeights: Column | undefined
  if (expectsWeights) {
    if (!Array.isArray(visual.weights) || visual.weights.length !== sourceRows.length || !visual.weights.every(isVisualNumber)) {
      throw new Error('The chart weights do not match the source rows.')
    }
    nextWeights = merged?.weights ? [...merged.weights, ...visual.weights] : [...visual.weights]
  } else if (visual.weights != null) {
    throw new Error('Unexpected chart weights.')
  }

  let pairs = merged?.pairs ?? undefined
  let pairIndices = merged?.pairIndices ?? undefined
  if (!merged) {
    if (visual.pairs != null || visual.pairIndices != null) {
      if (!Array.isArray(visual.pairs) || !Array.isArray(visual.pairIndices) ||
        visual.pairs.length !== visual.pairIndices.length ||
        visual.pairIndices.some(idx => !Number.isSafeInteger(idx) || idx < 0 || idx >= base.total)) {
        throw new Error('The correlation pair indices do not match this analysis.')
      }
      pairs = visual.pairs
      pairIndices = visual.pairIndices
    }
  }

  const nextValues = pageVectors.map((vector, i) =>
    merged?.values?.[i] ? [...merged.values[i]!, ...vector] : [...vector],
  )
  return {
    group: actualGroup.length ? [...actualGroup] : undefined,
    fields: [...visual.fields],
    sourceRows: merged?.sourceRows ? [...merged.sourceRows, ...sourceRows] : [...sourceRows],
    values: nextValues,
    weights: nextWeights,
    pairs,
    pairIndices,
    total: visual.total,
    offset: 0,
  }
}

/** Sequentially fetch, validate, and merge all ReadAnalysisVisual pages for one group. */
export async function loadAnalysisVisual(
  base: AnalysisResult,
  index: number,
  fetchPage: VisualPageFetcher,
  options: LoadVisualOptions = {},
): Promise<AnalysisVisual | undefined> {
  if (base.spec.method !== 'summary' && base.spec.method !== 'correlation') {
    throw new Error('Charts require a summary or correlation analysis.')
  }
  if (!Number.isSafeInteger(index) || index < 0 || index >= base.total) {
    throw new Error('Selected group is outside this analysis.')
  }
  let merged: AnalysisVisual | undefined
  let offset = 0
  while (true) {
    if (options.isCancelled?.()) return undefined
    const op = fetchPage({
      id: base.id,
      sheet: base.sheet,
      version: base.version,
      spec: base.spec,
      previewHash: base.previewHash,
      index,
      offset,
    })
    options.onOperation?.(op)
    let page: AnalysisResult
    try {
      page = await op
    } finally {
      options.onOperation?.(undefined)
    }
    if (options.isCancelled?.()) return undefined
    merged = mergeVisualPage(base, page, merged, options.expectedGroup)
    offset = merged.sourceRows?.length ?? 0
    options.onProgress?.(offset, merged.total)
    if (offset >= merged.total) return merged
  }
}

// Match distributionstats.Population.include. Missing data takes priority over zero weight.
export function matrixColumn(values: Column, weights?: Column | null) {
  let min = Infinity, max = -Infinity, count = 0, missing = 0, frequency = 0
  const positions = values.map((v, i) => {
    const weight = weights ? weights[i] : 1
    if (v == null || weight == null) {
      missing++
      return null
    }
    if (!weight) return null
    count++
    frequency += weight
    min = Math.min(min, v)
    max = Math.max(max, v)
    return v
  })
  const bins = Array<number>(!count ? 0 : min === max ? 1 : 10).fill(0)
  const span = max - min
  positions.forEach((v, i) => {
    if (v == null) return
    // Avoid overflow when finite endpoints are near opposite floating-point limits.
    const x = min === max ? 0.5 : Number.isFinite(span)
      ? (v - min) / span : (v / 2 - min / 2) / (max / 2 - min / 2)
    positions[i] = x
    bins[Math.min(bins.length - 1, Math.floor(x * bins.length))] += weights?.[i] ?? 1
  })
  return { min: count ? min : null, max: count ? max : null, count, frequency, missing, positions, bins }
}

export function matrixPair(input: AnalysisVisual, x: string, y: string, metric: string) {
  const i = input.pairs?.findIndex(p => p.metric === metric &&
    ((p.field === x && p.other === y) || (p.field === y && p.other === x))) ?? -1
  return { pair: input.pairs?.[i], index: input.pairIndices?.[i] }
}

export function scatterPoints(x: (number | null)[], y: (number | null)[], draw?: (x: number, y: number) => void) {
  let count = 0
  for (let i = 0; i < x.length; i++) {
    const a = x[i], b = y[i]
    if (a == null || b == null) continue
    draw?.(a, b)
    count++
  }
  return count
}
