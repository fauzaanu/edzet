// Hierarchy charts (treemap & sunburst): option normalization, strict byte-paged
// scene loading, SVG geometry builders, and deterministic local preview fallback
// mirroring internal/spreadsheets/hierarchy.go and hierarchy_svg.go.
import type {
  HierarchyNode,
  HierarchyOptions,
  HierarchyScenePage,
  HierarchySummary,
} from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartRange } from './chartSource'
import { numberText, valueText, type Value } from './formula'
import { cellRef, columnIndex, columnName, rangeCols, rangeRows } from './refs'

export type { HierarchyNode, HierarchyOptions, HierarchyScenePage, HierarchySummary }

export type HierarchyChartType = 'treemap' | 'sunburst'
export type HierarchySort = 'source' | 'descending' | 'ascending'

export const MAX_HIERARCHY_NODES = 2048
export const MAX_HIERARCHY_DEPTH = 16
export const MAX_HIERARCHY_ID_BYTES = 256
export const MAX_HIERARCHY_LABEL_BYTES = 1024
export const MAX_HIERARCHY_PATH_SEP_BYTES = 16
export const HIERARCHY_ROLE_FIELDS = ['id', 'parent', 'value', 'label'] as const
export const HIERARCHY_SORTS: readonly HierarchySort[] = ['source', 'descending', 'ascending']

export interface HierarchyColumn {
  column: string
  name: string
}

export interface HierarchyScene {
  kind: HierarchyChartType
  summary: HierarchySummary
  nodes: HierarchyNode[]
}

export interface HierarchyPlot {
  kind: HierarchyChartType
  options: HierarchyOptions
  columns: HierarchyColumn[]
  header: boolean
  firstRow: number
  rows: number
  seriesCount: number
  included: number
  excluded: Record<string, number>
  problem: string
  scene?: HierarchyScene
  /** Full reconciled node index before rootId filtering so breadcrumb labels and root picker stay available. */
  allNodes?: Array<{ id: string; parentId: string; label: string; ref: string; leaf: boolean; value: number; path: string[] }>
}

const encoder = new TextEncoder()
const graphemeSegmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })

function utf8Bytes(text: string): number {
  return encoder.encode(text).length
}

export function isHierarchyChart(type: string): type is HierarchyChartType {
  return type === 'treemap' || type === 'sunburst'
}

export function isUppercaseColumn(col: string): boolean {
  if (!col) return false
  const idx = columnIndex(col)
  return idx >= 0 && columnName(idx) === col
}

export function defaultHierarchyOptions(columns: readonly string[] = []): HierarchyOptions {
  if (columns.length >= 4) {
    return {
      id: columns[0],
      parent: columns[1],
      value: columns[2],
      label: columns[3],
      sort: 'source',
    }
  }
  if (columns.length === 3) {
    return {
      id: columns[0],
      parent: columns[1],
      value: columns[2],
      sort: 'source',
    }
  }
  if (columns.length === 2) {
    return {
      id: columns[0],
      value: columns[1],
      sort: 'source',
    }
  }
  return {
    id: columns[0] ?? '',
    value: '',
    sort: 'source',
  }
}

export function normalizeHierarchyOptions(raw?: HierarchyOptions | null): HierarchyOptions {
  const out: HierarchyOptions = {}
  const id = raw?.id?.trim() ?? ''
  const parent = raw?.parent?.trim() ?? ''
  const value = raw?.value?.trim() ?? ''
  const label = raw?.label?.trim() ?? ''
  const pathSep = raw?.pathSep ?? ''
  const rootId = raw?.rootId ?? ''
  const sort = raw?.sort?.trim() ?? ''

  if (id) out.id = id
  if (parent) out.parent = parent
  if (value) out.value = value
  if (label) out.label = label
  if (sort) out.sort = sort
  if (rootId) out.rootId = rootId
  if (pathSep) out.pathSep = pathSep
  return out
}

export function hierarchyProblem(
  options: HierarchyOptions | null | undefined,
  columns: readonly string[],
  rangeRef = '',
): string {
  if (!options) return 'Hierarchy charts require explicit ID and value column bindings.'
  const allowed = new Set(columns)
  const used = new Map<string, string>()

  const claim = (col: string | undefined, role: string, required: boolean): string => {
    const trimmed = col?.trim() ?? ''
    if (!trimmed) return required ? `Choose a column for ${role}.` : ''
    if (!isUppercaseColumn(trimmed) || !allowed.has(trimmed)) {
      return `${role} column ${trimmed} must be an uppercase column inside ${rangeRef || 'the selected range'}.`
    }
    const prev = used.get(trimmed)
    if (prev) return `${role} column ${trimmed} overlaps with ${prev}.`
    used.set(trimmed, role)
    return ''
  }

  let err = claim(options.id, 'Node ID', true)
  if (err) return err

  const hasParent = !!(options.parent?.trim())
  const hasPathSep = !!(options.pathSep && options.pathSep.length > 0)
  if (hasParent && hasPathSep) {
    return 'Clear the Parent column when using a path separator.'
  }
  if (hasParent) {
    err = claim(options.parent, 'Parent ID', false)
    if (err) return err
  }
  if (hasPathSep && utf8Bytes(options.pathSep!) > MAX_HIERARCHY_PATH_SEP_BYTES) {
    return `Path separator must be at most ${MAX_HIERARCHY_PATH_SEP_BYTES} UTF-8 bytes.`
  }

  err = claim(options.value, 'Value', true)
  if (err) return err

  if (options.label?.trim()) {
    err = claim(options.label, 'Label', false)
    if (err) return err
  }

  const sort = options.sort ?? ''
  if (sort && sort !== 'source' && sort !== 'descending' && sort !== 'ascending') {
    return 'Sort must be source, descending or ascending.'
  }

  if (options.rootId && utf8Bytes(options.rootId) > MAX_HIERARCHY_ID_BYTES) {
    return `Drill root ID must be at most ${MAX_HIERARCHY_ID_BYTES} UTF-8 bytes.`
  }
  return ''
}

// ------------------------------------------------------------ Paged IPC loader

export interface LoadHierarchySceneOptions {
  signal?: AbortSignal
  onProgress?: (loaded: number, total: number) => void
  startSequence?: number
  checkSequence?: boolean
}

export function validateHierarchyScenePage(
  page: HierarchyScenePage,
  expectedSequence: number,
  expectedOffset: number,
  expectedTotal?: number,
  checkSequence = true,
) {
  if (checkSequence && page.sequence !== expectedSequence) {
    throw new Error('Hierarchy page sequence mismatch. Refresh the inspector.')
  }
  if (
    !Number.isSafeInteger(page.offset) ||
    page.offset !== expectedOffset ||
    !Number.isSafeInteger(page.totalItems) ||
    page.totalItems < 0 ||
    (expectedTotal !== undefined && page.totalItems !== expectedTotal) ||
    !page.summary ||
    !isHierarchyChart(page.summary.kind)
  ) {
    throw new Error('Invalid hierarchy scene page. Refresh the inspector.')
  }
  const nodes = page.nodes ?? []
  const count = nodes.length
  const next = page.offset + count
  if (
    next > page.totalItems ||
    (page.offset < page.totalItems && count === 0) ||
    (next < page.totalItems ? page.nextOffset !== next : page.nextOffset != null)
  ) {
    throw new Error('Invalid hierarchy scene pagination. Refresh the inspector.')
  }
}

export async function loadHierarchyScene(
  readPage: (offset: number, sequence: number) => Promise<HierarchyScenePage | undefined>,
  options: LoadHierarchySceneOptions = {},
): Promise<HierarchyScene | undefined> {
  const { signal, onProgress, startSequence = 1, checkSequence = true } = options
  let offset = 0
  let sequence = startSequence
  let expectedTotal: number | undefined
  let summary: HierarchySummary | undefined
  const nodes: HierarchyNode[] = []

  while (true) {
    if (signal?.aborted) return undefined
    const page = await readPage(offset, sequence)
    if (signal?.aborted || !page) return undefined
    validateHierarchyScenePage(page, sequence, offset, expectedTotal, checkSequence)
    if (expectedTotal === undefined) {
      expectedTotal = page.totalItems
      summary = {
        ...page.summary,
        drillPath: page.summary.drillPath ? [...page.summary.drillPath] : page.summary.drillPath,
      }
    }
    if (page.nodes?.length) {
      for (const n of page.nodes) {
        nodes.push({
          ...n,
          path: n.path ? [...n.path] : [],
        })
      }
    }
    onProgress?.(nodes.length, expectedTotal)
    if (page.nextOffset == null) break
    if (page.nextOffset <= offset) {
      throw new Error('Invalid hierarchy scene progress. Refresh the inspector.')
    }
    offset = page.nextOffset
    sequence++
  }

  if (!summary || expectedTotal === undefined || nodes.length !== expectedTotal) {
    throw new Error('Incomplete hierarchy scene. Refresh the inspector.')
  }
  return {
    kind: summary.kind as HierarchyChartType,
    summary,
    nodes,
  }
}

// --------------------------------------------------- Local preview computation

class CompensatedSum {
  private sum = 0
  private comp = 0
  add(x: number) {
    const t = this.sum + x
    if (Math.abs(this.sum) >= Math.abs(x)) {
      this.comp += (this.sum - t) + x
    } else {
      this.comp += (x - t) + this.sum
    }
    this.sum = t
  }
  total() {
    return this.sum + this.comp
  }
}

interface RawNode {
  id: string
  parentID: string
  label: string
  ref: string
  parentRef: string
  valRef: string
  valBlankReason: string
  hasExplicitVal: boolean
  explicitVal: number
  explicitRow: boolean
  synthetic: boolean
  sourceOrder: number
  depth: number
  value: number
  path: string[]
  children: RawNode[]
  pruned: boolean
}

function cellKind(v: Value, isFormulaCell: boolean): string {
  if (v.kind === 'number') return Number.isFinite(v.num) ? 'number' : 'error'
  if (v.kind === 'empty') return 'blank'
  if (v.kind === 'bool') return 'boolean'
  if (v.kind === 'error') return 'error'
  if (!v.text && isFormulaCell) return 'formulaEmpty'
  return 'text'
}

interface RectBox {
  x: number
  y: number
  w: number
  h: number
}

function squarifyPartition(items: RawNode[], totalVal: number, rx: number, ry: number, rw: number, rh: number): RectBox[] {
  const out: RectBox[] = items.map(() => ({ x: rx, y: ry, w: 0, h: 0 }))
  if (totalVal <= 0 || rw <= 0 || rh <= 0) return out
  const posIdx: number[] = []
  for (let i = 0; i < items.length; i++) {
    if (items[i].value > 0) posIdx.push(i)
  }
  if (!posIdx.length) return out

  const worstAspect = (strip: number[], stripVal: number, remVal: number, remW: number, remH: number) => {
    if (stripVal <= 0 || remVal <= 0 || remW <= 0 || remH <= 0) return Infinity
    const frac = stripVal / remVal
    const thick = remW >= remH ? remW * frac : remH * frac
    const span = remW >= remH ? remH : remW
    if (thick <= 0 || span <= 0) return Infinity
    let worst = 0
    for (const idx of strip) {
      const length = span * (items[idx].value / stripVal)
      if (length <= 0) continue
      const ratio = Math.max(thick / length, length / thick)
      if (ratio > worst) worst = ratio
    }
    return worst
  }

  let remX = rx
  let remY = ry
  let remW = rw
  let remH = rh
  let remVal = totalVal
  let k = 0
  while (k < posIdx.length) {
    const strip = [posIdx[k]]
    let stripVal = items[posIdx[k]].value
    let best = worstAspect(strip, stripVal, remVal, remW, remH)
    k++
    while (k < posIdx.length) {
      const nextIdx = posIdx[k]
      const candVal = stripVal + items[nextIdx].value
      strip.push(nextIdx)
      const cand = worstAspect(strip, candVal, remVal, remW, remH)
      if (cand <= best + 1e-12) {
        stripVal = candVal
        best = cand
        k++
      } else {
        strip.pop()
        break
      }
    }
    const isLastStrip = k === posIdx.length
    let frac = stripVal / remVal
    if (isLastStrip || frac > 1) frac = 1
    if (remW >= remH) {
      const stripW = isLastStrip ? remW : remW * frac
      let curY = remY
      for (let j = 0; j < strip.length; j++) {
        const idx = strip[j]
        const itemH = Math.max(0, j === strip.length - 1 ? remY + remH - curY : remH * (items[idx].value / stripVal))
        out[idx] = { x: remX, y: curY, w: stripW, h: itemH }
        curY += itemH
      }
      remX += stripW
      remW -= stripW
    } else {
      const stripH = isLastStrip ? remH : remH * frac
      let curX = remX
      for (let j = 0; j < strip.length; j++) {
        const idx = strip[j]
        const itemW = Math.max(0, j === strip.length - 1 ? remX + remW - curX : remW * (items[idx].value / stripVal))
        out[idx] = { x: curX, y: remY, w: itemW, h: stripH }
        curX += itemW
      }
      remY += stripH
      remH -= stripH
    }
    remVal = Math.max(0, remVal - stripVal)
  }
  return out
}

function layoutTreemapNodes(
  siblings: RawNode[],
  viewTotal: number,
  rx: number,
  ry: number,
  rw: number,
  rh: number,
  depth: number,
  out: HierarchyNode[],
) {
  const sibSum = new CompensatedSum()
  for (const n of siblings) sibSum.add(n.value)
  const boxes = squarifyPartition(siblings, sibSum.total(), rx, ry, rw, rh)
  for (let i = 0; i < siblings.length; i++) {
    const n = siblings[i]
    const box = boxes[i]
    const share = viewTotal > 0 ? n.value / viewTotal : 0
    out.push({
      id: n.id,
      ...(n.parentID ? { parentId: n.parentID } : {}),
      label: n.label,
      ref: n.ref,
      depth,
      value: n.value,
      share,
      leaf: n.children.length === 0,
      ...(n.synthetic ? { synthetic: true } : {}),
      path: [...n.path],
      x: box.x,
      y: box.y,
      w: box.w,
      h: box.h,
    })
    if (n.children.length > 0) {
      layoutTreemapNodes(n.children, viewTotal, box.x, box.y, box.w, box.h, depth + 1, out)
    }
  }
}

function layoutSunburstNodes(
  siblings: RawNode[],
  viewTotal: number,
  startAngle: number,
  endAngle: number,
  innerStart: number,
  ringWidth: number,
  depth: number,
  out: HierarchyNode[],
) {
  const sibSum = new CompensatedSum()
  for (const n of siblings) sibSum.add(n.value)
  const parentTotal = sibSum.total()
  const innerR = innerStart + depth * ringWidth
  const outerR = innerStart + (depth + 1) * ringWidth
  const totalSpan = endAngle - startAngle
  let cur = startAngle
  let lastPos = -1
  for (let i = 0; i < siblings.length; i++) {
    if (siblings[i].value > 0) lastPos = i
  }
  for (let i = 0; i < siblings.length; i++) {
    const n = siblings[i]
    const a0 = cur
    let a1 = cur
    if (parentTotal > 0 && n.value > 0) {
      a1 = i === lastPos ? endAngle : cur + totalSpan * (n.value / parentTotal)
      cur = a1
    }
    const share = viewTotal > 0 ? n.value / viewTotal : 0
    out.push({
      id: n.id,
      ...(n.parentID ? { parentId: n.parentID } : {}),
      label: n.label,
      ref: n.ref,
      depth,
      value: n.value,
      share,
      leaf: n.children.length === 0,
      ...(n.synthetic ? { synthetic: true } : {}),
      path: [...n.path],
      startAngle: a0,
      endAngle: a1,
      innerR,
      outerR,
    })
    if (n.children.length > 0) {
      layoutSunburstNodes(n.children, viewTotal, a0, a1, innerStart, ringWidth, depth + 1, out)
    }
  }
}

export function buildLocalHierarchyPlot(
  range: ChartRange,
  valueFn: (row: number, col: number) => Value,
  headers: 'auto' | 'first' | 'none',
  type: HierarchyChartType,
  rawOptions?: HierarchyOptions | null,
  formulaFn?: (row: number, col: number) => boolean,
): HierarchyPlot {
  const colIndices = range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i)
  const colLetters = colIndices.map(c => columnName(c))
  const totalRows = rangeRows(range)
  const options = normalizeHierarchyOptions(rawOptions)

  const read = (row: number, col: number) => ({
    val: valueFn(row, col),
    formula: formulaFn ? formulaFn(row, col) : false,
  })

  const buildColumns = (hasHeader: boolean): HierarchyColumn[] =>
    colIndices.map((colIdx, idx) => {
      const col = colLetters[idx]
      const text = hasHeader ? valueText(valueFn(range.start.row, colIdx)).trim() : ''
      return { column: col, name: text || `Column ${col}` }
    })

  // Detect header using bound role columns when valid, otherwise all range columns.
  const roleIndices: number[] = []
  const addRoleIdx = (col?: string) => {
    if (!col || !isUppercaseColumn(col)) return
    const idx = columnIndex(col)
    if (colIndices.includes(idx) && !roleIndices.includes(idx)) roleIndices.push(idx)
  }
  addRoleIdx(options.id)
  addRoleIdx(options.parent)
  addRoleIdx(options.value)
  addRoleIdx(options.label)
  const headerCheckCols = roleIndices.length > 0 ? roleIndices : colIndices
  const header =
    headers === 'first' ||
    (headers === 'auto' &&
      totalRows > 1 &&
      headerCheckCols.every(colIdx => {
        const v = valueFn(range.start.row, colIdx)
        return v.kind === 'text' && v.text.trim() !== ''
      }))

  const firstRowIdx = range.start.row + (header ? 1 : 0)
  const dataRows = Math.max(0, range.end.row - firstRowIdx + 1)
  const columns = buildColumns(header)
  const excluded: Record<string, number> = {}

  const fail = (problem: string): HierarchyPlot => ({
    kind: type,
    options,
    columns,
    header,
    firstRow: firstRowIdx + 1,
    rows: dataRows,
    seriesCount: roleIndices.length,
    included: 0,
    excluded,
    problem,
  })

  const validationError = hierarchyProblem(options, colLetters)
  if (validationError) return fail(validationError)

  const idCol = columnIndex(options.id!)
  const parentCol = options.parent ? columnIndex(options.parent) : -1
  const valCol = columnIndex(options.value!)
  const lblCol = options.label ? columnIndex(options.label) : -1
  const sortMode: HierarchySort =
    options.sort === 'descending' || options.sort === 'ascending' ? options.sort : 'source'
  const pathMode = !options.parent && !!options.pathSep

  const nodes: RawNode[] = []
  const nodeByID = new Map<string, RawNode>()
  let orderSeq = 0

  const recordExclusion = (reason: string) => {
    excluded[reason] = (excluded[reason] ?? 0) + 1
  }

  const addNode = (node: Omit<RawNode, 'sourceOrder' | 'depth' | 'value' | 'path' | 'children' | 'pruned'>): string => {
    if (nodes.length >= MAX_HIERARCHY_NODES) {
      return `${node.ref}: hierarchy exceeds maximum of ${MAX_HIERARCHY_NODES} nodes`
    }
    const full: RawNode = {
      ...node,
      sourceOrder: orderSeq++,
      depth: 0,
      value: 0,
      path: [],
      children: [],
      pruned: false,
    }
    nodes.push(full)
    nodeByID.set(full.id, full)
    return ''
  }

  for (let row = firstRowIdx; row <= range.end.row; row++) {
    const idRef = cellRef({ row, col: idCol })
    const idCell = read(row, idCol)
    const idKind = cellKind(idCell.val, idCell.formula)
    const idText = valueText(idCell.val)
    if (idKind === 'blank' || idKind === 'formulaEmpty' || idKind === 'error' || !idText.trim()) {
      recordExclusion(idKind === 'text' ? 'blank' : idKind)
      continue
    }
    if (utf8Bytes(idText) > MAX_HIERARCHY_ID_BYTES) {
      return fail(`${idRef}: hierarchy node ID exceeds ${MAX_HIERARCHY_ID_BYTES} UTF-8 bytes`)
    }

    const valRef = cellRef({ row, col: valCol })
    const valCell = read(row, valCol)
    const valKind = cellKind(valCell.val, valCell.formula)
    let hasExplicitVal = false
    let explicitVal = 0
    let valBlankReason = ''
    if (valKind === 'number') {
      const num = valCell.val.kind === 'number' ? valCell.val.num : NaN
      if (!Number.isFinite(num) || num < 0) {
        return fail(`${valRef}: hierarchy value must be finite and nonnegative`)
      }
      hasExplicitVal = true
      explicitVal = num
    } else if (valKind === 'blank' || valKind === 'formulaEmpty') {
      valBlankReason = valKind
    } else {
      recordExclusion(valKind)
      continue
    }

    let labelText = ''
    if (lblCol >= 0) {
      const lblRef = cellRef({ row, col: lblCol })
      const lblCell = read(row, lblCol)
      const lblKind = cellKind(lblCell.val, lblCell.formula)
      if (lblKind === 'error') {
        return fail(`${lblRef}: hierarchy label error ${valueText(lblCell.val)}`)
      }
      if (lblKind !== 'blank' && lblKind !== 'formulaEmpty') {
        labelText = valueText(lblCell.val)
        if (utf8Bytes(labelText) > MAX_HIERARCHY_LABEL_BYTES) {
          return fail(`${lblRef}: hierarchy label exceeds ${MAX_HIERARCHY_LABEL_BYTES} UTF-8 bytes`)
        }
      }
    }

    if (pathMode) {
      const sep = options.pathSep!
      const trimmed = idText.startsWith(sep) ? idText.slice(sep.length) : idText
      const segs = trimmed.split(sep)
      if (!segs.length) {
        return fail(`${idRef}: hierarchy path "${idText}" is empty`)
      }
      for (const seg of segs) {
        if (!seg.trim()) {
          return fail(`${idRef}: hierarchy path "${idText}" contains an empty segment`)
        }
      }
      if (segs.length - 1 > MAX_HIERARCHY_DEPTH) {
        return fail(`${idRef}: hierarchy path "${idText}" exceeds maximum depth of ${MAX_HIERARCHY_DEPTH}`)
      }
      let ancestorID = ''
      for (let segIdx = 0; segIdx < segs.length; segIdx++) {
        const seg = segs[segIdx]
        const prevAncestor = ancestorID
        ancestorID = segIdx === 0 ? seg : prevAncestor + sep + seg
        if (utf8Bytes(ancestorID) > MAX_HIERARCHY_ID_BYTES) {
          return fail(`${idRef}: hierarchy path ID "${ancestorID}" exceeds ${MAX_HIERARCHY_ID_BYTES} UTF-8 bytes`)
        }
        const isTarget = segIdx === segs.length - 1
        const existing = nodeByID.get(ancestorID)
        if (!isTarget) {
          if (!existing) {
            const err = addNode({
              id: ancestorID,
              parentID: prevAncestor,
              label: seg,
              ref: idRef,
              parentRef: idRef,
              valRef: '',
              valBlankReason: '',
              hasExplicitVal: false,
              explicitVal: 0,
              explicitRow: false,
              synthetic: true,
            })
            if (err) return fail(err)
          }
          continue
        }
        const display = labelText || seg
        if (existing) {
          if (existing.explicitRow) {
            return fail(`Duplicate hierarchy node ID "${ancestorID}" at ${existing.ref} and ${idRef}`)
          }
          existing.explicitRow = true
          existing.synthetic = false
          existing.ref = idRef
          existing.parentRef = idRef
          existing.valRef = valRef
          existing.valBlankReason = valBlankReason
          existing.hasExplicitVal = hasExplicitVal
          existing.explicitVal = explicitVal
          existing.label = display
        } else {
          const err = addNode({
            id: ancestorID,
            parentID: prevAncestor,
            label: display,
            ref: idRef,
            parentRef: idRef,
            valRef,
            valBlankReason,
            hasExplicitVal,
            explicitVal,
            explicitRow: true,
            synthetic: false,
          })
          if (err) return fail(err)
        }
      }
      continue
    }

    let parentID = ''
    let parentRef = ''
    if (parentCol >= 0) {
      const pRef = cellRef({ row, col: parentCol })
      const pCell = read(row, parentCol)
      const pKind = cellKind(pCell.val, pCell.formula)
      if (pKind === 'error') {
        return fail(`${pRef}: hierarchy parent error ${valueText(pCell.val)}`)
      }
      if (pKind !== 'blank' && pKind !== 'formulaEmpty') {
        const pText = valueText(pCell.val)
        if (pText.trim()) {
          if (utf8Bytes(pText) > MAX_HIERARCHY_ID_BYTES) {
            return fail(`${pRef}: hierarchy parent ID exceeds ${MAX_HIERARCHY_ID_BYTES} UTF-8 bytes`)
          }
          parentID = pText
          parentRef = pRef
        }
      }
    }
    const dup = nodeByID.get(idText)
    if (dup) {
      return fail(`Duplicate hierarchy node ID "${idText}" at ${dup.ref} and ${idRef}`)
    }
    const err = addNode({
      id: idText,
      parentID,
      label: labelText || idText,
      ref: idRef,
      parentRef,
      valRef,
      valBlankReason,
      hasExplicitVal,
      explicitVal,
      explicitRow: true,
      synthetic: false,
    })
    if (err) return fail(err)
  }

  // Validate missing parents and self-loops.
  for (const n of nodes) {
    if (!n.parentID) continue
    if (n.parentID === n.id) {
      return fail(`${n.parentRef}: hierarchy cycle detected at node "${n.id}" (self-parent)`)
    }
    if (!nodeByID.has(n.parentID)) {
      return fail(`${n.parentRef}: missing parent "${n.parentID}" for node "${n.id}"`)
    }
  }

  // 3-color cycle DFS & depth calculation.
  const state = new Map<string, number>()
  for (const start of nodes) {
    if (state.get(start.id) === 2) continue
    const chain: RawNode[] = []
    let cur: RawNode | undefined = start
    while (cur && state.get(cur.id) !== 2) {
      if (state.get(cur.id) === 1) {
        const loopStart = Math.max(0, chain.indexOf(cur))
        const cycleIDs = [...chain.slice(loopStart).map(it => it.id), cur.id]
        const offender = chain[loopStart]
        return fail(`${offender.parentRef}: hierarchy cycle detected at node "${offender.id}" (${cycleIDs.join(' -> ')})`)
      }
      state.set(cur.id, 1)
      chain.push(cur)
      cur = cur.parentID ? nodeByID.get(cur.parentID) : undefined
    }
    let baseDepth = cur ? cur.depth : -1
    for (let i = chain.length - 1; i >= 0; i--) {
      baseDepth++
      const item = chain[i]
      item.depth = baseDepth
      state.set(item.id, 2)
      if (item.depth > MAX_HIERARCHY_DEPTH) {
        return fail(`${item.ref}: hierarchy node "${item.id}" exceeds maximum depth of ${MAX_HIERARCHY_DEPTH}`)
      }
    }
  }

  // Attach children and build stable root-to-node drill paths.
  const topRoots: RawNode[] = []
  for (const n of nodes) {
    if (!n.parentID) topRoots.push(n)
    else nodeByID.get(n.parentID)!.children.push(n)
  }
  const buildPaths = (n: RawNode, prefix: string[]) => {
    n.path = [...prefix, n.id]
    for (const child of n.children) buildPaths(child, n.path)
  }
  for (const root of topRoots) buildPaths(root, [])

  // Bottom-up reconciliation.
  let reconcileError = ''
  const reconcile = (n: RawNode): boolean => {
    if (reconcileError) return false
    if (n.children.length > 0) {
      const kept: RawNode[] = []
      const sum = new CompensatedSum()
      for (const child of n.children) {
        if (reconcile(child)) {
          kept.push(child)
          sum.add(child.value)
        }
        if (reconcileError) return false
      }
      n.children = kept
      if (kept.length > 0) {
        const childTotal = sum.total()
        if (!Number.isFinite(childTotal)) {
          reconcileError = `${n.ref}: reconciled total for node "${n.id}" overflows finite numbers`
          return false
        }
        if (n.hasExplicitVal) {
          const tol = 1e-9 * Math.max(1, Math.max(Math.abs(n.explicitVal), Math.abs(childTotal)))
          if (Math.abs(n.explicitVal - childTotal) > tol) {
            reconcileError = `${n.valRef}: parent node "${n.id}" value ${numberText(n.explicitVal)} does not match sum of children ${numberText(childTotal)}`
            return false
          }
        }
        n.value = childTotal
        return true
      }
    }
    if (!n.hasExplicitVal) {
      n.pruned = true
      if (n.explicitRow) {
        recordExclusion(n.valBlankReason || 'blank')
      }
      return false
    }
    n.value = n.explicitVal
    return true
  }

  const activeTopRoots: RawNode[] = []
  for (const root of topRoots) {
    if (reconcile(root)) activeTopRoots.push(root)
    if (reconcileError) return fail(reconcileError)
  }

  // Snapshot all active reconciled nodes for drill root selection & breadcrumb labels.
  const allNodes: NonNullable<HierarchyPlot['allNodes']> = []
  const collectAll = (n: RawNode) => {
    allNodes.push({
      id: n.id,
      parentId: n.parentID,
      label: n.label,
      ref: n.ref,
      leaf: n.children.length === 0,
      value: n.value,
      path: [...n.path],
    })
    for (const child of n.children) collectAll(child)
  }
  for (const root of activeTopRoots) collectAll(root)

  // Resolve drill-down rootId.
  let activeRoots = activeTopRoots
  let drillPath: string[] | undefined
  if (options.rootId) {
    const target = nodeByID.get(options.rootId)
    if (!target || target.pruned) {
      return fail(`Drill root "${options.rootId}" was not found in the hierarchy.`)
    }
    activeRoots = [target]
    drillPath = [...target.path]
  }

  // Deterministic sibling sorting (drill paths stay invariant).
  const sortSiblings = (list: RawNode[]) => {
    if (sortMode === 'descending') {
      list.sort((a, b) => (b.value !== a.value ? b.value - a.value : a.sourceOrder - b.sourceOrder))
    } else if (sortMode === 'ascending') {
      list.sort((a, b) => (a.value !== b.value ? a.value - b.value : a.sourceOrder - b.sourceOrder))
    } else {
      list.sort((a, b) => a.sourceOrder - b.sourceOrder)
    }
  }
  const sortSubtree = (list: RawNode[]) => {
    sortSiblings(list)
    for (const item of list) {
      if (item.children.length > 0) sortSubtree(item.children)
    }
  }
  sortSubtree(activeRoots)

  const totalSum = new CompensatedSum()
  for (const root of activeRoots) totalSum.add(root.value)
  const totalValue = totalSum.total()
  if (!Number.isFinite(totalValue)) {
    return fail('Hierarchy total overflows finite numbers.')
  }

  let maxRelDepth = 0
  const measure = (n: RawNode, relDepth: number) => {
    if (relDepth > maxRelDepth) maxRelDepth = relDepth
    for (const child of n.children) measure(child, relDepth + 1)
  }
  for (const root of activeRoots) measure(root, 0)

  const sceneNodes: HierarchyNode[] = []
  if (type === 'treemap') {
    layoutTreemapNodes(activeRoots, totalValue, 0, 0, 1, 1, 0, sceneNodes)
  } else {
    const sunburstInnerStart = 0.18
    const ringWidth = (1 - sunburstInnerStart) / (maxRelDepth + 1)
    layoutSunburstNodes(activeRoots, totalValue, 0, 2 * Math.PI, sunburstInnerStart, ringWidth, 0, sceneNodes)
  }

  let leafCount = 0
  let zeroCount = 0
  for (const node of sceneNodes) {
    if (node.leaf) leafCount++
    if (node.value === 0) zeroCount++
  }

  const summary: HierarchySummary = {
    kind: type,
    nodeCount: sceneNodes.length,
    leafCount,
    rootCount: activeRoots.length,
    maxDepth: maxRelDepth,
    totalValue,
    ...(zeroCount ? { zeroCount } : {}),
    sort: sortMode,
    ...(options.rootId ? { rootId: options.rootId } : {}),
    ...(drillPath?.length ? { drillPath } : {}),
    ...(pathMode ? { pathMode: true } : {}),
  }

  return {
    kind: type,
    options,
    columns,
    header,
    firstRow: firstRowIdx + 1,
    rows: dataRows,
    seriesCount: roleIndices.length,
    included: leafCount,
    excluded,
    problem: '',
    scene: {
      kind: type,
      summary,
      nodes: sceneNodes,
    },
    allNodes,
  }
}

// -------------------------------------------------- Pure SVG geometry builders

export function hierarchyNumber(v: number): string {
  if (!Number.isFinite(v)) return '—'
  return numberText(v)
}

export function hierarchyPercent(share: number): string {
  if (!Number.isFinite(share)) return '0.0%'
  return `${(share * 100).toFixed(1)}%`
}

export function shortenHierarchyLabel(label: string, maxGraphemes: number): string {
  if (maxGraphemes <= 0) return ''
  let out = ''
  let count = 0
  for (const { segment } of graphemeSegmenter.segment(label)) {
    if (count >= maxGraphemes) return out + '…'
    out += segment
    count++
  }
  return out
}

/**
 * Assigns categorical branch colors. When a single root spans the whole view
 * and has children, colors branch at depth 1 so sibling subtrees stay visually
 * distinct instead of painting the entire chart one monochrome hue.
 */
export function hierarchyBranchColorIndex(nodes: readonly HierarchyNode[]): Map<string, number> {
  const keyToIdx = new Map<string, number>()
  const nodeToIdx = new Map<string, number>()
  let rootCount = 0
  let hasDepth1 = false
  for (const n of nodes) {
    if (n.depth === 0) rootCount++
    else if (n.depth === 1) hasDepth1 = true
  }
  const colorDepth = rootCount === 1 && hasDepth1 ? 1 : 0
  let next = 0
  for (const n of nodes) {
    let key = n.id
    const path = n.path ?? []
    if (n.depth <= colorDepth) {
      key = n.id
    } else if (path.length > 0) {
      const targetPos = path.length - 1 - (n.depth - colorDepth)
      key = targetPos >= 0 && targetPos < path.length ? path[targetPos] : path[0]
    }
    let idx = keyToIdx.get(key)
    if (idx === undefined) {
      idx = next++
      keyToIdx.set(key, idx)
    }
    nodeToIdx.set(n.id, idx)
  }
  return nodeToIdx
}

export interface TreemapRectItem {
  node: HierarchyNode
  x: number
  y: number
  w: number
  h: number
  colorIndex: number
  fillOpacity: number
  showLabel: boolean
  showValue: boolean
  maxChars: number
}

export function treemapRects(
  nodes: readonly HierarchyNode[],
  box: { x: number; y: number; width: number; height: number },
): TreemapRectItem[] {
  const colorMap = hierarchyBranchColorIndex(nodes)
  const internals: TreemapRectItem[] = []
  const leaves: TreemapRectItem[] = []

  for (const node of nodes) {
    const nw = node.w ?? 0
    const nh = node.h ?? 0
    if (nw <= 0 || nh <= 0) continue
    const x = box.x + (node.x ?? 0) * box.width
    const y = box.y + (node.y ?? 0) * box.height
    const w = nw * box.width
    const h = nh * box.height
    const colorIndex = colorMap.get(node.id) ?? 0
    if (!node.leaf) {
      internals.push({
        node,
        x,
        y,
        w,
        h,
        colorIndex,
        fillOpacity: Math.max(0.08, 0.22 - 0.03 * node.depth),
        showLabel: false,
        showValue: false,
        maxChars: 0,
      })
    } else {
      leaves.push({
        node,
        x,
        y,
        w,
        h,
        colorIndex,
        fillOpacity: Math.max(0.55, 0.88 - 0.06 * node.depth),
        showLabel: w >= 52 && h >= 22,
        showValue: w >= 52 && h >= 36,
        maxChars: Math.max(4, Math.floor((w - 12) / 7)),
      })
    }
  }
  return [...internals, ...leaves]
}

export function sunburstPoint(cx: number, cy: number, radius: number, theta: number): [number, number] {
  return [cx + radius * Math.sin(theta), cy - radius * Math.cos(theta)]
}

/** Builds a closed SVG path for one sunburst arc sector (including full 2π rings via evenodd). */
export function sunburstSectorPath(
  cx: number,
  cy: number,
  innerR: number,
  outerR: number,
  startAngle: number,
  endAngle: number,
): string {
  const span = endAngle - startAngle
  if (span <= 0 || outerR <= innerR) return ''
  if (span >= 2 * Math.PI - 1e-9) {
    // Two half-circles for outer ring and inner hole so fill-rule="evenodd" fills the annulus cleanly.
    const rO = outerR.toFixed(3)
    const rI = innerR.toFixed(3)
    const outer = `M${cx.toFixed(3)} ${(cy - outerR).toFixed(3)} A${rO} ${rO} 0 1 1 ${cx.toFixed(3)} ${(cy + outerR).toFixed(3)} A${rO} ${rO} 0 1 1 ${cx.toFixed(3)} ${(cy - outerR).toFixed(3)} Z`
    if (innerR <= 0) return outer
    const inner = ` M${cx.toFixed(3)} ${(cy - innerR).toFixed(3)} A${rI} ${rI} 0 1 0 ${cx.toFixed(3)} ${(cy + innerR).toFixed(3)} A${rI} ${rI} 0 1 0 ${cx.toFixed(3)} ${(cy - innerR).toFixed(3)} Z`
    return outer + inner
  }
  const [ox1, oy1] = sunburstPoint(cx, cy, outerR, startAngle)
  const [ox2, oy2] = sunburstPoint(cx, cy, outerR, endAngle)
  const [ix2, iy2] = sunburstPoint(cx, cy, innerR, endAngle)
  const [ix1, iy1] = sunburstPoint(cx, cy, innerR, startAngle)
  const large = span > Math.PI ? 1 : 0
  return `M${ox1.toFixed(3)} ${oy1.toFixed(3)} A${outerR.toFixed(3)} ${outerR.toFixed(3)} 0 ${large} 1 ${ox2.toFixed(3)} ${oy2.toFixed(3)} L${ix2.toFixed(3)} ${iy2.toFixed(3)} A${innerR.toFixed(3)} ${innerR.toFixed(3)} 0 ${large} 0 ${ix1.toFixed(3)} ${iy1.toFixed(3)} Z`
}

export interface SunburstSectorItem {
  node: HierarchyNode
  path: string
  isFullRing: boolean
  labelX: number
  labelY: number
  showLabel: boolean
  maxChars: number
  colorIndex: number
  fillOpacity: number
}

export function sunburstSectors(
  nodes: readonly HierarchyNode[],
  cx: number,
  cy: number,
  maxR: number,
): SunburstSectorItem[] {
  const colorMap = hierarchyBranchColorIndex(nodes)
  const out: SunburstSectorItem[] = []
  for (const node of nodes) {
    const start = node.startAngle ?? 0
    const end = node.endAngle ?? 0
    const rI = (node.innerR ?? 0) * maxR
    const rO = (node.outerR ?? 0) * maxR
    const span = end - start
    if (span <= 0 || rO <= rI) continue
    const path = sunburstSectorPath(cx, cy, rI, rO, start, end)
    if (!path) continue
    const midR = (rI + rO) / 2
    const midA = (start + end) / 2
    const [labelX, labelY] = sunburstPoint(cx, cy, midR, midA)
    const arcLen = span * midR
    const ringThickness = rO - rI
    const usableSpan = Math.min(arcLen, Math.max(ringThickness * 1.9, 44))
    const showLabel = arcLen >= 42 && ringThickness >= 18
    out.push({
      node,
      path,
      isFullRing: span >= 2 * Math.PI - 1e-9,
      labelX,
      labelY,
      showLabel,
      maxChars: Math.max(3, Math.floor((usableSpan - 12) / 6.8)),
      colorIndex: colorMap.get(node.id) ?? 0,
      fillOpacity: Math.max(0.45, 0.9 - 0.1 * node.depth),
    })
  }
  return out
}

export interface HierarchyBreadcrumb {
  id: string
  label: string
  current: boolean
}

/**
 * Builds stable drill-down breadcrumbs keyed strictly by node ID so switching
 * sort order never alters or invalidates the breadcrumb path.
 */
export function buildHierarchyBreadcrumbs(
  drillPath: readonly string[] | null | undefined,
  labelLookup: ReadonlyMap<string, string>,
): HierarchyBreadcrumb[] {
  const ids = drillPath ?? []
  return ids.map((id, idx) => ({
    id,
    label: labelLookup.get(id) ?? id,
    current: idx === ids.length - 1,
  }))
}

/** Counts how many nodes share each display label so UI can disambiguate with stable ID. */
export function duplicateLabelCounts(nodes: readonly { label: string }[]): Map<string, number> {
  const counts = new Map<string, number>()
  for (const n of nodes) {
    counts.set(n.label, (counts.get(n.label) ?? 0) + 1)
  }
  return counts
}
