import { chartCellRef, observationID } from './chartSource'
import { errorMessage } from '../api/errors'
import type { ChartPreview } from '../../../bindings/edzet/internal/spreadsheets/models'
import { ChartJobClient, type ChartJobInput, type ChartPage, type GraphScene, type HierarchyScene, type MapScene } from './chartJobs'
import type { ChartData } from './chart'
import type { ChartPlot } from './chartLayers'
import { numberText } from './formula'

export const pageSize = 20

function disagreement(ref = ''): never {
  throw new Error('Chart preview differs from the grid' + (ref ? ' at ' + ref : '') + '. Refresh before saving.')
}

function sameNumber(a?: number | null, b?: number | null) {
  return a === b || (a != null && b != null && numberText(a) === numberText(b))
}

export function checkProfile(profile: ChartPreview, data: ChartData, plot: ChartPlot) {
  if (profile.seedRange !== data.seedRange || (data.effectiveRange && profile.range !== data.effectiveRange)) disagreement('the automatic range')
  if ((profile.orientation === 'rows') !== !!data.rowSeries) disagreement('the series orientation')
  if ((profile.sourceSheet || '') !== (data.sourceSheet || '')) disagreement('the source sheet')
  if (profile.graph || data.graph) {
    const remote = profile.graph
    const local = data.graph?.scene?.summary
    if (!remote || !local || !data.graph) disagreement('the graph summary')
    if (
      remote.kind !== local.kind ||
      remote.nodeCount !== local.nodeCount ||
      remote.edgeCount !== local.edgeCount ||
      remote.isolatedCount !== local.isolatedCount ||
      (remote.imbalancedCount ?? 0) !== (local.imbalancedCount ?? 0) ||
      (remote.stageCount ?? 0) !== (local.stageCount ?? 0) ||
      !sameNumber(remote.totalWeight, local.totalWeight)
    ) disagreement('the graph summary')
    if (
      profile.header !== data.header ||
      profile.rows !== data.labels.length ||
      profile.series !== data.graph.seriesCount ||
      profile.included !== data.graph.included
    ) disagreement()
    const expected: Record<string, number | undefined> = data.graph.excluded
    for (const key of new Set([...Object.keys(profile.excluded ?? {}), ...Object.keys(expected)])) {
      if ((profile.excluded?.[key] ?? 0) !== (expected[key] ?? 0)) disagreement()
    }
    return
  }
  if (profile.map || data.map) {
    const remote = profile.map
    const local = data.map?.scene?.summary
    if (!remote || !data.map) disagreement('the map summary')
    if (remote.kind !== data.map.kind) disagreement('the map kind')
    if (
      profile.header !== data.header ||
      profile.rows !== data.labels.length ||
      profile.series !== data.map.seriesCount
    ) disagreement()
    if (local && !data.map.hasLocalAsset) {
      if (
        remote.featureCount !== local.featureCount ||
        remote.matchedCount !== local.matchedCount ||
        (remote.markerCount ?? 0) !== (local.markerCount ?? 0) ||
        (remote.arcCount ?? 0) !== (local.arcCount ?? 0)
      ) disagreement('the map summary')
    }
    return
  }
  if (profile.hierarchy || data.hierarchy) {
    const remote = profile.hierarchy
    const local = data.hierarchy?.scene?.summary
    if (!remote || !local || !data.hierarchy) disagreement('the hierarchy summary')
    if (
      remote.kind !== local.kind ||
      remote.nodeCount !== local.nodeCount ||
      remote.leafCount !== local.leafCount ||
      remote.rootCount !== local.rootCount ||
      remote.maxDepth !== local.maxDepth ||
      (remote.zeroCount ?? 0) !== (local.zeroCount ?? 0) ||
      (remote.sort || 'source') !== (local.sort || 'source') ||
      (remote.rootId || '') !== (local.rootId || '') ||
      !!remote.pathMode !== !!local.pathMode ||
      !sameNumber(remote.totalValue, local.totalValue)
    ) disagreement('the hierarchy summary')
    const remoteDrill = remote.drillPath ?? []
    const localDrill = local.drillPath ?? []
    if (remoteDrill.length !== localDrill.length || remoteDrill.some((seg, i) => seg !== localDrill[i])) {
      disagreement('the hierarchy drill path')
    }
    if (
      profile.header !== data.header ||
      profile.rows !== data.labels.length ||
      profile.series !== data.hierarchy.seriesCount ||
      profile.included !== data.hierarchy.included
    ) disagreement()
    const expected: Record<string, number | undefined> = data.hierarchy.excluded
    for (const key of new Set([...Object.keys(profile.excluded ?? {}), ...Object.keys(expected)])) {
      if ((profile.excluded?.[key] ?? 0) !== (expected[key] ?? 0)) disagreement()
    }
    return
  }
  const market = data.market?.profile
  if (market || profile.market) {
    const remote = profile.market
    if (!remote || !market || remote.count !== market.count || remote.missing !== market.missing ||
        !sameNumber(remote.min, market.min) || !sameNumber(remote.max, market.max) ||
        !sameNumber(remote.maxVolume, market.maxVolume)) disagreement('the stock observations')
  }
  if (data.stages?.length !== profile.stages?.length) disagreement('the number of stages')
  data.stages?.forEach((stage, i) => {
    const remote = profile.stages?.[i]
    if (!remote || remote.kind !== stage.kind || remote.ref !== stage.ref || remote.gap !== stage.gap ||
        !sameNumber(remote.value, stage.value) || !sameNumber(remote.base, stage.base) || !sameNumber(remote.end, stage.end)) disagreement(stage.ref)
  })
  const distribution = data.distribution?.profile
  const saved = profile.distribution
  if (distribution || saved) {
    if (!distribution || !saved || distribution.quartiles !== saved.quartiles || distribution.binning !== saved.binning ||
        distribution.bins?.length !== saved.bins?.length || distribution.boxes?.length !== saved.boxes?.length) disagreement('the distribution')
    distribution.bins?.forEach((bin, i) => {
      const remote = saved.bins?.[i]
      if (!remote || remote.count !== bin.count || !sameNumber(remote.lower, bin.lower) || !sameNumber(remote.upper, bin.upper) ||
          !sameNumber(remote.share, bin.share) || !sameNumber(remote.cumulative, bin.cumulative)) disagreement('bin ' + (i + 1))
    })
    distribution.boxes?.forEach((box, i) => {
      const remote = saved.boxes?.[i]
      if (!remote || remote.column !== box.column || remote.count !== box.count || remote.missing !== box.missing ||
          remote.outliers !== box.outliers) disagreement(box.column)
      for (const key of ['min','low','q1','median','q3','high','max','mean'] as const) {
        if (box.count && !sameNumber(remote[key], box[key])) disagreement(box.column)
      }
    })
  }
  const local = plot.xy ?? data
  if (plot.scale || profile.scale) {
    const remote = profile.scale
    const axis = plot.scale
    if (!remote || !axis || !sameNumber(remote.min, axis.min) || !sameNumber(remote.max, axis.max) ||
        !sameNumber(remote.crossing, axis.crossing) || (remote.logBase || 0) !== (axis.logBase || 0) ||
        remote.grid !== axis.grid || !remote.ticks?.length || remote.labels?.length !== remote.ticks.length) disagreement('the value axis')
  }
  if (profile.header !== data.header || profile.rows !== data.labels.length ||
      profile.series !== (plot.xy?.layers.length ?? data.series.length) || profile.included !== local.included ||
      (profile.denominator != null && !sameNumber(profile.denominator, data.total))) disagreement()
  const expected: Record<string, number | undefined> = local.excluded
  for (const key of new Set([...Object.keys(profile.excluded ?? {}), ...Object.keys(expected)])) {
    if ((profile.excluded?.[key] ?? 0) !== (expected[key] ?? 0)) disagreement()
  }
}

export interface ReviewRow {
  label: string
  // Unbound fields and incomplete XY observations stay available from the raw grid.
  values: Map<string, number>
}

export function reviewRows(page: ChartPage, data: ChartData, plot: ChartPlot): ReviewRow[] {
  // Circular charts report all bound fields in the profile but page only the weight column.
  const count = data.excluded.unusedSeries ? 1 : plot.xy?.layers.length ?? data.series.length
  if ((page.orientation === 'rows') !== !!data.rowSeries) disagreement('the series orientation')
  if (page.firstRow !== data.firstRow + page.offset || page.columns?.length !== count) disagreement()
  const columns = page.columns
  return (page.labels ?? []).map((label, i) => {
    const row = page.offset + i
    const ref = observationID(data, row)
    if ((!plot.xy && label !== data.labels[row]) || !sameNumber(page.elapsed?.[i], data.elapsed?.[row])) disagreement((data.rowSeries ? 'column ' : 'row ') + ref)
    const values = new Map<string, number>()
    for (const [k, column] of columns.entries()) {
      const xy = plot.xy?.layers[k]
      const field = xy?.y ?? data.series[k]
      if (column.column !== field.column || column.xColumn !== xy?.x.column || column.sizeColumn !== xy?.size?.column) disagreement()
      const gap = xy ? [xy.x, xy.y, xy.size].find(s => s?.gaps[row])?.gaps[row] : field.gaps[row]
      if ((column.gaps?.[i] || undefined) !== gap) disagreement(chartCellRef(data, field.column, row))
      const check = (source: typeof field, value?: number | null) => {
        if (!sameNumber(value, gap ? null : source.values[row])) disagreement(chartCellRef(data, source.column, row))
        if (value != null) values.set(source.column, value)
      }
      check(field, column.values?.[i])
      if (plot.mixed) {
        const layer = plot.layers[k]
        if (!sameNumber(column.base?.[i], gap ? null : layer.base?.[row] ?? 0) ||
            !sameNumber(column.end?.[i], layer.values[row])) disagreement(chartCellRef(data, field.column, row))
      }
      if (xy) check(xy.x, column.x?.[i])
      if (xy?.size) check(xy.size, column.size?.[i])
    }
    return { label, values }
  })
}

/** One session per spec and workbook revision. Keep just the visible page. */
export class ChartReview {
  profile = $state.raw<ChartPreview>()
  rows = $state.raw<ReviewRow[]>([])
  graphScene = $state.raw<GraphScene>()
  graphLoading = $state(false)
  graphProgress = $state<{ loaded: number; total: number } | null>(null)
  mapScene = $state.raw<MapScene>()
  mapLoading = $state(false)
  mapProgress = $state<{ loaded: number; total: number } | null>(null)
  hierarchyScene = $state.raw<HierarchyScene>()
  hierarchyLoading = $state(false)
  hierarchyProgress = $state<{ loaded: number; total: number } | null>(null)
  offset = $state(0)
  busy = $state(true)
  problem = $state('')
  private client = new ChartJobClient()
  private graphAbort?: AbortController
  private mapAbort?: AbortController
  private hierarchyAbort?: AbortController
  private expiry?: ReturnType<typeof setTimeout>
  private active = true

  constructor(private request: ChartJobInput, private data: ChartData, private plot: ChartPlot) {}

  start() {
    const timer = setTimeout(() => void this.open(), 200)
    return () => {
      this.active = false
      clearTimeout(timer)
      clearTimeout(this.expiry)
      this.graphAbort?.abort()
      this.graphAbort = undefined
      this.mapAbort?.abort()
      this.mapAbort = undefined
      this.hierarchyAbort?.abort()
      this.hierarchyAbort = undefined
      void this.client.close()
    }
  }

  private fail(cause: unknown) {
    if (!this.active) return
    this.problem = errorMessage(cause) || 'Chart preview unavailable. Refresh to try again.'
    this.profile = undefined
    this.rows = []
    this.graphScene = undefined
    this.graphLoading = false
    this.graphProgress = null
    this.mapScene = undefined
    this.mapLoading = false
    this.mapProgress = null
    this.hierarchyScene = undefined
    this.hierarchyLoading = false
    this.hierarchyProgress = null
    this.busy = false
    clearTimeout(this.expiry)
    this.graphAbort?.abort()
    this.graphAbort = undefined
    this.mapAbort?.abort()
    this.mapAbort = undefined
    this.hierarchyAbort?.abort()
    this.hierarchyAbort = undefined
    void this.client.close()
  }

  private async open() {
    try {
      const info = await this.client.open(this.request)
      if (!this.active || !info?.profile) return
      checkProfile(info.profile, this.data, this.plot)
      this.profile = info.profile
      this.expiry = setTimeout(() => this.fail('Chart preview expired. Refresh before saving.'), info.expiresAt - Date.now())
      if (info.profile.graph) {
        await this.readGraph()
      } else if (info.profile.map) {
        await this.readMap()
      } else if (info.profile.hierarchy) {
        await this.readHierarchy()
      } else {
        await this.read(0)
      }
    } catch (cause) {
      this.fail(cause)
    }
  }

  private async readGraph() {
    if (!this.active || !this.profile?.graph) return
    this.busy = true
    this.graphLoading = true
    this.graphProgress = null
    this.graphAbort?.abort()
    const controller = new AbortController()
    this.graphAbort = controller
    try {
      const scene = await this.client.graphScene({
        signal: controller.signal,
        onProgress: (loaded, total) => {
          if (this.active && !controller.signal.aborted) {
            this.graphProgress = { loaded, total }
          }
        },
      })
      if (!this.active || controller.signal.aborted || !scene) return
      this.graphScene = scene
      this.graphLoading = false
      this.busy = false
    } catch (cause) {
      if (!controller.signal.aborted) this.fail(cause)
    } finally {
      if (this.graphAbort === controller) this.graphAbort = undefined
    }
  }

  private async readMap() {
    if (!this.active || !this.profile?.map) return
    this.busy = true
    this.mapLoading = true
    this.mapProgress = null
    this.mapAbort?.abort()
    const controller = new AbortController()
    this.mapAbort = controller
    try {
      const scene = await this.client.mapScene({
        signal: controller.signal,
        onProgress: (loaded, total) => {
          if (this.active && !controller.signal.aborted) {
            this.mapProgress = { loaded, total }
          }
        },
      })
      if (!this.active || controller.signal.aborted || !scene) return
      this.mapScene = scene
      this.mapLoading = false
      this.busy = false
    } catch (cause) {
      if (!controller.signal.aborted) this.fail(cause)
    } finally {
      if (this.mapAbort === controller) this.mapAbort = undefined
    }
  }

  private async readHierarchy() {
    if (!this.active || !this.profile?.hierarchy) return
    this.busy = true
    this.hierarchyLoading = true
    this.hierarchyProgress = null
    this.hierarchyAbort?.abort()
    const controller = new AbortController()
    this.hierarchyAbort = controller
    try {
      const scene = await this.client.hierarchyScene({
        signal: controller.signal,
        onProgress: (loaded, total) => {
          if (this.active && !controller.signal.aborted) {
            this.hierarchyProgress = { loaded, total }
          }
        },
      })
      if (!this.active || controller.signal.aborted || !scene) return
      this.hierarchyScene = scene
      this.hierarchyLoading = false
      this.busy = false
    } catch (cause) {
      if (!controller.signal.aborted) this.fail(cause)
    } finally {
      if (this.hierarchyAbort === controller) this.hierarchyAbort = undefined
    }
  }

  async read(offset: number) {
    if (!this.active || !this.profile) return
    this.busy = true
    this.offset = offset
    this.rows = []
    const rows: ReviewRow[] = []
    try {
      // The bridge may shorten a page for long labels. Never skip the remainder.
      while (rows.length < pageSize && offset + rows.length < this.profile.rows) {
        const page = await this.client.page(offset + rows.length, pageSize - rows.length)
        if (!this.active || !page) return
        rows.push(...reviewRows(page, this.data, this.plot))
        if (page.nextOffset == null) break
      }
      this.rows = rows
      this.busy = false
    } catch (cause) {
      this.fail(cause)
    }
  }
}
