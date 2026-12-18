// Chart bindings mirror the Go preview engine. Live edits use the grid evaluator.
import { radarPlot, type RadarPlot } from './chartRadar'
import { marketPlot, type MarketOptions, type MarketPlot } from './chartMarket'
import { buildLocalGraphPlot, isGraphChart, type GraphNodeTableSource, type GraphOptions, type GraphPlot } from './chartGraph'
import { buildLocalMapPlot, isMapChart, type MapOptions, type MapPlot } from './chartMap'
import { buildLocalHierarchyPlot, isHierarchyChart, type HierarchyOptions, type HierarchyPlot, type HierarchySummary } from './chartHierarchy'
import { stagePlot } from './chartStages'
import type { Stage } from '../../../bindings/edzet/internal/spreadsheets/models'
import { distributionPlot, type DistributionOptions, type DistributionPlot } from './chartDistribution'
import { sheetIndex } from '../ai/itemFocus'
import { supportsElapsed } from './chartElapsed'
import { chartCellLimit, chartCellRef, chartRangeRef, extendChartRange, type ChartRange } from './chartSource'
import type { SheetController } from './controller.svelte'
import { isFormula, numberText, serialDate, valueText, type Value } from './formula'
import { columnName, rangeCols, rangeRows } from './refs'

import { CHART_TYPES, type ChartType } from './chartRegistry'
export { CHART_TYPES, type ChartType }
export type Headers = 'auto' | 'first' | 'none'

export const reasons = {
  blank: 'blank', formulaEmpty: 'empty formula result', error: 'error',
  boolean: 'boolean', text: 'text', unusedSeries: 'outside first series',
}
type Reason = keyof typeof reasons
interface ChartDisplay {
  radar?: string
  market?: MarketOptions | null
  graph?: GraphOptions | null
  graphNodeSource?: GraphNodeTableSource | null
  map?: MapOptions | null
  hierarchy?: HierarchyOptions | null
  sheetNames?: readonly string[]
  subtotals?: string[] | null
  distribution?: DistributionOptions | null
  extend?: boolean
  orientation?: string
  sourceSheet?: string
  spacing?: string
  hideMarkers?: boolean
}
export interface ChartData {
  radar?: RadarPlot
  market?: MarketPlot
  graph?: GraphPlot
  map?: MapPlot
  hierarchy?: HierarchyPlot
  categoryColumn?: string
  categoryGaps?: (string | undefined)[]
  stages?: Stage[]
  distribution?: DistributionPlot
  options?: DistributionOptions
  seedRange?: string
  effectiveRange?: string
  rowSeries?: boolean
  sourceSheet?: string
  sheetName?: string
  filtered?: boolean
  elapsed?: number[]
  hideMarkers?: boolean
  labels: string[]
  series: { name: string; column: string; values: (number | null)[]; gaps: (Reason | undefined)[] }[]
  header: boolean
  firstRow: number
  included: number
  excluded: Partial<Record<Reason, number>>
  problem: string
  total: number
  legacyReview: string
}

/** The sheet has already changed. Match IDs as data, never as selectors. */
export function revealChart(panel: HTMLElement | undefined, id: string) {
  const cards = panel?.querySelectorAll<HTMLElement>('[data-chart-id]')
  Array.from(cards ?? []).find(card => card.dataset.chartId === id)?.scrollIntoView({ block: 'nearest' })
}

export function circular(type: ChartType) {
  return type === 'pie' || type === 'doughnut'
}

export function chartType(type: string): ChartType | undefined {
  return type === 'bar' ? 'column' : CHART_TYPES.find(item => item.value === type)?.value
}

/** A missing named source is broken. Never read the owner's cells as a fallback. */
export function chartSheetIndex(ctl: SheetController, sourceSheet?: string) {
  return sourceSheet ? sheetIndex({ sheet: sourceSheet }, ctl.sheets.map(sheet => sheet.name)) : ctl.sheetIndex
}

export function liveChart(ctl: SheetController, range: ChartRange, headers: string | undefined, type: ChartType, legacy = false, display: ChartDisplay = {}) {
  const index = chartSheetIndex(ctl, display.sourceSheet)
  if (index === null) return null
  const raw = (row: number, col: number) => ctl.raw({ row, col }, index)
  const effective = display.extend ? extendChartRange(range, display.orientation === 'rows', raw) : range
  let nextDisplay = display
  if (isGraphChart(type)) {
    const sheetNames = ctl.sheets.map(s => s.name)
    let graphNodeSource: GraphNodeTableSource | null = null
    const nodeSheet = display.graph?.nodeSheet?.trim()
    const nodeIndex = nodeSheet ? chartSheetIndex(ctl, nodeSheet) : index
    if (display.graph?.nodeRange?.trim() && nodeIndex !== null) {
      graphNodeSource = {
        sheetName: ctl.sheets[nodeIndex].name,
        explicitSheet: !!nodeSheet,
        value: (row: number, col: number) => ctl.value({ row, col }, nodeIndex),
        formula: (row: number, col: number) => isFormula(ctl.raw({ row, col }, nodeIndex)),
      }
    }
    nextDisplay = { ...display, graphNodeSource, sheetNames }
  }
  const data = chartData(effective, (row, col) => ctl.value({ row, col }, index),
    headers === 'first' || headers === 'none' ? headers : 'auto', type, legacy,
    (row, col) => isFormula(raw(row, col)), nextDisplay)
  if (display.extend) {
    data.seedRange = chartRangeRef(range)
    if (effective !== range && rangeRows(effective) * (effective.columns?.length ?? rangeCols(effective)) > chartCellLimit) {
      data.problem = 'Automatic growth exceeds 100,000 cells. Turn it off or shorten the table.'
    } else {
      data.effectiveRange = chartRangeRef(effective)
    }
  }
  data.sheetName = ctl.sheets[index].name
  if (display.sourceSheet) data.sourceSheet = data.sheetName
  data.filtered = index === ctl.sheetIndex ? !!ctl.hiddenRows.size : !!ctl.filters[index]
  return data
}

export function chartData(physical: ChartRange, value: (row: number, col: number) => Value,
  headers: Headers = 'auto', type: ChartType = 'column', legacy = false,
  formula?: (row: number, col: number) => boolean, display: ChartDisplay = {}): ChartData {
  // Transpose the logical coordinates only. Formula reads and diagnostics
  // continue to use physical cells, including on a different source sheet.
  const rowSeries = display.orientation === 'rows'
  const range: ChartRange = rowSeries ? {
    start: { row: physical.start.col, col: physical.start.row },
    end: { row: physical.end.col, col: physical.end.row },
  } : physical
  const rows = rangeRows(range)
  const cols = range.columns?.length ?? rangeCols(range)
  const single = cols === 1
  const xy = type === 'scatter' || type === 'bubble'
  const distribution = type === 'histogram' || type === 'pareto' || type === 'box'
  const firstCol = single || xy || distribution ? 0 : 1
  const data: ChartData = {
    rowSeries, labels: [], series: [], header: false, firstRow: range.start.row + 1, included: 0,
    excluded: {}, problem: '', total: 0, legacyReview: '',
  }
  if (rowSeries && (physical.columns || !CHART_TYPES.find(entry => entry.value === type)?.options.rowSeries)) {
    data.problem = 'Row series need a supported chart type and one rectangular range.'
    return data
  }
  if (rows * cols > chartCellLimit || cols - 1 > 256) {
    data.problem = 'Choose a smaller range with at most 100,000 cells and 256 value ' + (rowSeries ? 'rows.' : 'columns.')
    return data
  }
  if (isGraphChart(type)) {
    const plot = buildLocalGraphPlot(
      range,
      value,
      headers,
      type,
      display.graph,
      formula,
      display.graphNodeSource,
      display.sheetNames,
    )
    data.graph = plot
    data.header = plot.header
    data.firstRow = plot.firstRow
    data.labels = Array.from({ length: plot.rows }, (_, i) => String(i + 1))
    data.series = plot.columns.map(col => ({ name: col.name, column: col.column, values: [], gaps: [] }))
    data.included = plot.included
    data.excluded = plot.excluded as ChartData['excluded']
    data.problem = plot.problem
    return data
  }
  if (isMapChart(type)) {
    const plot = buildLocalMapPlot(range, value, headers, type, display.map, formula)
    data.map = plot
    data.header = plot.header
    data.firstRow = plot.firstRow
    data.labels = Array.from({ length: plot.rows }, (_, i) => String(i + 1))
    data.series = plot.columns.map(col => ({ name: col.name, column: col.column, values: [], gaps: [] }))
    data.included = plot.included
    data.excluded = plot.excluded as ChartData['excluded']
    data.problem = plot.problem
    return data
  }
  if (isHierarchyChart(type)) {
    const plot = buildLocalHierarchyPlot(range, value, headers, type, display.hierarchy, formula)
    data.hierarchy = plot
    data.header = plot.header
    data.firstRow = plot.firstRow
    data.labels = Array.from({ length: plot.rows }, (_, i) => String(i + 1))
    data.series = plot.columns.map(col => ({ name: col.name, column: col.column, values: [], gaps: [] }))
    data.included = plot.included
    data.excluded = plot.excluded as ChartData['excluded']
    data.problem = plot.problem
    return data
  }
  const sourceCol = (c: number) => range.columns?.[c] ?? range.start.col + c
  const fieldID = (c: number) => rowSeries ? String(sourceCol(c) + 1) : columnName(sourceCol(c))
  const read = <T>(fn: (row: number, col: number) => T, r: number, c: number) =>
    rowSeries ? fn(sourceCol(c), range.start.row + r) : fn(range.start.row + r, sourceCol(c))
  const cell = (r: number, c: number) => read(value, r, c)
  const top = Array.from({ length: cols - firstCol }, (_, i) => cell(0, i + firstCol))
  data.header = headers === 'first' || (headers === 'auto' && rows > 1 &&
    top.every(v => v.kind === 'text' && v.text.trim() !== ''))
  const first = data.header ? 1 : 0
  data.firstRow += first
  if (firstCol && (type === 'radar' || type === 'stock')) data.categoryColumn = fieldID(0)
  if (type === 'stock') {
    data.categoryGaps = []
  }
  if (type === 'line' && display.hideMarkers) data.hideMarkers = true
  if (display.spacing === 'elapsed' && supportsElapsed(type)) {
    if (single) data.problem = rowSeries ? 'Select a date row followed by one or more value rows.' : 'Select a date column followed by one or more value columns.'
    else data.elapsed = []
  }
  for (let r = first; r < rows; r++) {
    if (!firstCol) {
      data.labels.push(String(r - first + 1))
      continue
    }
    const category = cell(r, 0)
    if (data.categoryGaps) {
      data.categoryGaps.push(category.kind === 'empty' ? 'blank' : category.kind === 'error' ? 'error'
        : category.kind === 'text' && !category.text && (!formula || read(formula, r, 0)) ? 'formulaEmpty' : undefined)
    }
    let label = valueText(category)
    if (data.elapsed && !data.problem) {
      const ref = chartCellRef(data, fieldID(0), r - first)
      if (category.kind !== 'number' || !(category.num >= 61 && category.num < 2958466)) {
        data.problem = ref + ' needs a date from 1900-03-01 through 9999-12-31 for elapsed spacing.'
      } else if (category.num < data.elapsed[data.elapsed.length - 1]) {
        data.problem = ref + ' is earlier than the previous date. Use ascending dates or equal spacing.'
      } else {
        data.elapsed.push(category.num)
        label = serialDate(category.num) + (Number.isInteger(category.num) ? '' : ' (' + label + ')')
      }
    }
    data.labels.push(label)
  }
  let correction = 0
  let oldZeros = 0
  const oldHeader = legacy && rows > 1 && top.slice(0, 13 - firstCol).some(v => v.kind === 'text')
  for (let c = firstCol; c < cols; c++) {
    const column = fieldID(c)
    const label = data.header ? valueText(top[c - firstCol]) : ''
    const name = label.trim() ? label : 'Series ' + (data.series.length + 1)
    const values: (number | null)[] = []
    const gaps: (Reason | undefined)[] = []
    for (let r = first; r < rows; r++) {
      const v = cell(r, c)
      if (legacy && c < 13 && r < 201 && r >= Number(oldHeader) && v.kind !== 'number') oldZeros++
      let gap: Reason | undefined
      if (circular(type) && c > firstCol) gap = 'unusedSeries'
      else if (v.kind === 'number' && Number.isFinite(v.num)) {
        if (circular(type)) {
          if (v.num < 0 && !data.problem) data.problem = 'Negative pie weight at ' + chartCellRef(data, column, r - first) + '. Choose a nonnegative series.'
          const adjusted = v.num - correction
          const sum = data.total + adjusted
          correction = (sum - data.total) - adjusted
          data.total = sum
        }
        data.included++
      } else if (v.kind === 'empty') gap = 'blank'
      else if (v.kind === 'bool') gap = 'boolean'
      else if (v.kind === 'text') gap = !v.text && (!formula || read(formula, r, c)) ? 'formulaEmpty' : 'text'
      else gap = 'error'
      if (gap) data.excluded[gap] = (data.excluded[gap] ?? 0) + 1
      gaps.push(gap)
      values.push(!gap && v.kind === 'number' ? v.num : null)
    }
    data.series.push({ name, column, values, gaps })
  }
  if (!data.included && !data.problem) data.problem = 'No numeric values. Check the range and header setting.'
  else if (circular(type) && !data.problem && data.included > 1024) data.problem = 'Choose a smaller range with at most 1,024 numeric pie weights.'
  else if (circular(type) && !data.problem && !data.total) data.problem = 'Pie weights total zero. Include a positive value.'
  else if (circular(type) && !Number.isFinite(data.total)) data.problem = 'Pie total is too large. Rescale the values.'
  if (type === 'doughnut') data.problem = data.problem.replace('pie', 'doughnut').replace('Pie', 'Doughnut')
  if (type === 'radar' && !data.problem) {
    data.radar = radarPlot(data, display.radar)
    data.problem = data.radar.problem
  }
  if (type === 'stock' && !data.problem) {
    data.market = marketPlot(data, display.market)
    data.problem = data.market.problem
  }
  if ((type === 'waterfall' || type === 'funnel') && !data.problem) {
    const result = stagePlot(data, type, display.subtotals)
    data.stages = result.stages
    data.problem = result.problem
  }
  if (distribution && !data.problem) {
    data.options = display.distribution ?? {}
    data.distribution = distributionPlot(data, type, data.options)
    data.problem = data.distribution.problem
  }
  if (legacy && !rowSeries) {
    const changes = []
    if (rows > 201 || cols > 13) changes.push('Previously limited to ' + Math.min(rows, 201) + ' rows and ' + Math.min(cols, 13) + ' columns. Now using ' + rows + ' × ' + cols + '.')
    if (oldZeros) changes.push(oldZeros + ' nonnumeric cells previously counted as zero now leave gaps.')
    if (oldHeader !== data.header) changes.push(oldHeader ? 'The first row is now data.' : 'The first row is now a header.')
    data.legacyReview = changes.join(' ')
  }
  return data
}

export function chartSummary(
  data: ChartData,
  type: ChartType,
  mapSummaryOverride?: import('./chartMap').MapSummary,
  hierarchySummaryOverride?: HierarchySummary,
) {
  const excluded = Object.entries(data.excluded).map(([key, n]) => n + ' ' + reasons[key as Reason])
  const hierarchySummary = hierarchySummaryOverride ?? data.hierarchy?.scene?.summary
  if (hierarchySummary) {
    const s = hierarchySummary
    return [
      `${s.nodeCount} ${s.nodeCount === 1 ? 'node' : 'nodes'}`,
      `${s.leafCount} ${s.leafCount === 1 ? 'leaf' : 'leaves'}`,
      `Total ${numberText(s.totalValue)}`,
      `Sort ${s.sort || 'source'}`,
      `Depth ${s.maxDepth}`,
      data.header ? 'First row as headers' : 'No headers',
      ...(s.zeroCount ? [`${s.zeroCount} zero-value`] : []),
      ...(excluded.length ? ['Excluded ' + excluded.join(', ')] : []),
    ].join(' · ')
  }
  if (data.graph?.scene) {
    const s = data.graph.scene.summary
    return [
      `${s.nodeCount} ${s.nodeCount === 1 ? 'node' : 'nodes'}`,
      `${s.edgeCount} ${s.edgeCount === 1 ? 'edge' : 'edges'}`,
      `Total ${numberText(s.totalWeight)}`,
      data.header ? 'First row as headers' : 'No headers',
      ...(s.imbalancedCount ? [`${s.imbalancedCount} imbalanced`] : []),
      ...(s.isolatedCount ? [`${s.isolatedCount} isolated`] : []),
      ...(excluded.length ? ['Excluded ' + excluded.join(', ')] : []),
    ].join(' · ')
  }
  const mapSummary = mapSummaryOverride ?? data.map?.scene?.summary
  if (mapSummary) {
    const s = mapSummary
    const head =
      s.kind === 'geomap'
        ? !mapSummaryOverride && data.map?.hasLocalAsset
          ? 'Local GeoJSON dataset'
          : `${s.matchedCount} of ${s.featureCount} features matched`
        : s.kind === 'markermap'
          ? `${s.markerCount ?? 0} markers in ${s.markerClusterCount ?? 0} clusters`
          : `${s.arcCount ?? 0} arcs`
    return [
      head,
      `${s.projection || 'equirectangular'} · zoom ${s.zoom.toFixed(1)}`,
      data.header ? 'First row as headers' : 'No headers',
      ...(s.datelineSplitCount ? [`${s.datelineSplitCount} dateline-split`] : []),
      ...(s.selfLinkCount ? [`${s.selfLinkCount} self-links`] : []),
      ...(s.tinyPolygonCount ? [`${s.tinyPolygonCount} tiny polygons`] : []),
      ...(s.duplicateCount ? [`${s.duplicateCount} duplicates`] : []),
      ...(excluded.length ? ['Excluded ' + excluded.join(', ')] : []),
    ].join(' · ')
  }
  return [
    data.labels.length + (data.rowSeries ? ' columns · Series in rows' : ' rows'), data.included + ' numeric values',
    data.header ? (data.rowSeries ? 'First column as headers' : 'First row as headers') : 'No headers',
    ...(data.elapsed ? ['Elapsed time'] : []),
    ...(circular(type) ? ['First series only', ...(!data.problem ? ['Total ' + numberText(data.total)] : [])] : []),
    ...(excluded.length ? ['Excluded ' + excluded.join(', ')] : []),
  ].join(' · ')
}

/** Round axis bounds and ticks covering the values. */
export function axis(values: number[], ticks = 5): { min: number; max: number; step: number; ticks: number[] } {
  let min = 0
  let max = 0
  for (const n of values) {
    min = Math.min(min, n)
    max = Math.max(max, n)
  }
  if (min === max) max = min + 1
  const raw = (max - min) / ticks
  const magnitude = Math.pow(10, Math.floor(Math.log10(raw)))
  const step = [1, 2, 2.5, 5, 10].map(m => m * magnitude).find(s => s >= raw) ?? raw
  const lower = Math.floor(min / step) * step
  const upper = Math.ceil(max / step) * step
  if (!step || !Number.isFinite(upper - lower)) return { min, max, step: max - min, ticks: [min, max] }
  min = lower
  max = upper
  const list: number[] = []
  for (let t = min; list.length < 16 && Number.isFinite(t) && t <= max + step / 2; t += step) list.push(Number(t.toPrecision(12)))
  return { min, max, step, ticks: list }
}

export interface Slice { label: string; value: number; start: number; end: number; path: string }

/** Pie slices of the first series (invalid weights reject the whole pie). */
export function pieSlices(data: ChartData, cx: number, cy: number, radius: number, inner = 0): Slice[] {
  if (data.problem) return []
  const values = data.series[0]?.values ?? []
  if (values.some(v => v !== null && v < 0)) return []
  const total = data.total || values.reduce<number>((a, b) => a + (b ?? 0), 0)
  if (!total || !Number.isFinite(total)) return []
  const slices: Slice[] = []
  let angle = -Math.PI / 2
  values.forEach((value, i) => {
    if (value === null) return
    if (!value) {
      slices.push({ label: data.labels[i] ?? '', value, start: angle, end: angle, path: '' })
      return
    }
    const sweep = (value / total) * Math.PI * 2
    const end = angle + sweep
    const point = (a: number, r: number) => `${(cx + r * Math.cos(a)).toFixed(8)} ${(cy + r * Math.sin(a)).toFixed(8)}`
    const circle = (r: number) => `M ${cx - r} ${cy} a ${r} ${r} 0 1 0 ${r * 2} 0 a ${r} ${r} 0 1 0 ${-r * 2} 0 Z`
    const large = sweep > Math.PI ? 1 : 0
    const outer = `M ${point(angle, radius)} A ${radius} ${radius} 0 ${large} 1 ${point(end, radius)}`
    const path = sweep >= Math.PI * 2
      ? circle(radius) + (inner ? circle(inner) : '')
      : outer + (inner ? ` L ${point(end, inner)} A ${inner} ${inner} 0 ${large} 0 ${point(angle, inner)} Z` : ` L ${cx} ${cy} Z`)
    slices.push({ label: data.labels[i] ?? '', value, start: angle, end, path })
    angle = end
  })
  return slices
}

/** Categorical colours for series and slices; they read on light and dark paper. */
export const CHART_COLORS = ['#2f6fb0', '#d07a2c', '#3f8f5a', '#b5475c', '#7a5bb5', '#2e8c8c', '#9a7b2f', '#5a6b7d']
