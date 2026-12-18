// Native graph charts (network, sankey, alluvial, chord): option normalization,
// validation, byte-paged desktop scene consumer, SVG geometry helpers, and a
// deterministic lightweight local preview fallback for saved cards and tests.
import type {
  GraphOptions,
  GraphScenePage,
  GraphSummary,
} from '../../../bindings/edzet/internal/spreadsheets/models'
import type {
  Block,
  Curve,
  Point,
  Position,
  Ribbon,
  Sector,
  Span,
} from '../../../bindings/edzet/internal/spreadsheets/graphlayout/models'
import type { ChartRange } from './chartSource'
import { numberText, valueText, type Value } from './formula'
import { cellRef, columnName, parseCell, parseRange, rangeCols, rangeRows } from './refs'

export type {
  Block,
  Curve,
  GraphOptions,
  GraphScenePage,
  GraphSummary,
  Point,
  Position,
  Ribbon,
  Sector,
  Span,
}

export type GraphChartType = 'network' | 'sankey' | 'alluvial' | 'chord'
export type GraphLayoutMode = 'force' | 'radial' | 'packed'

export const MAX_GRAPH_NODES = 512
export const MAX_GRAPH_EDGES = 4096
export const MAX_GRAPH_STAGES = 64
export const MAX_GRAPH_ITERATIONS = 200
export const DEFAULT_GRAPH_ITERATIONS = 64
export const MAX_GRAPH_SEED = 0xffffffff
const MAX_GRAPH_DIAGNOSTICS = 50
const MAX_GRAPH_CELLS = 100_000

export interface GraphColumn {
  column: string
  name: string
}

export interface GraphScene {
  kind: GraphChartType
  summary: GraphSummary
  stageNames?: string[]
  networkNodes?: Position[]
  networkEdges?: Curve[]
  flowNodes?: Block[]
  flowLinks?: Ribbon[]
  chordSectors?: Sector[]
  chordRibbons?: Ribbon[]
}

export interface GraphDiagnostic {
  ref: string
  reason: string
  error?: string
}

export interface GraphPlot {
  problem: string
  columns: GraphColumn[]
  options: GraphOptions | null
  scene: GraphScene | null
  header: boolean
  firstRow: number
  included: number
  excluded: Record<string, number>
  diagnostics: GraphDiagnostic[]
  warnings: string[]
  rows: number
  seriesCount: number
}

export interface GraphNodeTableSource {
  sheetName: string
  explicitSheet: boolean
  value: (row: number, col: number) => Value
  formula?: (row: number, col: number) => boolean
}

export function isGraphChart(type: string): type is GraphChartType {
  return type === 'network' || type === 'sankey' || type === 'alluvial' || type === 'chord'
}

export function canonicalColumn(col?: string | null): string {
  const trimmed = (col ?? '').trim()
  if (!trimmed || !/^[A-Z]+$/.test(trimmed)) return ''
  const cell = parseCell(trimmed + '1')
  if (!cell) return ''
  return columnName(cell.col) === trimmed ? trimmed : ''
}

function columnIndex(col: string): number {
  const cell = parseCell(col + '1')
  return cell ? cell.col : -1
}

export function defaultGraphOptions(type: GraphChartType, columns: readonly string[] = []): GraphOptions {
  if (type === 'alluvial') {
    if (columns.length >= 3) {
      return {
        stages: columns.slice(0, Math.min(columns.length - 1, MAX_GRAPH_STAGES)),
        weight: columns[columns.length - 1],
      }
    }
    return {
      stages: [columns[0] ?? '', columns[1] ?? ''],
      weight: '',
    }
  }
  const source = columns[0] ?? ''
  const target = columns[1] ?? ''
  const weight = columns[2] ?? ''
  if (type === 'network') {
    const out: GraphOptions = { source, target, layout: 'force' }
    if (weight) out.weight = weight
    return out
  }
  return { source, target, weight }
}

/**
 * Normalizes a draft GraphOptions for serialization and preview.
 * Strips fields disallowed by `type` and trims empty optional strings.
 */
export function normalizeGraphOptions(type: GraphChartType, raw?: GraphOptions | null): GraphOptions {
  const g = raw ?? {}
  if (type === 'alluvial') {
    const stages = (g.stages ?? []).map(s => (s ?? '').trim()).filter(Boolean)
    const out: GraphOptions = { stages }
    const weight = (g.weight ?? '').trim()
    if (weight) out.weight = weight
    return out
  }

  const out: GraphOptions = {}
  const source = (g.source ?? '').trim()
  const target = (g.target ?? '').trim()
  const weight = (g.weight ?? '').trim()
  if (source) out.source = source
  if (target) out.target = target
  if (weight) out.weight = weight

  const nodeRange = (g.nodeRange ?? '').trim()
  if (nodeRange) {
    out.nodeRange = nodeRange
    const nodeSheet = (g.nodeSheet ?? '').trim()
    const nodeId = (g.nodeId ?? '').trim()
    const nodeLabel = (g.nodeLabel ?? '').trim()
    if (nodeSheet) out.nodeSheet = nodeSheet
    if (nodeId) out.nodeId = nodeId
    if (nodeLabel) out.nodeLabel = nodeLabel
  }

  if (type === 'network') {
    const layout = (g.layout ?? '').trim()
    if (layout) out.layout = layout
    if (g.seed != null && g.seed !== 0) out.seed = g.seed
    if (layout !== 'radial' && layout !== 'packed' && g.iterations != null && g.iterations !== 0) {
      out.iterations = g.iterations
    }
    if (g.directed) out.directed = true
  } else if (type === 'chord') {
    if (g.directed) out.directed = true
  }

  return out
}

/**
 * Validates graph options against the Go backend contract (internal/spreadsheets/graph.go).
 * Returns an empty string when valid, or an actionable error message.
 */
export function graphProblem(
  type: GraphChartType,
  options: GraphOptions | null | undefined,
  columns: readonly string[],
  sheetNames?: readonly string[],
): string {
  if (!options) return 'Graph charts require explicit column bindings.'
  const allowed = new Set(columns)
  const used = new Map<string, string>()

  const claim = (col: string | undefined, role: string): string => {
    if (!col) return `Choose a column for ${role}.`
    if (canonicalColumn(col) !== col || !allowed.has(col)) {
      return `Column ${col} for ${role} must be an uppercase column inside the selected range.`
    }
    const prev = used.get(col)
    if (prev) return `Column ${col} is assigned to both ${prev} and ${role}.`
    used.set(col, role)
    return ''
  }

  if (type === 'alluvial') {
    if (options.source || options.target) {
      return 'Alluvial charts use stage columns and weight, not source or target.'
    }
    if (options.nodeRange || options.nodeSheet || options.nodeId || options.nodeLabel) {
      return 'Node tables are not supported for alluvial charts.'
    }
    if (options.layout || options.seed || options.iterations || options.directed) {
      return 'Layout, seed, iterations and directed mode are not supported for alluvial charts.'
    }
    const stages = options.stages ?? []
    if (stages.length < 2 || stages.length > MAX_GRAPH_STAGES) {
      return `Alluvial charts require 2 to ${MAX_GRAPH_STAGES} stage columns.`
    }
    for (let i = 0; i < stages.length; i++) {
      const err = claim(stages[i], `stage ${i + 1}`)
      if (err) return err
    }
    const wErr = claim(options.weight, 'weight')
    if (wErr) return wErr
    return ''
  }

  if (options.stages?.length) {
    return 'Stage columns are only supported for alluvial charts.'
  }

  const sErr = claim(options.source, 'source')
  if (sErr) return sErr
  const tErr = claim(options.target, 'target')
  if (tErr) return tErr

  if (type === 'network') {
    if (options.weight) {
      const wErr = claim(options.weight, 'weight')
      if (wErr) return wErr
    }
    const layout = options.layout ?? ''
    if (layout !== '' && layout !== 'force' && layout !== 'radial' && layout !== 'packed') {
      return 'Network layout must be force, radial or packed.'
    }
    const iters = options.iterations ?? 0
    if (layout === 'radial' || layout === 'packed') {
      if (iters !== 0) return 'Force iterations must be 0 for radial or packed layout.'
    } else if (!Number.isInteger(iters) || iters < 0 || iters > MAX_GRAPH_ITERATIONS) {
      return `Force iterations must be 0 or between 1 and ${MAX_GRAPH_ITERATIONS}.`
    }
    const seed = options.seed ?? 0
    if (!Number.isInteger(seed) || seed < 0 || seed > MAX_GRAPH_SEED) {
      return `Seed must be an integer between 0 and ${MAX_GRAPH_SEED}.`
    }
  } else {
    if (!options.weight) {
      return `${type === 'sankey' ? 'Sankey' : 'Chord'} charts require a weight column.`
    }
    const wErr = claim(options.weight, 'weight')
    if (wErr) return wErr
    if (options.layout || options.seed || options.iterations) {
      return 'Layout, seed and iterations are only supported for network charts.'
    }
    if (type === 'sankey' && options.directed) {
      return 'Directed mode is only supported for network and chord charts.'
    }
  }

  if (!options.nodeRange) {
    if (options.nodeSheet || options.nodeId || options.nodeLabel) {
      return 'Node sheet, node ID and node label require a node range.'
    }
    return ''
  }

  if (options.nodeRange.includes(',')) {
    return 'Node range must be one contiguous A1 rectangle.'
  }
  const nr = parseRange(options.nodeRange)
  if (!nr) {
    return 'Enter a valid node range such as E1:F10.'
  }
  if (options.nodeSheet && sheetNames) {
    const lower = options.nodeSheet.toLowerCase()
    if (!sheetNames.some(s => s.toLowerCase() === lower)) {
      return `No sheet named "${options.nodeSheet}" for the node table.`
    }
  }
  let idCol = nr.start.col
  if (options.nodeId) {
    const canonical = canonicalColumn(options.nodeId)
    const idx = canonical ? columnIndex(canonical) : -1
    if (!canonical || idx < nr.start.col || idx > nr.end.col) {
      return `Node ID column ${options.nodeId} must be inside ${options.nodeRange}.`
    }
    idCol = idx
  }
  if (options.nodeLabel) {
    const canonical = canonicalColumn(options.nodeLabel)
    const idx = canonical ? columnIndex(canonical) : -1
    if (!canonical || idx < nr.start.col || idx > nr.end.col) {
      return `Node label column ${options.nodeLabel} must be inside ${options.nodeRange}.`
    }
    if (idx === idCol) {
      return `Node label column ${options.nodeLabel} must be distinct from the node ID column.`
    }
  }

  return ''
}

// ------------------------------------------------ byte-paged scene consumer

function pageItems(page: GraphScenePage): { nodes: number; edges: number; mismatched: boolean } {
  const kind = page.summary?.kind
  const nn = page.networkNodes?.length ?? 0
  const ne = page.networkEdges?.length ?? 0
  const fn = page.flowNodes?.length ?? 0
  const fl = page.flowLinks?.length ?? 0
  const cs = page.chordSectors?.length ?? 0
  const cr = page.chordRibbons?.length ?? 0
  if (kind === 'network') {
    return { nodes: nn, edges: ne, mismatched: fn > 0 || fl > 0 || cs > 0 || cr > 0 }
  }
  if (kind === 'sankey' || kind === 'alluvial') {
    return { nodes: fn, edges: fl, mismatched: nn > 0 || ne > 0 || cs > 0 || cr > 0 }
  }
  if (kind === 'chord') {
    return { nodes: cs, edges: cr, mismatched: nn > 0 || ne > 0 || fn > 0 || fl > 0 }
  }
  return { nodes: 0, edges: 0, mismatched: true }
}

/**
 * Validates one byte-paged GraphScenePage against the expected sequence and offset.
 */
export function validateGraphScenePage(
  page: GraphScenePage | null | undefined,
  expectedSequence: number | null,
  expectedOffset: number,
): { kind: GraphChartType; received: number; nextOffset: number | null } {
  if (!page || !page.summary || !isGraphChart(page.summary.kind)) {
    throw new Error('Invalid graph scene page. Refresh the inspector.')
  }
  const kind = page.summary.kind
  if (expectedSequence !== null && page.sequence !== expectedSequence) {
    throw new Error('Stale graph scene page sequence. Refresh the inspector.')
  }
  if (!Number.isSafeInteger(page.sequence) || page.sequence < 0) {
    throw new Error('Invalid graph scene page sequence. Refresh the inspector.')
  }
  if (!Number.isSafeInteger(page.offset) || page.offset !== expectedOffset || page.offset < 0) {
    throw new Error('Invalid graph scene page offset. Refresh the inspector.')
  }
  const nodeCount = page.summary.nodeCount
  const edgeCount = page.summary.edgeCount
  const totalItems = page.totalItems
  if (
    !Number.isSafeInteger(nodeCount) || nodeCount < 0 || nodeCount > MAX_GRAPH_NODES ||
    !Number.isSafeInteger(edgeCount) || edgeCount < 0 || edgeCount > MAX_GRAPH_EDGES ||
    !Number.isSafeInteger(totalItems) || totalItems !== nodeCount + edgeCount
  ) {
    throw new Error('Invalid graph scene bounds. Refresh the inspector.')
  }
  if (expectedOffset > totalItems) {
    throw new Error('Graph scene page offset exceeds total items. Refresh the inspector.')
  }

  const counts = pageItems(page)
  if (counts.mismatched) {
    throw new Error('Graph scene page payload does not match chart kind. Refresh the inspector.')
  }
  const received = counts.nodes + counts.edges
  const end = expectedOffset + received
  if (end > totalItems) {
    throw new Error('Graph scene page overflows total items. Refresh the inspector.')
  }
  if (expectedOffset < totalItems && received === 0) {
    throw new Error('Graph scene paging stalled without progress. Refresh the inspector.')
  }

  const expectedNodes = Math.min(end, nodeCount) - Math.min(expectedOffset, nodeCount)
  const expectedEdges = Math.max(0, end - nodeCount) - Math.max(0, expectedOffset - nodeCount)
  if (counts.nodes !== expectedNodes || counts.edges !== expectedEdges) {
    throw new Error('Graph scene page item layout is out of order. Refresh the inspector.')
  }

  const nextOffset = page.nextOffset ?? null
  if (end < totalItems) {
    if (nextOffset !== end) {
      throw new Error('Invalid next graph scene page offset. Refresh the inspector.')
    }
  } else if (nextOffset !== null) {
    throw new Error('Unexpected trailing graph scene page offset. Refresh the inspector.')
  }

  return { kind, received, nextOffset }
}

/**
 * Merges a validated GraphScenePage into the accumulated GraphScene.
 */
export function mergeGraphScenePage(
  accumulated: GraphScene | null,
  page: GraphScenePage,
  expectedSequence: number | null,
  expectedOffset: number,
): { scene: GraphScene; nextOffset: number | null; loadedItems: number; totalItems: number } {
  const { kind, received, nextOffset } = validateGraphScenePage(page, expectedSequence, expectedOffset)
  if (accumulated) {
    if (
      accumulated.kind !== kind ||
      accumulated.summary.nodeCount !== page.summary.nodeCount ||
      accumulated.summary.edgeCount !== page.summary.edgeCount
    ) {
      throw new Error('Graph scene changed across pages. Refresh the inspector.')
    }
  }

  const scene: GraphScene = accumulated
    ? {
        ...accumulated,
        summary: { ...page.summary },
        stageNames: page.stageNames?.length ? page.stageNames.slice() : accumulated.stageNames,
      }
    : {
        kind,
        summary: { ...page.summary },
        stageNames: page.stageNames?.length ? page.stageNames.slice() : undefined,
        ...(kind === 'network' ? { networkNodes: [], networkEdges: [] } : {}),
        ...(kind === 'sankey' || kind === 'alluvial' ? { flowNodes: [], flowLinks: [] } : {}),
        ...(kind === 'chord' ? { chordSectors: [], chordRibbons: [] } : {}),
      }

  if (kind === 'network') {
    scene.networkNodes = [...(scene.networkNodes ?? []), ...(page.networkNodes ?? [])]
    scene.networkEdges = [...(scene.networkEdges ?? []), ...(page.networkEdges ?? [])]
  } else if (kind === 'sankey' || kind === 'alluvial') {
    scene.flowNodes = [...(scene.flowNodes ?? []), ...(page.flowNodes ?? [])]
    scene.flowLinks = [...(scene.flowLinks ?? []), ...(page.flowLinks ?? [])]
  } else if (kind === 'chord') {
    scene.chordSectors = [...(scene.chordSectors ?? []), ...(page.chordSectors ?? [])]
    scene.chordRibbons = [...(scene.chordRibbons ?? []), ...(page.chordRibbons ?? [])]
  }

  return {
    scene,
    nextOffset,
    loadedItems: expectedOffset + received,
    totalItems: page.totalItems,
  }
}

export interface LoadGraphSceneOptions {
  signal?: AbortSignal
  startSequence?: number
  checkSequence?: boolean
  onProgress?: (loaded: number, total: number) => void
}

/**
 * Sequentially reads and merges all byte-bounded pages of a graph scene.
 * Resolves to undefined if aborted or if `readPage` signals supersession.
 */
export async function loadGraphScene(
  readPage: (offset: number, sequence: number) => Promise<GraphScenePage | undefined>,
  options: LoadGraphSceneOptions = {},
): Promise<GraphScene | undefined> {
  const { signal, startSequence = 1, checkSequence = true, onProgress } = options
  if (signal?.aborted) return undefined

  let offset = 0
  let sequence = startSequence
  let scene: GraphScene | null = null
  const maxPages = MAX_GRAPH_NODES + MAX_GRAPH_EDGES + 2

  for (let step = 0; step < maxPages; step++) {
    if (signal?.aborted) return undefined
    const page = await readPage(offset, sequence)
    if (signal?.aborted || !page) return undefined

    const merged = mergeGraphScenePage(scene, page, checkSequence ? sequence : null, offset)
    scene = merged.scene
    onProgress?.(merged.loadedItems, merged.totalItems)

    if (merged.nextOffset === null) {
      return scene
    }
    if (merged.nextOffset <= offset) {
      throw new Error('Graph scene paging failed to advance. Refresh the inspector.')
    }
    offset = merged.nextOffset
    sequence++
  }

  throw new Error('Graph scene exceeded maximum page count. Refresh the inspector.')
}

// ------------------------------------------------ SVG geometry helpers

const graphemeSegmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })

export function shortenGraphLabel(label: string, maxGraphemes = 15): string {
  let out = ''
  let count = 0
  for (const { segment } of graphemeSegmenter.segment(label)) {
    if (++count > maxGraphemes) return out + '…'
    out += segment
  }
  return out
}

export function graphDisplayLabel(node: { id: string; label?: string }): string {
  return node.label && node.label.trim() !== '' ? node.label : node.id
}

export function graphNumber(v: number): string {
  if (!Number.isFinite(v)) return '0'
  return numberText(v)
}

export function graphSignedNumber(v: number): string {
  const text = graphNumber(v)
  return v > 0 ? '+' + text : text
}

export function networkNodeRadius(degree: number, maxDegree: number, nodeCount = 0): number {
  const scale = nodeCount > 64 ? 0.44 : nodeCount > 28 ? 0.7 : 1
  if (degree <= 0 || maxDegree <= 0) return 5.5 * scale
  return (5.5 + 6.5 * Math.sqrt(degree / maxDegree)) * scale
}

export function networkEdgeWidth(weight: number, maxWeight: number, edgeCount = 0): number {
  const scale = edgeCount > 300 ? 0.5 : edgeCount > 100 ? 0.72 : 1
  if (weight === 0) return 1.1 * scale
  if (maxWeight > 0 && weight > 0) return (1.2 + 3.0 * Math.sqrt(weight / maxWeight)) * scale
  return 1.6 * scale
}

export function networkEdgePath(
  src: Point,
  dst: Point,
  control1: Point,
  control2: Point,
  mapX: (u: number) => number,
  mapY: (v: number) => number,
): string {
  return `M${mapX(src.x).toFixed(2)} ${mapY(src.y).toFixed(2)} C${mapX(control1.x).toFixed(2)} ${mapY(control1.y).toFixed(2)} ${mapX(control2.x).toFixed(2)} ${mapY(control2.y).toFixed(2)} ${mapX(dst.x).toFixed(2)} ${mapY(dst.y).toFixed(2)}`
}

/**
 * Computes a directed arrowhead polygon placed cleanly on the perimeter of the
 * target node along the incoming tangent of a cubic Bezier curve.
 */
export function networkArrowPoints(
  src: Point,
  dst: Point,
  control1: Point,
  control2: Point,
  targetRadius: number,
  mapX: (u: number) => number,
  mapY: (v: number) => number,
): string {
  const sx = mapX(src.x), sy = mapY(src.y)
  const c1x = mapX(control1.x), c1y = mapY(control1.y)
  const c2x = mapX(control2.x), c2y = mapY(control2.y)
  const tx = mapX(dst.x), ty = mapY(dst.y)

  let dx = tx - c2x
  let dy = ty - c2y
  if (Math.hypot(dx, dy) < 1e-4) {
    dx = tx - c1x
    dy = ty - c1y
  }
  if (Math.hypot(dx, dy) < 1e-4) {
    dx = tx - sx
    dy = ty - sy
  }
  const len = Math.hypot(dx, dy)
  if (len < 1e-4) return ''
  const ux = dx / len
  const uy = dy / len
  const px = -uy
  const py = ux
  const tipOffset = targetRadius + 1.5
  const tipX = tx - ux * tipOffset
  const tipY = ty - uy * tipOffset
  const arrowLen = 7.5
  const arrowHalf = 3.4
  const baseX = tipX - ux * arrowLen
  const baseY = tipY - uy * arrowLen
  return `${tipX.toFixed(2)},${tipY.toFixed(2)} ${(baseX + px * arrowHalf).toFixed(2)},${(baseY + py * arrowHalf).toFixed(2)} ${(baseX - px * arrowHalf).toFixed(2)},${(baseY - py * arrowHalf).toFixed(2)}`
}

export function flowRibbonPath(
  srcX: number,
  dstX: number,
  from: Span,
  to: Span,
  weight: number,
  bx: (normX: number) => number,
  by: (normY: number) => number,
  barW: number,
): { d: string; dashed: boolean } {
  const x0 = bx(srcX) + barW
  const x1 = bx(dstX)
  const mx = (x0 + x1) / 2
  const y0a = by(from.start)
  const y0b = by(from.end)
  const y1a = by(to.start)
  const y1b = by(to.end)
  if (weight === 0) {
    return {
      d: `M${x0.toFixed(2)} ${y0a.toFixed(2)} C${mx.toFixed(2)} ${y0a.toFixed(2)} ${mx.toFixed(2)} ${y1a.toFixed(2)} ${x1.toFixed(2)} ${y1a.toFixed(2)}`,
      dashed: true,
    }
  }
  const d =
    `M${x0.toFixed(2)} ${y0a.toFixed(2)} ` +
    `C${mx.toFixed(2)} ${y0a.toFixed(2)} ${mx.toFixed(2)} ${y1a.toFixed(2)} ${x1.toFixed(2)} ${y1a.toFixed(2)} ` +
    `L${x1.toFixed(2)} ${y1b.toFixed(2)} ` +
    `C${mx.toFixed(2)} ${y1b.toFixed(2)} ${mx.toFixed(2)} ${y0b.toFixed(2)} ${x0.toFixed(2)} ${y0b.toFixed(2)} Z`
  return { d, dashed: false }
}

export function polarPoint(cx: number, cy: number, radius: number, theta: number): [number, number] {
  return [cx + radius * Math.sin(theta), cy - radius * Math.cos(theta)]
}

export function chordSectorGeometry(
  arc: Span,
  cx: number,
  cy: number,
  rOuter: number,
  rInner: number,
): { kind: 'full' | 'arc' | 'dot'; d: string; dotX: number; dotY: number; midAngle: number } {
  const span = arc.end - arc.start
  const midAngle = (arc.start + arc.end) / 2
  if (span >= 2 * Math.PI - 1e-9) {
    return { kind: 'full', d: '', dotX: cx, dotY: cy, midAngle }
  }
  if (span > 0) {
    const [ox1, oy1] = polarPoint(cx, cy, rOuter, arc.start)
    const [ox2, oy2] = polarPoint(cx, cy, rOuter, arc.end)
    const [ix2, iy2] = polarPoint(cx, cy, rInner, arc.end)
    const [ix1, iy1] = polarPoint(cx, cy, rInner, arc.start)
    const large = span > Math.PI ? 1 : 0
    const d =
      `M${ox1.toFixed(2)} ${oy1.toFixed(2)} ` +
      `A${rOuter.toFixed(1)} ${rOuter.toFixed(1)} 0 ${large} 1 ${ox2.toFixed(2)} ${oy2.toFixed(2)} ` +
      `L${ix2.toFixed(2)} ${iy2.toFixed(2)} ` +
      `A${rInner.toFixed(1)} ${rInner.toFixed(1)} 0 ${large} 0 ${ix1.toFixed(2)} ${iy1.toFixed(2)} Z`
    return { kind: 'arc', d, dotX: 0, dotY: 0, midAngle }
  }
  const [dotX, dotY] = polarPoint(cx, cy, (rOuter + rInner) / 2, arc.start)
  return { kind: 'dot', d: '', dotX, dotY, midAngle }
}

export function chordRibbonGeometry(
  link: Ribbon,
  directed: boolean,
  cx: number,
  cy: number,
  rIn: number,
): { d: string; dashed: boolean; tipPoints: string } {
  if (link.weight === 0) {
    const [sx, sy] = polarPoint(cx, cy, rIn, link.from.start)
    const [tx, ty] = polarPoint(cx, cy, rIn, link.to.start)
    return {
      d: `M${sx.toFixed(2)} ${sy.toFixed(2)} Q${cx.toFixed(2)} ${cy.toFixed(2)} ${tx.toFixed(2)} ${ty.toFixed(2)}`,
      dashed: true,
      tipPoints: '',
    }
  }
  const lerpCenter = (x: number, y: number, t: number): [number, number] => [x + (cx - x) * t, y + (cy - y) * t]
  const sa1 = link.from.start, sa2 = link.from.end
  const ta1 = link.to.start, ta2 = link.to.end
  const rTarget = directed ? rIn - 7 : rIn
  const [sx1, sy1] = polarPoint(cx, cy, rIn, sa1)
  const [sx2, sy2] = polarPoint(cx, cy, rIn, sa2)
  const [tx1, ty1] = polarPoint(cx, cy, rTarget, ta1)
  const [tx2, ty2] = polarPoint(cx, cy, rTarget, ta2)
  const pull = link.source === link.target ? 0.72 : 0.68
  const [c1x, c1y] = lerpCenter(sx2, sy2, pull)
  const [c2x, c2y] = lerpCenter(tx1, ty1, pull)
  const [c3x, c3y] = lerpCenter(tx2, ty2, pull)
  const [c4x, c4y] = lerpCenter(sx1, sy1, pull)
  const largeSrc = sa2 - sa1 > Math.PI ? 1 : 0
  const largeDst = ta2 - ta1 > Math.PI ? 1 : 0
  const d =
    `M${sx1.toFixed(2)} ${sy1.toFixed(2)} ` +
    `A${rIn.toFixed(1)} ${rIn.toFixed(1)} 0 ${largeSrc} 1 ${sx2.toFixed(2)} ${sy2.toFixed(2)} ` +
    `C${c1x.toFixed(2)} ${c1y.toFixed(2)} ${c2x.toFixed(2)} ${c2y.toFixed(2)} ${tx1.toFixed(2)} ${ty1.toFixed(2)} ` +
    `A${rTarget.toFixed(1)} ${rTarget.toFixed(1)} 0 ${largeDst} 1 ${tx2.toFixed(2)} ${ty2.toFixed(2)} ` +
    `C${c3x.toFixed(2)} ${c3y.toFixed(2)} ${c4x.toFixed(2)} ${c4y.toFixed(2)} ${sx1.toFixed(2)} ${sy1.toFixed(2)} Z`

  let tipPoints = ''
  if (directed) {
    const midT = (ta1 + ta2) / 2
    const [tipX, tipY] = polarPoint(cx, cy, rIn, midT)
    const [b1x, b1y] = polarPoint(cx, cy, rTarget - 1.5, ta1 + (ta2 - ta1) * 0.25)
    const [b2x, b2y] = polarPoint(cx, cy, rTarget - 1.5, ta1 + (ta2 - ta1) * 0.75)
    tipPoints = `${tipX.toFixed(2)},${tipY.toFixed(2)} ${b1x.toFixed(2)},${b1y.toFixed(2)} ${b2x.toFixed(2)},${b2y.toFixed(2)}`
  }
  return { d, dashed: false, tipPoints }
}

// ------------------------------------------------ deterministic local preview

class NeumaierSum {
  value = 0
  correction = 0
  add(v: number) {
    const t = this.value + v
    if (this.value >= v) this.correction += (this.value - t) + v
    else this.correction += (v - t) + this.value
    this.value = t
  }
  total() {
    return this.value + this.correction
  }
}

function classifyCell(v: Value, isFormulaCell: boolean): string {
  if (v.kind === 'number' && Number.isFinite(v.num)) return 'number'
  if (v.kind === 'empty') return 'blank'
  if (v.kind === 'bool') return 'boolean'
  if (v.kind === 'text') return !v.text && isFormulaCell ? 'formulaEmpty' : 'text'
  return 'error'
}

interface RawNode { id: string; label: string; ref: string }
interface RawEdge { id: string; source: string; target: string; weight: number; ref: string }
interface Vertex extends RawNode { in: number; out: number; degree: number }

function prepareLocalGraph(nodesInput: RawNode[], edgesInput: RawEdge[]): {
  nodes: Vertex[]
  edges: RawEdge[]
  index: Map<string, number>
  total: number
  problem: string
} {
  if (nodesInput.length === 0 || nodesInput.length > MAX_GRAPH_NODES || edgesInput.length > MAX_GRAPH_EDGES) {
    return {
      nodes: [], edges: [], index: new Map(), total: 0,
      problem: `Select 1–${MAX_GRAPH_NODES} nodes and at most ${MAX_GRAPH_EDGES} edges.`,
    }
  }
  const nodes: Vertex[] = nodesInput
    .map(n => ({ ...n, in: 0, out: 0, degree: 0 }))
    .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
  const edges = edgesInput
    .slice()
    .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))

  const index = new Map<string, number>()
  for (let i = 0; i < nodes.length; i++) {
    if (index.has(nodes[i].id)) {
      return {
        nodes: [], edges: [], index: new Map(), total: 0,
        problem: `Duplicate node "${nodes[i].id}" at ${nodes[i].ref}.`,
      }
    }
    index.set(nodes[i].id, i)
  }

  const inSums = nodes.map(() => new NeumaierSum())
  const outSums = nodes.map(() => new NeumaierSum())
  const total = new NeumaierSum()
  for (const e of edges) {
    const si = index.get(e.source)
    const ti = index.get(e.target)
    if (si === undefined || ti === undefined) {
      const missing = si === undefined ? e.source : e.target
      return {
        nodes: [], edges: [], index: new Map(), total: 0,
        problem: `Edge ${e.id} at ${e.ref} references missing node "${missing}".`,
      }
    }
    total.add(e.weight)
    if (!Number.isFinite(total.value) || !Number.isFinite(total.total())) {
      return {
        nodes: [], edges: [], index: new Map(), total: 0,
        problem: `Edge ${e.id} at ${e.ref}: total overflow, rescale weights.`,
      }
    }
    inSums[ti].add(e.weight)
    outSums[si].add(e.weight)
    nodes[si].degree++
    nodes[ti].degree++
  }
  for (let i = 0; i < nodes.length; i++) {
    nodes[i].in = inSums[i].total()
    nodes[i].out = outSums[i].total()
  }
  return { nodes, edges, index, total: total.total(), problem: '' }
}

function mulberry32(seed: number) {
  let s = (seed >>> 0) || 1
  return () => {
    s = (s + 0x6d2b79f5) >>> 0
    let t = Math.imul(s ^ (s >>> 15), 1 | s)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

function layoutLocalNetwork(
  nodes: Vertex[],
  edges: RawEdge[],
  index: Map<string, number>,
  mode: GraphLayoutMode,
  seed: number,
  iterations: number,
): { nodes: Position[]; edges: Curve[] } {
  const n = nodes.length
  const pts: Point[] = Array.from({ length: n }, () => ({ x: 0.5, y: 0.5 }))

  if (n > 1) {
    if (mode === 'radial') {
      const order = nodes.map((_, i) => i).sort((a, b) => nodes[b].degree - nodes[a].degree || a - b)
      const rings = n <= 12 ? 1 : 2
      order.forEach((idx, rank) => {
        const ring = rings === 1 ? 0 : rank < Math.ceil(n / 3) ? 0 : 1
        const ringCount = rings === 1 ? n : ring === 0 ? Math.ceil(n / 3) : n - Math.ceil(n / 3)
        const pos = ring === 0 ? rank : rank - Math.ceil(n / 3)
        const r = rings === 1 ? 0.38 : ring === 0 ? 0.2 : 0.4
        const angle = (2 * Math.PI * pos) / ringCount - Math.PI / 2
        pts[idx] = { x: 0.5 + r * Math.cos(angle), y: 0.5 + r * Math.sin(angle) }
      })
    } else if (mode === 'packed') {
      const cols = Math.ceil(Math.sqrt(n))
      const rows = Math.ceil(n / cols)
      for (let i = 0; i < n; i++) {
        const col = i % cols
        const row = Math.floor(i / cols)
        pts[i] = {
          x: cols === 1 ? 0.5 : 0.14 + (0.72 * col) / (cols - 1),
          y: rows === 1 ? 0.5 : 0.14 + (0.72 * row) / (rows - 1),
        }
      }
    } else {
      const connected: number[] = []
      const isolated: number[] = []
      for (let i = 0; i < n; i++) {
        if (nodes[i].degree > 0) connected.push(i)
        else isolated.push(i)
      }
      const rng = mulberry32(seed)
      const active = connected.length > 0 ? connected : isolated
      for (const idx of active) {
        pts[idx] = { x: 0.14 + 0.72 * rng(), y: 0.18 + 0.68 * rng() }
      }
      if (active.length > 1) {
        const steps = Math.min(iterations > 0 ? iterations : DEFAULT_GRAPH_ITERATIONS, 64)
        const k = Math.sqrt(0.55 / active.length)
        const disp = Array.from({ length: n }, () => ({ x: 0, y: 0 }))
        for (let it = 0; it < steps; it++) {
          const temp = 0.12 * (1 - it / (steps + 1))
          for (const idx of active) { disp[idx].x = 0; disp[idx].y = 0 }
          for (let a = 0; a < active.length; a++) {
            const i = active[a]
            for (let b = a + 1; b < active.length; b++) {
              const j = active[b]
              let dx = pts[i].x - pts[j].x
              let dy = pts[i].y - pts[j].y
              let dist = Math.hypot(dx, dy)
              if (dist < 1e-4) { dx = 1e-3; dy = 0; dist = 1e-3 }
              const f = (k * k) / dist
              const fx = (dx / dist) * f
              const fy = (dy / dist) * f
              disp[i].x += fx; disp[i].y += fy
              disp[j].x -= fx; disp[j].y -= fy
            }
          }
          for (const e of edges) {
            const si = index.get(e.source)!
            const ti = index.get(e.target)!
            if (si === ti) continue
            const dx = pts[si].x - pts[ti].x
            const dy = pts[si].y - pts[ti].y
            const dist = Math.max(1e-4, Math.hypot(dx, dy))
            const f = (dist * dist) / k
            const fx = (dx / dist) * f
            const fy = (dy / dist) * f
            disp[si].x -= fx; disp[si].y -= fy
            disp[ti].x += fx; disp[ti].y += fy
          }
          for (const idx of active) {
            disp[idx].x += (0.5 - pts[idx].x) * 0.05
            disp[idx].y += (0.55 - pts[idx].y) * 0.05
            const d = Math.hypot(disp[idx].x, disp[idx].y)
            if (d > 0) {
              const step = Math.min(d, temp)
              pts[idx].x += (disp[idx].x / d) * step
              pts[idx].y += (disp[idx].y / d) * step
            }
          }
        }
        let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity
        for (const idx of active) {
          const p = pts[idx]
          if (p.x < minX) minX = p.x
          if (p.x > maxX) maxX = p.x
          if (p.y < minY) minY = p.y
          if (p.y > maxY) maxY = p.y
        }
        const topOffset = isolated.length > 0 && connected.length > 0 ? 0.26 : 0.14
        const availH = 0.88 - topOffset
        const availW = 0.72
        const spanX = Math.max(maxX - minX, 1e-6)
        const spanY = Math.max(maxY - minY, 1e-6)
        const scale = Math.min(availW / spanX, availH / spanY)
        const padX = (1 - (maxX - minX) * scale) / 2
        const padY = topOffset + (availH - (maxY - minY) * scale) / 2
        for (const idx of active) {
          pts[idx].x = padX + (pts[idx].x - minX) * scale
          pts[idx].y = padY + (pts[idx].y - minY) * scale
        }
      }
      if (isolated.length > 0 && connected.length > 0) {
        isolated.forEach((idx, rank) => {
          pts[idx] = {
            x: isolated.length === 1 ? 0.5 : 0.16 + (0.68 * rank) / (isolated.length - 1),
            y: 0.11,
          }
        })
      }
    }
  }

  const pairCounts = new Map<string, number>()
  const pairSeen = new Map<string, number>()
  for (const e of edges) {
    const key = e.source < e.target ? `${e.source}\0${e.target}` : `${e.target}\0${e.source}`
    pairCounts.set(key, (pairCounts.get(key) ?? 0) + 1)
  }

  const curves: Curve[] = edges.map(e => {
    const sp = pts[index.get(e.source)!]
    const tp = pts[index.get(e.target)!]
    if (e.source === e.target) {
      const r = 0.08
      return {
        ...e,
        control1: { x: sp.x - r, y: sp.y - r * 1.4 },
        control2: { x: sp.x + r, y: sp.y - r * 1.4 },
      }
    }
    const key = e.source < e.target ? `${e.source}\0${e.target}` : `${e.target}\0${e.source}`
    const totalParallel = pairCounts.get(key) ?? 1
    const rank = pairSeen.get(key) ?? 0
    pairSeen.set(key, rank + 1)
    const offset = totalParallel === 1 ? 0 : (rank - (totalParallel - 1) / 2) * 0.08
    const dx = tp.x - sp.x
    const dy = tp.y - sp.y
    const len = Math.max(1e-4, Math.hypot(dx, dy))
    const nx = (-dy / len) * offset
    const ny = (dx / len) * offset
    return {
      ...e,
      control1: { x: sp.x + dx / 3 + nx, y: sp.y + dy / 3 + ny },
      control2: { x: sp.x + (2 * dx) / 3 + nx, y: sp.y + (2 * dy) / 3 + ny },
    }
  })

  return {
    nodes: nodes.map((v, i) => ({ ...v, x: pts[i].x, y: pts[i].y })),
    edges: curves,
  }
}

function layoutLocalFlow(
  nodes: Vertex[],
  edges: RawEdge[],
  index: Map<string, number>,
): { nodes: Block[]; links: Ribbon[]; problem: string } {
  const n = nodes.length
  const outgoing: number[][] = Array.from({ length: n }, () => [])
  const inDegree = new Array<number>(n).fill(0)
  for (let k = 0; k < edges.length; k++) {
    const si = index.get(edges[k].source)!
    const ti = index.get(edges[k].target)!
    outgoing[si].push(k)
    inDegree[ti]++
  }

  const rem = inDegree.slice()
  const stages = new Array<number>(n).fill(0)
  const queue: number[] = []
  for (let i = 0; i < n; i++) {
    if (rem[i] === 0) queue.push(i)
  }
  let visited = 0
  for (let head = 0; head < queue.length; head++) {
    const u = queue[head]
    visited++
    for (const k of outgoing[u]) {
      const v = index.get(edges[k].target)!
      if (stages[u] + 1 > stages[v]) stages[v] = stages[u] + 1
      rem[v]--
      if (rem[v] === 0) queue.push(v)
    }
  }
  if (visited < n) {
    const cyc = edges.find(e => rem[index.get(e.source)!] > 0 && rem[index.get(e.target)!] > 0) ?? edges[0]
    return {
      nodes: [], links: [],
      problem: cyc ? `Sankey cycle through edge "${cyc.id}" at ${cyc.ref}.` : 'Sankey graph contains a cycle.',
    }
  }

  let maxStage = 0
  for (const s of stages) if (s > maxStage) maxStage = s
  const columns: number[][] = Array.from({ length: maxStage + 1 }, () => [])
  for (let i = 0; i < n; i++) columns[stages[i]].push(i)

  const gap = 0.03
  let scale = Infinity
  for (const col of columns) {
    let colWeight = 0
    for (const idx of col) colWeight += Math.max(nodes[idx].in, nodes[idx].out)
    const avail = Math.max(0.1, 1 - gap * Math.max(0, col.length - 1))
    if (colWeight > 0) scale = Math.min(scale, avail / colWeight)
  }
  if (!Number.isFinite(scale)) scale = 0

  const blocks: Block[] = new Array(n)
  for (let s = 0; s <= maxStage; s++) {
    const col = columns[s]
    const x = maxStage === 0 ? 0.5 : s / maxStage
    let y = 0
    for (const idx of col) {
      const v = nodes[idx]
      const h = Math.max(v.in, v.out) * scale
      const diff = v.in - v.out
      const internal = inDegree[idx] > 0 && outgoing[idx].length > 0
      const imbalanced = internal && Math.abs(diff) > 1e-12 * Math.max(v.in, v.out)
      blocks[idx] = {
        ...v,
        stage: s,
        x,
        span: { start: y, end: y + h },
        difference: diff,
        imbalanced,
      }
      y += h + gap
    }
  }

  const outCursor = blocks.map(b => b.span.start)
  const inCursor = blocks.map(b => b.span.start)
  const links: Ribbon[] = edges.map(e => {
    const si = index.get(e.source)!
    const ti = index.get(e.target)!
    const h = e.weight * scale
    const from: Span = { start: outCursor[si], end: outCursor[si] + h }
    const to: Span = { start: inCursor[ti], end: inCursor[ti] + h }
    outCursor[si] += h
    inCursor[ti] += h
    return { ...e, from, to }
  })

  return { nodes: blocks, links, problem: '' }
}

function layoutLocalChord(
  nodes: Vertex[],
  edges: RawEdge[],
  index: Map<string, number>,
  total: number,
  directed: boolean,
): { nodes: Sector[]; links: Ribbon[]; problem: string } {
  if (total === 0) {
    return { nodes: [], links: [], problem: 'Chord charts need positive total weight.' }
  }
  const n = nodes.length
  const gap = Math.min(0.03, Math.PI / (2 * n))
  const half = (2 * Math.PI - n * gap) / 2
  const sectors: Sector[] = new Array(n)
  const cursor = new Array<number>(n).fill(0)
  let angle = 0
  for (let i = 0; i < n; i++) {
    cursor[i] = angle
    const span = (nodes[i].in / total + nodes[i].out / total) * half
    sectors[i] = { ...nodes[i], arc: { start: angle, end: angle + span } }
    angle += span + gap
  }
  const links: Ribbon[] = new Array(edges.length)
  for (let k = 0; k < edges.length; k++) {
    const e = edges[k]
    const si = index.get(e.source)!
    const ti = index.get(e.target)!
    const w = (e.weight / total) * half
    const from: Span = { start: cursor[si], end: cursor[si] + w }
    cursor[si] += w
    let to: Span = { start: 0, end: 0 }
    if (!directed) {
      to = { start: cursor[ti], end: cursor[ti] + w }
      cursor[ti] += w
    }
    links[k] = { ...e, from, to }
  }
  if (directed) {
    for (let k = 0; k < edges.length; k++) {
      const e = edges[k]
      const ti = index.get(e.target)!
      const w = (e.weight / total) * half
      links[k].to = { start: cursor[ti], end: cursor[ti] + w }
      cursor[ti] += w
    }
  }
  return { nodes: sectors, links, problem: '' }
}

/**
 * Computes graph validation, column metadata, exclusions, and a lightweight
 * deterministic local preview scene (matching internal/spreadsheets/graph.go).
 */
export function buildLocalGraphPlot(
  range: ChartRange,
  value: (row: number, col: number) => Value,
  headers: 'auto' | 'first' | 'none',
  type: GraphChartType,
  rawOptions: GraphOptions | null | undefined,
  formula?: (row: number, col: number) => boolean,
  nodeSource?: GraphNodeTableSource | null,
  sheetNames?: readonly string[],
): GraphPlot {
  const rows = rangeRows(range)
  const cols = range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i)
  const colNames = cols.map(c => columnName(c))

  const normalized = rawOptions ? normalizeGraphOptions(type, rawOptions) : null
  const optionErr = graphProblem(type, normalized, colNames, sheetNames)

  // Determine which columns feed header detection (matching graph.go lines 328-337).
  const roleCols: number[] = []
  if (!optionErr && normalized) {
    if (type === 'alluvial') {
      for (const st of normalized.stages ?? []) roleCols.push(columnIndex(st))
      if (normalized.weight) roleCols.push(columnIndex(normalized.weight))
    } else {
      if (normalized.source) roleCols.push(columnIndex(normalized.source))
      if (normalized.target) roleCols.push(columnIndex(normalized.target))
      if (normalized.weight) roleCols.push(columnIndex(normalized.weight))
    }
  } else {
    roleCols.push(...cols)
  }

  const header =
    headers === 'first' ||
    (headers === 'auto' &&
      rows > 1 &&
      roleCols.length > 0 &&
      roleCols.every(col => {
        const v = value(range.start.row, col)
        return v.kind === 'text' && v.text.trim() !== ''
      }))

  const columns: GraphColumn[] = cols.map((col, idx) => {
    const colLetter = colNames[idx]
    const top = header ? valueText(value(range.start.row, col)).trim() : ''
    return { column: colLetter, name: top || `Column ${colLetter}` }
  })

  const firstRow = range.start.row + (header ? 1 : 0)
  const dataRows = Math.max(0, range.end.row - firstRow + 1)
  const seriesCount =
    normalized && !optionErr
      ? type === 'alluvial'
        ? (normalized.stages?.length ?? 0) + 1
        : normalized.weight
          ? 3
          : 2
      : cols.length

  const emptyPlot = (problem: string): GraphPlot => ({
    problem,
    columns,
    options: normalized,
    scene: null,
    header,
    firstRow: firstRow + 1,
    included: 0,
    excluded: {},
    diagnostics: [],
    warnings: [],
    rows: dataRows,
    seriesCount,
  })

  if (optionErr || !normalized) return emptyPlot(optionErr || 'Assign graph columns to preview this chart.')

  const excluded: Record<string, number> = {}
  const diagnostics: GraphDiagnostic[] = []
  const recordExclusion = (ref: string, reason: string, error?: string) => {
    excluded[reason] = (excluded[reason] ?? 0) + 1
    if (diagnostics.length < MAX_GRAPH_DIAGNOSTICS) {
      diagnostics.push(reason === 'error' && error ? { ref, reason, error } : { ref, reason })
    }
  }

  let included = 0

  if (type === 'alluvial') {
    const stageCols = (normalized.stages ?? []).map(columnIndex)
    const stageNames = (normalized.stages ?? []).map((colName, idx) => {
      if (header) {
        const text = valueText(value(range.start.row, stageCols[idx])).trim()
        if (text) return text
      }
      return colName
    })
    const wCol = columnIndex(normalized.weight!)
    const pathTotal = new NeumaierSum()
    const paths: { id: string; ref: string; stages: RawNode[]; weight: number }[] = []

    for (let row = firstRow; row <= range.end.row; row++) {
      const wRef = cellRef({ row, col: wCol })
      const vW = value(row, wCol)
      const wKind = classifyCell(vW, !!formula?.(row, wCol))
      if (wKind === 'number' && vW.kind === 'number') {
        if (!Number.isFinite(vW.num) || vW.num < 0) {
          return emptyPlot(`${wRef}: graph weight must be finite and nonnegative.`)
        }
      }
      let skip = false
      if (wKind !== 'number') {
        recordExclusion(wRef, wKind, vW.kind === 'error' ? vW.text : undefined)
        skip = true
      }
      const stages: RawNode[] = []
      for (const col of stageCols) {
        const ref = cellRef({ row, col })
        const v = value(row, col)
        const kind = classifyCell(v, !!formula?.(row, col))
        const text = valueText(v)
        if (kind === 'blank' || kind === 'formulaEmpty' || kind === 'error' || text.trim() === '') {
          recordExclusion(ref, kind === 'text' ? 'blank' : kind, v.kind === 'error' ? v.text : undefined)
          skip = true
          continue
        }
        stages.push({ id: text, label: text, ref })
      }
      if (skip || vW.kind !== 'number') continue
      paths.push({
        id: `r${row + 1}`,
        ref: cellRef({ row, col: stageCols[0] }),
        stages,
        weight: vW.num,
      })
      included++
      pathTotal.add(vW.num)
    }

    if (paths.length === 0) return emptyPlot('Select at least one valid alluvial path.')
    if (paths.length > Math.floor(MAX_GRAPH_EDGES / (stageCols.length - 1))) {
      return emptyPlot(`Select 2–${MAX_GRAPH_STAGES} stages and at most ${MAX_GRAPH_EDGES} transitions.`)
    }

    const categories = new Map<string, string>()
    const rawNodes: RawNode[] = []
    const rawEdges: RawEdge[] = []
    paths.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
    for (const p of paths) {
      let prev = ''
      for (let s = 0; s < p.stages.length; s++) {
        const st = p.stages[s]
        const scopedId = `${String(s).padStart(2, '0')}:${st.id}`
        if (!categories.has(scopedId)) {
          if (categories.size >= MAX_GRAPH_NODES) {
            return emptyPlot(`Select at most ${MAX_GRAPH_NODES} stage categories.`)
          }
          categories.set(scopedId, st.label)
          rawNodes.push({ id: scopedId, label: st.label, ref: st.ref })
        }
        if (s > 0) {
          rawEdges.push({
            id: `${p.id}:${String(s - 1).padStart(2, '0')}`,
            source: prev,
            target: scopedId,
            weight: p.weight,
            ref: p.ref,
          })
        }
        prev = scopedId
      }
    }

    const prepared = prepareLocalGraph(rawNodes, rawEdges)
    if (prepared.problem) return emptyPlot(prepared.problem)
    const flow = layoutLocalFlow(prepared.nodes, prepared.edges, prepared.index)
    if (flow.problem) return emptyPlot(flow.problem)

    let isolatedCount = 0
    let imbalancedCount = 0
    for (const b of flow.nodes) {
      if (b.degree === 0) isolatedCount++
      if (b.imbalanced) imbalancedCount++
    }
    const summary: GraphSummary = {
      kind: 'alluvial',
      nodeCount: flow.nodes.length,
      edgeCount: flow.links.length,
      totalWeight: pathTotal.total(),
      isolatedCount,
      imbalancedCount: imbalancedCount || undefined,
      stageCount: stageCols.length,
    }
    const warnings: string[] = []
    if (imbalancedCount > 0) {
      warnings.push(`${imbalancedCount} internal ${imbalancedCount === 1 ? 'node has' : 'nodes have'} unbalanced incoming and outgoing totals.`)
    }
    return {
      problem: '',
      columns,
      options: normalized,
      scene: { kind: 'alluvial', summary, stageNames, flowNodes: flow.nodes, flowLinks: flow.links },
      header,
      firstRow: firstRow + 1,
      included,
      excluded,
      diagnostics,
      warnings,
      rows: dataRows,
      seriesCount,
    }
  }

  // Network, Sankey, or Chord.
  const rawNodes: RawNode[] = []
  let canonicalNodeRange = ''
  let resolvedNodeSheet = ''

  if (normalized.nodeRange) {
    const nr = parseRange(normalized.nodeRange)
    if (!nr) return emptyPlot('Enter a valid node range.')
    if (rangeRows(nr) * rangeCols(nr) > MAX_GRAPH_CELLS) {
      return emptyPlot(`Node range exceeds ${MAX_GRAPH_CELLS} cells.`)
    }
    if (normalized.nodeSheet && !nodeSource) {
      return emptyPlot(`No sheet named "${normalized.nodeSheet}" for the node table.`)
    }
    canonicalNodeRange = `${cellRef(nr.start)}:${cellRef(nr.end)}`
    const readNode = nodeSource?.value ?? value
    const nodeFormula = nodeSource?.formula ?? formula
    if (nodeSource?.explicitSheet) resolvedNodeSheet = nodeSource.sheetName
    const nodeHeader =
      headers === 'first' ||
      (headers === 'auto' && header && rangeRows(nr) > 1 && (nr.start.row === range.start.row || nr.start.row === 0))
    const nodeFirst = nr.start.row + (nodeHeader ? 1 : 0)
    const idCol = normalized.nodeId ? columnIndex(normalized.nodeId) : nr.start.col
    const labelCol = normalized.nodeLabel ? columnIndex(normalized.nodeLabel) : -1

    for (let row = nodeFirst; row <= nr.end.row; row++) {
      const idRef = cellRef({ row, col: idCol })
      const vId = readNode(row, idCol)
      const idKind = classifyCell(vId, !!nodeFormula?.(row, idCol))
      const idText = valueText(vId)
      if (idKind === 'blank' || idKind === 'formulaEmpty' || idKind === 'error' || idText.trim() === '') {
        const diagRef = resolvedNodeSheet ? `${resolvedNodeSheet}!${idRef}` : idRef
        recordExclusion(diagRef, idKind === 'text' ? 'blank' : idKind, vId.kind === 'error' ? vId.text : undefined)
        continue
      }
      let label = ''
      if (labelCol >= 0) {
        const lblRef = cellRef({ row, col: labelCol })
        const vLbl = readNode(row, labelCol)
        const lblKind = classifyCell(vLbl, !!nodeFormula?.(row, labelCol))
        if (lblKind === 'error') {
          return emptyPlot(`${lblRef}: node label error ${vLbl.kind === 'error' ? vLbl.text : ''}.`)
        }
        if (lblKind !== 'blank' && lblKind !== 'formulaEmpty') {
          label = valueText(vLbl)
        }
      }
      rawNodes.push({ id: idText, label, ref: idRef })
    }
  }

  const srcCol = columnIndex(normalized.source!)
  const dstCol = columnIndex(normalized.target!)
  const wCol = normalized.weight ? columnIndex(normalized.weight) : -1
  const derived = new Map<string, string>()
  const rawEdges: RawEdge[] = []
  const edgeTotal = new NeumaierSum()

  for (let row = firstRow; row <= range.end.row; row++) {
    let weight = 1
    let skip = false
    if (wCol >= 0) {
      const wRef = cellRef({ row, col: wCol })
      const vW = value(row, wCol)
      const wKind = classifyCell(vW, !!formula?.(row, wCol))
      if (wKind === 'number' && vW.kind === 'number') {
        if (!Number.isFinite(vW.num) || vW.num < 0) {
          return emptyPlot(`${wRef}: graph weight must be finite and nonnegative.`)
        }
        weight = vW.num
      } else {
        recordExclusion(wRef, wKind, vW.kind === 'error' ? vW.text : undefined)
        skip = true
      }
    }
    const srcRef = cellRef({ row, col: srcCol })
    const vSrc = value(row, srcCol)
    const srcKind = classifyCell(vSrc, !!formula?.(row, srcCol))
    const srcText = valueText(vSrc)
    if (srcKind === 'blank' || srcKind === 'formulaEmpty' || srcKind === 'error' || srcText.trim() === '') {
      recordExclusion(srcRef, srcKind === 'text' ? 'blank' : srcKind, vSrc.kind === 'error' ? vSrc.text : undefined)
      skip = true
    }
    const dstRef = cellRef({ row, col: dstCol })
    const vDst = value(row, dstCol)
    const dstKind = classifyCell(vDst, !!formula?.(row, dstCol))
    const dstText = valueText(vDst)
    if (dstKind === 'blank' || dstKind === 'formulaEmpty' || dstKind === 'error' || dstText.trim() === '') {
      recordExclusion(dstRef, dstKind === 'text' ? 'blank' : dstKind, vDst.kind === 'error' ? vDst.text : undefined)
      skip = true
    }
    if (skip) continue
    if (!normalized.nodeRange) {
      if (!derived.has(srcText)) derived.set(srcText, srcRef)
      if (!derived.has(dstText)) derived.set(dstText, dstRef)
    }
    rawEdges.push({
      id: `row:${row + 1}`,
      source: srcText,
      target: dstText,
      weight,
      ref: srcRef,
    })
    included++
    edgeTotal.add(weight)
  }

  if (!normalized.nodeRange) {
    for (const [id, ref] of derived) rawNodes.push({ id, label: '', ref })
  }

  const prepared = prepareLocalGraph(rawNodes, rawEdges)
  if (prepared.problem) return emptyPlot(prepared.problem)

  const summary: GraphSummary = {
    kind: type,
    nodeCount: prepared.nodes.length,
    edgeCount: prepared.edges.length,
    totalWeight: edgeTotal.total(),
    isolatedCount: 0,
    ...(canonicalNodeRange ? { nodeRange: canonicalNodeRange } : {}),
    ...(resolvedNodeSheet ? { nodeSheet: resolvedNodeSheet } : {}),
  }
  const warnings: string[] = []
  let scene: GraphScene

  if (type === 'network') {
    const mode = (normalized.layout || 'force') as GraphLayoutMode
    const seed = normalized.seed ?? 0
    const iters = mode === 'force' ? (normalized.iterations || DEFAULT_GRAPH_ITERATIONS) : 0
    const net = layoutLocalNetwork(prepared.nodes, prepared.edges, prepared.index, mode, seed, iters)
    for (const node of net.nodes) if (node.degree === 0) summary.isolatedCount++
    summary.layout = mode
    summary.seed = seed
    summary.iterations = iters
    if (normalized.directed) summary.directed = true
    scene = { kind: 'network', summary, networkNodes: net.nodes, networkEdges: net.edges }
  } else if (type === 'sankey') {
    const flow = layoutLocalFlow(prepared.nodes, prepared.edges, prepared.index)
    if (flow.problem) return emptyPlot(flow.problem)
    let maxStage = 0
    let imbalancedCount = 0
    for (const b of flow.nodes) {
      if (b.stage > maxStage) maxStage = b.stage
      if (b.degree === 0) summary.isolatedCount++
      if (b.imbalanced) imbalancedCount++
    }
    if (flow.nodes.length > 0) summary.stageCount = maxStage + 1
    if (imbalancedCount > 0) {
      summary.imbalancedCount = imbalancedCount
      warnings.push(`${imbalancedCount} internal ${imbalancedCount === 1 ? 'node has' : 'nodes have'} unbalanced incoming and outgoing totals.`)
    }
    scene = { kind: 'sankey', summary, flowNodes: flow.nodes, flowLinks: flow.links }
  } else {
    const chord = layoutLocalChord(prepared.nodes, prepared.edges, prepared.index, prepared.total, !!normalized.directed)
    if (chord.problem) return emptyPlot(chord.problem)
    for (const sec of chord.nodes) if (sec.degree === 0) summary.isolatedCount++
    if (normalized.directed) summary.directed = true
    scene = { kind: 'chord', summary, chordSectors: chord.nodes, chordRibbons: chord.links }
  }

  if (summary.isolatedCount > 0) {
    warnings.push(`${summary.isolatedCount} isolated ${summary.isolatedCount === 1 ? 'node has' : 'nodes have'} no incident edges.`)
  }

  return {
    problem: '',
    columns,
    options: normalized,
    scene,
    header,
    firstRow: firstRow + 1,
    included,
    excluded,
    diagnostics,
    warnings,
    rows: dataRows,
    seriesCount,
  }
}
