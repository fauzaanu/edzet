/**
 * Codec for `.edzet` canvas bodies (`edzet-canvas` fenced JSON block).
 * Pure module: handles v1 parsing, unknown-field/unknown-type round-trip
 * preservation, newer-version read-only mode, and corrupt recovery.
 */

import type {
  ArrowHead,
  BackgroundKind,
  BackgroundStyle,
  CanvasMeta,
  CanvasObject,
  CanvasParseResult,
  CanvasScene,
  CanvasStyle,
  CardKind,
  CardObject,
  CardTarget,
  ConnectorEnd,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  DashStyle,
  FrameObject,
  NoteObject,
  ShapeKind,
  ShapeObject,
  StrokeObject,
  StrokePoint,
  TextAlign,
  TextDir,
  TextObject,
  UnknownCanvasObject,
} from './types'

const COORD_MIN = -1e6
const COORD_MAX = 1e6
const CURRENT_SCHEMA_VERSION = 1
const DEFAULT_GRID_SIZE = 24
const DEFAULT_STROKE_PRESSURE = 0.5

const KNOWN_TOP_KEYS = new Set(['version', 'objects', 'meta'])
const KNOWN_META_KEYS = new Set(['background', 'gridSize'])
const KNOWN_BASE_OBJ_KEYS = new Set([
  'id',
  'type',
  'x',
  'y',
  'width',
  'height',
  'rotation',
  'locked',
  'frameId',
  'parentId',
  'style',
])
const KNOWN_STYLE_KEYS = new Set([
  'strokeColor',
  'fillColor',
  'textColor',
  'strokeWidth',
  'opacity',
  'fontSize',
  'fontFamily',
  'textAlign',
  'cornerRadius',
  'dash',
  'noteColor',
])
const KNOWN_CONNECTOR_END_KEYS = new Set(['x', 'y', 'objectId', 'side', 'anchorX', 'anchorY'])
const KNOWN_CARD_TARGET_KEYS = new Set([
  'mode',
  'slideId',
  'slideTitle',
  'headingSlug',
  'headingText',
  'sheetName',
  'rangeRef',
  'chartId',
  'mediaKind',
  'poster',
  'browserDocId',
  'trailNodeId',
  'annotationId',
  'faviconUrl',
  'snapshotAsset',
  'capturedAt',
  'excerpt',
  'anchorColor',
  'selector',
  'elementLabel',
  'lockAspectRatio',
])

const KNOWN_TYPES: Readonly<Record<string, readonly string[]>> = {
  stroke: ['points'],
  text: ['text', 'dir'],
  note: ['text', 'dir'],
  shape: ['shape', 'label', 'dir'],
  frame: ['title', 'dir', 'background', 'backgroundStyle'],
  connector: ['from', 'to', 'label', 'dir', 'routing', 'startArrow', 'endArrow'],
  card: ['cardKind', 'docId', 'asset', 'url', 'title', 'description', 'target'],
}

const VALID_SHAPES = new Set<ShapeKind>([
  'rectangle',
  'rounded',
  'pill',
  'ellipse',
  'diamond',
  'triangle',
])
const VALID_ROUTING = new Set<ConnectorRouting>(['straight', 'curved', 'elbow'])
const VALID_ARROW = new Set<ArrowHead>(['none', 'arrow', 'dot'])
const VALID_SIDE = new Set<ConnectorSide>(['top', 'right', 'bottom', 'left', 'auto'])
const VALID_CARD_KINDS = new Set<CardKind>([
  'design',
  'document',
  'presentation',
  'spreadsheet',
  'media',
  'url',
  'browser',
])
const VALID_DIRS = new Set<TextDir>(['auto', 'ltr', 'rtl'])
const VALID_BG = new Set<BackgroundKind>(['dots', 'grid', 'plain'])
const VALID_BG_STYLE = new Set<BackgroundStyle>(['cover', 'ratio', 'repeat'])
const VALID_DASH = new Set<DashStyle>(['solid', 'dashed', 'dotted'])
const VALID_ALIGN = new Set<TextAlign>(['start', 'center', 'end'])

let idCounter = 0

export function createEmptyScene(): CanvasScene {
  return {
    version: CURRENT_SCHEMA_VERSION,
    objects: [],
    meta: {
      background: 'dots',
      gridSize: DEFAULT_GRID_SIZE,
    },
  }
}

export function generateObjectId(prefix = 'obj'): string {
  const safePrefix = prefix.replace(/[^a-zA-Z0-9_-]/g, '') || 'obj'
  idCounter = (idCounter + 1) & 0xffff
  const timePart = Date.now().toString(36)
  const countPart = idCounter.toString(36)
  let randPart = ''
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    const bytes = new Uint8Array(4)
    crypto.getRandomValues(bytes)
    for (let i = 0; i < bytes.length; i++) {
      randPart += bytes[i].toString(16).padStart(2, '0')
    }
  } else {
    randPart = Math.floor(Math.random() * 0xffffffff)
      .toString(16)
      .padStart(8, '0')
  }
  return `${safePrefix}_${timePart}${countPart}${randPart}`
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function collectExtra(
  raw: Record<string, unknown>,
  knownKeys: ReadonlySet<string>,
  extraKnown?: readonly string[],
): Record<string, unknown> | undefined {
  let out: Record<string, unknown> | undefined
  for (const key of Object.keys(raw)) {
    if (knownKeys.has(key)) continue
    if (extraKnown && extraKnown.includes(key)) continue
    if (!out) out = {}
    out[key] = raw[key]
  }
  return out
}

function clampCoord(value: unknown, fallback = 0): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) return fallback
  if (value < COORD_MIN) return COORD_MIN
  if (value > COORD_MAX) return COORD_MAX
  return value
}

function clampDim(value: unknown, fallback = 0): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) return fallback
  if (value < 0) return 0
  if (value > COORD_MAX) return COORD_MAX
  return value
}

function parseStyle(raw: unknown): CanvasStyle | undefined {
  if (!isPlainObject(raw)) return undefined
  const style: CanvasStyle = {}
  if (typeof raw.strokeColor === 'string') style.strokeColor = raw.strokeColor
  if (typeof raw.fillColor === 'string') style.fillColor = raw.fillColor
  if (typeof raw.textColor === 'string') style.textColor = raw.textColor
  if (typeof raw.strokeWidth === 'number' && Number.isFinite(raw.strokeWidth)) {
    style.strokeWidth = Math.max(0, raw.strokeWidth)
  }
  if (typeof raw.opacity === 'number' && Number.isFinite(raw.opacity)) {
    style.opacity = Math.max(0, Math.min(1, raw.opacity))
  }
  if (typeof raw.fontSize === 'number' && Number.isFinite(raw.fontSize)) {
    style.fontSize = Math.max(6, raw.fontSize)
  }
  if (typeof raw.fontFamily === 'string') style.fontFamily = raw.fontFamily
  if (typeof raw.textAlign === 'string' && VALID_ALIGN.has(raw.textAlign as TextAlign)) {
    style.textAlign = raw.textAlign as TextAlign
  }
  if (typeof raw.cornerRadius === 'number' && Number.isFinite(raw.cornerRadius)) {
    style.cornerRadius = Math.max(0, raw.cornerRadius)
  }
  if (typeof raw.dash === 'string' && VALID_DASH.has(raw.dash as DashStyle)) {
    style.dash = raw.dash as DashStyle
  }
  if (typeof raw.noteColor === 'string') style.noteColor = raw.noteColor
  const extra = collectExtra(raw, KNOWN_STYLE_KEYS)
  if (extra) style.extra = extra
  return style
}

function parseConnectorEnd(raw: unknown): ConnectorEnd {
  if (!isPlainObject(raw)) return { x: 0, y: 0 }
  const end: ConnectorEnd = {
    x: clampCoord(raw.x, 0),
    y: clampCoord(raw.y, 0),
  }
  if (typeof raw.objectId === 'string' && raw.objectId.length > 0) {
    end.objectId = raw.objectId
  }
  if (typeof raw.side === 'string' && VALID_SIDE.has(raw.side as ConnectorSide)) {
    end.side = raw.side as ConnectorSide
  }
  if (typeof raw.anchorX === 'number' && Number.isFinite(raw.anchorX)) {
    end.anchorX = Math.max(0, Math.min(1, raw.anchorX))
  }
  if (typeof raw.anchorY === 'number' && Number.isFinite(raw.anchorY)) {
    end.anchorY = Math.max(0, Math.min(1, raw.anchorY))
  }
  const extra = collectExtra(raw, KNOWN_CONNECTOR_END_KEYS)
  if (extra) end.extra = extra
  return end
}

function parseCardTarget(raw: unknown): CardTarget | undefined {
  if (!isPlainObject(raw)) return undefined
  const target: CardTarget = {}
  if (typeof raw.mode === 'string') target.mode = raw.mode
  if (typeof raw.slideId === 'string') target.slideId = raw.slideId
  if (typeof raw.slideTitle === 'string') target.slideTitle = raw.slideTitle
  if (typeof raw.headingSlug === 'string') target.headingSlug = raw.headingSlug
  if (typeof raw.headingText === 'string') target.headingText = raw.headingText
  if (typeof raw.sheetName === 'string') target.sheetName = raw.sheetName
  if (typeof raw.rangeRef === 'string') target.rangeRef = raw.rangeRef
  if (typeof raw.chartId === 'string') target.chartId = raw.chartId
  if (typeof raw.mediaKind === 'string') target.mediaKind = raw.mediaKind
  if (typeof raw.poster === 'string') target.poster = raw.poster
  if (typeof raw.browserDocId === 'string') target.browserDocId = raw.browserDocId
  if (typeof raw.trailNodeId === 'string') target.trailNodeId = raw.trailNodeId
  if (typeof raw.annotationId === 'string') target.annotationId = raw.annotationId
  if (typeof raw.faviconUrl === 'string') target.faviconUrl = raw.faviconUrl
  if (typeof raw.snapshotAsset === 'string') target.snapshotAsset = raw.snapshotAsset
  if (typeof raw.capturedAt === 'string') target.capturedAt = raw.capturedAt
  if (typeof raw.excerpt === 'string') target.excerpt = raw.excerpt
  if (typeof raw.anchorColor === 'string') target.anchorColor = raw.anchorColor
  if (typeof raw.selector === 'string') target.selector = raw.selector
  if (typeof raw.elementLabel === 'string') target.elementLabel = raw.elementLabel
  if (typeof raw.lockAspectRatio === 'boolean') target.lockAspectRatio = raw.lockAspectRatio
  const extra = collectExtra(raw, KNOWN_CARD_TARGET_KEYS)
  if (extra) target.extra = extra
  return target
}

function parsePoints(raw: unknown): StrokePoint[] {
  if (!Array.isArray(raw)) return []
  const points: StrokePoint[] = []
  for (let i = 0; i < raw.length; i++) {
    const entry = raw[i]
    if (!Array.isArray(entry) || entry.length < 2) continue
    const dx = typeof entry[0] === 'number' && Number.isFinite(entry[0]) ? entry[0] : 0
    const dy = typeof entry[1] === 'number' && Number.isFinite(entry[1]) ? entry[1] : 0
    const pRaw =
      entry.length >= 3 && typeof entry[2] === 'number' && Number.isFinite(entry[2])
        ? entry[2]
        : DEFAULT_STROKE_PRESSURE
    const pressure = Math.max(0, Math.min(1, pRaw))
    points.push([dx, dy, pressure])
  }
  return points
}

function parseDir(raw: unknown): TextDir | undefined {
  if (typeof raw === 'string' && VALID_DIRS.has(raw as TextDir)) {
    return raw as TextDir
  }
  return undefined
}

function resolveTextField(
  raw: Record<string, unknown>,
  canonicalKey: string,
  aliasKeys: readonly string[],
): { value: string | undefined; consumedAlias?: string } {
  const canonical = typeof raw[canonicalKey] === 'string' ? (raw[canonicalKey] as string) : undefined
  if (canonical !== undefined && canonical.length > 0) {
    return { value: canonical }
  }
  for (const alias of aliasKeys) {
    const candidate = raw[alias]
    if (typeof candidate === 'string' && candidate.length > 0) {
      return { value: candidate, consumedAlias: alias }
    }
  }
  return { value: canonical }
}

function collectExtraExcluding(
  raw: Record<string, unknown>,
  knownKeys: ReadonlySet<string>,
  extraKnown: readonly string[],
  consumedAlias?: string,
): Record<string, unknown> | undefined {
  if (!consumedAlias) {
    return collectExtra(raw, knownKeys, extraKnown)
  }
  return collectExtra(raw, knownKeys, [...extraKnown, consumedAlias])
}

function parseObject(raw: unknown): CanvasObject | null {
  if (!isPlainObject(raw)) return null
  if (typeof raw.type !== 'string' || raw.type.length === 0) return null
  if (typeof raw.id !== 'string' || !raw.id.trim()) return null
  const id = raw.id
  for (const key of ['x', 'y', 'width', 'height', 'rotation']) {
    if (raw[key] !== undefined && !Number.isFinite(raw[key])) return null
  }
  if (raw.style !== undefined && !isPlainObject(raw.style)) return null
  if (raw.type === 'connector') {
    for (const end of [raw.from, raw.to]) {
      if (!isPlainObject(end) || !Number.isFinite(end.x) || !Number.isFinite(end.y)) return null
    }
  }
  if (raw.type === 'stroke' && (!Array.isArray(raw.points) || raw.points.some(point =>
    !Array.isArray(point) || point.length < 2 || !point.every(Number.isFinite)))) return null
  if (raw.type === 'card' && raw.target !== undefined && !isPlainObject(raw.target)) return null
  if (Object.hasOwn(KNOWN_TYPES, raw.type)) {
    for (const key of ['text', 'label', 'title']) {
      if (raw[key] !== undefined && typeof raw[key] !== 'string') return null
    }
  }
  const base = {
    id,
    x: clampCoord(raw.x, 0),
    y: clampCoord(raw.y, 0),
    width: clampDim(raw.width, 0),
    height: clampDim(raw.height, 0),
    ...(typeof raw.rotation === 'number' && Number.isFinite(raw.rotation)
      ? { rotation: raw.rotation }
      : {}),
    ...(typeof raw.locked === 'boolean' ? { locked: raw.locked } : {}),
    ...(typeof raw.frameId === 'string' && raw.frameId.length > 0
      ? { frameId: raw.frameId }
      : {}),
    ...(typeof raw.parentId === 'string' && raw.parentId ? { parentId: raw.parentId } : {}),
    ...(raw.style !== undefined ? { style: parseStyle(raw.style) } : {}),
  }

  const type = raw.type
  const typeKeys = Object.hasOwn(KNOWN_TYPES, type) ? KNOWN_TYPES[type] : undefined

  if (!typeKeys) {
    const extra = collectExtra(raw, KNOWN_BASE_OBJ_KEYS)
    const unknownObj: UnknownCanvasObject = {
      ...base,
      type: 'unknown',
      unknownType: type,
      ...(extra ? { extra } : {}),
    }
    return unknownObj
  }

  switch (type) {
    case 'stroke': {
      const extra = collectExtra(raw, KNOWN_BASE_OBJ_KEYS, typeKeys)
      const obj: StrokeObject = {
        ...base,
        type: 'stroke',
        points: parsePoints(raw.points),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'text': {
      const resolved = resolveTextField(raw, 'text', ['label', 'title'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      const dir = parseDir(raw.dir)
      const obj: TextObject = {
        ...base,
        type: 'text',
        text: resolved.value ?? '',
        ...(dir ? { dir } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'note': {
      const resolved = resolveTextField(raw, 'text', ['label', 'title'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      const dir = parseDir(raw.dir)
      const obj: NoteObject = {
        ...base,
        type: 'note',
        text: resolved.value ?? '',
        ...(dir ? { dir } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'shape': {
      const resolved = resolveTextField(raw, 'label', ['text', 'title'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      const shape =
        typeof raw.shape === 'string' && VALID_SHAPES.has(raw.shape as ShapeKind)
          ? (raw.shape as ShapeKind)
          : 'rounded'
      const dir = parseDir(raw.dir)
      const obj: ShapeObject = {
        ...base,
        type: 'shape',
        shape,
        ...(resolved.value !== undefined ? { label: resolved.value } : {}),
        ...(dir ? { dir } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'frame': {
      const resolved = resolveTextField(raw, 'title', ['label', 'text'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      const dir = parseDir(raw.dir)
      const backgroundStyle =
        typeof raw.backgroundStyle === 'string' &&
        VALID_BG_STYLE.has(raw.backgroundStyle as BackgroundStyle)
          ? (raw.backgroundStyle as BackgroundStyle)
          : undefined
      const obj: FrameObject = {
        ...base,
        type: 'frame',
        title: resolved.value ?? '',
        ...(dir ? { dir } : {}),
        ...(typeof raw.background === 'string' ? { background: raw.background } : {}),
        ...(backgroundStyle ? { backgroundStyle } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'connector': {
      const resolved = resolveTextField(raw, 'label', ['text', 'title'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      const dir = parseDir(raw.dir)
      const routing =
        typeof raw.routing === 'string' && VALID_ROUTING.has(raw.routing as ConnectorRouting)
          ? (raw.routing as ConnectorRouting)
          : undefined
      const startArrow =
        typeof raw.startArrow === 'string' && VALID_ARROW.has(raw.startArrow as ArrowHead)
          ? (raw.startArrow as ArrowHead)
          : undefined
      const endArrow =
        typeof raw.endArrow === 'string' && VALID_ARROW.has(raw.endArrow as ArrowHead)
          ? (raw.endArrow as ArrowHead)
          : undefined
      const obj: ConnectorObject = {
        ...base,
        type: 'connector',
        from: parseConnectorEnd(raw.from),
        to: parseConnectorEnd(raw.to),
        ...(resolved.value !== undefined ? { label: resolved.value } : {}),
        ...(dir ? { dir } : {}),
        ...(routing ? { routing } : {}),
        ...(startArrow ? { startArrow } : {}),
        ...(endArrow ? { endArrow } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    case 'card': {
      const resolved = resolveTextField(raw, 'title', ['label', 'text'])
      const extra = collectExtraExcluding(raw, KNOWN_BASE_OBJ_KEYS, typeKeys, resolved.consumedAlias)
      // Preserve unknown non-empty cardKind strings so future card kinds round-trip cleanly.
      const rawKind = typeof raw.cardKind === 'string' ? raw.cardKind.trim() : ''
      const cardKind: CardKind = rawKind.length > 0
        ? (VALID_CARD_KINDS.has(rawKind as CardKind) ? (rawKind as CardKind) : rawKind)
        : 'document'
      const target = parseCardTarget(raw.target)
      const obj: CardObject = {
        ...base,
        type: 'card',
        cardKind,
        title: resolved.value ?? '',
        ...(typeof raw.docId === 'string' ? { docId: raw.docId } : {}),
        ...(typeof raw.asset === 'string' ? { asset: raw.asset } : {}),
        ...(typeof raw.url === 'string' ? { url: raw.url } : {}),
        ...(typeof raw.description === 'string' ? { description: raw.description } : {}),
        ...(target ? { target } : {}),
        ...(extra ? { extra } : {}),
      }
      return obj
    }
    default:
      return null
  }
}

export function isSafeCardUrl(raw: string | undefined | null): boolean {
  const trimmed = (raw ?? '').trim()
  if (!trimmed || /[\r\n\0]/.test(trimmed)) return false
  try {
    const parsed = new URL(trimmed)
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && Boolean(parsed.host)
  } catch {
    return false
  }
}

export function normalizeSafeCardUrl(raw: string | undefined | null): string {
  const trimmed = (raw ?? '').trim()
  if (!trimmed || /[\r\n\0]/.test(trimmed)) return ''
  const candidate = /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(trimmed) ? trimmed : `https://${trimmed}`
  return isSafeCardUrl(candidate) ? candidate : ''
}

function parseMeta(raw: unknown): CanvasMeta {
  if (!isPlainObject(raw)) {
    return { background: 'dots', gridSize: DEFAULT_GRID_SIZE }
  }
  const meta: CanvasMeta = {}
  if (typeof raw.background === 'string' && VALID_BG.has(raw.background as BackgroundKind)) {
    meta.background = raw.background as BackgroundKind
  } else {
    meta.background = 'dots'
  }
  if (typeof raw.gridSize === 'number' && Number.isFinite(raw.gridSize) && raw.gridSize >= 1 && raw.gridSize <= 1000) {
    meta.gridSize = raw.gridSize
  } else {
    meta.gridSize = DEFAULT_GRID_SIZE
  }
  const extra = collectExtra(raw, KNOWN_META_KEYS)
  if (extra) meta.extra = extra
  return meta
}

/**
 * Extract the payload inside the first fenced `edzet-canvas` block.
 * Matches Go's extractFencedCanvasJSON: 0–3 leading spaces, backtick or tilde
 * fences of length >= 3, optional trailing info tokens, and closing fence of the
 * same character with length >= opening fence length.
 */
function extractCanvasFence(body: string): string | null {
  const lines = body.replace(/\r\n/g, '\n').split('\n')
  let openFenceChar = ''
  let openFenceLen = 0
  let startLine = -1

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (openFenceLen === 0) {
      const m = /^ {0,3}(`{3,}|~{3,})[ \t]*edzet-canvas(?:[ \t].*)?$/.exec(line)
      if (m) {
        openFenceChar = m[1][0]
        openFenceLen = m[1].length
        startLine = i + 1
      }
    } else {
      const trimmed = line.replace(/^ {0,3}/, '').replace(/[ \t]+$/, '')
      if (trimmed.length >= openFenceLen) {
        let allSame = true
        for (let k = 0; k < trimmed.length; k++) {
          if (trimmed[k] !== openFenceChar) {
            allSame = false
            break
          }
        }
        if (allSame) {
          return lines.slice(startLine, i).join('\n')
        }
      }
    }
  }
  return null
}

/**
 * Normalize an already-decoded canvas scene object directly without JSON/fence round-tripping.
 */
export function parseCanvasObject(parsed: unknown, rawBody = ''): CanvasParseResult {
  if (!isPlainObject(parsed)) return invalidScene(rawBody, 'Canvas JSON root must be an object')
  const version = parsed.version
  if (typeof version !== 'number' || !Number.isInteger(version) || version < 1) {
    return invalidScene(rawBody, 'Canvas schema version must be a positive integer')
  }
  if (!Array.isArray(parsed.objects)) return invalidScene(rawBody, 'Canvas objects must be an array')
  if (parsed.meta !== undefined && !isPlainObject(parsed.meta)) return invalidScene(rawBody, 'Invalid canvas metadata')

  const ids = new Set<string>()
  const objects: CanvasObject[] = []
  for (const raw of parsed.objects) {
    const obj = parseObject(raw)
    if (!obj || ids.has(obj.id)) return invalidScene(rawBody, `Invalid or duplicate canvas object at index ${objects.length}`)
    ids.add(obj.id)
    objects.push(obj)
  }

  const newer = version > CURRENT_SCHEMA_VERSION
  const extra = collectExtra(parsed, KNOWN_TOP_KEYS)
  return {
    scene: { version, objects, meta: parseMeta(parsed.meta), ...(extra ? { extra } : {}) },
    readOnly: newer,
    readOnlyReason: newer ? 'newer_version' : '',
    corrupt: false,
    rawBody,
    errorMessage: newer ? `Canvas version ${version} is newer than supported version ${CURRENT_SCHEMA_VERSION}` : undefined,
  }
}

function invalidScene(rawBody: string, errorMessage: string): CanvasParseResult {
  return { scene: null, readOnly: true, readOnlyReason: 'corrupt', corrupt: true, rawBody, errorMessage }
}

/**
 * Parse a `.edzet` markdown body containing a fenced `edzet-canvas` JSON block.
 * - Empty / whitespace body -> fresh v1 empty scene.
 * - `version > 1` -> read-only (`readOnlyReason: 'newer_version'`), rawBody preserved.
 * - Missing block or invalid JSON -> `corrupt: true`, `readOnly: true`, `readOnlyReason: 'corrupt'`.
 */
export function parseCanvasBody(body: string): CanvasParseResult {
  if (typeof body !== 'string') return invalidScene('', 'Missing canvas body')
  const rawBody = body
  if (rawBody.trim() === '') {
    return {
      scene: createEmptyScene(),
      readOnly: false,
      readOnlyReason: '',
      corrupt: false,
      rawBody,
    }
  }

  const jsonPayload = extractCanvasFence(rawBody)
  if (jsonPayload === null) return invalidScene(rawBody, 'Missing fenced edzet-canvas block')

  let parsed: unknown
  try {
    parsed = JSON.parse(jsonPayload)
  } catch {
    return invalidScene(rawBody, 'Invalid JSON in edzet-canvas block')
  }

  return parseCanvasObject(parsed, rawBody)
}

function serializeStyle(style: CanvasStyle): Record<string, unknown> {
  const out: Record<string, unknown> = style.extra ? { ...style.extra } : {}
  if (style.strokeColor !== undefined) out.strokeColor = style.strokeColor
  if (style.fillColor !== undefined) out.fillColor = style.fillColor
  if (style.textColor !== undefined) out.textColor = style.textColor
  if (style.strokeWidth !== undefined) out.strokeWidth = style.strokeWidth
  if (style.opacity !== undefined) out.opacity = style.opacity
  if (style.fontSize !== undefined) out.fontSize = style.fontSize
  if (style.fontFamily !== undefined) out.fontFamily = style.fontFamily
  if (style.textAlign !== undefined) out.textAlign = style.textAlign
  if (style.cornerRadius !== undefined) out.cornerRadius = style.cornerRadius
  if (style.dash !== undefined) out.dash = style.dash
  if (style.noteColor !== undefined) out.noteColor = style.noteColor
  return out
}

function serializeConnectorEnd(end: ConnectorEnd): Record<string, unknown> {
  const out: Record<string, unknown> = end.extra ? { ...end.extra } : {}
  out.x = end.x
  out.y = end.y
  if (end.objectId) out.objectId = end.objectId
  if (end.side !== undefined) out.side = end.side
  if (end.anchorX !== undefined) out.anchorX = end.anchorX
  if (end.anchorY !== undefined) out.anchorY = end.anchorY
  return out
}

function serializeCardTarget(target: CardTarget): Record<string, unknown> {
  const out: Record<string, unknown> = target.extra ? { ...target.extra } : {}
  if (target.mode !== undefined) out.mode = target.mode
  if (target.slideId !== undefined) out.slideId = target.slideId
  if (target.slideTitle !== undefined) out.slideTitle = target.slideTitle
  if (target.headingSlug !== undefined) out.headingSlug = target.headingSlug
  if (target.headingText !== undefined) out.headingText = target.headingText
  if (target.sheetName !== undefined) out.sheetName = target.sheetName
  if (target.rangeRef !== undefined) out.rangeRef = target.rangeRef
  if (target.chartId !== undefined) out.chartId = target.chartId
  if (target.mediaKind !== undefined) out.mediaKind = target.mediaKind
  if (target.poster !== undefined) out.poster = target.poster
  if (target.browserDocId !== undefined) out.browserDocId = target.browserDocId
  if (target.trailNodeId !== undefined) out.trailNodeId = target.trailNodeId
  if (target.annotationId !== undefined) out.annotationId = target.annotationId
  if (target.faviconUrl !== undefined) out.faviconUrl = target.faviconUrl
  if (target.snapshotAsset !== undefined) out.snapshotAsset = target.snapshotAsset
  if (target.capturedAt !== undefined) out.capturedAt = target.capturedAt
  if (target.excerpt !== undefined) out.excerpt = target.excerpt
  if (target.anchorColor !== undefined) out.anchorColor = target.anchorColor
  if (target.selector !== undefined) out.selector = target.selector
  if (target.elementLabel !== undefined) out.elementLabel = target.elementLabel
  if (target.lockAspectRatio === true) out.lockAspectRatio = true
  return out
}

function serializeObject(obj: CanvasObject): Record<string, unknown> {
  const out: Record<string, unknown> = obj.extra ? { ...obj.extra } : {}
  out.id = obj.id
  out.type = obj.type === 'unknown' ? obj.unknownType : obj.type
  out.x = obj.x
  out.y = obj.y
  out.width = obj.width
  out.height = obj.height
  if (obj.rotation !== undefined && obj.rotation !== 0) out.rotation = obj.rotation
  if (obj.locked) out.locked = true
  if (obj.frameId) out.frameId = obj.frameId
  if (obj.parentId) out.parentId = obj.parentId
  if (obj.style !== undefined) {
    const serializedStyle = serializeStyle(obj.style)
    if (Object.keys(serializedStyle).length > 0) {
      out.style = serializedStyle
    }
  }

  switch (obj.type) {
    case 'stroke':
      out.points = obj.points
      break
    case 'text':
      out.text = obj.text
      if (obj.dir !== undefined) out.dir = obj.dir
      break
    case 'note':
      out.text = obj.text
      if (obj.dir !== undefined) out.dir = obj.dir
      break
    case 'shape':
      out.shape = obj.shape
      if (obj.label !== undefined) out.label = obj.label
      if (obj.dir !== undefined) out.dir = obj.dir
      break
    case 'frame':
      out.title = obj.title
      if (obj.dir !== undefined) out.dir = obj.dir
      if (obj.background !== undefined) out.background = obj.background
      if (obj.backgroundStyle !== undefined) out.backgroundStyle = obj.backgroundStyle
      break
    case 'connector':
      out.from = serializeConnectorEnd(obj.from)
      out.to = serializeConnectorEnd(obj.to)
      if (obj.label !== undefined) out.label = obj.label
      if (obj.dir !== undefined) out.dir = obj.dir
      if (obj.routing !== undefined) out.routing = obj.routing
      if (obj.startArrow !== undefined) out.startArrow = obj.startArrow
      if (obj.endArrow !== undefined) out.endArrow = obj.endArrow
      break
    case 'card':
      out.cardKind = obj.cardKind
      if (obj.docId !== undefined) out.docId = obj.docId
      if (obj.asset !== undefined) out.asset = obj.asset
      if (obj.url !== undefined) out.url = obj.url
      out.title = obj.title
      if (obj.description !== undefined) out.description = obj.description
      if (obj.target !== undefined) out.target = serializeCardTarget(obj.target)
      break
    case 'unknown':
      break
  }

  return out
}

/**
 * Serialize a `CanvasScene` directly to a plain JSON-compatible object (no fence/string round-trip).
 */
export function serializeCanvasObject(scene: CanvasScene): Record<string, unknown> {
  const metaOut: Record<string, unknown> = scene.meta?.extra ? { ...scene.meta.extra } : {}
  metaOut.background = scene.meta?.background ?? 'dots'
  metaOut.gridSize = scene.meta?.gridSize ?? DEFAULT_GRID_SIZE

  const root: Record<string, unknown> = scene.extra ? { ...scene.extra } : {}
  root.version = scene.version || CURRENT_SCHEMA_VERSION
  root.objects = scene.objects.map(serializeObject)
  root.meta = metaOut
  return root
}

/**
 * Serialize a `CanvasScene` into a clean fenced ```` ```edzet-canvas ```` block.
 * Preserves unknown top-level, meta, object, style, connector-end, and card-target fields.
 */
export function serializeCanvasBody(scene: CanvasScene): string {
  const root = serializeCanvasObject(scene)
  return '```edzet-canvas\n' + JSON.stringify(root, null, 2) + '\n```\n'
}
