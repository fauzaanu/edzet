// Native offline maps (geomap, markermap, arcmap): option normalization,
// validation, strict byte-paged desktop scene consumer, pure SVG geometry &
// color helpers, and a deterministic offline local preview fallback for saved
// sheet cards and unit tests.
import type {
  MapArc,
  MapDiagnostic,
  MapMarkerCluster,
  MapOptions,
  MapRegionMark,
  MapScenePage,
  MapSummary,
} from '../../../bindings/edzet/internal/spreadsheets/models'
import type { Point as MapPoint } from '../../../bindings/edzet/internal/spreadsheets/geomaps/models'
import type { ChartRange } from './chartSource'
import { chartSource } from './chartSource'
import { numberText, valueText, type Value } from './formula'
import { cellRef, columnName, parseCell, rangeCols, rangeRows } from './refs'

export type {
  MapArc,
  MapDiagnostic,
  MapMarkerCluster,
  MapOptions,
  MapPoint,
  MapRegionMark,
  MapScenePage,
  MapSummary,
}

export type MapChartType = 'geomap' | 'markermap' | 'arcmap'
export type MapProjection = 'equirectangular' | 'mercator'
export type MapScaleMode = 'continuous' | 'diverging' | 'categorical'

export const DEFAULT_MAP_PRESET = 'edzet-islands-v1'
export const DEFAULT_MAP_WIDTH = 720
export const DEFAULT_MAP_HEIGHT = 420
export const DEFAULT_CLUSTER_RADIUS = 12
export const MAX_CLUSTER_RADIUS = 128
export const MAX_MAP_ZOOM = 22
export const MAX_MAP_TOLERANCE = 8
export const MAX_MAP_DIMENSION = 16384
export const MAX_MAP_MARKS = 40_000
export const MAX_MAP_CATEGORIES = 32
export const MAX_CLUSTER_REFS = 32
export const MAX_MAP_DIAGNOSTICS_SUMMARY = 16
const MAX_MAP_CELLS = 100_000
const MERCATOR_MAX_LAT = 85.0511287798066

export interface MapPresetInfo {
  id: string
  name: string
  description: string
  source: string
  license: string
  datasetVersion: string
  attribution: string
  assetHash: string
  featureCount: number
}

export const MAP_PRESETS: readonly MapPresetInfo[] = [
  {
    id: 'edzet-islands-v1',
    name: 'Synthetic Islands Archipelago (Mixed Thaana/English)',
    description:
      'Original synthetic mixed Thaana/English island archipelago with inner lagoon holes, sub-pixel tiny islands, duplicate display names with distinct leading-zero IDs, and antimeridian features.',
    source: 'Edzet synthetic island archipelago fixture (not surveyed boundaries)',
    license: 'AGPL-3.0-only (Edzet repository license)',
    datasetVersion: '1',
    attribution: 'Edzet synthetic island archipelago fixture v1 · AGPL-3.0-only (not surveyed boundaries)',
    assetHash: '39f0e8116c6c9030086a43bffc5c8f4260ea96ab53d03b5b4894da670246e0f2',
    featureCount: 8,
  },
  {
    id: 'edzet-regions-v1',
    name: 'Synthetic World Regions',
    description:
      'Original synthetic macro-region world fixture covering wide longitudes, high latitudes, and an antimeridian corridor for offline choropleth, marker, and trans-Pacific arc maps.',
    source: 'Edzet synthetic world regions fixture (not surveyed boundaries)',
    license: 'AGPL-3.0-only (Edzet repository license)',
    datasetVersion: '1',
    attribution: 'Edzet synthetic world regions fixture v1 · AGPL-3.0-only (not surveyed boundaries)',
    assetHash: '31c5cd2b1671108cc881f32fead7582a423c3187abdb3d291517d64e41dc7429',
    featureCount: 8,
  },
]

export function lookupMapPreset(id?: string | null): MapPresetInfo | undefined {
  if (!id) return undefined
  return MAP_PRESETS.find(p => p.id === id)
}

export interface MapColumn {
  column: string
  name: string
}

export interface MapScene {
  kind: MapChartType
  summary: MapSummary
  marks: MapRegionMark[]
  clusters: MapMarkerCluster[]
  arcs: MapArc[]
  diagnostics: MapDiagnostic[]
}

export interface MapPlot {
  kind: MapChartType
  problem: string
  columns: MapColumn[]
  options: MapOptions | null
  scene: MapScene | null
  hasLocalAsset: boolean
  header: boolean
  firstRow: number
  included: number
  excluded: Record<string, number>
  warnings: string[]
  rows: number
  seriesCount: number
}

export const MAP_ROLE_FIELDS = [
  'key',
  'value',
  'category',
  'label',
  'lat',
  'lon',
  'size',
  'fromKey',
  'toKey',
  'fromLat',
  'fromLon',
  'toLat',
  'toLon',
  'weight',
] as const

export type MapRoleField = (typeof MAP_ROLE_FIELDS)[number]

export function isMapChart(type: string): type is MapChartType {
  return type === 'geomap' || type === 'markermap' || type === 'arcmap'
}

const utf8Encoder = new TextEncoder()
function utf8ByteLength(text: string): number {
  return utf8Encoder.encode(text).length
}

function hasControlChars(text: string): boolean {
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i)
    if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) return true
  }
  return false
}

function validMapText(s: string, limit: number): boolean {
  return (
    s !== '' &&
    utf8ByteLength(s) <= limit &&
    s.trim() === s &&
    !hasControlChars(s) &&
    !s.includes('\uFFFD')
  )
}

function validSHA256Hex(s: string): boolean {
  return /^[0-9a-f]{64}$/.test(s)
}

export function canonicalMapColumn(col?: string | null): string {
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

/**
 * Validates a project-relative local GeoJSON asset path before any I/O.
 * Mirrors internal/spreadsheets/geomap.go ValidateMapAssetPath.
 */
export function validateMapAssetPath(assetPath: string): string {
  if (!assetPath || utf8ByteLength(assetPath) > 512) {
    return 'Map asset path must be 1 to 512 UTF-8 bytes.'
  }
  if (assetPath.trim() !== assetPath || hasControlChars(assetPath)) {
    return 'Map asset path cannot contain leading/trailing whitespace or control characters.'
  }
  if (
    assetPath.includes('://') ||
    assetPath.includes('\\') ||
    assetPath.startsWith('/') ||
    assetPath.startsWith('~')
  ) {
    return 'Map asset path must be a project-relative local path without URLs or backslashes.'
  }
  if (assetPath.length >= 2 && assetPath[1] === ':') {
    return 'Map asset path must be relative to the project root.'
  }
  const segments = assetPath.split('/')
  for (const seg of segments) {
    if (seg === '' || seg === '.' || seg === '..') {
      return 'Map asset path cannot contain empty, "." or ".." segments.'
    }
  }
  const lower = assetPath.toLowerCase()
  if (!lower.endsWith('.geojson') && !lower.endsWith('.json')) {
    return 'Map asset path must end in .geojson or .json.'
  }
  return ''
}

export function defaultMapOptions(type: MapChartType, columns: readonly string[] = []): MapOptions {
  if (type === 'geomap') {
    const out: MapOptions = {
      preset: DEFAULT_MAP_PRESET,
      key: columns[0] ?? '',
      projection: 'equirectangular',
      scaleMode: 'continuous',
    }
    if (columns[1]) out.value = columns[1]
    return out
  }
  if (type === 'markermap') {
    if (columns.length >= 2) {
      const out: MapOptions = {
        preset: DEFAULT_MAP_PRESET,
        lat: columns[0],
        lon: columns[1],
        projection: 'equirectangular',
        scaleMode: 'continuous',
      }
      if (columns[2]) out.value = columns[2]
      if (columns[3]) out.label = columns[3]
      return out
    }
    return {
      preset: DEFAULT_MAP_PRESET,
      key: columns[0] ?? '',
      projection: 'equirectangular',
      scaleMode: 'continuous',
    }
  }
  // arcmap
  if (columns.length >= 4) {
    const out: MapOptions = {
      preset: DEFAULT_MAP_PRESET,
      fromLat: columns[0],
      fromLon: columns[1],
      toLat: columns[2],
      toLon: columns[3],
      directed: true,
      projection: 'equirectangular',
    }
    if (columns[4]) out.weight = columns[4]
    return out
  }
  const out: MapOptions = {
    preset: DEFAULT_MAP_PRESET,
    fromKey: columns[0] ?? '',
    toKey: columns[1] ?? '',
    directed: true,
    projection: 'equirectangular',
  }
  if (columns[2]) out.weight = columns[2]
  return out
}

/**
 * Normalizes a draft MapOptions for serialization and preview.
 * Strips fields disallowed by `type` and drops empty optional fields while
 * preserving invalid/conflicting values that mapProblem() should flag.
 */
export function normalizeMapOptions(type: MapChartType, raw?: MapOptions | null): MapOptions {
  const m = raw ?? {}
  const out: MapOptions = {}

  const setText = <K extends keyof MapOptions>(key: K, val: string | undefined) => {
    const t = (val ?? '').trim()
    if (t) (out as Record<string, unknown>)[key as string] = t
  }

  setText('preset', m.preset)
  setText('assetPath', m.assetPath)
  setText('assetHash', m.assetHash)
  setText('datasetVersion', m.datasetVersion)
  setText('attribution', m.attribution)
  setText('license', m.license)
  setText('source', m.source)
  setText('idProperty', m.idProperty)
  setText('nameProperty', m.nameProperty)

  if (type === 'geomap') {
    setText('key', m.key)
    setText('value', m.value)
    setText('category', m.category)
    setText('label', m.label)
  } else if (type === 'markermap') {
    setText('key', m.key)
    setText('lat', m.lat)
    setText('lon', m.lon)
    setText('value', m.value)
    setText('category', m.category)
    setText('label', m.label)
    setText('size', m.size)
    if (m.clusterRadius != null && m.clusterRadius !== 0) {
      out.clusterRadius = m.clusterRadius
    }
  } else if (type === 'arcmap') {
    setText('fromKey', m.fromKey)
    setText('toKey', m.toKey)
    setText('fromLat', m.fromLat)
    setText('fromLon', m.fromLon)
    setText('toLat', m.toLat)
    setText('toLon', m.toLon)
    setText('weight', m.weight)
    setText('category', m.category)
    setText('label', m.label)
    if (m.directed) out.directed = true
  }

  setText('projection', m.projection)
  if (m.centerLon != null && m.centerLon !== 0) out.centerLon = m.centerLon
  if (m.centerLat != null && m.centerLat !== 0) out.centerLat = m.centerLat
  if (m.zoom != null && m.zoom !== 0) out.zoom = m.zoom
  if (m.width != null && m.width !== 0) out.width = m.width
  if (m.height != null && m.height !== 0) out.height = m.height
  if (m.tolerance != null && m.tolerance !== 0) out.tolerance = m.tolerance
  setText('scaleMode', m.scaleMode)

  return out
}

function columnsFromInput(rangeOrCols: ChartRange | string | readonly string[] | null | undefined): string[] {
  if (!rangeOrCols) return []
  if (Array.isArray(rangeOrCols)) return rangeOrCols.slice()
  let parsed: ChartRange | null = null
  if (typeof rangeOrCols === 'string') {
    parsed = chartSource(rangeOrCols).range ?? null
  } else {
    parsed = rangeOrCols as ChartRange
  }
  if (!parsed) return []
  const cols = parsed.columns ?? Array.from({ length: rangeCols(parsed) }, (_, i) => parsed!.start.col + i)
  return cols.map(c => columnName(c))
}

/**
 * Validates map options against the Go backend contract (internal/spreadsheets/geomap.go).
 * Returns an empty string when valid, or an actionable error message.
 */
export function mapProblem(
  type: MapChartType,
  rangeOrCols: ChartRange | string | readonly string[] | null | undefined,
  options: MapOptions | null | undefined,
): string {
  if (!options) return 'Map charts require explicit map options and role bindings.'
  if (options.preset && options.assetPath) {
    return 'Choose either a built-in preset or a local GeoJSON asset path, not both.'
  }
  if (options.preset && !lookupMapPreset(options.preset)) {
    return `Unknown offline map preset "${options.preset}".`
  }
  if (options.assetPath) {
    const pathErr = validateMapAssetPath(options.assetPath)
    if (pathErr) return pathErr
  }
  if (options.assetHash && !validSHA256Hex(options.assetHash)) {
    return 'Asset SHA-256 hash must be a 64-character lowercase hex digest.'
  }
  const textChecks: [string, string | undefined, number][] = [
    ['source', options.source, 1024],
    ['license', options.license, 1024],
    ['datasetVersion', options.datasetVersion, 1024],
    ['attribution', options.attribution, 1024],
    ['idProperty', options.idProperty, 256],
    ['nameProperty', options.nameProperty, 256],
  ]
  for (const [name, val, limit] of textChecks) {
    if (val && !validMapText(val, limit)) {
      return `Map ${name} must be trimmed valid UTF-8 up to ${limit} bytes without control characters.`
    }
  }

  const proj = options.projection ?? ''
  if (proj !== '' && proj !== 'equirectangular' && proj !== 'mercator') {
    return 'Projection must be equirectangular or mercator.'
  }
  const centerLon = options.centerLon ?? 0
  if (!Number.isFinite(centerLon) || Math.abs(centerLon) > 180) {
    return 'Center longitude must be between -180 and 180.'
  }
  const centerLat = options.centerLat ?? 0
  if (!Number.isFinite(centerLat) || Math.abs(centerLat) > 90) {
    return 'Center latitude must be between -90 and 90.'
  }
  const zoom = options.zoom ?? 0
  if (!Number.isFinite(zoom) || zoom < 0 || zoom > MAX_MAP_ZOOM) {
    return `Zoom must be between 0 and ${MAX_MAP_ZOOM}.`
  }
  const width = options.width ?? 0
  const height = options.height ?? 0
  if (
    !Number.isInteger(width) || width < 0 || width > MAX_MAP_DIMENSION ||
    !Number.isInteger(height) || height < 0 || height > MAX_MAP_DIMENSION
  ) {
    return `Map width and height must be 0 (default) or between 1 and ${MAX_MAP_DIMENSION}.`
  }
  const tol = options.tolerance ?? 0
  if (!Number.isFinite(tol) || tol < 0 || tol > MAX_MAP_TOLERANCE) {
    return `Simplification tolerance must be between 0 and ${MAX_MAP_TOLERANCE} px.`
  }
  const scaleMode = options.scaleMode ?? ''
  if (scaleMode !== '' && scaleMode !== 'continuous' && scaleMode !== 'diverging' && scaleMode !== 'categorical') {
    return 'Scale mode must be continuous, diverging or categorical.'
  }
  const clusterRadius = options.clusterRadius ?? 0
  if (!Number.isFinite(clusterRadius) || clusterRadius < 0 || clusterRadius > MAX_CLUSTER_RADIUS) {
    return `Cluster radius must be between 0 and ${MAX_CLUSTER_RADIUS} px.`
  }

  const columns = columnsFromInput(rangeOrCols)
  if (!columns.length) return 'Select a valid data range for this map.'
  const allowed = new Set(columns)
  const used = new Map<string, string>()

  const claim = (col: string | undefined, role: string): string => {
    if (!col) return `Choose a column for ${role}.`
    if (canonicalMapColumn(col) !== col || !allowed.has(col)) {
      return `Column ${col} for ${role} must be an uppercase column inside the selected range.`
    }
    const prev = used.get(col)
    if (prev) return `Column ${col} is assigned to both ${prev} and ${role}.`
    used.set(col, role)
    return ''
  }
  const claimOpt = (col: string | undefined, role: string): string => (col ? claim(col, role) : '')
  const hasGeo = !!(options.preset || options.assetPath)

  if (type === 'geomap') {
    if (!hasGeo) return 'Projection maps require an offline preset or local GeoJSON asset path.'
    if (
      options.lat || options.lon || options.size || options.fromKey || options.toKey ||
      options.fromLat || options.fromLon || options.toLat || options.toLon ||
      options.weight || options.directed || (options.clusterRadius ?? 0) !== 0
    ) {
      return 'Projection maps do not accept marker or arc role options.'
    }
    return (
      claim(options.key, 'key') ||
      claimOpt(options.value, 'value') ||
      claimOpt(options.category, 'category') ||
      claimOpt(options.label, 'label')
    )
  }

  if (type === 'markermap') {
    if (
      options.fromKey || options.toKey || options.fromLat || options.fromLon ||
      options.toLat || options.toLon || options.weight || options.directed
    ) {
      return 'Marker maps do not accept arc role options.'
    }
    const hasCoords = !!(options.lat || options.lon)
    const hasKey = !!options.key
    if (hasCoords === hasKey) {
      return 'Marker maps require either Lat and Lon columns or a Region Key column.'
    }
    if (hasCoords) {
      const err = claim(options.lat, 'latitude') || claim(options.lon, 'longitude')
      if (err) return err
    } else {
      if (!hasGeo) return 'Marker maps in region key mode require an offline preset or local GeoJSON asset.'
      const err = claim(options.key, 'key')
      if (err) return err
    }
    return (
      claimOpt(options.value, 'value') ||
      claimOpt(options.category, 'category') ||
      claimOpt(options.label, 'label') ||
      claimOpt(options.size, 'size')
    )
  }

  // arcmap
  if (options.key || options.value || options.lat || options.lon || options.size || (options.clusterRadius ?? 0) !== 0) {
    return 'Arc maps do not accept projection or marker role options.'
  }
  const hasCoords = !!(options.fromLat || options.fromLon || options.toLat || options.toLon)
  const hasKeys = !!(options.fromKey || options.toKey)
  if (hasCoords === hasKeys) {
    return 'Arc maps require either From/To Lat & Lon columns or From/To Key columns.'
  }
  if (hasCoords) {
    const err =
      claim(options.fromLat, 'from latitude') ||
      claim(options.fromLon, 'from longitude') ||
      claim(options.toLat, 'to latitude') ||
      claim(options.toLon, 'to longitude')
    if (err) return err
  } else {
    if (!hasGeo) return 'Arc maps in region key mode require an offline preset or local GeoJSON asset.'
    const err = claim(options.fromKey, 'from key') || claim(options.toKey, 'to key')
    if (err) return err
  }
  return (
    claimOpt(options.weight, 'weight') ||
    claimOpt(options.category, 'category') ||
    claimOpt(options.label, 'label')
  )
}

// ------------------------------------------------ byte-paged scene consumer

/**
 * Validates one byte-paged MapScenePage against expected sequence and offset.
 */
export function validateMapScenePage(
  page: MapScenePage | null | undefined,
  expectedSequence: number | null,
  expectedOffset: number,
): { kind: MapChartType; received: number; nextOffset: number | null } {
  if (!page || !page.summary || !isMapChart(page.summary.kind)) {
    throw new Error('Invalid map scene page. Refresh the inspector.')
  }
  const kind = page.summary.kind
  if (expectedSequence !== null && page.sequence !== expectedSequence) {
    throw new Error('Stale map scene page sequence. Refresh the inspector.')
  }
  if (!Number.isSafeInteger(page.sequence) || page.sequence < 0) {
    throw new Error('Invalid map scene page sequence. Refresh the inspector.')
  }
  if (!Number.isSafeInteger(page.offset) || page.offset !== expectedOffset || page.offset < 0) {
    throw new Error('Invalid map scene page offset. Refresh the inspector.')
  }
  const totalItems = page.totalItems
  if (!Number.isSafeInteger(totalItems) || totalItems < 0) {
    throw new Error('Invalid map scene bounds. Refresh the inspector.')
  }
  if (expectedOffset > totalItems) {
    throw new Error('Map scene page offset exceeds total items. Refresh the inspector.')
  }

  const nMarks = page.marks?.length ?? 0
  const nClusters = page.clusters?.length ?? 0
  const nArcs = page.arcs?.length ?? 0
  const nDiags = page.diagnostics?.length ?? 0
  const received = nMarks + nClusters + nArcs + nDiags
  const end = expectedOffset + received
  if (end > totalItems) {
    throw new Error('Map scene page overflows total items. Refresh the inspector.')
  }
  if (expectedOffset < totalItems && received === 0) {
    throw new Error('Map scene paging stalled without progress. Refresh the inspector.')
  }

  const nextOffset = page.nextOffset ?? null
  if (end < totalItems) {
    if (nextOffset !== end) {
      throw new Error('Invalid next map scene page offset. Refresh the inspector.')
    }
  } else if (nextOffset !== null) {
    throw new Error('Unexpected trailing map scene page offset. Refresh the inspector.')
  }

  return { kind, received, nextOffset }
}

function clonePoints(pts: readonly MapPoint[] | null | undefined): MapPoint[] {
  if (!pts?.length) return []
  return pts.map(p => ({ x: p.x, y: p.y }))
}

function cloneMark(mk: MapRegionMark): MapRegionMark {
  return {
    ...mk,
    locator: mk.locator ? { x: mk.locator.x, y: mk.locator.y } : mk.locator,
    paths: (mk.paths ?? []).map(ring => clonePoints(ring)),
  }
}

function appendMarkChunk(marks: MapRegionMark[], chunk: MapRegionMark): void {
  const active = marks.length > 0 && marks[marks.length - 1].continued ? marks[marks.length - 1] : null
  const isChunked = (chunk.pointTotal ?? 0) > 0

  if (!isChunked) {
    if (active) {
      throw new Error('Incomplete chunked map polygon before next region. Refresh the inspector.')
    }
    marks.push(cloneMark(chunk))
    return
  }

  const paths = chunk.paths ?? []
  if (paths.length !== 1 || !paths[0]) {
    throw new Error('Invalid chunked map polygon ring payload. Refresh the inspector.')
  }
  const pts = clonePoints(paths[0])
  const ringIdx = chunk.pathOffset ?? 0
  const ptOff = chunk.pointOffset ?? 0
  const ptTotal = chunk.pointTotal ?? 0
  if (
    !Number.isSafeInteger(ringIdx) || ringIdx < 0 ||
    !Number.isSafeInteger(ptOff) || ptOff < 0 ||
    !Number.isSafeInteger(ptTotal) || ptTotal < 1 ||
    ptOff + pts.length > ptTotal
  ) {
    throw new Error('Invalid map polygon chunk bounds. Refresh the inspector.')
  }

  if (active) {
    if (active.feature !== chunk.feature || active.part !== chunk.part) {
      throw new Error('Map polygon chunk does not match active region. Refresh the inspector.')
    }
    const existingPaths = (active.paths ??= [])
    if (ringIdx === existingPaths.length - 1) {
      const ring = existingPaths[ringIdx] ?? []
      if (ring.length !== ptOff) {
        throw new Error('Out-of-order map polygon point chunk. Refresh the inspector.')
      }
      ring.push(...pts)
      existingPaths[ringIdx] = ring
    } else if (ringIdx === existingPaths.length && ptOff === 0) {
      existingPaths.push(pts)
    } else {
      throw new Error('Out-of-order map polygon ring chunk. Refresh the inspector.')
    }
    if (chunk.continued) {
      active.continued = true
    } else {
      delete active.continued
      delete active.pathOffset
      delete active.pointOffset
      delete active.pointTotal
    }
    return
  }

  if (ringIdx !== 0 || ptOff !== 0) {
    throw new Error('Map polygon chunk started mid-ring. Refresh the inspector.')
  }
  const started: MapRegionMark = {
    ...cloneMark(chunk),
    paths: [pts],
  }
  if (!chunk.continued) {
    delete started.continued
    delete started.pathOffset
    delete started.pointOffset
    delete started.pointTotal
  }
  marks.push(started)
}

/**
 * Merges one validated MapScenePage into the accumulated MapScene, reassembling
 * any large polygon rings chunked across pages and validating section order.
 */
export function mergeMapScenePage(
  accumulated: MapScene | null,
  page: MapScenePage,
  expectedSequence: number | null,
  expectedOffset: number,
): { scene: MapScene; nextOffset: number | null; loadedItems: number; totalItems: number } {
  const { kind, received, nextOffset } = validateMapScenePage(page, expectedSequence, expectedOffset)
  if (accumulated) {
    if (
      accumulated.kind !== kind ||
      accumulated.summary.projection !== page.summary.projection ||
      accumulated.summary.width !== page.summary.width ||
      accumulated.summary.height !== page.summary.height ||
      accumulated.summary.featureCount !== page.summary.featureCount ||
      accumulated.summary.matchedCount !== page.summary.matchedCount
    ) {
      throw new Error('Map scene changed across pages. Refresh the inspector.')
    }
  }

  // Enforce strict item section order: marks -> clusters -> arcs -> diagnostics.
  const prevPhase = accumulated
    ? accumulated.diagnostics.length > 0
      ? 3
      : accumulated.arcs.length > 0
        ? 2
        : accumulated.clusters.length > 0
          ? 1
          : 0
    : 0
  if (prevPhase > 0 && (page.marks?.length ?? 0) > 0) {
    throw new Error('Map scene page marks arrived out of order. Refresh the inspector.')
  }
  if (prevPhase > 1 && (page.clusters?.length ?? 0) > 0) {
    throw new Error('Map scene page clusters arrived out of order. Refresh the inspector.')
  }
  if (prevPhase > 2 && (page.arcs?.length ?? 0) > 0) {
    throw new Error('Map scene page arcs arrived out of order. Refresh the inspector.')
  }

  const summary: MapSummary = accumulated
    ? {
        ...page.summary,
        diagnostics: page.summary.diagnostics?.length
          ? page.summary.diagnostics
          : accumulated.summary.diagnostics,
        categories: page.summary.categories?.length
          ? page.summary.categories
          : accumulated.summary.categories,
      }
    : { ...page.summary }

  const marks = accumulated ? accumulated.marks.slice() : []
  const clusters = accumulated ? accumulated.clusters.slice() : []
  const arcs = accumulated ? accumulated.arcs.slice() : []
  const diagnostics = accumulated ? accumulated.diagnostics.slice() : []

  if (page.marks?.length) {
    for (const chunk of page.marks) {
      appendMarkChunk(marks, chunk)
    }
  }
  if (marks.length > MAX_MAP_MARKS) {
    throw new Error('Map scene exceeded maximum mark count. Refresh the inspector.')
  }
  const hasOpenChunk = marks.length > 0 && !!marks[marks.length - 1].continued
  if (hasOpenChunk && ((page.clusters?.length ?? 0) > 0 || (page.arcs?.length ?? 0) > 0 || (page.diagnostics?.length ?? 0) > 0)) {
    throw new Error('Incomplete chunked map polygon before next section. Refresh the inspector.')
  }
  if (page.clusters?.length) {
    for (const cl of page.clusters) {
      clusters.push({ ...cl, refs: cl.refs?.slice() })
    }
  }
  if (page.arcs?.length) {
    for (const a of page.arcs) {
      arcs.push({
        ...a,
        anchor: a.anchor ? { x: a.anchor.x, y: a.anchor.y } : a.anchor,
        segments: (a.segments ?? []).map(seg => clonePoints(seg)),
      })
    }
  }
  if (page.diagnostics?.length) {
    for (const d of page.diagnostics) {
      diagnostics.push({
        ...d,
        indices: d.indices?.slice(),
        refs: d.refs?.slice(),
      })
    }
  }
  if (nextOffset === null && hasOpenChunk) {
    throw new Error('Map scene ended with an incomplete chunked polygon. Refresh the inspector.')
  }

  return {
    scene: { kind, summary, marks, clusters, arcs, diagnostics },
    nextOffset,
    loadedItems: expectedOffset + received,
    totalItems: page.totalItems,
  }
}

export interface LoadMapSceneOptions {
  signal?: AbortSignal
  startSequence?: number
  checkSequence?: boolean
  onProgress?: (loaded: number, total: number) => void
}

/**
 * Sequentially reads and merges all byte-bounded pages of a map scene.
 * Resolves to undefined if aborted or if `readPage` signals supersession.
 */
export async function loadMapScene(
  readPage: (offset: number, sequence: number) => Promise<MapScenePage | undefined>,
  options: LoadMapSceneOptions = {},
): Promise<MapScene | undefined> {
  const { signal, startSequence = 1, checkSequence = true, onProgress } = options
  if (signal?.aborted) return undefined

  let offset = 0
  let sequence = startSequence
  let scene: MapScene | null = null
  const maxPages = 65_536

  for (let step = 0; step < maxPages; step++) {
    if (signal?.aborted) return undefined
    const page = await readPage(offset, sequence)
    if (signal?.aborted || !page) return undefined

    const merged = mergeMapScenePage(scene, page, checkSequence ? sequence : null, offset)
    scene = merged.scene
    onProgress?.(merged.loadedItems, merged.totalItems)

    if (merged.nextOffset === null) {
      return scene
    }
    if (merged.nextOffset <= offset) {
      throw new Error('Map scene paging failed to advance. Refresh the inspector.')
    }
    offset = merged.nextOffset
    sequence++
  }

  throw new Error('Map scene exceeded maximum page count. Refresh the inspector.')
}

// ------------------------------------------------ SVG color & geometry helpers

export const MAP_SEQ_CLASSIC = ['#dbeafe', '#93c5fd', '#3b82f6', '#1d4ed8', '#1e3a8a'] as const
export const MAP_SEQ_OCEAN = ['#d9f2f0', '#7cd4cf', '#2aa6a1', '#0f7673', '#0b4b4a'] as const
export const MAP_SEQ_EMBER = ['#fde8d8', '#f6b286', '#e0703c', '#b8402a', '#7a1f16'] as const
export const MAP_DIVERGING = ['#b8402a', '#e4967e', '#f4f1ea', '#82b4dc', '#2053a6'] as const

export function mapRamp(theme?: string): readonly string[] {
  if (theme === 'ocean') return MAP_SEQ_OCEAN
  if (theme === 'ember') return MAP_SEQ_EMBER
  return MAP_SEQ_CLASSIC
}

export function mapContinuousColor(theme: string | undefined, val: number, lo: number, hi: number): string {
  const ramp = mapRamp(theme)
  if (!Number.isFinite(val) || !Number.isFinite(lo) || !Number.isFinite(hi) || hi <= lo) {
    return ramp[2]
  }
  const t = Math.max(0, Math.min(1, (val - lo) / (hi - lo)))
  const idx = Math.min(ramp.length - 1, Math.floor(t * (ramp.length - 1)))
  return ramp[idx]
}

export function mapDivergingColor(val: number, lo: number, hi: number): string {
  const span = Math.max(Math.abs(lo), Math.abs(hi))
  if (!Number.isFinite(val) || !Number.isFinite(span) || span === 0 || val === 0) {
    return MAP_DIVERGING[2]
  }
  const t = Math.max(-1, Math.min(1, val / span))
  const norm = (t + 1) / 2
  const idx = Math.min(MAP_DIVERGING.length - 1, Math.floor(norm * (MAP_DIVERGING.length - 1)))
  return MAP_DIVERGING[idx]
}

export function mapDisplayLabel(mark: Pick<MapRegionMark, 'id' | 'name' | 'label'>): string {
  if (mark.label && mark.label.trim() !== '') return mark.label
  if (mark.name && mark.name.trim() !== '') return mark.name
  return mark.id
}

const graphemeSegmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
export function shortenMapLabel(label: string, maxGraphemes = 18): string {
  let out = ''
  let count = 0
  for (const { segment } of graphemeSegmenter.segment(label)) {
    if (++count > maxGraphemes) return out + '…'
    out += segment
  }
  return out
}

export function mapNumber(v: number): string {
  if (!Number.isFinite(v)) return '0'
  return numberText(v)
}

export type RegionStatus = 'basemap' | 'unmatched' | 'zero' | 'value' | 'category' | 'matched' | 'missing'

/**
 * Classifies one region mark so true numeric zero (`0`) is always visibly
 * distinct from missing/blank cells and unmatched features.
 */
export function classifyRegionMark(
  mark: MapRegionMark,
  summary: MapSummary,
  asBasemap: boolean,
  hasValueOrCatBinding: boolean,
): RegionStatus {
  if (asBasemap) return 'basemap'
  if (mark.row < 0) return 'unmatched'
  if (summary.scaleMode === 'categorical' || (mark.category && !mark.hasValue)) {
    return mark.category ? 'category' : 'missing'
  }
  if (mark.hasValue && mark.value != null) {
    return mark.value === 0 ? 'zero' : 'value'
  }
  if (!hasValueOrCatBinding) return 'matched'
  return 'missing'
}

export function mapFitTransform(
  viewWidth: number,
  viewHeight: number,
  frameX: number,
  frameY: number,
  frameW: number,
  frameH: number,
): { scale: number; offX: number; offY: number; tx: (x: number) => number; ty: (y: number) => number } {
  const vw = Math.max(1, viewWidth)
  const vh = Math.max(1, viewHeight)
  const scale = Math.min(frameW / vw, frameH / vh)
  const offX = frameX + (frameW - vw * scale) / 2
  const offY = frameY + (frameH - vh * scale) / 2
  return {
    scale,
    offX,
    offY,
    tx: (x: number) => offX + x * scale,
    ty: (y: number) => offY + y * scale,
  }
}

/**
 * Builds an even-odd polygon SVG path string (`fill-rule="evenodd"`) preserving
 * exterior rings and inner lagoon holes cleanly.
 */
export function regionPolygonPath(
  paths: readonly (readonly MapPoint[] | null)[] | null | undefined,
  tx: (x: number) => number,
  ty: (y: number) => number,
): string {
  if (!paths?.length) return ''
  const parts: string[] = []
  for (const ring of paths) {
    if (!ring || ring.length < 2) continue
    const segs = [`M${tx(ring[0].x).toFixed(3)} ${ty(ring[0].y).toFixed(3)}`]
    for (let i = 1; i < ring.length; i++) {
      segs.push(`L${tx(ring[i].x).toFixed(3)} ${ty(ring[i].y).toFixed(3)}`)
    }
    segs.push('Z')
    parts.push(segs.join(' '))
  }
  return parts.join(' ')
}

export function regionLinePaths(
  paths: readonly (readonly MapPoint[] | null)[] | null | undefined,
  tx: (x: number) => number,
  ty: (y: number) => number,
): string[] {
  if (!paths?.length) return []
  const out: string[] = []
  for (const seg of paths) {
    if (!seg || seg.length < 2) continue
    const parts = [`M${tx(seg[0].x).toFixed(3)} ${ty(seg[0].y).toFixed(3)}`]
    for (let i = 1; i < seg.length; i++) {
      parts.push(`L${tx(seg[i].x).toFixed(3)} ${ty(seg[i].y).toFixed(3)}`)
    }
    out.push(parts.join(' '))
  }
  return out
}

export function tinyLocatorGeometry(
  mark: MapRegionMark,
  tx: (x: number) => number,
  ty: (y: number) => number,
): { cx: number; cy: number; ringRadius: number; dotRadius: number } | null {
  if (!mark.tiny || !mark.locator) return null
  return {
    cx: tx(mark.locator.x),
    cy: ty(mark.locator.y),
    ringRadius: 6.5,
    dotRadius: 2.8,
  }
}

export function markLabelPosition(
  mark: MapRegionMark,
  tx: (x: number) => number,
  ty: (y: number) => number,
): { x: number; y: number } | null {
  if (mark.tiny && mark.locator) {
    return { x: tx(mark.locator.x), y: ty(mark.locator.y) - 10 }
  }
  const pts = mark.paths?.[0]
  if (!pts?.length) return null
  let minX = pts[0].x, maxX = pts[0].x
  let minY = pts[0].y, maxY = pts[0].y
  for (let i = 1; i < pts.length; i++) {
    if (pts[i].x < minX) minX = pts[i].x
    if (pts[i].x > maxX) maxX = pts[i].x
    if (pts[i].y < minY) minY = pts[i].y
    if (pts[i].y > maxY) maxY = pts[i].y
  }
  return {
    x: tx((minX + maxX) / 2),
    y: ty((minY + maxY) / 2) + 3,
  }
}

export function markerClusterRadius(cluster: MapMarkerCluster, maxSize: number): number {
  if (cluster.count > 1) {
    return 9 + Math.min(11, 3.2 * Math.log2(cluster.count))
  }
  if (cluster.size != null && maxSize > 0 && cluster.size > 0) {
    return 4 + 10 * Math.sqrt(cluster.size / maxSize)
  }
  return 5.4
}

export function arcStrokeWidth(weight: number, maxWeight: number): number {
  if (weight === 0) return 1.1
  if (maxWeight > 0 && weight > 0) {
    return 1.2 + 3.4 * Math.sqrt(weight / maxWeight)
  }
  return 1.8
}

export function arcSelfLoopPath(
  anchor: MapPoint,
  tx: (x: number) => number,
  ty: (y: number) => number,
): { d: string; ax: number; ay: number } {
  const ax = tx(anchor.x)
  const ay = ty(anchor.y)
  const d = `M${ax.toFixed(3)} ${ay.toFixed(3)} C${(ax - 16).toFixed(3)} ${(ay - 22).toFixed(3)} ${(ax + 16).toFixed(3)} ${(ay - 22).toFixed(3)} ${(ax + 0.5).toFixed(3)} ${ay.toFixed(3)}`
  return { d, ax, ay }
}

export function arcSegmentPaths(
  segments: readonly (readonly MapPoint[] | null)[] | null | undefined,
  tx: (x: number) => number,
  ty: (y: number) => number,
): string[] {
  return regionLinePaths(segments, tx, ty)
}

/**
 * Computes an SVG polygon arrowhead at the destination end of an arc segment.
 */
export function arcArrowPoints(
  segment: readonly MapPoint[] | null | undefined,
  tx: (x: number) => number,
  ty: (y: number) => number,
  strokeW = 2,
): string {
  if (!segment || segment.length < 2) return ''
  const end = segment[segment.length - 1]
  const ex = tx(end.x)
  const ey = ty(end.y)
  let dx = 0
  let dy = 0
  for (let i = segment.length - 2; i >= 0; i--) {
    const px = tx(segment[i].x)
    const py = ty(segment[i].y)
    dx = ex - px
    dy = ey - py
    if (Math.hypot(dx, dy) >= 1e-3) break
  }
  const len = Math.hypot(dx, dy)
  if (len < 1e-3) return ''
  const ux = dx / len
  const uy = dy / len
  const nx = -uy
  const ny = ux
  const arrowLen = Math.max(7.5, strokeW * 2.8)
  const arrowHalf = Math.max(3.6, strokeW * 1.35)
  const tipX = ex - ux * 2.6
  const tipY = ey - uy * 2.6
  const baseX = tipX - ux * arrowLen
  const baseY = tipY - uy * arrowLen
  return `${tipX.toFixed(2)},${tipY.toFixed(2)} ${(baseX + nx * arrowHalf).toFixed(2)},${(baseY + ny * arrowHalf).toFixed(2)} ${(baseX - nx * arrowHalf).toFixed(2)},${(baseY - ny * arrowHalf).toFixed(2)}`
}

export function mapAttributionText(summary: MapSummary): string {
  const credit =
    summary.attribution ||
    [summary.source, summary.license].filter(Boolean).join(' · ') ||
    'Offline map dataset'
  const ver = summary.datasetVersion ? ` · Dataset v${summary.datasetVersion}` : ''
  const cam = ` · ${summary.projection || 'equirectangular'} (zoom ${summary.zoom.toFixed(1)}, center ${summary.centerLon.toFixed(2)}°, ${summary.centerLat.toFixed(2)}°)`
  return `${credit}${ver}${cam}`
}

// ------------------------------------------------ embedded offline preset geometry
// Exact synthetic WGS84 fixtures matching internal/spreadsheets/geomap_presets.go
// so saved map cards on the sheet render accurately 100% offline.

interface PresetFeature {
  id: string
  name: string
  polygons: [number, number][][][] // array of polygons, each polygon = array of rings
}

const PRESET_GEOMETRY: Record<string, PresetFeature[]> = {
  'edzet-islands-v1': [
    {
      id: '001',
      name: 'ރަށް A',
      polygons: [
        [
          [[72, 3], [73, 3], [74, 3], [74, 5], [72, 5], [72, 3]],
          [[72.5, 3.5], [72.5, 4], [73, 4], [73, 3.5], [72.5, 3.5]],
        ],
        [
          [[73.1, 5.1], [73.101, 5.1], [73.101, 5.101], [73.1, 5.101], [73.1, 5.1]],
        ],
      ],
    },
    {
      id: '002',
      name: 'ރަށް A',
      polygons: [[[[179, -2], [-179, -2], [-179, 2], [179, 2], [179, -2]]]],
    },
    {
      id: '003',
      name: 'Harbour މާލެ',
      polygons: [[[[73.45, 4.15], [73.55, 4.15], [73.55, 4.25], [73.45, 4.25], [73.45, 4.15]]]],
    },
    {
      id: '004',
      name: 'އައްޑޫ South',
      polygons: [
        [[[73.05, -0.72], [73.22, -0.72], [73.22, -0.58], [73.05, -0.58], [73.05, -0.72]]],
        [[[73.25, -0.65], [73.2508, -0.65], [73.2508, -0.6492], [73.25, -0.6492], [73.25, -0.65]]],
      ],
    },
    {
      id: '005',
      name: 'North Atoll',
      polygons: [[[[72.8, 6.6], [73.1, 6.6], [73.1, 6.95], [72.8, 6.95], [72.8, 6.6]]]],
    },
    {
      id: '006',
      name: 'Tiny Reef ކުޑަ',
      polygons: [[[[73.3, 2.0], [73.301, 2.0], [73.301, 2.001], [73.3, 2.001], [73.3, 2.0]]]],
    },
    {
      id: '007',
      name: 'East Outpost',
      polygons: [[[[176.5, 1.0], [178.0, 1.0], [178.0, 2.5], [176.5, 2.5], [176.5, 1.0]]]],
    },
    {
      id: '008',
      name: 'West Outpost',
      polygons: [[[[-178.0, 1.0], [-176.5, 1.0], [-176.5, 2.5], [-178.0, 2.5], [-178.0, 1.0]]]],
    },
  ],
  'edzet-regions-v1': [
    {
      id: 'americas-north',
      name: 'North Americas',
      polygons: [[[[-135, 15], [-55, 15], [-55, 62], [-135, 62], [-135, 15]]]],
    },
    {
      id: 'americas-south',
      name: 'South Americas',
      polygons: [[[[-82, -52], [-35, -52], [-35, 12], [-82, 12], [-82, -52]]]],
    },
    {
      id: 'europe-africa',
      name: 'Europe & Africa',
      polygons: [[[[-18, -35], [45, -35], [45, 65], [-18, 65], [-18, -35]]]],
    },
    {
      id: 'asia-central',
      name: 'Central & South Asia',
      polygons: [[[[50, 5], [105, 5], [105, 58], [50, 58], [50, 5]]]],
    },
    {
      id: 'pacific-west',
      name: 'West Pacific',
      polygons: [[[[108, 10], [152, 10], [152, 50], [108, 50], [108, 10]]]],
    },
    {
      id: 'oceania',
      name: 'Oceania',
      polygons: [[[[114, -44], [174, -44], [174, -8], [114, -8], [114, -44]]]],
    },
    {
      id: 'pacific-dateline',
      name: 'Dateline Corridor',
      polygons: [[[[172, 12], [-152, 12], [-152, 32], [172, 32], [172, 12]]]],
    },
    {
      id: 'high-north',
      name: 'High North',
      polygons: [[[[-60, 66], [90, 66], [90, 78], [-60, 78], [-60, 66]]]],
    },
  ],
}

// ------------------------------------------------ local projection & fallback

interface LocalView {
  width: number
  height: number
  longitude: number
  latitude: number
  zoom: number
  projection: MapProjection
  tolerance: number
}

function normalizeLon(lon: number): number {
  let x = lon
  while (x > 180) x -= 360
  while (x < -180) x += 360
  return x
}

function projectNorth(lat: number, projection: MapProjection): number {
  if (projection === 'mercator') {
    const clamped = Math.max(-MERCATOR_MAX_LAT, Math.min(MERCATOR_MAX_LAT, lat))
    return Math.max(-180, Math.min(180, (Math.asinh(Math.tan((clamped * Math.PI) / 180)) * 180) / Math.PI))
  }
  return lat
}

function projectLonLat(lon: number, lat: number, view: LocalView): MapPoint {
  const world = view.width * Math.pow(2, view.zoom)
  const scale = world / 360
  const centerN = projectNorth(view.latitude, view.projection)
  const shift = 360 * Math.round((view.longitude - lon) / 360)
  const x = view.width / 2 + (lon + shift - view.longitude) * scale
  const y = view.height / 2 + (centerN - projectNorth(lat, view.projection)) * scale
  return { x, y }
}

function clipRingRect(ring: MapPoint[], w: number, h: number): MapPoint[] {
  if (ring.length < 3) return []
  // Exclude last closing vertex for Sutherland-Hodgman, then close.
  let pts = ring.slice(0, ring.length - 1)
  const clipEdge = (
    inside: (p: MapPoint) => boolean,
    intersect: (a: MapPoint, b: MapPoint) => MapPoint,
  ) => {
    const out: MapPoint[] = []
    if (!pts.length) return
    let prev = pts[pts.length - 1]
    let prevIn = inside(prev)
    for (const cur of pts) {
      const curIn = inside(cur)
      if (curIn) {
        if (!prevIn) out.push(intersect(prev, cur))
        out.push(cur)
      } else if (prevIn) {
        out.push(intersect(prev, cur))
      }
      prev = cur
      prevIn = curIn
    }
    pts = out
  }
  const lerpX = (a: MapPoint, b: MapPoint, x: number): MapPoint => ({
    x,
    y: a.y + ((x - a.x) / (b.x - a.x || 1)) * (b.y - a.y),
  })
  const lerpY = (a: MapPoint, b: MapPoint, y: number): MapPoint => ({
    x: a.x + ((y - a.y) / (b.y - a.y || 1)) * (b.x - a.x),
    y,
  })
  clipEdge(p => p.x >= 0, (a, b) => lerpX(a, b, 0))
  clipEdge(p => p.x <= w, (a, b) => lerpX(a, b, w))
  clipEdge(p => p.y >= 0, (a, b) => lerpY(a, b, 0))
  clipEdge(p => p.y <= h, (a, b) => lerpY(a, b, h))
  if (pts.length < 3) return []
  pts.push({ x: pts[0].x, y: pts[0].y })
  return pts
}

function isTinyRing(ring: readonly MapPoint[]): boolean {
  if (!ring.length) return false
  let minX = ring[0].x, maxX = ring[0].x
  let minY = ring[0].y, maxY = ring[0].y
  for (let i = 1; i < ring.length; i++) {
    if (ring[i].x < minX) minX = ring[i].x
    if (ring[i].x > maxX) maxX = ring[i].x
    if (ring[i].y < minY) minY = ring[i].y
    if (ring[i].y > maxY) maxY = ring[i].y
  }
  return maxX - minX < 1 && maxY - minY < 1
}

function featureCentroid(f: PresetFeature): MapPoint {
  const outer = f.polygons[0]?.[0]
  if (!outer?.length) return { x: 0, y: 0 }
  let shift = 0
  let sumX = 0, sumY = 0
  const count = outer.length > 1 && outer[0][0] === outer[outer.length - 1][0] && outer[0][1] === outer[outer.length - 1][1]
    ? outer.length - 1
    : outer.length
  for (let i = 0; i < count; i++) {
    if (i > 0) {
      const d = outer[i][0] - outer[i - 1][0]
      if (d > 180) shift -= 360
      else if (d < -180) shift += 360
    }
    sumX += outer[i][0] + shift
    sumY += outer[i][1]
  }
  return { x: normalizeLon(sumX / Math.max(1, count)), y: sumY / Math.max(1, count) }
}

function projectPresetMarks(features: readonly PresetFeature[], view: LocalView): {
  feature: number
  part: number
  paths: MapPoint[][]
  tiny: boolean
  locator?: MapPoint
}[] {
  const world = view.width * Math.pow(2, view.zoom)
  const scale = world / 360
  const centerN = projectNorth(view.latitude, view.projection)
  const out: { feature: number; part: number; paths: MapPoint[][]; tiny: boolean; locator?: MapPoint }[] = []

  for (let fi = 0; fi < features.length; fi++) {
    const f = features[fi]
    for (let pi = 0; pi < f.polygons.length; pi++) {
      const rings = f.polygons[pi]
      const projectedRings: MapPoint[][] = []
      let left = Infinity, right = -Infinity
      for (let ri = 0; ri < rings.length; ri++) {
        const ring = rings[ri]
        const anchor = ri === 0 ? view.longitude : view.longitude + ((left + right) / 2 - view.width / 2) / scale
        let shift = 360 * Math.round((anchor - ring[0][0]) / 360)
        const line: MapPoint[] = []
        for (let n = 0; n < ring.length; n++) {
          if (n > 0) {
            const delta = ring[n][0] - ring[n - 1][0]
            if (delta > 180) shift -= 360
            else if (delta < -180) shift += 360
          }
          const lon = ring[n][0] + shift
          const x = view.width / 2 + (lon - view.longitude) * scale
          const y = view.height / 2 + (centerN - projectNorth(ring[n][1], view.projection)) * scale
          line.push({ x, y })
          if (ri === 0) {
            if (x < left) left = x
            if (x > right) right = x
          }
        }
        projectedRings.push(line)
      }
      const cMin = Math.ceil(-right / world)
      const cMax = Math.floor((view.width - left) / world)
      for (let copy = cMin; copy <= cMax; copy++) {
        const off = copy * world
        const clipped: MapPoint[][] = []
        let tiny = false
        for (let ri = 0; ri < projectedRings.length; ri++) {
          const shifted = projectedRings[ri].map(p => ({ x: p.x + off, y: p.y }))
          const cr = clipRingRect(shifted, view.width, view.height)
          if (cr.length >= 3) {
            if (ri === 0) tiny = isTinyRing(shifted)
            clipped.push(cr)
          } else if (ri === 0) {
            break
          }
        }
        if (clipped.length > 0) {
          out.push({
            feature: fi,
            part: pi,
            paths: clipped,
            tiny,
            locator: tiny ? { x: clipped[0][0].x, y: clipped[0][0].y } : undefined,
          })
        }
      }
    }
  }
  return out
}

function classifyCell(v: Value, isFormulaCell: boolean): string {
  if (v.kind === 'number' && Number.isFinite(v.num)) return 'number'
  if (v.kind === 'empty') return 'blank'
  if (v.kind === 'bool') return 'boolean'
  if (v.kind === 'text') return !v.text && isFormulaCell ? 'formulaEmpty' : 'text'
  return 'error'
}

function localJoin(features: readonly PresetFeature[], keys: readonly string[]): {
  regions: { id: string; name: string; row: number }[]
  diagnostics: MapDiagnostic[]
} {
  const rowMap = new Map<string, number[]>()
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i]
    const list = rowMap.get(k)
    if (list) list.push(i)
    else rowMap.set(k, [i])
  }
  const featMap = new Map<string, number[]>()
  for (let i = 0; i < features.length; i++) {
    const id = features[i].id
    const list = featMap.get(id)
    if (list) list.push(i)
    else featMap.set(id, [i])
  }

  const diagnostics: MapDiagnostic[] = []
  const report = (id: string, indices: number[], otherCount: number, side: 'feature' | 'row') => {
    if (id === '') {
      diagnostics.push({ code: `missing-${side}`, id: '', indices: indices.slice() })
      return
    }
    if (indices.length > 1) {
      diagnostics.push({ code: `duplicate-${side}`, id, indices: indices.slice() })
    }
    if (otherCount === 0) {
      diagnostics.push({ code: `unmatched-${side}`, id, indices: indices.slice() })
    }
  }

  const regions: { id: string; name: string; row: number }[] = []
  for (let i = 0; i < features.length; i++) {
    const f = features[i]
    const a = featMap.get(f.id) ?? []
    const b = rowMap.get(f.id) ?? []
    if (i === a[0]) report(f.id, a, b.length, 'feature')
    regions.push({ id: f.id, name: f.name, row: a.length === 1 && b.length === 1 ? b[0] : -1 })
  }
  for (let i = 0; i < keys.length; i++) {
    const id = keys[i]
    const list = rowMap.get(id)!
    if (i === list[0]) report(id, list, (featMap.get(id) ?? []).length, 'row')
  }
  return { regions, diagnostics }
}

/**
 * Splits a curved WGS84 arc along the shortest longitude path across the
 * viewport antimeridian seam (`view.longitude ± 180°`).
 */
export function buildLocalArcSubPolylines(
  fromLon: number,
  fromLat: number,
  toLon: number,
  toLat: number,
  projection: MapProjection,
  centerLon: number,
): MapPoint[][] {
  let dLon = toLon - fromLon
  if (dLon > 180) dLon -= 360
  else if (dLon < -180) dLon += 360
  const dLat = toLat - fromLat
  const chord = Math.hypot(dLon, dLat)
  const latLimit = projection === 'mercator' ? 84.5 : 89.5
  const archAmp = Math.min(chord * 0.14, 18)
  const archSign = (fromLat + toLat) / 2 > 45 ? -1 : 1

  const steps = 16
  const pts: MapPoint[] = []
  for (let i = 0; i <= steps; i++) {
    const t = i / steps
    const uLon = fromLon + t * dLon
    const rawLat = fromLat + t * dLat + archSign * archAmp * Math.sin(Math.PI * t)
    const lat = Math.max(-latLimit, Math.min(latLimit, rawLat))
    pts.push({ x: uLon, y: lat })
  }

  const seamLo = centerLon - 180
  const seamHi = centerLon + 180
  const baseShift = 360 * Math.round((centerLon - pts[0].x) / 360)
  for (const p of pts) p.x += baseShift

  const subs: MapPoint[][] = []
  let cur: MapPoint[] = [{ x: normalizeLon(pts[0].x), y: pts[0].y }]
  for (let i = 1; i < pts.length; i++) {
    const prev = pts[i - 1]
    let next = pts[i]
    if (prev.x <= seamHi && next.x > seamHi) {
      const t = (seamHi - prev.x) / (next.x - prev.x)
      const cLat = prev.y + t * (next.y - prev.y)
      cur.push({ x: normalizeLon(seamHi - 1e-6), y: cLat })
      if (cur.length >= 2) subs.push(cur)
      for (let j = i; j < pts.length; j++) pts[j].x -= 360
      next = pts[i]
      cur = [
        { x: normalizeLon(seamLo + 1e-6), y: cLat },
        { x: normalizeLon(next.x), y: next.y },
      ]
      continue
    }
    if (prev.x >= seamLo && next.x < seamLo) {
      const t = (seamLo - prev.x) / (next.x - prev.x)
      const cLat = prev.y + t * (next.y - prev.y)
      cur.push({ x: normalizeLon(seamLo + 1e-6), y: cLat })
      if (cur.length >= 2) subs.push(cur)
      for (let j = i; j < pts.length; j++) pts[j].x += 360
      next = pts[i]
      cur = [
        { x: normalizeLon(seamHi - 1e-6), y: cLat },
        { x: normalizeLon(next.x), y: next.y },
      ]
      continue
    }
    cur.push({ x: normalizeLon(next.x), y: next.y })
  }
  if (cur.length >= 2) subs.push(cur)
  return subs
}

/**
 * Deterministic offline local preview fallback for saved map cards and unit tests.
 */
export function buildLocalMapPlot(
  range: ChartRange,
  value: (row: number, col: number) => Value,
  headers: 'auto' | 'first' | 'none',
  type: MapChartType,
  rawOptions: MapOptions | null | undefined,
  formula?: (row: number, col: number) => boolean,
): MapPlot {
  const rows = rangeRows(range)
  const colIndices = range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i)
  const colLetters = colIndices.map(c => columnName(c))

  const readVal = (r: number, c: number) => value(r, c)
  const isForm = (r: number, c: number) => (formula ? formula(r, c) : false)

  const normalized = rawOptions ? normalizeMapOptions(type, rawOptions) : null
  const roleCols: number[] = []
  const addRole = (col?: string) => {
    if (!col) return
    const idx = columnIndex(col)
    if (idx >= 0 && colIndices.includes(idx)) roleCols.push(idx)
  }
  if (normalized) {
    if (type === 'geomap') {
      addRole(normalized.key)
      addRole(normalized.value)
      addRole(normalized.category)
      addRole(normalized.label)
    } else if (type === 'markermap') {
      addRole(normalized.key)
      addRole(normalized.lat)
      addRole(normalized.lon)
      addRole(normalized.value)
      addRole(normalized.category)
      addRole(normalized.label)
      addRole(normalized.size)
    } else {
      addRole(normalized.fromKey)
      addRole(normalized.toKey)
      addRole(normalized.fromLat)
      addRole(normalized.fromLon)
      addRole(normalized.toLat)
      addRole(normalized.toLon)
      addRole(normalized.weight)
      addRole(normalized.category)
      addRole(normalized.label)
    }
  }

  let header = headers === 'first'
  if (headers === 'auto' && rows > 1) {
    const checkCols = roleCols.length ? roleCols : colIndices
    header = checkCols.every(c => {
      const v = readVal(range.start.row, c)
      return v.kind === 'text' && v.text.trim() !== ''
    })
  }
  const firstIdx = range.start.row + (header ? 1 : 0)
  const dataRowCount = Math.max(0, range.end.row - firstIdx + 1)
  const columns: MapColumn[] = colIndices.map((c, i) => {
    const h = header ? valueText(readVal(range.start.row, c)).trim() : ''
    return { column: colLetters[i], name: h || `Column ${colLetters[i]}` }
  })

  const emptyPlot = (problem: string): MapPlot => ({
    kind: type,
    problem,
    columns,
    options: normalized,
    scene: null,
    hasLocalAsset: !!normalized?.assetPath,
    header,
    firstRow: firstIdx + 1,
    included: 0,
    excluded: {},
    warnings: [],
    rows: dataRowCount,
    seriesCount: roleCols.length,
  })

  if (rows * colIndices.length > MAX_MAP_CELLS || colIndices.length - 1 > 256) {
    return emptyPlot('Choose a smaller range with at most 100,000 cells and 256 columns.')
  }
  const problem = mapProblem(type, colLetters, normalized)
  if (problem || !normalized) {
    return emptyPlot(problem || 'Map charts require explicit map options and role bindings.')
  }

  const view: LocalView = {
    width: normalized.width && normalized.width > 0 ? normalized.width : DEFAULT_MAP_WIDTH,
    height: normalized.height && normalized.height > 0 ? normalized.height : DEFAULT_MAP_HEIGHT,
    longitude: normalized.centerLon ?? 0,
    latitude: normalized.centerLat ?? 0,
    zoom: normalized.zoom ?? 0,
    projection: (normalized.projection as MapProjection) || 'equirectangular',
    tolerance: normalized.tolerance ?? 0,
  }
  const scaleMode = (normalized.scaleMode as MapScaleMode) || 'continuous'
  const presetInfo = lookupMapPreset(normalized.preset)
  const presetFeatures = normalized.preset ? PRESET_GEOMETRY[normalized.preset] : undefined

  const summary: MapSummary = {
    kind: type,
    projection: view.projection,
    width: view.width,
    height: view.height,
    centerLon: view.longitude,
    centerLat: view.latitude,
    zoom: view.zoom,
    tolerance: view.tolerance,
    scaleMode,
    preset: normalized.preset,
    assetPath: normalized.assetPath,
    assetHash: normalized.assetHash || presetInfo?.assetHash,
    datasetVersion: normalized.datasetVersion || presetInfo?.datasetVersion || '1',
    source:
      normalized.source ||
      presetInfo?.source ||
      (normalized.assetPath ? `Local GeoJSON: ${normalized.assetPath}` : 'Workbook WGS84 coordinates'),
    license:
      normalized.license ||
      presetInfo?.license ||
      (normalized.assetPath ? 'User-supplied local dataset' : 'Workbook data'),
    attribution:
      normalized.attribution ||
      presetInfo?.attribution ||
      (normalized.assetPath
        ? `Local GeoJSON: ${normalized.assetPath} · v${normalized.datasetVersion || '1'}`
        : `Workbook WGS84 coordinates · v${normalized.datasetVersion || '1'}`),
    directed: type === 'arcmap' ? !!normalized.directed : undefined,
    featureCount: presetFeatures?.length ?? 0,
    matchedCount: 0,
  }

  const excluded: Record<string, number> = {}
  const recordExclusion = (reason: string) => {
    excluded[reason] = (excluded[reason] ?? 0) + 1
  }
  let included = 0
  let minVal: number | null = null
  let maxVal: number | null = null
  const trackNum = (v: number) => {
    included++
    if (minVal === null || v < minVal) minVal = v
    if (maxVal === null || v > maxVal) maxVal = v
  }
  const categories: string[] = []
  const seenCat = new Set<string>()
  const trackCategory = (cat: string) => {
    if (!cat || seenCat.has(cat)) return
    seenCat.add(cat)
    if (categories.length < MAX_MAP_CATEGORIES) categories.push(cat)
  }

  const marks: MapRegionMark[] = []
  const clusters: MapMarkerCluster[] = []
  const arcs: MapArc[] = []
  const diagnostics: MapDiagnostic[] = []
  const warnings: string[] = []

  const addBasemap = () => {
    if (!presetFeatures) return
    const proj = projectPresetMarks(presetFeatures, view)
    for (const pm of proj) {
      const f = presetFeatures[pm.feature]
      if (pm.tiny) summary.tinyPolygonCount = (summary.tinyPolygonCount ?? 0) + 1
      marks.push({
        feature: pm.feature,
        part: pm.part,
        kind: 'Polygon',
        id: f.id,
        name: f.name,
        row: -1,
        tiny: pm.tiny || undefined,
        locator: pm.locator,
        paths: pm.paths,
      })
    }
  }

  const mapRowRefs = (indices: readonly number[], rowRefs: readonly string[]) =>
    indices.slice(0, MAX_CLUSTER_REFS).map(idx => rowRefs[idx]).filter(Boolean)

  if (type === 'geomap') {
    const keyCol = columnIndex(normalized.key!)
    const valCol = normalized.value ? columnIndex(normalized.value) : -1
    const catCol = normalized.category ? columnIndex(normalized.category) : -1
    const lblCol = normalized.label ? columnIndex(normalized.label) : -1

    const keys: string[] = []
    const rowRefs: string[] = []
    const rowVals: (number | null)[] = []
    const rowCats: string[] = []
    const rowLabels: string[] = []

    for (let row = firstIdx; row <= range.end.row; row++) {
      const kRef = cellRef({ row, col: keyCol })
      rowRefs.push(kRef)
      const vK = readVal(row, keyCol)
      const kKind = classifyCell(vK, isForm(row, keyCol))
      if (kKind === 'error') {
        recordExclusion('error')
        keys.push('')
      } else if (kKind === 'blank' || kKind === 'formulaEmpty') {
        keys.push('')
      } else {
        const keyStr = valueText(vK)
        if (!validMapText(keyStr, 256)) {
          return emptyPlot(`${kRef}: invalid map lookup key (must be trimmed valid UTF-8 up to 256 bytes).`)
        }
        keys.push(keyStr)
      }

      let val: number | null = null
      let cat = ''
      let lbl = ''
      if (valCol >= 0) {
        const vV = readVal(row, valCol)
        const vKind = classifyCell(vV, isForm(row, valCol))
        if (vKind === 'number' && vV.kind === 'number') {
          val = vV.num
          trackNum(val)
        } else if (vKind === 'blank' || vKind === 'formulaEmpty') {
          val = null
        } else if (vKind === 'text' && vV.kind === 'text') {
          if (scaleMode === 'categorical') {
            cat = vV.text
            trackCategory(cat)
          } else {
            recordExclusion('text')
          }
        } else {
          recordExclusion(vKind)
        }
      }
      if (catCol >= 0) {
        const vC = readVal(row, catCol)
        const cKind = classifyCell(vC, isForm(row, catCol))
        if (cKind === 'error') recordExclusion('error')
        else if (cKind !== 'blank' && cKind !== 'formulaEmpty') {
          cat = valueText(vC)
          trackCategory(cat)
        }
      }
      if (lblCol >= 0) {
        const vL = readVal(row, lblCol)
        const lKind = classifyCell(vL, isForm(row, lblCol))
        if (lKind === 'error') recordExclusion('error')
        else if (lKind !== 'blank' && lKind !== 'formulaEmpty') {
          lbl = valueText(vL)
        }
      }
      rowVals.push(val)
      rowCats.push(cat)
      rowLabels.push(lbl)
    }

    if (presetFeatures) {
      const joined = localJoin(presetFeatures, keys)
      const hasValOrCat = valCol >= 0 || catCol >= 0
      for (const reg of joined.regions) {
        if (reg.row >= 0) {
          summary.matchedCount++
          if (hasValOrCat) {
            const v = rowVals[reg.row]
            const c = rowCats[reg.row]
            if (v !== null) {
              if (v === 0) summary.zeroValueCount = (summary.zeroValueCount ?? 0) + 1
            } else if (!c) {
              summary.missingValueCount = (summary.missingValueCount ?? 0) + 1
            }
          }
        }
      }
      for (const d of joined.diagnostics) {
        const md: MapDiagnostic = { code: d.code, id: d.id, indices: d.indices }
        if (d.code === 'duplicate-feature') {
          summary.duplicateCount = (summary.duplicateCount ?? 0) + (d.indices?.length ?? 0)
        } else if (d.code === 'duplicate-row') {
          summary.duplicateCount = (summary.duplicateCount ?? 0) + (d.indices?.length ?? 0)
          md.refs = mapRowRefs(d.indices ?? [], rowRefs)
        } else if (d.code === 'unmatched-feature') {
          summary.unmatchedFeatureCount = (summary.unmatchedFeatureCount ?? 0) + (d.indices?.length ?? 0)
        } else if (d.code === 'unmatched-row') {
          summary.unmatchedRowCount = (summary.unmatchedRowCount ?? 0) + (d.indices?.length ?? 0)
          md.refs = mapRowRefs(d.indices ?? [], rowRefs)
        } else if (d.code === 'missing-row') {
          summary.missingRowCount = (summary.missingRowCount ?? 0) + (d.indices?.length ?? 0)
          md.refs = mapRowRefs(d.indices ?? [], rowRefs)
        }
        diagnostics.push(md)
      }

      const proj = projectPresetMarks(presetFeatures, view)
      for (const pm of proj) {
        const reg = joined.regions[pm.feature]
        if (pm.tiny) summary.tinyPolygonCount = (summary.tinyPolygonCount ?? 0) + 1
        const mk: MapRegionMark = {
          feature: pm.feature,
          part: pm.part,
          kind: 'Polygon',
          id: reg.id,
          name: reg.name,
          row: reg.row,
          tiny: pm.tiny || undefined,
          locator: pm.locator,
          paths: pm.paths,
        }
        if (reg.row >= 0 && reg.row < rowRefs.length) {
          mk.ref = rowRefs[reg.row]
          if (rowLabels[reg.row]) mk.label = rowLabels[reg.row]
          if (rowCats[reg.row]) mk.category = rowCats[reg.row]
          if (rowVals[reg.row] !== null) {
            mk.hasValue = true
            mk.value = rowVals[reg.row]
          }
        }
        marks.push(mk)
      }
    }
  } else if (type === 'markermap') {
    addBasemap()
    const valCol = normalized.value ? columnIndex(normalized.value) : -1
    const catCol = normalized.category ? columnIndex(normalized.category) : -1
    const lblCol = normalized.label ? columnIndex(normalized.label) : -1
    const sizeCol = normalized.size ? columnIndex(normalized.size) : -1

    interface RawMarker {
      lon: number
      lat: number
      ref: string
      label: string
      category: string
      val: number | null
      size: number | null
    }
    const rawMarkers: RawMarker[] = []

    const readExtras = (row: number): { val: number | null; cat: string; lbl: string; size: number | null; err?: string } => {
      let val: number | null = null
      let cat = ''
      let lbl = ''
      let size: number | null = null
      if (valCol >= 0) {
        const vV = readVal(row, valCol)
        const vKind = classifyCell(vV, isForm(row, valCol))
        if (vKind === 'number' && vV.kind === 'number') {
          val = vV.num
          trackNum(val)
          if (val === 0) summary.zeroValueCount = (summary.zeroValueCount ?? 0) + 1
        } else if (vKind === 'blank' || vKind === 'formulaEmpty') {
          summary.missingValueCount = (summary.missingValueCount ?? 0) + 1
        } else if (vKind === 'text' && vV.kind === 'text') {
          if (scaleMode === 'categorical') {
            cat = vV.text
            trackCategory(cat)
          } else {
            recordExclusion('text')
          }
        } else {
          recordExclusion(vKind)
        }
      }
      if (catCol >= 0) {
        const vC = readVal(row, catCol)
        const cKind = classifyCell(vC, isForm(row, catCol))
        if (cKind === 'error') recordExclusion('error')
        else if (cKind !== 'blank' && cKind !== 'formulaEmpty') {
          cat = valueText(vC)
          trackCategory(cat)
        }
      }
      if (lblCol >= 0) {
        const vL = readVal(row, lblCol)
        const lKind = classifyCell(vL, isForm(row, lblCol))
        if (lKind === 'error') recordExclusion('error')
        else if (lKind !== 'blank' && lKind !== 'formulaEmpty') {
          lbl = valueText(vL)
        }
      }
      if (sizeCol >= 0) {
        const vS = readVal(row, sizeCol)
        const sKind = classifyCell(vS, isForm(row, sizeCol))
        if (sKind === 'number' && vS.kind === 'number') {
          if (vS.num < 0) return { val, cat, lbl, size, err: `${cellRef({ row, col: sizeCol })}: marker size must be nonnegative.` }
          size = vS.num
        } else if (sKind !== 'blank' && sKind !== 'formulaEmpty') {
          recordExclusion(sKind)
        }
      }
      return { val, cat, lbl, size }
    }

    if (normalized.key) {
      const keyCol = columnIndex(normalized.key)
      const keys: string[] = []
      const rowRefs: string[] = []
      const extras: { val: number | null; cat: string; lbl: string; size: number | null }[] = []
      for (let row = firstIdx; row <= range.end.row; row++) {
        const kRef = cellRef({ row, col: keyCol })
        rowRefs.push(kRef)
        const vK = readVal(row, keyCol)
        const kKind = classifyCell(vK, isForm(row, keyCol))
        if (kKind === 'error') {
          recordExclusion('error')
          keys.push('')
        } else if (kKind === 'blank' || kKind === 'formulaEmpty') {
          keys.push('')
        } else {
          const ks = valueText(vK)
          if (!validMapText(ks, 256)) return emptyPlot(`${kRef}: invalid map lookup key.`)
          keys.push(ks)
        }
        const ex = readExtras(row)
        if (ex.err) return emptyPlot(ex.err)
        extras.push(ex)
      }
      if (presetFeatures) {
        summary.zeroValueCount = 0
        summary.missingValueCount = 0
        const joined = localJoin(presetFeatures, keys)
        const hasValOrCat = valCol >= 0 || catCol >= 0
        for (let fi = 0; fi < joined.regions.length; fi++) {
          const reg = joined.regions[fi]
          if (reg.row < 0) continue
          summary.matchedCount++
          const ex = extras[reg.row]
          if (hasValOrCat) {
            if (ex.val !== null) {
              if (ex.val === 0) summary.zeroValueCount = (summary.zeroValueCount ?? 0) + 1
            } else if (!ex.cat) {
              summary.missingValueCount = (summary.missingValueCount ?? 0) + 1
            }
          }
          const c = featureCentroid(presetFeatures[fi])
          rawMarkers.push({
            lon: c.x,
            lat: c.y,
            ref: rowRefs[reg.row],
            label: ex.lbl || reg.name || reg.id,
            category: ex.cat,
            val: ex.val,
            size: ex.size,
          })
        }
        for (const d of joined.diagnostics) {
          const md: MapDiagnostic = { code: d.code, id: d.id, indices: d.indices }
          if (d.code === 'duplicate-feature') summary.duplicateCount = (summary.duplicateCount ?? 0) + (d.indices?.length ?? 0)
          else if (d.code === 'duplicate-row') {
            summary.duplicateCount = (summary.duplicateCount ?? 0) + (d.indices?.length ?? 0)
            md.refs = mapRowRefs(d.indices ?? [], rowRefs)
          } else if (d.code === 'unmatched-feature') summary.unmatchedFeatureCount = (summary.unmatchedFeatureCount ?? 0) + (d.indices?.length ?? 0)
          else if (d.code === 'unmatched-row') {
            summary.unmatchedRowCount = (summary.unmatchedRowCount ?? 0) + (d.indices?.length ?? 0)
            md.refs = mapRowRefs(d.indices ?? [], rowRefs)
          } else if (d.code === 'missing-row') {
            summary.missingRowCount = (summary.missingRowCount ?? 0) + (d.indices?.length ?? 0)
            md.refs = mapRowRefs(d.indices ?? [], rowRefs)
          }
          diagnostics.push(md)
        }
      }
    } else {
      const latCol = columnIndex(normalized.lat!)
      const lonCol = columnIndex(normalized.lon!)
      for (let row = firstIdx; row <= range.end.row; row++) {
        const latRef = cellRef({ row, col: latCol })
        const lonRef = cellRef({ row, col: lonCol })
        const vLat = readVal(row, latCol)
        const vLon = readVal(row, lonCol)
        const latKind = classifyCell(vLat, isForm(row, latCol))
        const lonKind = classifyCell(vLon, isForm(row, lonCol))
        if ((latKind === 'blank' || latKind === 'formulaEmpty') && (lonKind === 'blank' || lonKind === 'formulaEmpty')) {
          recordExclusion(latKind)
          continue
        }
        if (latKind === 'error' || lonKind === 'error') {
          recordExclusion('error')
          continue
        }
        if (latKind !== 'number' || vLat.kind !== 'number' || Math.abs(vLat.num) > 90) {
          return emptyPlot(`${latRef}: latitude must be a finite number in [-90, 90].`)
        }
        if (lonKind !== 'number' || vLon.kind !== 'number' || Math.abs(vLon.num) > 180) {
          return emptyPlot(`${lonRef}: longitude must be a finite number in [-180, 180].`)
        }
        const ex = readExtras(row)
        if (ex.err) return emptyPlot(ex.err)
        rawMarkers.push({
          lon: vLon.num,
          lat: vLat.num,
          ref: latRef,
          label: ex.lbl || `${vLat.num.toFixed(4)}, ${vLon.num.toFixed(4)}`,
          category: ex.cat,
          val: ex.val,
          size: ex.size,
        })
      }
      summary.matchedCount = rawMarkers.length
    }

    summary.markerCount = rawMarkers.length
    const radius = normalized.clusterRadius && normalized.clusterRadius > 0 ? normalized.clusterRadius : DEFAULT_CLUSTER_RADIUS
    const r2 = radius * radius
    const cellSize = Math.max(1, radius)
    const grid = new Map<string, number[]>()
    interface Acc {
      ax: number; ay: number; sx: number; sy: number; sLon: number; sLat: number
      count: number; firstLabel: string; category: string; mixedCat: boolean
      hasVal: boolean; valSum: number; hasSize: boolean; sizeSum: number; refs: string[]
    }
    const accs: Acc[] = []

    for (const mk of rawMarkers) {
      const pt = projectLonLat(mk.lon, mk.lat, view)
      if (pt.x < 0 || pt.x > view.width || pt.y < 0 || pt.y > view.height) continue
      const gx = Math.floor(pt.x / cellSize)
      const gy = Math.floor(pt.y / cellSize)
      let best = -1
      let bestD2 = r2 + 1
      for (let dx = -1; dx <= 1; dx++) {
        for (let dy = -1; dy <= 1; dy++) {
          const bucket = grid.get(`${gx + dx},${gy + dy}`)
          if (!bucket) continue
          for (const cid of bucket) {
            const a = accs[cid]
            const d2 = (pt.x - a.ax) ** 2 + (pt.y - a.ay) ** 2
            if (d2 <= r2 && (best < 0 || d2 < bestD2 || (d2 === bestD2 && cid < best))) {
              best = cid
              bestD2 = d2
            }
          }
        }
      }
      if (best < 0) {
        const cid = accs.length
        accs.push({
          ax: pt.x, ay: pt.y, sx: pt.x, sy: pt.y, sLon: mk.lon, sLat: mk.lat,
          count: 1, firstLabel: mk.label, category: mk.category, mixedCat: false,
          hasVal: mk.val !== null, valSum: mk.val ?? 0,
          hasSize: mk.size !== null, sizeSum: mk.size ?? 0,
          refs: [mk.ref],
        })
        const key = `${gx},${gy}`
        const bucket = grid.get(key)
        if (bucket) bucket.push(cid)
        else grid.set(key, [cid])
      } else {
        const a = accs[best]
        a.sx += pt.x
        a.sy += pt.y
        a.sLon += mk.lon
        a.sLat += mk.lat
        a.count++
        if (mk.category) {
          if (!a.category) a.category = mk.category
          else if (a.category !== mk.category) a.mixedCat = true
        }
        if (mk.val !== null) {
          a.hasVal = true
          a.valSum += mk.val
        }
        if (mk.size !== null) {
          a.hasSize = true
          a.sizeSum += mk.size
        }
        if (a.refs.length < MAX_CLUSTER_REFS) a.refs.push(mk.ref)
      }
    }

    for (let i = 0; i < accs.length; i++) {
      const a = accs[i]
      clusters.push({
        id: `c${i}`,
        x: a.sx / a.count,
        y: a.sy / a.count,
        lon: normalizeLon(a.sLon / a.count),
        lat: a.sLat / a.count,
        count: a.count,
        label: a.count > 1 ? `${a.firstLabel} (+${a.count - 1})` : a.firstLabel,
        category: a.mixedCat ? 'mixed' : a.category || undefined,
        hasValue: a.hasVal || undefined,
        value: a.hasVal ? a.valSum : undefined,
        size: a.hasSize ? a.sizeSum : undefined,
        refs: a.refs,
      })
    }
    summary.markerClusterCount = clusters.length
  } else {
    // arcmap
    addBasemap()
    const wCol = normalized.weight ? columnIndex(normalized.weight) : -1
    const catCol = normalized.category ? columnIndex(normalized.category) : -1
    const lblCol = normalized.label ? columnIndex(normalized.label) : -1

    const featureIndex = new Map<string, number>()
    const centroids: MapPoint[] = []
    if (presetFeatures) {
      for (let i = 0; i < presetFeatures.length; i++) {
        featureIndex.set(presetFeatures[i].id, i)
        centroids.push(featureCentroid(presetFeatures[i]))
      }
    }

    for (let row = firstIdx; row <= range.end.row; row++) {
      let weight = 1
      if (wCol >= 0) {
        const wRef = cellRef({ row, col: wCol })
        const vW = readVal(row, wCol)
        const wKind = classifyCell(vW, isForm(row, wCol))
        if (wKind === 'number' && vW.kind === 'number') {
          if (vW.num < 0) return emptyPlot(`${wRef}: arc weight must be finite and nonnegative.`)
          weight = vW.num
          trackNum(weight)
          if (weight === 0) summary.zeroValueCount = (summary.zeroValueCount ?? 0) + 1
        } else if (wKind === 'blank' || wKind === 'formulaEmpty') {
          summary.missingValueCount = (summary.missingValueCount ?? 0) + 1
          recordExclusion(wKind)
          continue
        } else {
          recordExclusion(wKind)
          continue
        }
      }
      let cat = ''
      let lbl = ''
      if (catCol >= 0) {
        const vC = readVal(row, catCol)
        const cKind = classifyCell(vC, isForm(row, catCol))
        if (cKind === 'error') recordExclusion('error')
        else if (cKind !== 'blank' && cKind !== 'formulaEmpty') {
          cat = valueText(vC)
          trackCategory(cat)
        }
      }
      if (lblCol >= 0) {
        const vL = readVal(row, lblCol)
        const lKind = classifyCell(vL, isForm(row, lblCol))
        if (lKind === 'error') recordExclusion('error')
        else if (lKind !== 'blank' && lKind !== 'formulaEmpty') {
          lbl = valueText(vL)
        }
      }

      let fromLon = 0, fromLat = 0, toLon = 0, toLat = 0
      let fromName = '', toName = '', ref = ''
      let selfLink = false

      if (normalized.fromKey) {
        const fCol = columnIndex(normalized.fromKey)
        const tCol = columnIndex(normalized.toKey!)
        const fRef = cellRef({ row, col: fCol })
        const tRef = cellRef({ row, col: tCol })
        ref = fRef
        const vF = readVal(row, fCol)
        const vT = readVal(row, tCol)
        const fKind = classifyCell(vF, isForm(row, fCol))
        const tKind = classifyCell(vT, isForm(row, tCol))
        if (fKind === 'error' || tKind === 'error') {
          if (fKind === 'error') recordExclusion('error')
          if (tKind === 'error') recordExclusion('error')
          continue
        }
        const fKey = fKind === 'blank' || fKind === 'formulaEmpty' ? '' : valueText(vF)
        const tKey = tKind === 'blank' || tKind === 'formulaEmpty' ? '' : valueText(vT)
        if (!fKey || !tKey) {
          summary.missingRowCount = (summary.missingRowCount ?? 0) + 1
          diagnostics.push({
            code: 'missing-row',
            indices: [row - firstIdx],
            refs: [...(!fKey ? [fRef] : []), ...(!tKey ? [tRef] : [])],
          })
          continue
        }
        if (!presetFeatures) continue
        const fIdx = featureIndex.get(fKey)
        const tIdx = featureIndex.get(tKey)
        if (fIdx === undefined || tIdx === undefined) {
          if (fIdx === undefined) {
            summary.unmatchedRowCount = (summary.unmatchedRowCount ?? 0) + 1
            diagnostics.push({ code: 'unmatched-row', id: fKey, indices: [row - firstIdx], refs: [fRef] })
          }
          if (tIdx === undefined) {
            summary.unmatchedRowCount = (summary.unmatchedRowCount ?? 0) + 1
            diagnostics.push({ code: 'unmatched-row', id: tKey, indices: [row - firstIdx], refs: [tRef] })
          }
          continue
        }
        fromLon = centroids[fIdx].x
        fromLat = centroids[fIdx].y
        toLon = centroids[tIdx].x
        toLat = centroids[tIdx].y
        fromName = presetFeatures[fIdx].name || fKey
        toName = presetFeatures[tIdx].name || tKey
        selfLink = fIdx === tIdx
      } else {
        const cols = [
          { col: columnIndex(normalized.fromLat!), isLat: true },
          { col: columnIndex(normalized.fromLon!), isLat: false },
          { col: columnIndex(normalized.toLat!), isLat: true },
          { col: columnIndex(normalized.toLon!), isLat: false },
        ]
        ref = cellRef({ row, col: cols[0].col })
        const vals: number[] = []
        let allBlank = true
        let hasErr = false
        for (const spec of cols) {
          const v = readVal(row, spec.col)
          const k = classifyCell(v, isForm(row, spec.col))
          if (k !== 'blank' && k !== 'formulaEmpty') allBlank = false
          if (k === 'error') {
            recordExclusion('error')
            hasErr = true
          }
        }
        if (allBlank) {
          recordExclusion('blank')
          continue
        }
        if (hasErr) continue
        for (const spec of cols) {
          const v = readVal(row, spec.col)
          const k = classifyCell(v, isForm(row, spec.col))
          const lim = spec.isLat ? 90 : 180
          if (k !== 'number' || v.kind !== 'number' || Math.abs(v.num) > lim) {
            return emptyPlot(`${cellRef({ row, col: spec.col })}: ${spec.isLat ? 'latitude' : 'longitude'} must be a finite number in [-${lim}, ${lim}].`)
          }
          vals.push(v.num)
        }
        ;[fromLat, fromLon, toLat, toLon] = vals
        fromName = `${fromLat.toFixed(2)},${fromLon.toFixed(2)}`
        toName = `${toLat.toFixed(2)},${toLon.toFixed(2)}`
        selfLink = Math.abs(fromLat - toLat) < 1e-9 && Math.abs(normalizeLon(toLon - fromLon)) < 1e-9
      }

      if (wCol < 0) trackNum(weight)
      const datelineSplit = !selfLink && Math.abs(toLon - fromLon) > 180
      if (selfLink) summary.selfLinkCount = (summary.selfLinkCount ?? 0) + 1
      if (datelineSplit) summary.datelineSplitCount = (summary.datelineSplitCount ?? 0) + 1

      if (selfLink) {
        arcs.push({
          id: `a${row + 1}`,
          ref,
          from: fromName,
          to: toName,
          label: lbl || undefined,
          category: cat || undefined,
          weight,
          directed: normalized.directed || undefined,
          selfLink: true,
          anchor: projectLonLat(fromLon, fromLat, view),
        })
      } else {
        const subs = buildLocalArcSubPolylines(fromLon, fromLat, toLon, toLat, view.projection, view.longitude)
        const segments = subs.map(sub => sub.map(pt => projectLonLat(pt.x, pt.y, view)))
        arcs.push({
          id: `a${row + 1}`,
          ref,
          from: fromName,
          to: toName,
          label: lbl || undefined,
          category: cat || undefined,
          weight,
          directed: normalized.directed || undefined,
          datelineSplit: datelineSplit || undefined,
          segments,
        })
      }
    }
    summary.arcCount = arcs.length
    summary.matchedCount = arcs.length
  }

  if (minVal !== null && maxVal !== null) {
    summary.valueMin = minVal
    summary.valueMax = maxVal
  }
  if (categories.length) summary.categories = categories
  summary.diagnosticCount = diagnostics.length
  if (diagnostics.length) {
    summary.diagnostics = diagnostics.slice(0, MAX_MAP_DIAGNOSTICS_SUMMARY)
  }

  return {
    kind: type,
    problem: '',
    columns,
    options: normalized,
    scene: { kind: type, summary, marks, clusters, arcs, diagnostics },
    hasLocalAsset: !!normalized.assetPath,
    header,
    firstRow: firstIdx + 1,
    included,
    excluded,
    warnings,
    rows: dataRowCount,
    seriesCount: roleCols.length,
  }
}
