/**
 * Typed frontend API wrapper for Edzet Canvas (Wails CanvasService) plus
 * bounded in-memory CardPreviewCache for live linked-card previews.
 */

import * as CanvasService from '../../../bindings/edzet/internal/desktop/canvasservice'
import { Call, isDesktopRuntime } from '../core/runtime'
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
import { parseCanvasObject, serializeCanvasObject } from './codec'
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
  flushError?: string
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
  flushError?: string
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
  design?: import('../design/types').Scene
  docId?: string
  ambiguousHeadings?: CardHeadingOption[]
  presentationDeck?: Deck | null
  mediaMime?: string
}

export class CanvasLoadError extends Error {
  constructor(message: string, readonly rawBody = '') {
    super(message)
  }
}

function normalizeSceneFromGo(rawScene: unknown, rawBody = ''): CanvasScene {
  const parsed = parseCanvasObject(rawScene, rawBody)
  if (parsed.corrupt) throw new CanvasLoadError(parsed.errorMessage, rawBody)
  return parsed.scene
}

function serializeSceneForGo(scene: CanvasScene): Record<string, unknown> {
  return serializeCanvasObject(scene)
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

function mapCanvasDocument(doc: GoCanvasDocument & { flushError?: string }): CanvasDocumentData {
  if (doc.corrupt || doc.readOnlyReason === 'corrupt') {
    throw new CanvasLoadError(doc.errorMessage || 'Cannot parse this board.', doc.rawBody)
  }
  const scene = normalizeSceneFromGo(doc.scene, doc.rawBody)
  const readOnlyReason = scene.version > 1 ? 'newer_version' : mapReadOnlyReason(doc.readOnlyReason)
  return {
    id: doc.id,
    projectId: doc.projectId,
    folderId: doc.folderId ?? null,
    title: doc.title || 'Untitled canvas',
    version: doc.version,
    updatedAt: doc.updatedAt ?? '',
    scene,
    rawBody: doc.rawBody ?? '',
    readOnly: Boolean(doc.readOnly || readOnlyReason),
    readOnlyReason,
    corrupt: Boolean(doc.corrupt),
    flushError: doc.flushError,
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
    design: raw.design ?? undefined,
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
  if (doc.id !== id || !Number.isSafeInteger(doc.version) || doc.version < 1) {
    throw new CanvasLoadError('Invalid board identity or version.', doc.rawBody)
  }
  return mapCanvasDocument(doc)
}

export async function saveCanvas(
  id: string,
  version: number,
  scene: CanvasScene,
): Promise<CanvasSavedData> {
  const saved: GoCanvasSaved & { flushError?: string } = await CanvasService.SaveCanvas(
    id,
    version,
    serializeSceneForGo(scene),
  )
  if (saved.id !== id || !Number.isSafeInteger(saved.version) || saved.version <= version) {
    throw new Error('The board save was not confirmed.')
  }
  return {
    id: saved.id,
    flushError: saved.flushError,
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

export type CanvasPDFPageMode = 'canvas' | 'a4' | 'letter'

function sanitizeBrowserFilename(title: string, ext: string): string {
  const normExt = ext.startsWith('.') ? ext.toLowerCase() : `.${ext.toLowerCase()}`
  let base = (title || '').trim()
  if (base.toLowerCase().endsWith(normExt)) {
    base = base.slice(0, -normExt.length).trim()
  }
  base = base
    .replace(/[\\/:*?"<>|\u0000-\u001f]+/g, ' ')
    .replace(/\s+/g, ' ')
    .replace(/^[. ]+|[. ]+$/g, '')
    .slice(0, 100)
  return `${base || 'canvas'}${normExt}`
}

function base64ToUint8Array(base64: string): Uint8Array<ArrayBuffer> {
  const binary = atob(base64)
  const buffer = new ArrayBuffer(binary.length)
  const bytes = new Uint8Array(buffer)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

function triggerBrowserDownload(filename: string, bytes: Uint8Array<ArrayBuffer>, mimeType: string): void {
  if (typeof document === 'undefined' || typeof URL === 'undefined') return
  const blob = new Blob([bytes], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.style.display = 'none'
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function buildBrowserFallbackPDF(
  jpegBytes: Uint8Array,
  widthPx: number,
  heightPx: number,
  pageMode: CanvasPDFPageMode,
): Uint8Array<ArrayBuffer> {
  let pageW: number
  let pageH: number
  let imgX = 0
  let imgY = 0
  let imgW: number
  let imgH: number
  if (pageMode === 'a4' || pageMode === 'letter') {
    const shortPt = pageMode === 'a4' ? 595.28 : 612
    const longPt = pageMode === 'a4' ? 841.89 : 792
    pageW = widthPx >= heightPx ? longPt : shortPt
    pageH = widthPx >= heightPx ? shortPt : longPt
    const availW = pageW - 48
    const availH = pageH - 48
    const scale = Math.min(availW / widthPx, availH / heightPx)
    imgW = widthPx * scale
    imgH = heightPx * scale
    imgX = (pageW - imgW) / 2
    imgY = (pageH - imgH) / 2
  } else {
    pageW = (widthPx * 72) / 144
    pageH = (heightPx * 72) / 144
    const maxDim = Math.max(pageW, pageH)
    if (maxDim > 14400) {
      const s = 14400 / maxDim
      pageW *= s
      pageH *= s
    } else if (maxDim < 144) {
      const s = 144 / maxDim
      pageW *= s
      pageH *= s
    }
    imgW = pageW
    imgH = pageH
  }
  const fmt = (n: number) => Number(n.toFixed(4)).toString()
  const contentStr = `q\n${fmt(imgW)} 0 0 ${fmt(imgH)} ${fmt(imgX)} ${fmt(imgY)} cm\n/Im0 Do\nQ\n`
  const enc = new TextEncoder()
  const parts: Uint8Array[] = []
  let len = 0
  const pushStr = (s: string) => {
    const b = enc.encode(s)
    parts.push(b)
    len += b.length
  }
  const pushBytes = (b: Uint8Array) => {
    parts.push(b)
    len += b.length
  }
  const offsets: number[] = [0]
  pushStr('%PDF-1.4\n')
  offsets[1] = len
  pushStr('1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n')
  offsets[2] = len
  pushStr('2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n')
  offsets[3] = len
  pushStr(
    `3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${fmt(pageW)} ${fmt(pageH)}] /Resources << /XObject << /Im0 4 0 R >> /ProcSet [/PDF /ImageC] >> /Contents 5 0 R >>\nendobj\n`,
  )
  offsets[4] = len
  pushStr(
    `4 0 obj\n<< /Type /XObject /Subtype /Image /Width ${widthPx} /Height ${heightPx} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${jpegBytes.length} >>\nstream\n`,
  )
  pushBytes(jpegBytes)
  pushStr('\nendstream\nendobj\n')
  offsets[5] = len
  const contentBytes = enc.encode(contentStr)
  pushStr(`5 0 obj\n<< /Length ${contentBytes.length} >>\nstream\n`)
  pushBytes(contentBytes)
  pushStr('endstream\nendobj\n')
  const xrefOff = len
  pushStr('xref\n0 6\n0000000000 65535 f \n')
  for (let i = 1; i <= 5; i++) {
    pushStr(`${String(offsets[i]).padStart(10, '0')} 00000 n \n`)
  }
  pushStr(`trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xrefOff}\n%%EOF\n`)

  const out = new Uint8Array(new ArrayBuffer(len))
  let pos = 0
  for (const p of parts) {
    out.set(p, pos)
    pos += p.length
  }
  return out
}

export async function exportCanvasImageFile(
  title: string,
  format: 'jpeg' | 'png',
  dataBase64: string,
): Promise<ExportResult> {
  if (isDesktopRuntime()) {
    return CanvasService.ExportCanvasImageFile(title, format, dataBase64)
  }
  const ext = format === 'png' ? '.png' : '.jpg'
  const mime = format === 'png' ? 'image/png' : 'image/jpeg'
  const filename = sanitizeBrowserFilename(title, ext)
  triggerBrowserDownload(filename, base64ToUint8Array(dataBase64), mime)
  return {
    format: '' as ExportResult['format'],
    filename,
    mediaType: mime,
    path: '',
    cancelled: false,
  }
}

// Older desktop builds lack these methods. Permission, validation and disk
// failures must reach the UI instead of triggering a second write.
function missingCanvasMethod(error: unknown): boolean {
  return error instanceof ReferenceError || (error instanceof Error &&
    /unknown (?:rpc )?method|method .*not found|no such method|unsupported method/i.test(error.message))
}

export async function flushCanvas(id: string): Promise<boolean> {
  if (!isDesktopRuntime()) return false
  try {
    await Call.ByName('CanvasService', 'FlushCanvas', id)
    return true
  } catch (error) {
    if (missingCanvasMethod(error)) return false
    throw error
  }
}

export async function exportCanvasSVGFile(id: string, svgContent: string, suggestedName: string): Promise<ExportResult> {
  const filename = sanitizeBrowserFilename(suggestedName, '.svg')
  if (isDesktopRuntime()) {
    try {
      return await Call.ByName<ExportResult>('CanvasService', 'ExportCanvasSVGFile', id, svgContent, filename)
    } catch (error) {
      if (!missingCanvasMethod(error)) throw error
    }
  }
  const mediaType = 'image/svg+xml'
  triggerBrowserDownload(filename, new TextEncoder().encode(svgContent), mediaType)
  return { format: 'svg' as ExportResult['format'], filename, mediaType, path: '', cancelled: false }
}

export async function exportCanvasPDFFile(
  title: string,
  jpegBase64: string,
  widthPx: number,
  heightPx: number,
  pageMode: CanvasPDFPageMode = 'canvas',
): Promise<ExportResult> {
  if (isDesktopRuntime()) {
    return CanvasService.ExportCanvasPDFFile(title, jpegBase64, widthPx, heightPx, pageMode)
  }
  const filename = sanitizeBrowserFilename(title, '.pdf')
  const jpegBytes = base64ToUint8Array(jpegBase64)
  const pdfBytes = buildBrowserFallbackPDF(jpegBytes, widthPx, heightPx, pageMode)
  triggerBrowserDownload(filename, pdfBytes, 'application/pdf')
  return {
    format: 'pdf' as ExportResult['format'],
    filename,
    mediaType: 'application/pdf',
    path: '',
    cancelled: false,
  }
}

// ---------------------------------------------------------------------------
// Bounded In-Memory Card Preview Cache
// ---------------------------------------------------------------------------

export function cardPreviewCacheKey(
  vaultPath: string,
  card: Pick<CardObject, 'cardKind' | 'docId' | 'asset' | 'url' | 'target' | 'title'>,
  sourceVersion: number | string,
): string {
  const source = card.docId || card.asset || card.url || ''
  const chartTitle = card.cardKind === 'spreadsheet' ? card.title : ''
  // Preserve the prefix and source delimiters used for targeted invalidation.
  return `${vaultPath}|${card.cardKind}|${source}|${sourceVersion}|${JSON.stringify([card.target, chartTitle])}`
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
