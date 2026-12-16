/**
 * Pure TypeScript Browser Trail & Annotations model mirroring
 * `internal/browser/trail/trail.go`. Zero Svelte or DOM dependencies.
 */

export const DEFAULT_ZOOM = 1
export const DEFAULT_APPEARANCE: BrowserAppearance = 'system'
export const DEFAULT_VIEWPORT = 'responsive'
export const DEFAULT_COLOR: AnnotationColor = 'amber'

export const VALID_ANNOTATION_COLORS = ['amber', 'blue', 'green', 'rose', 'violet'] as const

const STORED_PREFIX = '<!-- edzet:browser '
const ANCHOR_PREFIX = '<!-- edzet-anchor: '
const COMMENT_SUFFIX = ' -->'
const ACTIVE_MARKER = '*(active)*'
const PAGE_NOTE_PLACEHOLDER = '[Page note]'
const ELEMENT_PREFIX = '[Element: '

const NODE_LINE_PATTERN = /^[-*]\s+\[([^\]]+)\]\s+(.*)$/
const HEADING_NODE_PATTERN = /^###\s+\[([^\]]+)\](?:\s+(.*))?$/
const NODE_ID_NUM_PATTERN = /^n(\d+)$/
const ANN_ID_NUM_PATTERN = /^c(\d+)$/

export type BrowserAppearance = 'system' | 'light' | 'dark'
export type AnnotationColor = (typeof VALID_ANNOTATION_COLORS)[number]
export type AnnotationStatus = 'anchored' | 'unanchored' | 'page_level'

export interface BrowserSettingsMeta {
  activeNode: string
  zoom: number
  appearance: BrowserAppearance
  viewport: string
}

export interface TrailNode {
  id: string
  parentId: string
  title: string
  url: string
  active: boolean
  faviconUrl?: string
}

export interface TrailTreeItem {
  node: TrailNode
  depth: number
  annotationCount: number
  unanchoredCount: number
  children: TrailTreeItem[]
}

export interface AnchorRect {
  x: number
  y: number
}

export interface BrowserAnnotation {
  id: string
  node: string
  selector?: string
  exact?: string
  elementLabel?: string
  prefix?: string
  suffix?: string
  rect?: AnchorRect
  color: AnnotationColor
  pageLevel?: boolean
  unanchored?: boolean
  quote?: string
  body: string
}

export interface BrowserAnnotationInput {
  id?: string
  node: string
  selector?: string
  exact?: string
  elementLabel?: string
  prefix?: string
  suffix?: string
  rect?: AnchorRect
  color?: AnnotationColor | string
  pageLevel?: boolean
  unanchored?: boolean
  quote?: string
  body: string
}

export interface BrowserAnnotationPatch {
  body?: string
  color?: AnnotationColor | string
  quote?: string
  selector?: string
  exact?: string
  elementLabel?: string
  prefix?: string
  suffix?: string
  rect?: AnchorRect | null
  clearRect?: boolean
  pageLevel?: boolean
  unanchored?: boolean
}

export interface TrailNodeMetaPatch {
  url?: string
  title?: string
  faviconUrl?: string
}

export interface BrowserTrailDocument {
  meta: BrowserSettingsMeta
  nodes: TrailNode[]
  annotations: BrowserAnnotation[]
}

export function defaultBrowserMeta(): BrowserSettingsMeta {
  return {
    activeNode: '',
    zoom: DEFAULT_ZOOM,
    appearance: DEFAULT_APPEARANCE,
    viewport: DEFAULT_VIEWPORT,
  }
}

export function createEmptyBrowserDocument(): BrowserTrailDocument {
  return {
    meta: defaultBrowserMeta(),
    nodes: [],
    annotations: [],
  }
}

export function normalizeAnnotationColor(color?: string): AnnotationColor {
  const normalized = (color ?? '').trim().toLowerCase()
  if ((VALID_ANNOTATION_COLORS as readonly string[]).includes(normalized)) {
    return normalized as AnnotationColor
  }
  return DEFAULT_COLOR
}

export function normalizeBrowserMeta(meta?: Partial<BrowserSettingsMeta> | null): BrowserSettingsMeta {
  const activeNode = typeof meta?.activeNode === 'string' ? meta.activeNode.trim() : ''
  const rawZoom = typeof meta?.zoom === 'number' ? meta.zoom : Number(meta?.zoom)
  const zoom = Number.isFinite(rawZoom) && rawZoom > 0 ? rawZoom : DEFAULT_ZOOM
  const rawAppearance = typeof meta?.appearance === 'string' ? meta.appearance.trim().toLowerCase() : ''
  const appearance: BrowserAppearance =
    rawAppearance === 'light' || rawAppearance === 'dark' || rawAppearance === 'system'
      ? rawAppearance
      : DEFAULT_APPEARANCE
  const rawViewport = typeof meta?.viewport === 'string' ? meta.viewport.trim().toLowerCase() : ''
  const viewport = rawViewport || DEFAULT_VIEWPORT
  return { activeNode, zoom, appearance, viewport }
}

function cloneRect(rect?: AnchorRect | null): AnchorRect | undefined {
  if (!rect || !Number.isFinite(rect.x) || !Number.isFinite(rect.y)) return undefined
  return { x: rect.x, y: rect.y }
}

function cleanAnnotation(ann: BrowserAnnotation): BrowserAnnotation {
  const out: BrowserAnnotation = {
    id: ann.id,
    node: ann.node,
    color: normalizeAnnotationColor(ann.color),
    body: ann.body ?? '',
  }
  if (ann.selector) out.selector = ann.selector
  if (ann.exact) out.exact = ann.exact
  if (ann.elementLabel) out.elementLabel = ann.elementLabel
  if (ann.prefix) out.prefix = ann.prefix
  if (ann.suffix) out.suffix = ann.suffix
  const rect = cloneRect(ann.rect)
  if (rect) out.rect = rect
  if (ann.pageLevel) out.pageLevel = true
  if (ann.unanchored) out.unanchored = true
  if (ann.quote) out.quote = ann.quote
  return out
}

function cloneDocument(doc: BrowserTrailDocument): BrowserTrailDocument {
  return {
    meta: normalizeBrowserMeta(doc.meta),
    nodes: (doc.nodes ?? []).map(node => ({
      id: node.id,
      parentId: node.parentId ?? '',
      title: node.title ?? '',
      url: node.url ?? '',
      active: Boolean(node.active),
      ...(node.faviconUrl ? { faviconUrl: node.faviconUrl } : {}),
    })),
    annotations: (doc.annotations ?? []).map(cleanAnnotation),
  }
}

export function normalizeBrowserDocument(doc: BrowserTrailDocument): BrowserTrailDocument {
  const out = cloneDocument(doc)
  let activeId = ''
  if (out.meta.activeNode && out.nodes.some(n => n.id === out.meta.activeNode)) {
    activeId = out.meta.activeNode
  } else {
    const flagged = out.nodes.find(n => n.active)
    if (flagged) activeId = flagged.id
  }
  out.meta.activeNode = activeId
  for (const node of out.nodes) {
    node.active = Boolean(activeId) && node.id === activeId
  }
  return out
}

/**
 * Marshals JSON matching Go's `encoding/json.Marshal` escaping of `<`, `>`, `&`,
 * U+2028, and U+2029 so stored/anchor HTML comments are byte-identical and can
 * never contain unescaped `-->` sequences.
 */
function marshalJSON(value: unknown): string {
  return JSON.stringify(value)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026')
    .replace(/\u2028/g, '\\u2028')
    .replace(/\u2029/g, '\\u2029')
}

function singleLine(input: string): string {
  return input.replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029]/g, ' ').trim()
}

function escapeLinkTitle(title: string): string {
  const cleaned = singleLine(title)
  let out = ''
  for (let i = 0; i < cleaned.length; i++) {
    const ch = cleaned[i]
    if (ch === '\\' || ch === '[' || ch === ']') {
      out += '\\' + ch
    } else {
      out += ch
    }
  }
  return out
}

function formatLinkURL(raw: string): string {
  const cleaned = singleLine(raw)
  if (!cleaned) return ''
  const needsAngle = /[ ()\t\\]/.test(cleaned)
  if (!needsAngle) return cleaned
  if (!/[<>]/.test(cleaned)) return `<${cleaned}>`
  let out = ''
  for (let i = 0; i < cleaned.length; i++) {
    const ch = cleaned[i]
    if (ch === '\\' || ch === '(' || ch === ')') {
      out += '\\' + ch
    } else if (ch === ' ') {
      out += '%20'
    } else {
      out += ch
    }
  }
  return out
}

function parseMarkdownLink(input: string): { title: string; url: string; ok: boolean } {
  if (!input.startsWith('[')) return { title: '', url: '', ok: false }
  let title = ''
  let i = 1
  let closed = false
  while (i < input.length) {
    if (input[i] === '\\' && i + 1 < input.length) {
      title += input[i + 1]
      i += 2
      continue
    }
    if (input[i] === ']') {
      closed = true
      i++
      break
    }
    title += input[i]
    i++
  }
  if (!closed || i >= input.length || input[i] !== '(') {
    return { title: '', url: '', ok: false }
  }
  i++ // skip '('

  if (i < input.length && input[i] === '<') {
    i++ // skip '<'
    let url = ''
    let angleClosed = false
    while (i < input.length) {
      if (input[i] === '\\' && i + 1 < input.length) {
        url += input[i + 1]
        i += 2
        continue
      }
      if (input[i] === '>') {
        angleClosed = true
        i++
        break
      }
      url += input[i]
      i++
    }
    if (!angleClosed || i >= input.length || input[i] !== ')') {
      return { title: '', url: '', ok: false }
    }
    if (input.slice(i + 1).trim() !== '') {
      return { title: '', url: '', ok: false }
    }
    return { title, url, ok: true }
  }

  let url = ''
  let depth = 1
  while (i < input.length) {
    if (input[i] === '\\' && i + 1 < input.length) {
      url += input[i + 1]
      i += 2
      continue
    }
    if (input[i] === '(') {
      depth++
      url += input[i]
      i++
      continue
    }
    if (input[i] === ')') {
      depth--
      if (depth === 0) {
        i++
        break
      }
      url += input[i]
      i++
      continue
    }
    url += input[i]
    i++
  }
  if (depth !== 0 || input.slice(i).trim() !== '') {
    return { title: '', url: '', ok: false }
  }
  return { title, url, ok: true }
}

function measureIndent(line: string): { depth: number; trimmed: string } {
  let spaces = 0
  let i = 0
  while (i < line.length) {
    const ch = line[i]
    if (ch === ' ') {
      spaces++
      i++
    } else if (ch === '\t') {
      spaces += 2
      i++
    } else {
      return { depth: Math.floor(spaces / 2), trimmed: line.slice(i).trim() }
    }
  }
  return { depth: Math.floor(spaces / 2), trimmed: '' }
}

function parseTrailSection(lines: string[]): TrailNode[] {
  const stack: { depth: number; id: string }[] = []
  const nodes: TrailNode[] = []

  for (const raw of lines) {
    if (!raw.trim()) continue
    const { depth, trimmed } = measureIndent(raw)
    const match = NODE_LINE_PATTERN.exec(trimmed)
    if (!match) continue

    const id = match[1].trim()
    let rest = match[2].trim()
    let active = false
    if (rest.endsWith(ACTIVE_MARKER)) {
      active = true
      rest = rest.slice(0, -ACTIVE_MARKER.length).trim()
    }
    const link = parseMarkdownLink(rest)
    if (!link.ok) continue

    while (stack.length > 0 && stack[stack.length - 1].depth >= depth) {
      stack.pop()
    }
    const parentId = stack.length > 0 ? stack[stack.length - 1].id : ''
    nodes.push({
      id,
      parentId,
      title: link.title,
      url: link.url,
      active,
    })
    stack.push({ depth, id })
  }
  return nodes
}

function isQuoteLine(line: string): boolean {
  return line.replace(/^[ \t]+/, '').startsWith('>')
}

function stripQuotePrefix(line: string): string {
  const rest = line.replace(/^[ \t]+/, '').slice(1)
  return rest.startsWith(' ') ? rest.slice(1) : rest
}

function isAnchorCommentLine(line: string): boolean {
  const trimmed = line.trim()
  return trimmed.startsWith(ANCHOR_PREFIX) && trimmed.endsWith(COMMENT_SUFFIX)
}

function peekAnnotationStart(
  lines: string[],
  start: number,
): { quoteLines: string[]; anchorIdx: number; ok: boolean } {
  if (isAnchorCommentLine(lines[start])) {
    return { quoteLines: [], anchorIdx: start, ok: true }
  }
  if (!isQuoteLine(lines[start])) {
    return { quoteLines: [], anchorIdx: -1, ok: false }
  }
  const quoteLines: string[] = []
  let j = start
  while (j < lines.length && isQuoteLine(lines[j])) {
    quoteLines.push(stripQuotePrefix(lines[j]))
    j++
  }
  if (j < lines.length && isAnchorCommentLine(lines[j])) {
    return { quoteLines, anchorIdx: j, ok: true }
  }
  return { quoteLines: [], anchorIdx: -1, ok: false }
}

function parseAnchorComment(line: string): BrowserAnnotation | null {
  const trimmed = line.trim()
  const raw = trimmed.slice(ANCHOR_PREFIX.length, -COMMENT_SUFFIX.length)
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    const p = parsed as Record<string, unknown>
    const rawRect = p.rect && typeof p.rect === 'object' && !Array.isArray(p.rect)
      ? (p.rect as Record<string, unknown>)
      : null
    const rect =
      rawRect && typeof rawRect.x === 'number' && typeof rawRect.y === 'number'
        ? cloneRect({ x: rawRect.x, y: rawRect.y })
        : undefined
    return cleanAnnotation({
      id: typeof p.id === 'string' ? p.id.trim() : '',
      node: typeof p.node === 'string' ? p.node.trim() : '',
      selector: typeof p.selector === 'string' ? p.selector : undefined,
      exact: typeof p.exact === 'string' ? p.exact : undefined,
      elementLabel: typeof p.elementLabel === 'string' ? p.elementLabel : undefined,
      prefix: typeof p.prefix === 'string' ? p.prefix : undefined,
      suffix: typeof p.suffix === 'string' ? p.suffix : undefined,
      rect,
      color: normalizeAnnotationColor(typeof p.color === 'string' ? p.color : undefined),
      pageLevel: Boolean(p.pageLevel),
      unanchored: Boolean(p.unanchored),
      body: '',
    })
  } catch {
    return null
  }
}

function applyParsedQuote(ann: BrowserAnnotation, quoteLines: string[]): void {
  if (quoteLines.length === 0) {
    if (!ann.quote && !ann.pageLevel && !ann.elementLabel && ann.exact) {
      ann.quote = ann.exact
    }
    return
  }
  const joined = quoteLines.join('\n')
  if (joined === PAGE_NOTE_PLACEHOLDER && ann.pageLevel) {
    delete ann.quote
    return
  }
  if (joined.startsWith(ELEMENT_PREFIX) && joined.endsWith(']')) {
    const label = joined.slice(ELEMENT_PREFIX.length, -1)
    if (!ann.elementLabel && label) {
      ann.elementLabel = label
    }
    delete ann.quote
    return
  }
  if (joined.length >= 2 && joined.startsWith('"') && joined.endsWith('"')) {
    const inner = joined.slice(1, -1)
    if (inner) ann.quote = inner
    else delete ann.quote
    return
  }
  if (joined) ann.quote = joined
}

function parseAnnotationsSection(lines: string[]): BrowserAnnotation[] {
  const annotations: BrowserAnnotation[] = []
  let currentNodeId = ''

  let i = 0
  while (i < lines.length) {
    const trimmed = lines[i].trim()
    if (!trimmed) {
      i++
      continue
    }
    const headingMatch = HEADING_NODE_PATTERN.exec(trimmed)
    if (headingMatch) {
      currentNodeId = headingMatch[1].trim()
      i++
      continue
    }

    const start = peekAnnotationStart(lines, i)
    if (!start.ok) {
      i++
      continue
    }

    const ann = parseAnchorComment(lines[start.anchorIdx])
    if (!ann) {
      i = start.anchorIdx + 1
      continue
    }
    if (!ann.node) {
      ann.node = currentNodeId
    }
    applyParsedQuote(ann, start.quoteLines)

    i = start.anchorIdx + 1
    const bodyStart = i
    while (i < lines.length) {
      const t = lines[i].trim()
      if (HEADING_NODE_PATTERN.test(t)) break
      if (peekAnnotationStart(lines, i).ok) break
      i++
    }
    const bodyLines = lines.slice(bodyStart, i)
    while (bodyLines.length > 0 && bodyLines[bodyLines.length - 1].trim() === '') {
      bodyLines.pop()
    }
    ann.body = bodyLines.join('\n')
    ann.color = normalizeAnnotationColor(ann.color)
    annotations.push(cleanAnnotation(ann))
  }
  return annotations
}

/**
 * Separates the optional stored settings header (`<!-- edzet:browser {...} -->`)
 * from the clean Markdown body.
 */
export function splitStoredBrowserDocument(stored: string): {
  meta: BrowserSettingsMeta
  markdown: string
  hasHeader: boolean
} {
  if (!stored || !stored.startsWith(STORED_PREFIX)) {
    return { meta: defaultBrowserMeta(), markdown: stored ?? '', hasHeader: false }
  }
  const rest = stored.slice(STORED_PREFIX.length)
  const nl = rest.indexOf('\n')
  const line = (nl >= 0 ? rest.slice(0, nl) : rest).replace(/\r+$/, '')
  const body = nl >= 0 ? rest.slice(nl + 1) : ''
  if (!line.endsWith(COMMENT_SUFFIX)) {
    return { meta: defaultBrowserMeta(), markdown: stored, hasHeader: false }
  }
  const rawJSON = line.slice(0, -COMMENT_SUFFIX.length)
  try {
    const parsed: unknown = JSON.parse(rawJSON)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { meta: defaultBrowserMeta(), markdown: stored, hasHeader: false }
    }
    const obj = parsed as Record<string, unknown>
    const activeNode =
      typeof obj.active_node === 'string'
        ? obj.active_node
        : typeof obj.activeNode === 'string'
          ? obj.activeNode
          : ''
    const zoom = typeof obj.zoom === 'number' ? obj.zoom : Number(obj.zoom)
    const appearance = typeof obj.appearance === 'string' ? obj.appearance : DEFAULT_APPEARANCE
    const viewport = typeof obj.viewport === 'string' ? obj.viewport : DEFAULT_VIEWPORT
    return {
      meta: normalizeBrowserMeta({
        activeNode,
        zoom: Number.isFinite(zoom) ? zoom : DEFAULT_ZOOM,
        appearance: appearance as BrowserAppearance,
        viewport,
      }),
      markdown: body.replace(/^[\r\n]+/, ''),
      hasHeader: true,
    }
  } catch {
    return { meta: defaultBrowserMeta(), markdown: stored, hasHeader: false }
  }
}

/**
 * Prefixes clean Trail/Annotations Markdown with the single-line JSON settings
 * header used for SQLite storage.
 */
export function joinStoredBrowserDocument(meta: BrowserSettingsMeta, markdown: string): string {
  const normalized = normalizeBrowserMeta(meta)
  const payload: Record<string, unknown> = {}
  if (normalized.activeNode) {
    payload.active_node = normalized.activeNode
  }
  payload.zoom = normalized.zoom
  payload.appearance = normalized.appearance
  payload.viewport = normalized.viewport

  const header = STORED_PREFIX + marshalJSON(payload) + COMMENT_SUFFIX
  const body = (markdown ?? '').replace(/^[\r\n]+/, '')
  if (!body) return `${header}\n`
  return `${header}\n\n${body}`
}

/**
 * Parses a pure Markdown Trail & Annotations body (without the stored settings header).
 */
export function parseBrowserMarkdown(markdown: string): BrowserTrailDocument {
  const doc = createEmptyBrowserDocument()
  const normalized = (markdown ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n')
  if (!normalized.trim()) return doc

  const lines = normalized.split('\n')
  let section: 'none' | 'trail' | 'annotations' = 'none'
  const trailLines: string[] = []
  const annLines: string[] = []

  for (const line of lines) {
    const trimmed = line.trim()
    if (trimmed.startsWith('## ')) {
      const heading = trimmed.slice(3).trim().toLowerCase()
      if (heading === 'trail') {
        section = 'trail'
      } else if (heading === 'annotations') {
        section = 'annotations'
      } else {
        section = 'none'
      }
      continue
    }
    if (section === 'trail') trailLines.push(line)
    else if (section === 'annotations') annLines.push(line)
  }

  doc.nodes = parseTrailSection(trailLines)
  doc.annotations = parseAnnotationsSection(annLines)
  return normalizeBrowserDocument(doc)
}

/**
 * Parses a stored browser document (with or without the settings header) into
 * a normalized `BrowserTrailDocument`.
 */
export function parseBrowserDocument(storedBody: string): BrowserTrailDocument {
  const { meta, markdown, hasHeader } = splitStoredBrowserDocument(storedBody ?? '')
  const doc = parseBrowserMarkdown(markdown)
  if (hasHeader) {
    const activeFromBody = doc.meta.activeNode
    doc.meta = meta
    if (!doc.meta.activeNode && activeFromBody) {
      doc.meta.activeNode = activeFromBody
    }
  }
  return normalizeBrowserDocument(doc)
}

function formatAnnotationQuote(ann: BrowserAnnotation): string {
  let quote = ann.quote ?? ''
  if (!quote && !ann.pageLevel && !ann.elementLabel && ann.exact) {
    quote = ann.exact
  }
  if (quote) {
    const lines = quote.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n')
    let out = ''
    for (let i = 0; i < lines.length; i++) {
      out += '> '
      if (i === 0) out += '"'
      out += lines[i]
      if (i === lines.length - 1) out += '"'
      out += '\n'
    }
    return out
  }
  if (ann.elementLabel) {
    return `> ${ELEMENT_PREFIX}${singleLine(ann.elementLabel)}]\n`
  }
  if (ann.pageLevel) {
    return `> ${PAGE_NOTE_PLACEHOLDER}\n`
  }
  return ''
}

function buildAnchorPayload(ann: BrowserAnnotation): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    id: ann.id,
    node: ann.node,
  }
  if (ann.selector) payload.selector = ann.selector
  if (ann.exact) payload.exact = ann.exact
  if (ann.elementLabel) payload.elementLabel = ann.elementLabel
  if (ann.prefix) payload.prefix = ann.prefix
  if (ann.suffix) payload.suffix = ann.suffix
  if (ann.rect) payload.rect = { x: ann.rect.x, y: ann.rect.y }
  const color = normalizeAnnotationColor(ann.color)
  if (color) payload.color = color
  if (ann.pageLevel) payload.pageLevel = true
  if (ann.unanchored) payload.unanchored = true
  return payload
}

/**
 * Renders the document's Trail and Annotations sections as clean portable
 * Markdown (without the stored settings header), matching Go `SerializeMarkdown`.
 */
export function serializeBrowserMarkdown(doc: BrowserTrailDocument): string {
  const cp = normalizeBrowserDocument(doc)
  let out = '## Trail\n'

  const tree = buildTrailTree(cp)
  if (cp.nodes.length > 0) {
    out += '\n'
    const visited = new Set<string>()
    const writeNode = (item: TrailTreeItem): void => {
      const { node, depth } = item
      if (visited.has(node.id)) return
      visited.add(node.id)
      const title = node.title || node.url || 'Untitled'
      out += `${'  '.repeat(depth)}- [${node.id}] [${escapeLinkTitle(title)}](${formatLinkURL(node.url)})`
      if (node.active) {
        out += ` ${ACTIVE_MARKER}`
      }
      out += '\n'
      for (const child of item.children) {
        writeNode(child)
      }
    }
    for (const root of tree) {
      writeNode(root)
    }
  }

  if (cp.annotations.length > 0) {
    out += '\n## Annotations\n'
    const byNode = new Map<string, BrowserAnnotation[]>()
    const orphanOrder: string[] = []
    const nodeIds = new Set(cp.nodes.map(n => n.id))

    for (const ann of cp.annotations) {
      const existing = byNode.get(ann.node)
      if (!nodeIds.has(ann.node) && !existing) {
        orphanOrder.push(ann.node)
      }
      if (existing) existing.push(ann)
      else byNode.set(ann.node, [ann])
    }

    const writeGroup = (nodeId: string, title: string, items: BrowserAnnotation[] | undefined): void => {
      if (!items || items.length === 0) return
      out += '\n'
      const cleanTitle = singleLine(title)
      out += cleanTitle ? `### [${nodeId}] ${cleanTitle}\n` : `### [${nodeId}]\n`
      for (let i = 0; i < items.length; i++) {
        if (i > 0) out += '\n'
        const ann = items[i]
        out += formatAnnotationQuote(ann)
        out += `${ANCHOR_PREFIX}${marshalJSON(buildAnchorPayload(ann))}${COMMENT_SUFFIX}\n`
        const body = (ann.body ?? '')
          .replace(/\r\n/g, '\n')
          .replace(/\r/g, '\n')
          .replace(/\n+$/, '')
        if (body) {
          out += `${body}\n`
        }
      }
    }

    const seenGroup = new Set<string>()
    const walkOrder = (item: TrailTreeItem): void => {
      if (seenGroup.has(item.node.id)) return
      seenGroup.add(item.node.id)
      writeGroup(item.node.id, item.node.title, byNode.get(item.node.id))
      for (const child of item.children) {
        walkOrder(child)
      }
    }
    for (const root of tree) {
      walkOrder(root)
    }
    for (const orphanId of orphanOrder) {
      if (!seenGroup.has(orphanId)) {
        seenGroup.add(orphanId)
        writeGroup(orphanId, '', byNode.get(orphanId))
      }
    }
  }

  return out
}

/**
 * Renders `doc` with its stored JSON settings header, matching Go `SerializeStored`.
 */
export function serializeBrowserDocument(doc: BrowserTrailDocument): string {
  const cp = normalizeBrowserDocument(doc)
  return joinStoredBrowserDocument(cp.meta, serializeBrowserMarkdown(cp))
}

/**
 * Builds a hierarchical Trail forest with depth and per-node annotation counts.
 */
export function buildTrailTree(doc: BrowserTrailDocument): TrailTreeItem[] {
  if (!doc.nodes || doc.nodes.length === 0) return []

  const counts = new Map<string, { total: number; unanchored: number }>()
  for (const ann of doc.annotations ?? []) {
    const entry = counts.get(ann.node) ?? { total: 0, unanchored: 0 }
    entry.total += 1
    if (ann.unanchored) entry.unanchored += 1
    counts.set(ann.node, entry)
  }

  const byId = new Map<string, TrailTreeItem>()
  const ordered: TrailTreeItem[] = []
  for (const node of doc.nodes) {
    const stat = counts.get(node.id) ?? { total: 0, unanchored: 0 }
    const item: TrailTreeItem = {
      node: { ...node },
      depth: 0,
      annotationCount: stat.total,
      unanchoredCount: stat.unanchored,
      children: [],
    }
    ordered.push(item)
    byId.set(node.id, item)
  }

  const roots: TrailTreeItem[] = []
  for (const item of ordered) {
    const parentId = item.node.parentId
    if (!parentId || parentId === item.node.id) {
      roots.push(item)
      continue
    }
    const parent = byId.get(parentId)
    if (parent) {
      parent.children.push(item)
    } else {
      roots.push(item)
    }
  }

  // Assign depths and guard against any hand-edited parent cycles.
  const visited = new Set<string>()
  const assignDepth = (item: TrailTreeItem, depth: number): void => {
    if (visited.has(item.node.id)) return
    visited.add(item.node.id)
    item.depth = depth
    for (const child of item.children) {
      assignDepth(child, depth + 1)
    }
  }
  for (const root of roots) {
    assignDepth(root, 0)
  }
  for (const item of ordered) {
    if (!visited.has(item.node.id)) {
      roots.push(item)
      assignDepth(item, 0)
    }
  }

  return roots
}

/**
 * Flattens a Trail forest into pre-order DFS rows for scrollable sidebar/drawer rendering.
 * Any node whose id is present in `collapsedIds` keeps itself visible while omitting its subtree.
 */
export function flattenTrailTree(
  items: readonly TrailTreeItem[],
  collapsedIds?: ReadonlySet<string>,
): TrailTreeItem[] {
  const flat: TrailTreeItem[] = []
  const visited = new Set<string>()
  const walk = (list: readonly TrailTreeItem[]): void => {
    for (const item of list) {
      if (visited.has(item.node.id)) continue
      visited.add(item.node.id)
      flat.push(item)
      if (item.children.length > 0 && !collapsedIds?.has(item.node.id)) {
        walk(item.children)
      }
    }
  }
  walk(items)
  return flat
}

export function findTrailNode(doc: BrowserTrailDocument, nodeId: string): TrailNode | null {
  const trimmed = nodeId.trim()
  return doc.nodes.find(node => node.id === trimmed) ?? null
}

export function activeTrailNode(doc: BrowserTrailDocument): TrailNode | null {
  if (doc.meta.activeNode) {
    const found = findTrailNode(doc, doc.meta.activeNode)
    if (found) return found
  }
  return doc.nodes.find(node => node.active) ?? null
}

export function annotationsForNode(doc: BrowserTrailDocument, nodeId: string): BrowserAnnotation[] {
  const trimmed = nodeId.trim()
  return doc.annotations.filter(ann => ann.node === trimmed).map(cleanAnnotation)
}

export function nextNodeId(doc: BrowserTrailDocument): string {
  let maxId = 0
  for (const node of doc.nodes) {
    const match = NODE_ID_NUM_PATTERN.exec(node.id)
    if (match) {
      const num = Number.parseInt(match[1], 10)
      if (Number.isFinite(num) && num > maxId) maxId = num
    }
  }
  return `n${maxId + 1}`
}

export function nextAnnotationId(doc: BrowserTrailDocument): string {
  let maxId = 0
  for (const ann of doc.annotations) {
    const match = ANN_ID_NUM_PATTERN.exec(ann.id)
    if (match) {
      const num = Number.parseInt(match[1], 10)
      if (Number.isFinite(num) && num > maxId) maxId = num
    }
  }
  return `c${maxId + 1}`
}

function subtreeEndIndex(nodes: readonly TrailNode[], rootIdx: number): number {
  const inSubtree = new Set<string>([nodes[rootIdx].id])
  let end = rootIdx + 1
  while (end < nodes.length) {
    if (inSubtree.has(nodes[end].parentId)) {
      inSubtree.add(nodes[end].id)
      end++
      continue
    }
    break
  }
  return end
}

/**
 * Appends a new top-level root branch (trailhead) and makes it active.
 */
export function addRootNode(
  doc: BrowserTrailDocument,
  url: string,
  title = '',
): { doc: BrowserTrailDocument; node: TrailNode } {
  const next = cloneDocument(doc)
  const cleanUrl = url.trim()
  const cleanTitle = title.trim() || cleanUrl || 'New Page'
  const node: TrailNode = {
    id: nextNodeId(next),
    parentId: '',
    title: cleanTitle,
    url: cleanUrl,
    active: true,
  }
  next.nodes.push(node)
  next.meta.activeNode = node.id
  const normalized = normalizeBrowserDocument(next)
  const created = normalized.nodes.find(n => n.id === node.id)!
  return { doc: normalized, node: { ...created } }
}

/**
 * Records navigation from `parentId` to `url`/`title`:
 * - Empty `parentId` creates a new top-level root branch.
 * - Reloading the same URL on `parentId` deduplicates in place.
 * - Navigating to an existing direct child's URL activates that child without duplicating.
 * - Otherwise inserts a new child branch under `parentId` without erasing earlier sibling branches.
 */
export function navigateFromNode(
  doc: BrowserTrailDocument,
  parentId: string,
  url: string,
  title = '',
): { doc: BrowserTrailDocument; node: TrailNode } {
  const cleanParentId = parentId.trim()
  const cleanUrl = url.trim()
  const cleanTitle = title.trim()
  if (!cleanUrl) {
    throw new Error('url is required')
  }
  if (!cleanParentId) {
    return addRootNode(doc, cleanUrl, cleanTitle)
  }

  const next = cloneDocument(doc)
  const parentIdx = next.nodes.findIndex(n => n.id === cleanParentId)
  if (parentIdx < 0) {
    throw new Error(`trail node "${cleanParentId}" not found`)
  }

  // Same-URL reload on current node: deduplicate in place.
  if (next.nodes[parentIdx].url === cleanUrl) {
    if (cleanTitle) next.nodes[parentIdx].title = cleanTitle
    next.meta.activeNode = cleanParentId
    const normalized = normalizeBrowserDocument(next)
    const active = normalized.nodes.find(n => n.id === cleanParentId)!
    return { doc: normalized, node: { ...active } }
  }

  // Existing direct child with the same URL: activate it rather than duplicating.
  const existingChildIdx = next.nodes.findIndex(
    n => n.parentId === cleanParentId && n.url === cleanUrl,
  )
  if (existingChildIdx >= 0) {
    if (cleanTitle) next.nodes[existingChildIdx].title = cleanTitle
    const existingId = next.nodes[existingChildIdx].id
    next.meta.activeNode = existingId
    const normalized = normalizeBrowserDocument(next)
    const active = normalized.nodes.find(n => n.id === existingId)!
    return { doc: normalized, node: { ...active } }
  }

  const node: TrailNode = {
    id: nextNodeId(next),
    parentId: cleanParentId,
    title: cleanTitle || cleanUrl,
    url: cleanUrl,
    active: true,
  }
  const insertAt = subtreeEndIndex(next.nodes, parentIdx)
  next.nodes.splice(insertAt, 0, node)
  next.meta.activeNode = node.id
  const normalized = normalizeBrowserDocument(next)
  const created = normalized.nodes.find(n => n.id === node.id)!
  return { doc: normalized, node: { ...created } }
}

export interface AppendBranchNodeOptions {
  activate?: boolean
  faviconUrl?: string
}

/**
 * Appends a new Trail node under `parentId` (or as a top-level root when
 * `parentId` is empty or missing). When `options.activate` is `false`,
 * preserves `doc.meta.activeNode` and the existing active node's `active` flag
 * so background tabs never steal focus from the user's current page.
 */
export function appendBranchNode(
  doc: BrowserTrailDocument,
  parentId: string,
  url: string,
  title = '',
  options: AppendBranchNodeOptions = {},
): { doc: BrowserTrailDocument; node: TrailNode } {
  const cleanParentId = parentId.trim()
  const cleanUrl = url.trim()
  const cleanTitle = title.trim()
  const cleanFavicon = options.faviconUrl?.trim() || ''
  const activate = options.activate ?? true
  if (!cleanUrl) {
    throw new Error('url is required')
  }

  const next = cloneDocument(doc)
  const parentIdx = cleanParentId ? next.nodes.findIndex(n => n.id === cleanParentId) : -1
  const resolvedParentId = parentIdx >= 0 ? cleanParentId : ''

  const node: TrailNode = {
    id: nextNodeId(next),
    parentId: resolvedParentId,
    title: cleanTitle || cleanUrl,
    url: cleanUrl,
    active: activate,
    ...(cleanFavicon ? { faviconUrl: cleanFavicon } : {}),
  }

  if (parentIdx >= 0) {
    const insertAt = subtreeEndIndex(next.nodes, parentIdx)
    next.nodes.splice(insertAt, 0, node)
  } else {
    next.nodes.push(node)
  }

  if (activate) {
    next.meta.activeNode = node.id
  }

  const normalized = normalizeBrowserDocument(next)
  const created = normalized.nodes.find(n => n.id === node.id)!
  return { doc: normalized, node: { ...created } }
}

/**
 * Marks `nodeId` as active and updates `meta.activeNode`.
 */
export function activateTrailNode(doc: BrowserTrailDocument, nodeId: string): BrowserTrailDocument {
  const cleanId = nodeId.trim()
  const next = cloneDocument(doc)
  if (!next.nodes.some(n => n.id === cleanId)) {
    return normalizeBrowserDocument(next)
  }
  next.meta.activeNode = cleanId
  return normalizeBrowserDocument(next)
}

function urlOrigin(raw?: string): string {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) return ''
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
    return parsed.origin.toLowerCase()
  } catch {
    return ''
  }
}

/**
 * Updates a node's URL, title, and/or favicon URL. Passing `faviconUrl: ''`
 * clears the stored favicon; changing a node's URL to a different origin also
 * clears any previous origin's favicon unless a new `faviconUrl` is provided.
 */
export function updateTrailNodeMeta(
  doc: BrowserTrailDocument,
  nodeId: string,
  patch: TrailNodeMetaPatch,
): BrowserTrailDocument {
  const cleanId = nodeId.trim()
  const next = cloneDocument(doc)
  const idx = next.nodes.findIndex(n => n.id === cleanId)
  if (idx < 0) return normalizeBrowserDocument(next)

  const prevUrl = next.nodes[idx].url
  const nextUrl = patch.url?.trim()
  const nextTitle = patch.title?.trim()
  if (nextUrl) {
    next.nodes[idx].url = nextUrl
    if (patch.faviconUrl === undefined && urlOrigin(prevUrl) !== urlOrigin(nextUrl)) {
      delete next.nodes[idx].faviconUrl
    }
  }
  if (nextTitle) next.nodes[idx].title = nextTitle
  if (patch.faviconUrl !== undefined) {
    const nextFavicon = patch.faviconUrl.trim()
    if (nextFavicon) next.nodes[idx].faviconUrl = nextFavicon
    else delete next.nodes[idx].faviconUrl
  }
  return normalizeBrowserDocument(next)
}

/**
 * Removes `nodeId`, re-parenting its direct children to its parent, dropping
 * its annotations, and picking a sane next active node if it was active.
 */
export function removeTrailNode(doc: BrowserTrailDocument, nodeId: string): BrowserTrailDocument {
  const cleanId = nodeId.trim()
  const next = cloneDocument(doc)
  const idx = next.nodes.findIndex(n => n.id === cleanId)
  if (idx < 0) return normalizeBrowserDocument(next)

  const removed = next.nodes[idx]
  const wasActive = removed.active || next.meta.activeNode === cleanId

  // Re-parent direct children to removed.parentId.
  let firstChildId = ''
  for (const node of next.nodes) {
    if (node.parentId === cleanId) {
      node.parentId = removed.parentId
      if (!firstChildId) firstChildId = node.id
    }
  }

  // Pick sibling candidates before deleting.
  let nextSiblingId = ''
  let prevSiblingId = ''
  for (let i = 0; i < next.nodes.length; i++) {
    const node = next.nodes[i]
    if (i === idx || node.parentId !== removed.parentId) continue
    if (i < idx) {
      prevSiblingId = node.id
    } else if (!nextSiblingId) {
      nextSiblingId = node.id
    }
  }

  next.nodes.splice(idx, 1)
  next.annotations = next.annotations.filter(ann => ann.node !== cleanId)

  if (wasActive) {
    let nextActive = ''
    if (firstChildId) {
      nextActive = firstChildId
    } else if (nextSiblingId) {
      nextActive = nextSiblingId
    } else if (prevSiblingId) {
      nextActive = prevSiblingId
    } else if (removed.parentId && next.nodes.some(n => n.id === removed.parentId)) {
      nextActive = removed.parentId
    } else if (next.nodes.length > 0) {
      nextActive = next.nodes[0].id
    }
    next.meta.activeNode = nextActive
  }
  return normalizeBrowserDocument(next)
}

/**
 * Extracts a standalone `BrowserTrailDocument` containing only `nodeId`
 * remapped to root `"n1"`, along with that node's annotations remapped to `"n1"`.
 */
export function extractSingleNodeDocument(
  doc: BrowserTrailDocument,
  nodeId: string,
): BrowserTrailDocument {
  const cleanId = nodeId.trim()
  const src = doc.nodes.find(n => n.id === cleanId)
  if (!src) {
    throw new Error(`trail node "${cleanId}" not found`)
  }
  const out = createEmptyBrowserDocument()
  out.meta = normalizeBrowserMeta({ ...doc.meta, activeNode: 'n1' })
  out.nodes = [
    {
      id: 'n1',
      parentId: '',
      title: src.title,
      url: src.url,
      active: true,
      ...(src.faviconUrl ? { faviconUrl: src.faviconUrl } : {}),
    },
  ]
  for (const ann of doc.annotations) {
    if (ann.node !== cleanId) continue
    const id = ann.id.trim() || nextAnnotationId(out)
    out.annotations.push(
      cleanAnnotation({
        ...ann,
        id,
        node: 'n1',
        rect: cloneRect(ann.rect),
        color: normalizeAnnotationColor(ann.color),
      }),
    )
  }
  return normalizeBrowserDocument(out)
}

/**
 * Validates and appends an annotation to the document.
 */
export function addAnnotation(
  doc: BrowserTrailDocument,
  ann: BrowserAnnotationInput,
): { doc: BrowserTrailDocument; annotation: BrowserAnnotation } {
  const next = cloneDocument(doc)
  const nodeId = (ann.node ?? '').trim()
  if (!nodeId || !next.nodes.some(n => n.id === nodeId)) {
    throw new Error(`trail node "${nodeId}" not found`)
  }
  const id = (ann.id ?? '').trim() || nextAnnotationId(next)
  if (next.annotations.some(existing => existing.id === id)) {
    throw new Error(`annotation "${id}" already exists`)
  }
  const quote =
    ann.quote || (!ann.pageLevel && !ann.elementLabel && ann.exact ? ann.exact : undefined)
  const created = cleanAnnotation({
    id,
    node: nodeId,
    selector: ann.selector,
    exact: ann.exact,
    elementLabel: ann.elementLabel,
    prefix: ann.prefix,
    suffix: ann.suffix,
    rect: cloneRect(ann.rect),
    color: normalizeAnnotationColor(ann.color),
    pageLevel: Boolean(ann.pageLevel),
    unanchored: Boolean(ann.unanchored),
    quote,
    body: ann.body ?? '',
  })
  next.annotations.push(created)
  return {
    doc: normalizeBrowserDocument(next),
    annotation: cleanAnnotation(created),
  }
}

/**
 * Applies optional field updates to the annotation matching `id`.
 */
export function updateAnnotation(
  doc: BrowserTrailDocument,
  id: string,
  patch: BrowserAnnotationPatch,
): BrowserTrailDocument {
  const cleanId = id.trim()
  const next = cloneDocument(doc)
  const idx = next.annotations.findIndex(a => a.id === cleanId)
  if (idx < 0) return normalizeBrowserDocument(next)

  const ann = { ...next.annotations[idx] }
  if (patch.body !== undefined) ann.body = patch.body
  if (patch.color !== undefined) ann.color = normalizeAnnotationColor(patch.color)
  if (patch.quote !== undefined) ann.quote = patch.quote || undefined
  if (patch.selector !== undefined) ann.selector = patch.selector || undefined
  if (patch.exact !== undefined) ann.exact = patch.exact || undefined
  if (patch.elementLabel !== undefined) ann.elementLabel = patch.elementLabel || undefined
  if (patch.prefix !== undefined) ann.prefix = patch.prefix || undefined
  if (patch.suffix !== undefined) ann.suffix = patch.suffix || undefined
  if (patch.clearRect || patch.rect === null) {
    delete ann.rect
  } else if (patch.rect !== undefined) {
    ann.rect = cloneRect(patch.rect)
  }
  if (patch.pageLevel !== undefined) ann.pageLevel = patch.pageLevel || undefined
  if (patch.unanchored !== undefined) ann.unanchored = patch.unanchored || undefined

  next.annotations[idx] = cleanAnnotation(ann)
  return normalizeBrowserDocument(next)
}

/**
 * Removes the annotation matching `id`.
 */
export function deleteAnnotation(doc: BrowserTrailDocument, id: string): BrowserTrailDocument {
  const cleanId = id.trim()
  const next = cloneDocument(doc)
  next.annotations = next.annotations.filter(a => a.id !== cleanId)
  return normalizeBrowserDocument(next)
}

/**
 * Updates an annotation's CSS selector (and optional rect) after DOM drift and
 * clears its `unanchored` flag.
 */
export function healAnnotationSelector(
  doc: BrowserTrailDocument,
  id: string,
  selector: string,
  rect?: AnchorRect,
): BrowserTrailDocument {
  const cleanId = id.trim()
  const next = cloneDocument(doc)
  const idx = next.annotations.findIndex(a => a.id === cleanId)
  if (idx < 0) return normalizeBrowserDocument(next)

  const ann = { ...next.annotations[idx] }
  ann.selector = selector.trim() || undefined
  delete ann.unanchored
  if (rect !== undefined) {
    ann.rect = cloneRect(rect)
  }
  next.annotations[idx] = cleanAnnotation(ann)
  return normalizeBrowserDocument(next)
}

/**
 * Converts an annotation into a page-level note by clearing element/text anchor
 * locators and setting `pageLevel: true` and clearing `unanchored`.
 */
export function convertAnnotationToPageNote(
  doc: BrowserTrailDocument,
  id: string,
): BrowserTrailDocument {
  const cleanId = id.trim()
  const next = cloneDocument(doc)
  const idx = next.annotations.findIndex(a => a.id === cleanId)
  if (idx < 0) return normalizeBrowserDocument(next)

  const ann = { ...next.annotations[idx] }
  ann.pageLevel = true
  delete ann.unanchored
  delete ann.selector
  delete ann.exact
  delete ann.elementLabel
  delete ann.prefix
  delete ann.suffix
  delete ann.rect
  next.annotations[idx] = cleanAnnotation(ann)
  return normalizeBrowserDocument(next)
}

/**
 * Batch-updates annotation anchor statuses reported by the live page overlay.
 */
export function setAnnotationStatuses(
  doc: BrowserTrailDocument,
  statuses: Record<string, AnnotationStatus>,
): BrowserTrailDocument {
  const next = cloneDocument(doc)
  next.annotations = next.annotations.map(ann => {
    const status = statuses[ann.id]
    if (!status) return ann
    const updated = { ...ann }
    if (status === 'anchored') {
      delete updated.unanchored
      delete updated.pageLevel
    } else if (status === 'unanchored') {
      updated.unanchored = true
      delete updated.pageLevel
    } else if (status === 'page_level') {
      updated.pageLevel = true
      delete updated.unanchored
    }
    return cleanAnnotation(updated)
  })
  return normalizeBrowserDocument(next)
}

/**
 * Returns a clean hostname for toolbar pills and trail dropdown rows.
 */
export function displayDomain(url: string): string {
  const trimmed = (url ?? '').trim()
  if (!trimmed) return ''
  if (/^about:/i.test(trimmed)) return trimmed
  try {
    const candidate = /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(trimmed) ? trimmed : `https://${trimmed}`
    const parsed = new URL(candidate)
    if (parsed.hostname) {
      return parsed.hostname.replace(/^www\./i, '')
    }
    if (parsed.protocol === 'file:') {
      const leaf = parsed.pathname.split('/').filter(Boolean).pop()
      return leaf || 'file'
    }
    return parsed.protocol.replace(/:$/, '') || trimmed
  } catch {
    return trimmed
  }
}

const TITLE_SITE_SEPARATORS = [' - ', ' | ', ' — ', ' – '] as const
const MAX_SITE_LABEL_LENGTH = 42
const MAX_SITE_LABEL_WORDS = 5

/**
 * Splits a page title into a clean primary title and a muted trailing site label
 * for compact single-line Trail rows (e.g. `"Meditations - Wikipedia"` ->
 * `{ title: "Meditations", site: "Wikipedia" }`). Falls back to `displayDomain(url)`
 * when no separator suffix is present and omits `site` when identical to `title`.
 */
export function formatTrailTitleAndSite(title: string, url: string): { title: string; site: string } {
  const rawTitle = (title ?? '').trim()
  const domain = displayDomain(url)
  const fallbackSite = domain && !/^about:/i.test(domain) ? domain : ''

  if (!rawTitle) {
    return { title: domain || 'New Page', site: '' }
  }

  let bestIdx = -1
  let bestSep = ''
  for (const sep of TITLE_SITE_SEPARATORS) {
    const idx = rawTitle.lastIndexOf(sep)
    if (idx > bestIdx) {
      bestIdx = idx
      bestSep = sep
    }
  }

  if (bestIdx > 0) {
    const left = rawTitle.slice(0, bestIdx).trim()
    const right = rawTitle.slice(bestIdx + bestSep.length).trim()
    if (
      left &&
      right &&
      right.length <= MAX_SITE_LABEL_LENGTH &&
      right.split(/\s+/).length <= MAX_SITE_LABEL_WORDS
    ) {
      const site = right.toLowerCase() === left.toLowerCase() ? '' : right
      return { title: left, site }
    }
  }

  const site = fallbackSite && fallbackSite.toLowerCase() !== rawTitle.toLowerCase() ? fallbackSite : ''
  return { title: rawTitle, site }
}

/** Use the complete tree when filtering so collapsed pages remain discoverable.
 * A long sequence of visits only adds indentation at actual forks. */
export function trailPageRows(items: readonly TrailTreeItem[], query: string) {
  const filter = query.trim().toLowerCase()
  const parents = new Map<string, { indent: number; site: string; title: string; fork: boolean }>()
  return items.flatMap(({ node, children, annotationCount, unanchoredCount }) => {
    const parent = parents.get(node.parentId)
    const { title, site } = formatTrailTitleAndSite(node.title, node.url)
    const indent = parent ? Math.min(3, parent.indent + Number(parent.fork)) : 0
    parents.set(node.id, { indent, site, title, fork: children.length > 1 })
    if (filter && ![node.title, node.url].some(value => value.toLowerCase().includes(filter))) return []
    return [{
      node,
      title,
      site: !filter && parent?.site === site ? '' : site,
      parentTitle: parent?.title ?? '',
      indent: filter ? 0 : indent,
      branch: !filter && Boolean(parent?.fork),
      fork: !filter && children.length > 1,
      expandable: !filter && children.length > 0,
      annotationCount,
      unanchoredCount,
    }]
  })
}
