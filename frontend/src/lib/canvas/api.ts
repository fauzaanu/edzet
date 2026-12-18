/**
 * Typed frontend API wrapper for Edzet Canvas (Wails CanvasService) plus
 * bounded in-memory CardPreviewCache for live linked-card previews.
 */

import * as CanvasService from '../../../bindings/edzet/internal/desktop/canvasservice'
import type {
  CanvasDocument as GoCanvasDocument,
  CanvasOpResult as GoCanvasOpResult,
  CanvasSaved as GoCanvasSaved,
  CardAnnotationOption,
  CardChartOption,
  CardHeadingOption,
  CardPreview as GoCardPreview,
  CardSheetOption,
  CardSlideOption,
  CardTargetOptions,
  CardTrailNodeOption,
  JSONCanvasImportResult as GoJSONCanvasImportResult,
} from '../../../bindings/edzet/internal/app/models'
import type {
  JSONCanvasExportReport,
  Op as GoCanvasOp,
} from '../../../bindings/edzet/internal/canvas/models'
import type { ExportResult } from '../../../bindings/edzet/internal/model/models'
import { parse as parseDeck, type Deck } from '../presentations/deck'
import { createEmptyScene, parseCanvasBody, serializeCanvasBody } from './codec'
import type {
  BrowserCardPreview,
  CanvasObject,
  CanvasScene,
  CardKind,
  CardObject,
  CardPreview,
  CardPreviewStatus,
  DocumentCardPreview,
  MediaCardPreview,
  PresentationCardPreview,
  ReadOnlyReason,
  SpreadsheetCardPreview,
  SpreadsheetCellPreview,
  UrlCardPreview,
} from './types'

export type {
  CardAnnotationOption,
  CardChartOption,
  CardHeadingOption,
  CardSheetOption,
  CardSlideOption,
  CardTargetOptions,
  CardTrailNodeOption,
  ExportResult,
  JSONCanvasExportReport,
}

export interface CanvasDocumentData {
  id: string
  projectId: string
  folderId: string | null
  title: string
  version: number
  updatedAt: string
  scene: CanvasScene
  rawBody: string
  readOnly: boolean
  readOnlyReason: ReadOnlyReason
  corrupt: boolean
  errorMessage: string
}

export interface CanvasSavedData {
  id: string
  version: number
  updatedAt: string
}

export interface CanvasOpResultData {
  id: string
  version: number
  updatedAt: string
  opId: string
  scene: CanvasScene
}

export interface JSONCanvasImportData {
  document: CanvasDocumentData
  warnings: string[]
  unresolvedPaths: string[]
  danglingEdges: string[]
}

/** Extended resolved card preview carrying parsed deck and heading options for desktop overlay & inspector. */
export interface DesktopCardPreview extends CardPreview {
  docId?: string
  ambiguousHeadings?: CardHeadingOption[]
  presentationDeck?: Deck | null
  mediaMime?: string
}

function normalizeSceneFromGo(rawScene: unknown, rawBody?: string): CanvasScene {
  if (rawScene && typeof rawScene === 'object' && !Array.isArray(rawScene)) {
    const fenced = '```edzet-canvas\n' + JSON.stringify(rawScene) + '\n```\n'
    const parsed = parseCanvasBody(fenced)
    if (!parsed.corrupt) return parsed.scene
  }
  if (rawBody) {
    const parsed = parseCanvasBody(rawBody)
    if (!parsed.corrupt) return parsed.scene
  }
  return createEmptyScene()
}

function serializeSceneForGo(scene: CanvasScene): Record<string, unknown> {
  const fenced = serializeCanvasBody(scene)
  const start = fenced.indexOf('{')
  const end = fenced.lastIndexOf('}')
  if (start >= 0 && end > start) {
    return JSON.parse(fenced.slice(start, end + 1)) as Record<string, unknown>
  }
  return {
    version: scene.version || 1,
    objects: [],
    meta: { background: 'dots', gridSize: 24 },
  }
}

function serializeCardForGo(card: CardObject): Record<string, unknown> {
  const sceneObj = serializeSceneForGo({
    version: 1,
    objects: [card],
    meta: { background: 'dots', gridSize: 24 },
  })
  const objects = sceneObj.objects as Record<string, unknown>[]
  return objects[0] ?? { id: card.id, type: 'card', cardKind: card.cardKind, title: card.title }
}

function mapReadOnlyReason(reason?: string): ReadOnlyReason {
  if (reason === 'newer_version' || reason === 'corrupt') return reason
  return ''
}

function mapCanvasDocument(doc: GoCanvasDocument): CanvasDocumentData {
  const readOnlyReason = mapReadOnlyReason(doc.readOnlyReason)
  const scene = doc.corrupt
    ? createEmptyScene()
    : normalizeSceneFromGo(doc.scene, doc.rawBody)
  return {
    id: doc.id,
    projectId: doc.projectId,
    folderId: doc.folderId ?? null,
    title: doc.title || 'Untitled canvas',
    version: doc.version,
    updatedAt: doc.updatedAt ?? '',
    scene,
    rawBody: doc.rawBody ?? '',
    readOnly: Boolean(doc.readOnly),
    readOnlyReason,
    corrupt: Boolean(doc.corrupt),
    errorMessage: doc.errorMessage ?? '',
  }
}

function mapPreviewStatus(status?: string): CardPreviewStatus {
  if (
    status === 'ok' ||
    status === 'missing_source' ||
    status === 'missing_target' ||
    status === 'unavailable' ||
    status === 'loading'
  ) {
    return status
  }
  return 'unavailable'
}

function mapCardKind(kind?: string): CardKind | undefined {
  const trimmed = kind?.trim()
  if (!trimmed) return undefined
  return trimmed as CardKind
}

function mapCardPreview(objectId: string, raw: GoCardPreview): DesktopCardPreview {
  const status = mapPreviewStatus(raw.status)
  const cardKind = mapCardKind(raw.cardKind)

  let presentation: PresentationCardPreview | undefined
  let presentationDeck: Deck | null = null
  if (raw.presentation) {
    const p = raw.presentation
    if (p.deckBody) {
      try {
        presentationDeck = parseDeck(p.deckBody)
      } catch {
        presentationDeck = null
      }
    }
    presentation = {
      kind: 'presentation',
      slideCount: p.slideCount,
      slideIndex: p.slideIndex,
      resolvedSlideId: p.resolvedSlideId || undefined,
      slideTitle: p.slideTitle || undefined,
      deckSubset: presentationDeck ?? p.deck ?? undefined,
      slides: p.slides?.length ? p.slides : undefined,
    }
  }

  let documentPreview: DocumentCardPreview | undefined
  let ambiguousHeadings: CardHeadingOption[] | undefined
  if (raw.document) {
    const d = raw.document
    ambiguousHeadings = d.ambiguousHeadings?.length ? d.ambiguousHeadings : undefined
    documentPreview = {
      kind: 'document',
      title: d.title || raw.title || '',
      heading: d.headingText || undefined,
      excerpt: d.excerpt || '',
      direction: d.direction === 'rtl' ? 'rtl' : 'ltr',
      ambiguousHeadings: Boolean(ambiguousHeadings && ambiguousHeadings.length > 1),
      headings: d.headings?.length ? d.headings : undefined,
    }
  }

  let spreadsheet: SpreadsheetCardPreview | undefined
  if (raw.spreadsheet) {
    const s = raw.spreadsheet
    const cells: SpreadsheetCellPreview[][] = (s.cells ?? []).map(row =>
      (row ?? []).map(cell => {
        const display = cell?.display ?? ''
        const numeric =
          !cell?.isEmpty &&
          display.trim().length > 0 &&
          /^[-+]?[\d,]+(?:\.\d+)?%?$/.test(display.trim())
        return {
          display,
          formula: Boolean(cell?.isFormula),
          numeric,
        }
      }),
    )
    const rawChart = s.chart
    const chartType =
      rawChart?.type === 'line' || rawChart?.type === 'pie' ? rawChart.type : 'bar'
    spreadsheet = {
      kind: 'spreadsheet',
      sheetName: s.sheetName || '',
      rangeRef: s.rangeRef || '',
      colLabels: s.colLabels ?? [],
      rowLabels: s.rowLabels ?? [],
      cells,
      rtl: Boolean(s.rtl),
      truncated: Boolean(s.truncated),
      sheetNames: s.sheetNames?.length ? s.sheetNames : undefined,
      charts: s.charts?.length ? s.charts : undefined,
      chart: rawChart
        ? {
            chartId: rawChart.chartId || '',
            type: chartType,
            title: rawChart.title || undefined,
            rangeRef: rawChart.rangeRef || '',
            sheetName: rawChart.sheetName || s.sheetName || '',
            labels: rawChart.labels ?? [],
            series: (rawChart.series ?? []).map(ser => ({
              name: ser?.name ?? '',
              values: ser?.values ?? [],
            })),
            rtl: Boolean(rawChart.rtl),
          }
        : undefined,
    }
  }

  let media: MediaCardPreview | undefined
  let mediaMime: string | undefined
  if (raw.media) {
    const m = raw.media
    mediaMime = m.mime || undefined
    const mediaKind =
      m.mediaKind === 'audio' || m.mediaKind === 'video' ? m.mediaKind : 'image'
    media = {
      kind: 'media',
      mediaKind,
      filename: m.filename || '',
      asset: m.asset || '',
      mediaUrl: m.mediaUrl || undefined,
      posterUrl: m.posterUrl || undefined,
      sizeBytes: m.sizeBytes,
    }
  }

  let url: UrlCardPreview | undefined
  if (raw.url) {
    url = {
      kind: 'url',
      url: raw.url.url || '',
      host: raw.url.host || '',
      browserDocId: raw.url.browserDocId || undefined,
      trailNodeId: raw.url.trailNodeId || undefined,
      annotationId: raw.url.annotationId || undefined,
      faviconUrl: raw.url.faviconUrl || undefined,
      snapshotAsset: raw.url.snapshotAsset || undefined,
      snapshotUrl: raw.url.snapshotUrl || undefined,
      capturedAt: raw.url.capturedAt || undefined,
      excerpt: raw.url.excerpt || undefined,
      anchorColor: raw.url.anchorColor || undefined,
    }
  }

  let browser: BrowserCardPreview | undefined
  if (raw.browser) {
    browser = {
      kind: 'browser',
      url: raw.browser.url || undefined,
      host: raw.browser.host || undefined,
      browserDocId: raw.browser.browserDocId || undefined,
      trailNodeId: raw.browser.trailNodeId || undefined,
      trailTitle: raw.browser.trailTitle || undefined,
      annotationId: raw.browser.annotationId || undefined,
      faviconUrl: raw.browser.faviconUrl || undefined,
      snapshotAsset: raw.browser.snapshotAsset || undefined,
      snapshotUrl: raw.browser.snapshotUrl || undefined,
      capturedAt: raw.browser.capturedAt || undefined,
      excerpt: raw.browser.excerpt || undefined,
      anchorColor: raw.browser.anchorColor || undefined,
      nodeCount: raw.browser.nodeCount || undefined,
      annotationCount: raw.browser.annotationCount || undefined,
      nodes: raw.browser.nodes?.length ? raw.browser.nodes : undefined,
    }
  }

  return {
    objectId,
    status,
    cardKind,
    docId: raw.docId || undefined,
    title: raw.title || undefined,
    errorMessage: raw.message || undefined,
    presentation,
    presentationDeck,
    document: documentPreview,
    ambiguousHeadings,
    spreadsheet,
    media,
    mediaMime,
    url,
    browser,
  }
}

export async function createCanvas(
  projectId: string,
  folderId: string | null,
  title: string,
): Promise<CanvasDocumentData> {
  const created = await CanvasService.CreateCanvas(projectId, folderId, title)
  return mapCanvasDocument(created)
}

export async function getCanvas(id: string): Promise<CanvasDocumentData> {
  const doc = await CanvasService.GetCanvas(id)
  return mapCanvasDocument(doc)
}

export async function saveCanvas(
  id: string,
  version: number,
  scene: CanvasScene,
): Promise<CanvasSavedData> {
  const saved: GoCanvasSaved = await CanvasService.SaveCanvas(
    id,
    version,
    serializeSceneForGo(scene),
  )
  return {
    id: saved.id,
    version: saved.version,
    updatedAt: saved.updatedAt ?? '',
  }
}

export async function applyCanvasOps(
  id: string,
  version: number,
  opId: string,
  ops: GoCanvasOp[],
): Promise<CanvasOpResultData> {
  const result: GoCanvasOpResult = await CanvasService.ApplyCanvasOps(id, version, opId, ops)
  return {
    id: result.id,
    version: result.version,
    updatedAt: result.updatedAt ?? '',
    opId: result.opId ?? opId,
    scene: normalizeSceneFromGo(result.scene),
  }
}

export async function resolveCardPreview(
  canvasId: string,
  card: CardObject,
): Promise<DesktopCardPreview> {
  const raw = await CanvasService.ResolveCardPreview(canvasId, serializeCardForGo(card))
  return mapCardPreview(card.id, raw)
}

export async function listCardTargets(docId: string): Promise<CardTargetOptions> {
  return CanvasService.ListCardTargets(docId)
}

export async function importJSONCanvas(
  projectId: string,
  folderId: string | null,
  title: string,
  rawJSON: string,
): Promise<JSONCanvasImportData> {
  const res: GoJSONCanvasImportResult = await CanvasService.ImportJSONCanvas(
    projectId,
    folderId,
    title,
    rawJSON,
  )
  return {
    document: mapCanvasDocument(res.document),
    warnings: res.warnings ?? [],
    unresolvedPaths: res.unresolvedPaths ?? [],
    danglingEdges: res.danglingEdges ?? [],
  }
}

export async function inspectJSONCanvasExport(id: string): Promise<JSONCanvasExportReport> {
  const report = await CanvasService.InspectJSONCanvasExport(id)
  return {
    lossy: Boolean(report.lossy),
    droppedCount: report.droppedCount ?? 0,
    roundedCount: report.roundedCount ?? 0,
    warnings: report.warnings ?? [],
    items: report.items ?? [],
  }
}

export async function exportJSONCanvas(id: string, acceptLossy: boolean): Promise<string> {
  return CanvasService.ExportJSONCanvas(id, acceptLossy)
}

export async function exportJSONCanvasFile(
  id: string,
  acceptLossy: boolean,
): Promise<ExportResult> {
  return CanvasService.ExportJSONCanvasFile(id, acceptLossy)
}

// ---------------------------------------------------------------------------
// Bounded In-Memory Card Preview Cache
// ---------------------------------------------------------------------------

export function cardPreviewCacheKey(
  vaultPath: string,
  card: Pick<CardObject, 'cardKind' | 'docId' | 'asset' | 'url' | 'target'>,
  sourceVersion: number | string,
): string {
  const source = card.docId || card.asset || card.url || ''
  const targetJson = card.target ? JSON.stringify(card.target) : ''
  return `${vaultPath}|${card.cardKind}|${source}|${sourceVersion}|${targetJson}`
}

export class CardPreviewCache {
  private readonly maxEntries: number
  private readonly store = new Map<string, DesktopCardPreview>()

  constructor(maxEntries = 200) {
    this.maxEntries = Math.max(16, maxEntries)
  }

  get size(): number {
    return this.store.size
  }

  get(key: string): DesktopCardPreview | undefined {
    const hit = this.store.get(key)
    if (!hit) return undefined
    // Refresh LRU order
    this.store.delete(key)
    this.store.set(key, hit)
    return hit
  }

  set(key: string, preview: DesktopCardPreview): void {
    if (this.store.has(key)) this.store.delete(key)
    this.store.set(key, preview)
    if (this.store.size > this.maxEntries) {
      const oldest = this.store.keys().next().value
      if (oldest !== undefined) this.store.delete(oldest)
    }
  }

  invalidateVault(vaultPath: string): void {
    const prefix = `${vaultPath}|`
    for (const key of [...this.store.keys()]) {
      if (key.startsWith(prefix)) this.store.delete(key)
    }
  }

  invalidateSource(sourceId: string): void {
    if (!sourceId) return
    const needle = `|${sourceId}|`
    for (const key of [...this.store.keys()]) {
      if (key.includes(needle)) this.store.delete(key)
    }
  }

  clear(): void {
    this.store.clear()
  }
}

export const cardPreviewCache = new CardPreviewCache(200)

/** Helper to check whether a canvas object is a linked card. */
export function isCardObject(obj: CanvasObject): obj is CardObject {
  return obj.type === 'card'
}
